package uploader

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// setLocalMtimes stamps every given relative path under root with mtime.
func setLocalMtimes(t *testing.T, root string, mtime time.Time, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreserveTimesRequestsLocalMtime(t *testing.T) {
	rec := &sftptest.ChtimesRecorder{}
	srv := sftptest.Start(t, sftptest.WithChtimesRecorder(rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "hi", "sub/a.txt": "a"})
	want := time.Date(2020, 5, 4, 3, 2, 1, 0, time.UTC)
	setLocalMtimes(t, local, want, "index.html", "sub/a.txt")

	cfg := baseConfig(srv)
	cfg.PreserveTimes = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	got := map[string]int64{}
	for _, c := range rec.Calls() {
		got[c.Path] = c.Mtime
	}
	for _, p := range []string{"/www/index.html", "/www/sub/a.txt"} {
		if got[p] != want.Unix() {
			t.Errorf("expected mtime %d requested for %s, got %d (calls: %+v)", want.Unix(), p, got[p], got)
		}
	}
}

func TestPreserveTimesOffByDefault(t *testing.T) {
	rec := &sftptest.ChtimesRecorder{}
	srv := sftptest.Start(t, sftptest.WithChtimesRecorder(rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "hi"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if calls := rec.Calls(); len(calls) != 0 {
		t.Errorf("expected no modification-time requests without preserve-times, got %+v", calls)
	}
}

func TestPreserveTimesFailureWarnsOnceNotPerFile(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithFailSetstat())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "b.txt": "2", "c.txt": "3"})

	cfg := baseConfig(srv)
	cfg.PreserveTimes = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("a rejected time change must not fail the deploy: %v", err)
	}
	if stats.FilesUploaded != 3 {
		t.Errorf("expected 3 uploads, got %d", stats.FilesUploaded)
	}
	warned := 0
	for _, w := range log.warnings {
		if strings.Contains(w, "preserve the modification time") {
			warned++
		}
	}
	if warned != 1 {
		t.Errorf("expected exactly 1 preserve-times warning, got %d: %v", warned, log.warnings)
	}
}

// A connection that drops during the time change is not a refusal: the file is
// sent again and gets its time, and nothing blames the server (issue #392).
func TestPreserveTimesSurvivesAConnectionLoss(t *testing.T) {
	rec := &sftptest.ChtimesRecorder{}
	srv := sftptest.Start(t, sftptest.WithChtimesRecorder(rec),
		sftptest.WithDropOnRequest("Setstat", "/www/index.html"))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "hi"})
	want := time.Date(2020, 5, 4, 3, 2, 1, 0, time.UTC)
	setLocalMtimes(t, local, want, "index.html")

	cfg := baseConfig(srv)
	cfg.Retries = 2
	cfg.PreserveTimes = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("expected the deploy to survive the drop, got %v", err)
	}
	if stats.FilesUploaded != 1 {
		t.Errorf("FilesUploaded = %d, want 1", stats.FilesUploaded)
	}
	if calls := rec.Calls(); len(calls) != 1 || calls[0].Mtime != want.Unix() {
		t.Errorf("expected one time change to %d, got %+v", want.Unix(), calls)
	}
	if hasWarning(log, "may reject SETSTAT") {
		t.Errorf("a lost connection was reported as a refusal: %v", log.warnings)
	}
}

// The same for the chmod, which runs on the temporary file before the rename.
func TestFileModeSurvivesAConnectionLoss(t *testing.T) {
	rec := &sftptest.SetstatRecorder{}
	srv := sftptest.Start(t, sftptest.WithSetstatRecorder(rec),
		sftptest.WithDropOnRequest("Setstat", uploadTempPath("/www/index.html", 0)))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "hi"})

	mode := os.FileMode(0o600)
	cfg := baseConfig(srv)
	cfg.Retries = 2
	cfg.FileMode = &mode
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatalf("expected the deploy to survive the drop, got %v", err)
	}
	if got := readRemote(t, srv, "/www/index.html"); got != "hi" {
		t.Errorf("content = %q, want %q", got, "hi")
	}
	if calls := rec.Calls(); len(calls) != 1 || calls[0].Mode&0o777 != 0o600 {
		t.Errorf("expected exactly one chmod to 0600, got %+v", calls)
	}
	if hasWarning(log, "may reject SETSTAT") {
		t.Errorf("a lost connection was reported as a refusal: %v", log.warnings)
	}
}
