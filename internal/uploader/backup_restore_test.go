package uploader

import (
	"context"
	"testing"

	"github.com/pkg/sftp"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// Issue #318, sweep half. A publish without posix-rename interrupted between
// parking the live file and renaming its upload into place leaves the live
// content under <final>.easysftp-tmp.bak and nothing at <final>. The sweep of
// the next run used to remove that backup as debris; under sync, with the
// manifest still recording the file as current, nothing ever uploaded it
// again, so the file stayed gone after a green run.
func TestSweepRestoresAParkedBackupWhoseLiveFileIsMissing(t *testing.T) {
	shrinkStaleTempMaxAge(t)
	srv := sftptest.Start(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "home", "about.html": "about"})
	if _, err := Run(context.Background(), syncConfig(srv, local), testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// The state an interrupted publish leaves behind.
	client := srv.Client(t)
	if err := client.Rename("/www/index.html", "/www/index.html"+bakSuffix); err != nil {
		t.Fatal(err)
	}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), syncConfig(srv, local), log)
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 0 {
		t.Fatalf("uploaded %d file(s); the test needs the manifest to call index.html current", stats.FilesUploaded)
	}
	if got := readRemote(t, srv, "/www/index.html"); got != "home" {
		t.Errorf("index.html reads %q after a green run, want it restored", got)
	}
	if remoteExists(t, srv, "/www/index.html"+bakSuffix) {
		t.Error("the backup is still there after being restored")
	}
	if !logged(log.warnings, "restored /www/index.html") {
		t.Errorf("the repair was not reported: %q", log.warnings)
	}
}

// What did not change: a backup next to an existing live file is a stale
// copy of an older version and is still swept.
func TestSweepStillRemovesABackupWhoseLiveFileExists(t *testing.T) {
	shrinkStaleTempMaxAge(t)
	srv := sftptest.Start(t)
	seedRemoteFile(t, srv, "/www", "index.html", "current")
	seedRemoteFile(t, srv, "/www", "index.html"+bakSuffix, "older")

	local := t.TempDir()
	writeTree(t, local, map[string]string{"other.html": "x"})
	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/www/index.html"); got != "current" {
		t.Errorf("the live file was touched: %q", got)
	}
	if remoteExists(t, srv, "/www/index.html"+bakSuffix) {
		t.Error("the stale backup was not swept")
	}
}

// Issue #318, publish half. The publish of the same file used to start with
// an unconditional Remove(backup). With the live file parked there and the
// next rename failing, that removal cost the file it was supposed to protect.
// The backup here is younger than staleTempMaxAge, so the sweep leaves it to
// the publish path.
func TestNonAtomicPublishRestoresAParkedBackupBeforeReplacing(t *testing.T) {
	t.Run("the rename fails: the parked content is live again", func(t *testing.T) {
		srv := sftptest.Start(t,
			sftptest.WithFailPosixRename(sftp.ErrSSHFxOpUnsupported),
			withFailPublishRename("/www/index.html"))
		seedRemoteFile(t, srv, "/www", "index.html"+bakSuffix, "original")

		local := t.TempDir()
		writeTree(t, local, map[string]string{"index.html": "replacement"})
		cfg := baseConfig(srv)
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
		if _, err := Run(context.Background(), cfg, testLogger{t}); err == nil {
			t.Fatal("expected the failed publish to fail the run")
		}
		if !remoteExists(t, srv, "/www/index.html") {
			t.Fatal("index.html is missing; the parked copy was deleted")
		}
		if got := readRemote(t, srv, "/www/index.html"); got != "original" {
			t.Errorf("index.html reads %q, want the parked content", got)
		}
	})

	t.Run("the rename succeeds: the upload is live and the backup is gone", func(t *testing.T) {
		srv := sftptest.Start(t, sftptest.WithFailPosixRename(sftp.ErrSSHFxOpUnsupported))
		seedRemoteFile(t, srv, "/www", "index.html"+bakSuffix, "original")

		local := t.TempDir()
		writeTree(t, local, map[string]string{"index.html": "replacement"})
		cfg := baseConfig(srv)
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
		if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
			t.Fatal(err)
		}
		if got := readRemote(t, srv, "/www/index.html"); got != "replacement" {
			t.Errorf("index.html reads %q", got)
		}
		if remoteHasTmpFile(t, srv, "/www", "index.html") {
			t.Error("a temporary or backup file was left behind")
		}
	})
}
