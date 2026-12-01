package uploader

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

// chmodsOn returns the modes requested on p (the live path, not a temp file).
func chmodsOn(rec *setstatRecorder, p string) []uint32 {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var modes []uint32
	for _, c := range rec.calls {
		if c.path == p {
			modes = append(modes, c.mode&0o777)
		}
	}
	return modes
}

func resetCalls(rec *setstatRecorder) {
	rec.mu.Lock()
	rec.calls = nil
	rec.mu.Unlock()
}

// Issue #323, finding 1: switching permissions.files under sync used to reach
// only files whose content changed afterwards, because the chmod lives in the
// upload. The docs' own remedy for world-writable files from a Windows runner
// (files: "0644") therefore fixed nothing that was already deployed.
func TestSyncReappliesAChangedFileModeToUnchangedFiles(t *testing.T) {
	rec := &setstatRecorder{}
	srv := startTestServer(t, withSetstatRecorder(rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "css/site.css": "body{}"})

	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	resetCalls(rec)
	mode := fs.FileMode(0o640)
	cfg := syncConfig(srv, local)
	cfg.FileMode = &mode
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 0 {
		t.Fatalf("uploaded %d file(s); the test needs unchanged content", stats.FilesUploaded)
	}
	for _, p := range []string{"/www/index.html", "/www/css/site.css"} {
		if got := chmodsOn(rec, p); len(got) != 1 || got[0] != 0o640 {
			t.Errorf("%s: chmod requests %o, want exactly one 0640", p, got)
		}
	}
	if e := readRemoteManifest(t, srv).Files["index.html"]; !e.modeMatches(0o640) {
		t.Errorf("the manifest does not record the requested mode: %+v", e)
	}

	// Nothing changed since: no request at all.
	resetCalls(rec)
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := chmodsOn(rec, "/www/index.html"); len(got) != 0 {
		t.Errorf("a no-op sync still chmods: %o", got)
	}
}

// A manifest written before the mode was recorded cannot say what was
// requested, so the first sync after upgrading sets it once and records it.
func TestSyncSetsTheModeOnceForAnOlderManifest(t *testing.T) {
	rec := &setstatRecorder{}
	srv := startTestServer(t, withSetstatRecorder(rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// Rewrite the manifest without the mode field, as v3.8.x wrote it.
	m := readRemoteManifest(t, srv)
	for rel, e := range m.Files {
		e.Mode = nil
		m.Files[rel] = e
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"mode"`) {
		t.Fatalf("the rewritten manifest still carries a mode: %s", data)
	}
	writeRemoteFiles(t, srv, map[string]string{"/www/" + manifestName: string(data)})

	resetCalls(rec)
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := chmodsOn(rec, "/www/index.html"); len(got) != 1 {
		t.Errorf("chmod requests %o, want exactly one", got)
	}
	if e := readRemoteManifest(t, srv).Files["index.html"]; e.Mode == nil {
		t.Error("the mode was not recorded after the upgrade run")
	}
}

// A dry run reports the chmods and requests none.
func TestSyncDryRunDoesNotChmodUnchangedFiles(t *testing.T) {
	rec := &setstatRecorder{}
	srv := startTestServer(t, withSetstatRecorder(rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	resetCalls(rec)
	mode := fs.FileMode(0o600)
	cfg := syncConfig(srv, local)
	cfg.FileMode = &mode
	cfg.DryRun = true
	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatal(err)
	}
	if got := chmodsOn(rec, "/www/index.html"); len(got) != 0 {
		t.Errorf("a dry run requested chmod %o", got)
	}
	if !logged(log.infos, "setting the file mode on 1 unchanged file") {
		t.Errorf("the dry run does not report the pending chmod: %q", log.infos)
	}
}

// A server that rejects SETSTAT keeps the run green and warns once, as the
// upload path does; the mode is still recorded, so the next run does not
// ask again for every file.
func TestSyncFileModeRefusedByTheServerWarnsOnce(t *testing.T) {
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.html": "a", "b.html": "b"})
	refusing := startTestServer(t, withFailSetstat())
	// The first sync mirrors the local mode, which stays silent on a refusal.
	if _, err := Run(context.Background(), syncConfig(refusing, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	// 0600 differs from the mirrored local mode on every platform (0644 on
	// Linux and macOS, 0666 on Windows), so the chmod is really needed.
	mode := fs.FileMode(0o600)
	cfg := syncConfig(refusing, local)
	cfg.FileMode = &mode
	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatalf("a refused chmod failed the run: %v", err)
	}
	n := 0
	for _, w := range log.warnings {
		if strings.Contains(w, "could not set file-mode 0600") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("expected exactly one file-mode warning, got %d: %q", n, log.warnings)
	}
	if e := readRemoteManifest(t, refusing).Files["a.html"]; !e.modeMatches(0o600) {
		t.Errorf("the refused mode was not recorded, so every run would retry it: %+v", e)
	}
}
