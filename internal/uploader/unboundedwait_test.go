package uploader

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// hangOnRetryCleanup fails the first publish of one file, which makes the
// uploader retry it, and then never answers the Remove the retry starts with.
// The Remove before that (the failed attempt's own cleanup) goes through.
type hangOnRetryCleanup struct {
	inner   sftp.FileCmder
	tmp     string
	release chan struct{}
	failed  atomic.Bool
	removes atomic.Int32
}

func (h *hangOnRetryCleanup) Filecmd(r *sftp.Request) error {
	if r.Method == "Remove" && r.Filepath == h.tmp && h.removes.Add(1) == 2 {
		<-h.release
	}
	return h.inner.Filecmd(r)
}

func (h *hangOnRetryCleanup) PosixRename(r *sftp.Request) error {
	if !h.failed.Swap(true) {
		return errors.New("injected transient failure")
	}
	return sftptest.PosixRenamePassthrough(h.inner, r)
}

// The Remove that clears the previous attempt's temp file is a remote
// operation, so a server that hangs on it is a stall (issue #382).
func TestStallWatchdogCoversTheCleanupBeforeARetry(t *testing.T) {
	hang := &hangOnRetryCleanup{tmp: uploadTempPath("/www/a.txt", 0), release: make(chan struct{})}
	srv := sftptest.Start(t, sftptest.WithHandlers(func(h sftp.Handlers) sftp.Handlers {
		hang.inner = h.FileCmd
		h.FileCmd = hang
		return h
	}))
	defer close(hang.release)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "x"})

	cfg := baseConfig(srv)
	cfg.StallTimeout = 500 * time.Millisecond
	cfg.Retries = 1
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), cfg, testLogger{t})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "transfer stalled") {
			t.Errorf("got %v, want the stall-timeout error", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the run hangs on the cleanup Remove and the stall watchdog does not see it")
	}
}

// deafRemote is a server that never ends the SFTP session: Close blocks until
// the transport is gone, like sftp.Client.Close does.
type deafRemote struct {
	remoteFS
	transport ssh.Conn
}

func (d deafRemote) Close() error { return d.transport.Wait() }

// Closing a connection waits for the server, and that wait has to end even if
// the server never answers (issue #382). The transport must be closed too:
// that is what ends the abandoned wait instead of leaking it.
func TestClosingASessionDoesNotWaitForADeafServer(t *testing.T) {
	defer func(d time.Duration) { closeGrace = d }(closeGrace)
	closeGrace = 200 * time.Millisecond

	srv := sftptest.Start(t)
	cfg := baseConfig(srv)
	cfg.Connections, cfg.Concurrency = 3, 3
	sess, err := newSession(context.Background(), cfg, newTuning(cfg), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	sess.setSpread(3)
	for i := range 3 {
		_, c, _ := sess.acquire(i)
		c.remote = deafRemote{c.remote, c.ssh}
	}

	closed := make(chan struct{})
	go func() {
		sess.close()
		close(closed)
	}()
	// The lock must be free while the close waits, like during every other
	// network operation of the session.
	read := make(chan struct{})
	go func() {
		_ = sess.liveSSH()
		close(read)
	}()
	for what, ch := range map[string]chan struct{}{"closing the session": closed, "reading it meanwhile": read} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s is stuck behind a server that never ends the SFTP session", what)
		}
	}
	waitFor(t, "every transport to be closed", func() bool { return srv.LiveConns() == 0 })
}
