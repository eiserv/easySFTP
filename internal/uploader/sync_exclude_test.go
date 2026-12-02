package uploader

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// Issue #315: sync deletes what no longer exists locally. A file the user
// adds to exclude still exists; the typical reason to exclude a deployed file
// is to start managing it on the server by hand, so deleting it on the next
// sync destroys exactly the copy the user meant to keep.
func TestSyncLeavesANewlyExcludedFileOnTheServer(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "config.php": "repo config"})

	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	// Production edits the file on the server, then excludes it from deploys.
	writeRemoteFiles(t, srv, map[string]string{"/www/config.php": "production config"})

	cfg := syncConfig(srv, local)
	cfg.Uploads[0].Ignore = []string{"config.php"}
	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 0 {
		t.Errorf("files deleted: %d, want 0", stats.FilesDeleted)
	}
	if got := readRemote(t, srv, "/www/config.php"); got != "production config" {
		t.Errorf("the excluded file was touched: %q", got)
	}
	if !logged(log.infos, "no longer managing", "config.php") {
		t.Errorf("no line says the file is left alone: %q", log.infos)
	}

	// It is out of the manifest now: deleting it locally later, or dropping
	// the exclude and deleting it, must not reach the server copy through a
	// stale entry.
	if _, ok := readRemoteManifest(t, srv).Files["config.php"]; ok {
		t.Error("the excluded file is still in the manifest")
	}
	if err := os.Remove(filepath.Join(local, "config.php")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/www/config.php"); got != "production config" {
		t.Errorf("a later sync removed the released file: %q", got)
	}
}

// A directory pattern excludes everything below it, which matchesHow
// resolves through the ancestors, so the released set is the whole subtree.
func TestSyncLeavesANewlyExcludedDirectoryOnTheServer(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html":           "home",
		"uploads/a.jpg":        "a",
		"uploads/nested/b.jpg": "b",
	})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	cfg := syncConfig(srv, local)
	cfg.Uploads[0].Ignore = []string{"uploads/"}
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 0 || stats.DirsDeleted != 0 {
		t.Errorf("deleted %d file(s) and %d dir(s), want none", stats.FilesDeleted, stats.DirsDeleted)
	}
	for _, p := range []string{"/www/uploads/a.jpg", "/www/uploads/nested/b.jpg"} {
		if !remoteExists(t, srv, p) {
			t.Errorf("%s was removed", p)
		}
	}
}

// What did not change: a file that is gone locally is still deleted, in the
// same run that releases an excluded one.
func TestSyncStillDeletesAFileGoneLocallyNextToAnExcludedOne(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "old.html": "old", "config.php": "c"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(local, "old.html")); err != nil {
		t.Fatal(err)
	}
	cfg := syncConfig(srv, local)
	cfg.Uploads[0].Ignore = []string{"config.php"}
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 1 || remoteExists(t, srv, "/www/old.html") {
		t.Errorf("old.html was not deleted (deleted %d)", stats.FilesDeleted)
	}
	if !remoteExists(t, srv, "/www/config.php") {
		t.Error("config.php was deleted")
	}
}

// A file that turned into a symlink is skipped by the planner (SFTP uploads
// regular files only) but still exists locally, so it is released too.
func TestSyncLeavesAFileThatBecameASymlinkOnTheServer(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "robots.txt": "deployed", "shared/robots.txt": "shared"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(local, "robots.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(local, "shared", "robots.txt"), filepath.Join(local, "robots.txt")); err != nil {
		t.Skipf("cannot create a symlink on this machine: %v", err)
	}
	stats, err := Run(context.Background(), syncConfig(srv, local), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 0 {
		t.Errorf("files deleted: %d, want 0", stats.FilesDeleted)
	}
	if got := readRemote(t, srv, "/www/robots.txt"); got != "deployed" {
		t.Errorf("the file that became a symlink was touched: %q", got)
	}
}

// An excluded entry that sits where the plan now needs a file's parent
// directory to be a file would fail the upload on every run (issue #280),
// so it still goes, like any other entry in the upload's way.
func TestSyncStillDeletesAnExcludedEntryInTheUploadsWay(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "about/team.html": "team"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}
	// about/ becomes a file; the old about/team.html is excluded by name.
	if err := os.RemoveAll(filepath.Join(local, "about")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, local, map[string]string{"about": "about page"})
	cfg := syncConfig(srv, local)
	cfg.Uploads[0].Ignore = []string{"/about/team.html"}
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatalf("the excluded entry blocked the upload: %v", err)
	}
	if got := readRemote(t, srv, "/www/about"); got != "about page" {
		t.Errorf("about was not uploaded: %q", got)
	}
}

func logged(lines []string, parts ...string) bool {
	for _, l := range lines {
		all := true
		for _, p := range parts {
			if !strings.Contains(l, p) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}
