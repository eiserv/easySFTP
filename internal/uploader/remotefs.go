package uploader

import (
	"io"
	"os"
	"time"

	"github.com/pkg/sftp"
)

// remoteFS is everything a run asks of the remote side once a connection is
// open. session.do hands one to every remote operation outside the per-file
// upload path, and the upload path gets one from session.acquire, so this is
// the single seam between easySFTP and its transport (issue #243): planning,
// concurrency, the retry budget, the stall watchdog, the sync manifest and the
// delete guards are all written against it and know nothing about SFTP.
//
// sftpFS is the implementation every run uses. A fork that wants another
// protocol writes a second one and returns it from connect; nothing above this
// interface has to change, and a test can hand the functions that take one an
// in-memory fake instead of a server (see remotefs_test.go).
//
// The method set is the subset of *sftp.Client the code actually calls, with
// the same names and semantics, so an implementation has to honor what the
// callers rely on, not just the signatures:
//
//   - A path that does not exist is reported with an error satisfying
//     errors.Is(err, os.ErrNotExist). A server that cannot say "not there"
//     precisely is handled (remoteAbsent asks Lstat), but only if a real
//     absence still surfaces as os.ErrNotExist somewhere.
//   - A dead connection is reported with an error isConnError recognizes
//     (io.EOF, a *net.OpError, net.ErrClosed, sftp.ErrSSHFxConnectionLost),
//     because that is what makes session.do and the upload path redial
//     instead of failing the file.
//   - PosixRename replaces newname atomically when it exists. Its failure is
//     classified by posixRenameUnsupported, which reads a *sftp.StatusError
//     and HasExtension("posix-rename@openssh.com"); an implementation without
//     an atomic replace reports SSH_FX_OP_UNSUPPORTED (or an unannounced
//     generic failure) so the run falls back to renameReplaceViaBackup.
//   - Rename may refuse an existing newname, as SFTP's plain rename does on
//     most servers; nothing relies on it overwriting.
//   - MkdirAll succeeds when the directory already exists.
//   - Getwd is the cheapest round-trip the server answers; probeLink times it
//     to measure the link, so it must not do real work on the server.
//
// Implementations must be safe for concurrent use: the per-file upload workers
// and the parallel metadata phases share one value per connection.
type remoteFS interface {
	OpenFile(path string, flags int) (remoteFile, error)
	Stat(path string) (os.FileInfo, error)
	Lstat(path string) (os.FileInfo, error)
	ReadDir(path string) ([]os.FileInfo, error)
	MkdirAll(path string) error
	Chmod(path string, mode os.FileMode) error
	Chtimes(path string, atime, mtime time.Time) error
	Remove(path string) error
	RemoveDirectory(path string) error
	Rename(oldname, newname string) error
	PosixRename(oldname, newname string) error
	HasExtension(name string) (string, bool)
	Getwd() (string, error)
	Close() error
}

// remoteFile is an open remote file. Reads serve the sync manifest; uploads go
// through ReadFromWithConcurrency, which is how request_concurrency reaches the
// wire (issue #276): an implementation that cannot pipeline writes may treat
// it as io.Copy and ignore the concurrency.
type remoteFile interface {
	io.Reader
	io.Writer
	io.Closer
	ReadFromWithConcurrency(r io.Reader, concurrency int) (int64, error)
}

// sftpFS is the SFTP implementation of remoteFS: pkg/sftp's client, which has
// every method already, except that OpenFile returns its concrete *sftp.File.
type sftpFS struct{ *sftp.Client }

var _ remoteFS = sftpFS{}

func (c sftpFS) OpenFile(path string, flags int) (remoteFile, error) {
	f, err := c.Client.OpenFile(path, flags)
	if err != nil {
		// Never a typed nil inside the interface: callers test for nil.
		return nil, err
	}
	return f, nil
}
