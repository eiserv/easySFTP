package uploader

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/pkg/sftp"

	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// The in-process SSH/SFTP server these tests run against is pkg/sftptest
// (issue #243). This file keeps only what is specific to the uploader: the
// loggers and the one fault that knows easySFTP's backup naming.

// faultyPublishRename fails the rename that publishes an upload over target,
// while letting the rename that puts a backup back succeed. That is what makes
// the non-atomic publish path testable: it parks the live file under
// "<final>.easysftp-tmp.bak", renames the upload onto the final name, and
// rolls the backup back if that fails, so a test has to fail the middle step
// only (issue #242).
//
// Every attempt is failed rather than just the first, so a retry cannot
// quietly turn the test green.
type faultyPublishRename struct {
	inner  sftp.FileCmder
	target string
}

// withFailPublishRename makes every plain rename onto target fail, except one
// coming from the backup name. Give it after sftptest.WithFailPosixRename so
// the server reaches the fallback in the first place.
func withFailPublishRename(target string) sftptest.Option {
	return sftptest.WithHandlers(func(h sftp.Handlers) sftp.Handlers {
		h.FileCmd = &faultyPublishRename{inner: h.FileCmd, target: target}
		return h
	})
}

func (f *faultyPublishRename) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" && r.Target == f.target && !strings.HasSuffix(r.Filepath, bakSuffix) {
		return errors.New("injected publish rename failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultyPublishRename) PosixRename(r *sftp.Request) error {
	return sftptest.PosixRenamePassthrough(f.inner, r)
}

// testLogger routes uploader logs into the test log.
type testLogger struct{ t *testing.T }

func (l testLogger) Infof(format string, args ...any)    { l.t.Logf("INFO  "+format, args...) }
func (l testLogger) Warningf(format string, args ...any) { l.t.Logf("WARN  "+format, args...) }
func (l testLogger) Group(name string)                   { l.t.Logf("GROUP %s", name) }
func (l testLogger) EndGroup()                           {}

// recordingLogger wraps testLogger and additionally records every info and
// warning message, so tests can assert what a run logged. Safe for concurrent
// use since uploads happen in parallel workers.
type recordingLogger struct {
	testLogger
	mu       sync.Mutex
	infos    []string
	warnings []string
}

func (l *recordingLogger) Infof(format string, args ...any) {
	l.testLogger.Infof(format, args...)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.infos = append(l.infos, fmt.Sprintf(format, args...))
}

func (l *recordingLogger) Warningf(format string, args ...any) {
	l.testLogger.Warningf(format, args...)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warnings = append(l.warnings, fmt.Sprintf(format, args...))
}
