package uploader

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// manifestName is the default manifest file name, the one a test config that
// does not set manifest-name ends up using. Production code never reads a
// constant for this: it goes through cfg.SyncManifestName(), which honors the
// manifest-name input (issue #108).
const manifestName = config.DefaultManifestName

func syncConfig(srv *sftptest.Server, local string) *config.Config {
	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www", Strategy: config.StrategySync}}
	return cfg
}

func TestReadManifestWarnsWhenOpenFails(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithFailOpen("/www/"+manifestName))
	// The manifest has to be there for this to be the case it names: a
	// manifest that cannot be opened *and is not there* is a first sync, and
	// is silent whether or not the server says so in its status code
	// (issue #152).
	seedRemoteFile(t, srv, "/www", manifestName, `{"version":3,"files":{}}`)
	log := &recordingLogger{testLogger: testLogger{t}}

	got, err := readManifest(sftpFS{srv.Client(t)}, "/www", manifestName, nil, log)

	if err != nil {
		t.Fatalf("readManifest returned error %v, want nil for a non-connection open failure", err)
	}
	if len(got.Files) != 0 {
		t.Fatalf("readManifest returned %d files after an open failure, want 0", len(got.Files))
	}
	if len(log.warnings) != 1 || !strings.Contains(log.warnings[0], "could not open sync manifest") {
		t.Fatalf("expected one manifest open warning, got %v", log.warnings)
	}
}

func TestReadManifestKeepsMissingManifestSilent(t *testing.T) {
	srv := sftptest.Start(t)
	log := &recordingLogger{testLogger: testLogger{t}}

	got, err := readManifest(sftpFS{srv.Client(t)}, "/www", manifestName, nil, log)

	if err != nil {
		t.Fatalf("readManifest returned error %v, want nil for a missing manifest", err)
	}
	if len(got.Files) != 0 {
		t.Fatalf("readManifest returned %d files for a missing manifest, want 0", len(got.Files))
	}
	if len(log.warnings) != 0 {
		t.Fatalf("missing manifest should be silent, got warnings %v", log.warnings)
	}
}

func TestSyncIncremental(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"a.txt":    "1",
		"keep.txt": "keep",
		"b/c.txt":  "c",
	})

	// First sync: everything is new.
	stats, err := Run(context.Background(), syncConfig(srv, local), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 3 || stats.FilesDeleted != 0 || stats.FilesSkipped != 0 {
		t.Fatalf("first sync: up=%d del=%d skip=%d, want 3/0/0", stats.FilesUploaded, stats.FilesDeleted, stats.FilesSkipped)
	}
	if !remoteExists(t, srv, "/www/"+manifestName) {
		t.Fatal("manifest was not written")
	}

	// Change a.txt, delete b/c.txt, leave keep.txt untouched, add new.txt.
	writeTree(t, local, map[string]string{"a.txt": "2", "new.txt": "n"})
	if err := os.Remove(filepath.Join(local, "b", "c.txt")); err != nil {
		t.Fatal(err)
	}

	stats, err = Run(context.Background(), syncConfig(srv, local), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 2 { // a.txt (changed) + new.txt (new)
		t.Errorf("second sync uploads: got %d, want 2", stats.FilesUploaded)
	}
	if stats.FilesDeleted != 1 { // b/c.txt
		t.Errorf("second sync deletes: got %d, want 1", stats.FilesDeleted)
	}
	if stats.FilesSkipped != 1 { // keep.txt unchanged
		t.Errorf("second sync skipped: got %d, want 1", stats.FilesSkipped)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "2" {
		t.Errorf("a.txt not updated: %q", got)
	}
	if got := readRemote(t, srv, "/www/keep.txt"); got != "keep" {
		t.Errorf("keep.txt changed unexpectedly: %q", got)
	}
	if remoteExists(t, srv, "/www/b/c.txt") || remoteExists(t, srv, "/www/b") {
		t.Error("removed file / empty dir was not pruned")
	}
}

// The manifest is the only source of what may be deleted, so files placed on
// the server by someone else are never touched.
func TestSyncLeavesUnmanagedFilesAlone(t *testing.T) {
	srv := sftptest.Start(t)
	client := srv.Client(t)
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	f, err := client.Create("/www/human.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("do not touch"))
	f.Close()

	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})

	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/www/human.txt"); got != "do not touch" {
		t.Errorf("unmanaged file was modified/deleted: %q", got)
	}
}

func TestSyncMaxDeletesGuard(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c"})

	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// Remove two files; with max_deletes=1 the second run must refuse.
	if err := os.Remove(filepath.Join(local, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(local, "c.txt")); err != nil {
		t.Fatal(err)
	}
	cfg := syncConfig(srv, local)
	cfg.Safety.MaxDeletes = 1

	_, err := Run(context.Background(), cfg, testLogger{t})
	// The key must be spelled exactly as the config file spells it: the
	// message tells the user what to raise, so a wrong key sends them to a
	// field the strict parser then rejects (issue #140).
	if err == nil || !strings.Contains(err.Error(), "safety.max_deletes") {
		t.Fatalf("expected a safety.max_deletes guard error, got %v", err)
	}
	// Nothing was deleted because the guard fires before any removal.
	if !remoteExists(t, srv, "/www/b.txt") {
		t.Error("guard should have aborted before deleting")
	}
}

func TestCleanRefusesRemoteRoot(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/", Strategy: config.StrategyClean}}

	_, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil || !strings.Contains(err.Error(), "remote root") {
		t.Fatalf("expected remote-root guard error, got %v", err)
	}
}

func TestSyncSingleFileRejected(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: filepath.Join(local, "a.txt"), Remote: "/www/a.txt", Strategy: config.StrategySync}}

	_, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil || !strings.Contains(err.Error(), "requires a directory") {
		t.Fatalf("expected single-file rejection, got %v", err)
	}
}

// hashPlanFiles hashes files concurrently; its result must be identical to
// hashing each file sequentially with hashFile.
func TestHashPlanFilesMatchesSequentialHash(t *testing.T) {
	dir := t.TempDir()
	files := make([]fileItem, 64)
	for i := range files {
		p := filepath.Join(dir, fmt.Sprintf("f%02d.txt", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("content-%d", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		files[i] = fileItem{localPath: p}
	}

	if err := hashPlanFiles(context.Background(), files, 8, nil); err != nil {
		t.Fatal(err)
	}

	for i := range files {
		want, err := hashFile(files[i].localPath)
		if err != nil {
			t.Fatal(err)
		}
		if files[i].hash == "" {
			t.Errorf("file %d: hash was not set", i)
		}
		if files[i].hash != want {
			t.Errorf("file %d: hash = %q, want %q", i, files[i].hash, want)
		}
	}
}

// A read error on any file must surface from the pool rather than being lost.
func TestHashPlanFilesPropagatesError(t *testing.T) {
	files := []fileItem{
		{localPath: filepath.Join(t.TempDir(), "does-not-exist")},
	}
	if err := hashPlanFiles(context.Background(), files, 4, nil); err == nil {
		t.Fatal("expected an error hashing a missing file, got nil")
	}
}

// When a file's size and mtime still match its manifest entry, hashPlanFiles
// must reuse the stored hash instead of reading the file; proven here by
// giving it a wrong-but-matching cached hash and checking it wins.
func TestHashPlanFilesFastPathReusesCachedHash(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	files := []fileItem{{localPath: p, rel: "a.txt", size: fi.Size(), mtime: fi.ModTime().UnixNano()}}
	cached := map[string]manifestEntry{
		"a.txt": {Hash: "stale-cached-hash", Size: fi.Size(), MTime: fi.ModTime().UnixNano()},
	}

	if err := hashPlanFiles(context.Background(), files, 4, cached); err != nil {
		t.Fatal(err)
	}
	if files[0].hash != "stale-cached-hash" {
		t.Errorf("fast path did not reuse the cached hash: got %q", files[0].hash)
	}
}

// A manifest entry whose size or mtime differs must trigger a real re-hash,
// not a false-positive fast-path hit.
func TestHashPlanFilesFastPathMissOnMismatch(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	want, err := hashFile(p)
	if err != nil {
		t.Fatal(err)
	}

	cases := []manifestEntry{
		{Hash: "stale", Size: fi.Size() + 1, MTime: fi.ModTime().UnixNano()}, // size mismatch
		{Hash: "stale", Size: fi.Size(), MTime: fi.ModTime().UnixNano() + 1}, // mtime mismatch (one nanosecond off)
		{Hash: "stale", Size: fi.Size(), MTime: fi.ModTime().Unix()},         // v2 upgrade: whole seconds, never comparable
		{Hash: "stale", Size: fi.Size(), MTime: 0},                           // v1 upgrade: MTime unknown
	}
	for _, entry := range cases {
		files := []fileItem{{localPath: p, rel: "a.txt", size: fi.Size(), mtime: fi.ModTime().UnixNano()}}
		cached := map[string]manifestEntry{"a.txt": entry}
		if err := hashPlanFiles(context.Background(), files, 4, cached); err != nil {
			t.Fatal(err)
		}
		if files[0].hash != want {
			t.Errorf("entry %+v: expected a real re-hash, got %q want %q", entry, files[0].hash, want)
		}
	}
}

// A normalized timestamp (Nix's mtime 1, the 1980 ZIP epoch, rules_pkg's
// 2000-01-01) is identical on every build, so it says nothing about whether
// the content changed: the fast path must re-hash such a file even when size
// and mtime both match the manifest (issue #323). A real timestamp just past
// the cutoff still hits.
func TestHashPlanFilesFastPathIgnoresNormalizedMTimes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "version.txt")
	if err := os.WriteFile(p, []byte("1.2.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := hashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		mtime time.Time
		reuse bool
	}{
		{"nix store", time.Unix(1, 0), false},
		{"zip epoch", time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), false},
		{"rules_pkg portable_mtime", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), false},
		{"a real timestamp", time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mtime := tc.mtime.UnixNano()
			files := []fileItem{{localPath: p, rel: "version.txt", size: 5, mtime: mtime}}
			cached := map[string]manifestEntry{"version.txt": {Hash: "hash-of-1.2.3", Size: 5, MTime: mtime}}
			if err := hashPlanFiles(context.Background(), files, 1, cached); err != nil {
				t.Fatal(err)
			}
			switch got := files[0].hash; {
			case tc.reuse && got != "hash-of-1.2.3":
				t.Errorf("a real timestamp no longer takes the fast path: %q", got)
			case !tc.reuse && got != want:
				t.Errorf("a normalized timestamp reused the stale hash: %q", got)
			}
		})
	}
}

// A manifest written by an older easySFTP version (v1: hash only, no
// size/mtime) must still be read correctly; an upgrade re-hashes once, then
// starts writing v2 manifests with the fast-path fields populated.
// With sync-fast-path opted in, an unchanged file (same size, same mtime) is
// skipped without a real re-hash; behavior stays identical to the default,
// only the local I/O it takes to get there changes. A changed file with a
// distinct size and a clearly later mtime is still detected and re-uploaded
// (size or mtime differing is all the fast path needs).
func TestSyncFastPathSkipsUnchangedFile(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "keep.txt": "keep"})

	cfg := syncConfig(srv, local)
	cfg.SyncFastPath = true

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(local, "a.txt"), []byte("twenty-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(local, "a.txt"), future, future); err != nil {
		t.Fatal(err)
	}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 || stats.FilesSkipped != 1 {
		t.Fatalf("up=%d skip=%d, want 1/1", stats.FilesUploaded, stats.FilesSkipped)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "twenty-two" {
		t.Errorf("changed file was not re-uploaded: %q", got)
	}
}

// The regression #162 fixes: with sync-fast-path on, a same-size edit landing
// in the same wall-clock second as the recorded upload was invisible to the
// old whole-second mtime comparison and silently never deployed. Nanosecond
// mtimes make the second run see the changed timestamp, re-hash and upload.
func TestSyncFastPathCatchesSameSecondSameSizeEdit(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})
	file := filepath.Join(local, "a.txt")

	// Pin the first upload's mtime to a known sub-second timestamp, and skip
	// on filesystems that round it away (FAT and some network filesystems):
	// there the window simply stays as wide as the filesystem's clock.
	first := time.Now().Truncate(time.Second).Add(100 * time.Millisecond)
	if err := os.Chtimes(file, first, first); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(file); err != nil || fi.ModTime().Nanosecond() == 0 {
		t.Skipf("filesystem stores whole-second mtimes (stat err %v); sub-second detection cannot apply here", err)
	}

	cfg := syncConfig(srv, local)
	cfg.SyncFastPath = true
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// Same size ("1" -> "2"), 200ms later within the same second: exactly the
	// build-then-postprocess churn CI produces.
	writeTree(t, local, map[string]string{"a.txt": "2"})
	second := first.Add(200 * time.Millisecond)
	if err := os.Chtimes(file, second, second); err != nil {
		t.Fatal(err)
	}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 {
		t.Fatalf("same-second same-size edit: got %d uploads, want 1", stats.FilesUploaded)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "2" {
		t.Fatalf("same-second same-size edit was not deployed: remote content %q", got)
	}
}

// Documents the remaining (much narrower) limitation: a same-size edit whose
// mtime is bit-for-bit identical to the recorded one, down to the nanosecond,
// is still invisible to the size+mtime check, which is the tradeoff
// docs/strategies.md describes. This is not a "should" test; it pins the
// documented behavior so a future change to the comparison doesn't silently
// alter it either way.
func TestSyncFastPathMissesIdenticalMtimeSameSizeEdit(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})

	cfg := syncConfig(srv, local)
	cfg.SyncFastPath = true

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	fi, err := os.Stat(filepath.Join(local, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	mtime := fi.ModTime()

	// Same size ("1" -> "2"), mtime forced back to exactly what the manifest
	// already recorded, nanoseconds included.
	writeTree(t, local, map[string]string{"a.txt": "2"})
	if err := os.Chtimes(filepath.Join(local, "a.txt"), mtime, mtime); err != nil {
		t.Fatal(err)
	}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "1" {
		t.Fatalf("expected the fast path to miss the identical-mtime edit and leave the old content, got %q", got)
	}
}

func TestSyncUpgradesV1Manifest(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "keep.txt": "keep"})

	hashA, err := hashFile(filepath.Join(local, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	hashKeep, err := hashFile(filepath.Join(local, "keep.txt"))
	if err != nil {
		t.Fatal(err)
	}

	client := srv.Client(t)
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	v1 := fmt.Sprintf(`{"version":1,"files":{"a.txt":%q,"keep.txt":%q}}`, hashA, hashKeep)
	f, err := client.Create("/www/" + manifestName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(v1)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	// The v1 manifest lists files that were never actually uploaded; put them
	// on the server too so this looks like a real prior sync.
	for name, content := range map[string]string{"a.txt": "1", "keep.txt": "keep"} {
		wf, err := client.Create("/www/" + name)
		if err != nil {
			t.Fatal(err)
		}
		wf.Write([]byte(content))
		wf.Close()
	}

	stats, err := Run(context.Background(), syncConfig(srv, local), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 0 || stats.FilesDeleted != 0 || stats.FilesSkipped != 2 {
		t.Fatalf("upgrading a v1 manifest: up=%d del=%d skip=%d, want 0/0/2", stats.FilesUploaded, stats.FilesDeleted, stats.FilesSkipped)
	}

	data, err := io.ReadAll(mustOpen(t, client, "/www/"+manifestName))
	if err != nil {
		t.Fatal(err)
	}
	var got manifest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("rewritten manifest is not valid v2 JSON: %v", err)
	}
	if got.Version != manifestVersion {
		t.Errorf("manifest version = %d, want %d", got.Version, manifestVersion)
	}
	if e := got.Files["a.txt"]; e.Size == 0 || e.MTime == 0 {
		t.Errorf("rewritten manifest entry missing size/mtime: %+v", e)
	}
}

// A v2 manifest recorded mtimes in whole seconds; those must never be taken
// for the nanosecond values v3 records, or a stale hash could be reused. Here
// the v2 entry carries a stale hash with a matching size and (whole-second)
// mtime: the upgrade must drop the second-resolution mtime, re-hash the file
// for real, catch the mismatch and re-upload, then write a v3 manifest with
// the nanosecond mtime recorded.
func TestSyncUpgradesV2ManifestWithFullRehash(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "2"})
	fi, err := os.Stat(filepath.Join(local, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}

	client := srv.Client(t)
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	// What a pre-v3 easySFTP left behind after uploading the old content "1":
	// its hash, the (same) size, and the mtime truncated to whole seconds.
	v2 := fmt.Sprintf(`{"version":2,"files":{"a.txt":{"hash":"stale-hash-of-old-content","size":%d,"mtime":%d}}}`,
		fi.Size(), fi.ModTime().Unix())
	f, err := client.Create("/www/" + manifestName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(v2)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	wf, err := client.Create("/www/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	wf.Write([]byte("1"))
	wf.Close()

	cfg := syncConfig(srv, local)
	cfg.SyncFastPath = true
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 {
		t.Fatalf("upgrading a v2 manifest: got %d uploads, want 1 (the stale hash must not be reused)", stats.FilesUploaded)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "2" {
		t.Fatalf("changed file was not deployed during the v2 upgrade: %q", got)
	}

	m := readRemoteManifest(t, srv)
	if m.Version != manifestVersion {
		t.Errorf("rewritten manifest version = %d, want %d", m.Version, manifestVersion)
	}
	if e := m.Files["a.txt"]; e.MTime != fi.ModTime().UnixNano() {
		t.Errorf("rewritten manifest mtime = %d, want the nanosecond %d", e.MTime, fi.ModTime().UnixNano())
	}
}

func mustOpen(t *testing.T, client *sftp.Client, path string) *sftp.File {
	t.Helper()
	f, err := client.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// readRemoteManifest fetches and decodes the manifest the server currently
// holds for /www.
func readRemoteManifest(t *testing.T, srv *sftptest.Server) manifest {
	t.Helper()
	data, err := io.ReadAll(mustOpen(t, srv.Client(t), "/www/"+manifestName))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	return m
}

// A sync that fails partway through its uploads must persist a recovery
// manifest recording the files that did upload, so the next run resumes
// instead of re-uploading them.
func TestSyncPartialUploadFailureWritesRecoveryManifest(t *testing.T) {
	fault := &sftptest.FaultyPathCmd{Method: "PosixRename", Path: "/www/b.txt"}
	srv := sftptest.Start(t, sftptest.WithFaultyPath(fault))

	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "b.txt": "1"})

	cfg := syncConfig(srv, local)
	// One worker makes the order deterministic: a.txt completes, b.txt fails.
	cfg.Concurrency = 1

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	writeTree(t, local, map[string]string{"a.txt": "2", "b.txt": "2"})
	fault.Enabled.Store(true)
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil || !strings.Contains(err.Error(), "b.txt") {
		t.Fatalf("expected the b.txt upload to fail, got %v", err)
	}
	if stats.FilesUploaded != 1 {
		t.Fatalf("partial run uploads: got %d, want 1 (a.txt)", stats.FilesUploaded)
	}

	hashNew, err := hashFile(filepath.Join(local, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	m := readRemoteManifest(t, srv)
	if got := m.Files["a.txt"].Hash; got != hashNew {
		t.Errorf("recovery manifest a.txt hash = %q, want the new upload's %q", got, hashNew)
	}
	if got := m.Files["b.txt"].Hash; got == "" || got == m.Files["a.txt"].Hash {
		t.Errorf("recovery manifest b.txt entry should keep its old hash, got %q", got)
	}

	// The fault clears; the retry must resume: only b.txt is re-uploaded.
	fault.Enabled.Store(false)
	stats, err = Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 || stats.FilesSkipped != 1 {
		t.Fatalf("resume run: up=%d skip=%d, want 1/1 (only b.txt re-uploaded)", stats.FilesUploaded, stats.FilesSkipped)
	}
	if got := readRemote(t, srv, "/www/b.txt"); got != "2" {
		t.Errorf("b.txt not updated on resume: %q", got)
	}
}

// A sync that fails partway through its deletions must persist a recovery
// manifest without the files that were actually removed, so the next run does
// not count phantom deletions.
func TestSyncPartialDeleteFailureWritesRecoveryManifest(t *testing.T) {
	fault := &sftptest.FaultyPathCmd{Method: "Remove", Path: "/www/c.txt"}
	srv := sftptest.Start(t, sftptest.WithFaultyPath(fault))

	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c"})

	cfg := syncConfig(srv, local)
	cfg.Concurrency = 1 // keep this older ordered-progress check deterministic
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// b.txt and c.txt disappear locally; deletions run in sorted order, so
	// b.txt is removed first, then the c.txt removal fails.
	for _, name := range []string{"b.txt", "c.txt"} {
		if err := os.Remove(filepath.Join(local, name)); err != nil {
			t.Fatal(err)
		}
	}
	fault.Enabled.Store(true)
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil || !strings.Contains(err.Error(), "c.txt") {
		t.Fatalf("expected the c.txt deletion to fail, got %v", err)
	}
	if stats.FilesDeleted != 1 {
		t.Fatalf("partial run deletions: got %d, want 1 (b.txt)", stats.FilesDeleted)
	}

	m := readRemoteManifest(t, srv)
	if _, ok := m.Files["b.txt"]; ok {
		t.Error("recovery manifest still lists deleted b.txt")
	}
	if _, ok := m.Files["c.txt"]; !ok {
		t.Error("recovery manifest lost c.txt, which is still on the server")
	}

	fault.Enabled.Store(false)
	stats, err = Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 1 {
		t.Errorf("resume run deletions: got %d, want 1 (only c.txt)", stats.FilesDeleted)
	}
	if remoteExists(t, srv, "/www/c.txt") {
		t.Error("c.txt still on the server after the resume run")
	}
}

// When even the recovery manifest cannot be written (here: every rename
// fails), the run must fail with the original upload error and only warn
// about the manifest.
func TestSyncRecoveryManifestWriteFailureIsNonFatal(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithFailRename())

	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})

	log := &recordingLogger{testLogger: testLogger{t}}
	_, err := Run(context.Background(), syncConfig(srv, local), log)
	if err == nil || !strings.Contains(err.Error(), "a.txt") {
		t.Fatalf("expected the upload failure to surface, got %v", err)
	}
	found := false
	for _, w := range log.warnings {
		if strings.Contains(w, "partial progress") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a warning about the unwritable recovery manifest, got %v", log.warnings)
	}
}

// A sync whose upload is killed by the stall-timeout watchdog must still
// record its progress in the recovery manifest: sess.do refuses to redial a
// stalled server, but the recovery write is a single small round-trip that is
// let through on one fresh connection so the retry resumes instead of
// re-uploading everything. See issue #115.
func TestSyncRecoveryManifestWrittenAfterStall(t *testing.T) {
	// The server stalls each connection after 256 KiB. A fresh connection
	// carrying only the handshake plus the tiny manifest write stays well
	// under that, so the recovery write goes through even though the big
	// upload starved.
	srv := sftptest.Start(t, sftptest.WithStallAfter(256*1024))

	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "b.txt": "1"})

	cfg := syncConfig(srv, local)
	cfg.Concurrency = 1            // a.txt completes before b.txt is attempted
	cfg.SftpRequestConcurrency = 1 // makes the stall visible to the watchdog fast
	cfg.StallTimeout = 1 * time.Second
	cfg.Retries = 1 // one reconnect for the recovery write

	// Seed the manifest with a healthy first sync (both files tiny).
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// a.txt changes small; b.txt grows past the stall point.
	writeTree(t, local, map[string]string{"a.txt": "2", "b.txt": strings.Repeat("x", 2<<20)})
	log := &recordingLogger{testLogger: testLogger{t}}
	_, err := Run(context.Background(), cfg, log)
	if err == nil || !strings.Contains(err.Error(), "stalled") {
		t.Fatalf("expected a transfer-stalled error, got %v", err)
	}

	// The recovery manifest was written despite the stall: a.txt carries its
	// new hash, b.txt keeps the old one. Without the fix the write is refused
	// and the manifest still shows a.txt's original hash.
	hashNew, err := hashFile(filepath.Join(local, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	m := readRemoteManifest(t, srv)
	if got := m.Files["a.txt"].Hash; got != hashNew {
		t.Fatalf("recovery manifest a.txt hash = %q, want the new upload's %q (recovery write did not run after the stall)", got, hashNew)
	}
	found := false
	for _, msg := range log.infos {
		if strings.Contains(msg, "recorded partial progress") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected an info that partial progress was recorded, got %v", log.infos)
	}

	// Shrink b.txt again so a resume run runs clean: a.txt is now unchanged
	// (skipped), only b.txt re-uploads.
	writeTree(t, local, map[string]string{"b.txt": "3"})
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 || stats.FilesSkipped != 1 {
		t.Fatalf("resume run: up=%d skip=%d, want 1/1 (only b.txt re-uploaded)", stats.FilesUploaded, stats.FilesSkipped)
	}
}

func TestSyncDryRunChangesNothing(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a", "b.txt": "b"})

	cfg := syncConfig(srv, local)
	cfg.DryRun = true

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 2 {
		t.Errorf("expected 2 planned uploads, got %d", stats.FilesUploaded)
	}
	if remoteExists(t, srv, "/www/"+manifestName) || remoteExists(t, srv, "/www/a.txt") {
		t.Error("dry-run must not write anything to the server")
	}
}
