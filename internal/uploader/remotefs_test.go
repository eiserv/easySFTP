package uploader

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// memFS is a remoteFS with no transport at all: a map of files, a set of
// directories and a log of the calls made. It is what the remoteFS seam buys
// (issue #243): a function that takes a remoteFS can be tested against it in
// microseconds and without a server, and a fault is a field instead of a
// wrapped request handler.
//
// It follows the contract documented on remoteFS: absence is os.ErrNotExist,
// Rename refuses an existing target, MkdirAll is idempotent.
type memFS struct {
	mu    sync.Mutex
	files map[string][]byte
	dirs  map[string]bool
	calls []string

	// posixRename, when set, is what PosixRename answers instead of renaming.
	posixRename error
	// extensions is what HasExtension reports as announced.
	extensions map[string]bool
}

func newMemFS() *memFS {
	return &memFS{files: map[string][]byte{}, dirs: map[string]bool{"/": true}, extensions: map[string]bool{}}
}

var _ remoteFS = (*memFS)(nil)

func (m *memFS) log(format string, args ...any) {
	m.calls = append(m.calls, fmt.Sprintf(format, args...))
}

func notExist(op, p string) error { return &fs.PathError{Op: op, Path: p, Err: os.ErrNotExist} }

func (m *memFS) OpenFile(p string, flags int) (remoteFile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log("open %s", p)
	if flags&(os.O_WRONLY|os.O_RDWR) == 0 {
		data, ok := m.files[p]
		if !ok {
			return nil, notExist("open", p)
		}
		return &memFile{r: bytes.NewReader(data)}, nil
	}
	if !m.dirs[path.Dir(p)] {
		return nil, notExist("open", p)
	}
	return &memFile{commit: func(b []byte) {
		m.mu.Lock()
		m.files[p] = b
		m.mu.Unlock()
	}}, nil
}

func (m *memFS) Stat(p string) (os.FileInfo, error) { return m.Lstat(p) }

func (m *memFS) Lstat(p string) (os.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if data, ok := m.files[p]; ok {
		return memInfo{name: path.Base(p), size: int64(len(data))}, nil
	}
	if m.dirs[p] {
		return memInfo{name: path.Base(p), dir: true}, nil
	}
	return nil, notExist("lstat", p)
}

func (m *memFS) ReadDir(p string) ([]os.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[p] {
		return nil, notExist("readdir", p)
	}
	var out []os.FileInfo
	for f, data := range m.files {
		if path.Dir(f) == p {
			out = append(out, memInfo{name: path.Base(f), size: int64(len(data))})
		}
	}
	for d := range m.dirs {
		if d != p && path.Dir(d) == p {
			out = append(out, memInfo{name: path.Base(d), dir: true})
		}
	}
	return out, nil
}

func (m *memFS) MkdirAll(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for d := p; !m.dirs[d]; d = path.Dir(d) {
		m.dirs[d] = true
	}
	return nil
}

func (m *memFS) Chmod(p string, _ os.FileMode) error {
	_, err := m.Lstat(p)
	return err
}

func (m *memFS) Chtimes(p string, _, _ time.Time) error {
	_, err := m.Lstat(p)
	return err
}

func (m *memFS) Remove(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log("remove %s", p)
	if _, ok := m.files[p]; !ok {
		return notExist("remove", p)
	}
	delete(m.files, p)
	return nil
}

func (m *memFS) RemoveDirectory(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[p] {
		return notExist("rmdir", p)
	}
	delete(m.dirs, p)
	return nil
}

func (m *memFS) Rename(oldname, newname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log("rename %s %s", oldname, newname)
	return m.move(oldname, newname, false)
}

func (m *memFS) PosixRename(oldname, newname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log("posix-rename %s %s", oldname, newname)
	if m.posixRename != nil {
		return m.posixRename
	}
	return m.move(oldname, newname, true)
}

func (m *memFS) move(oldname, newname string, replace bool) error {
	data, ok := m.files[oldname]
	if !ok {
		return notExist("rename", oldname)
	}
	if _, exists := m.files[newname]; exists && !replace {
		return fmt.Errorf("rename %s %s: target exists", oldname, newname)
	}
	m.files[newname] = data
	delete(m.files, oldname)
	return nil
}

func (m *memFS) HasExtension(name string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return "1", m.extensions[name]
}

func (m *memFS) Getwd() (string, error) { return "/", nil }
func (m *memFS) Close() error           { return nil }

// memFile is an open memFS file: a reader for an existing one, a buffer that
// is committed on Close for a new one.
type memFile struct {
	r      *bytes.Reader
	buf    bytes.Buffer
	commit func([]byte)
}

func (f *memFile) Read(p []byte) (int, error) {
	if f.r == nil {
		return 0, errors.New("memFile: not open for reading")
	}
	return f.r.Read(p)
}

func (f *memFile) Write(p []byte) (int, error) { return f.buf.Write(p) }

func (f *memFile) ReadFromWithConcurrency(r io.Reader, _ int) (int64, error) {
	return f.buf.ReadFrom(r)
}

func (f *memFile) Close() error {
	if f.commit != nil {
		f.commit(bytes.Clone(f.buf.Bytes()))
		f.commit = nil
	}
	return nil
}

type memInfo struct {
	name string
	size int64
	dir  bool
}

func (i memInfo) Name() string { return i.name }
func (i memInfo) Size() int64  { return i.size }
func (i memInfo) Mode() os.FileMode {
	if i.dir {
		return os.ModeDir | 0o755
	}
	return 0o644
}
func (i memInfo) ModTime() time.Time { return time.Time{} }
func (i memInfo) IsDir() bool        { return i.dir }
func (i memInfo) Sys() any           { return nil }

// TestRenameReplaceFallsBackOnAFake drives the publish path's fallback
// (issue #152, #242) through the remoteFS seam alone: a server that answers
// posix-rename with SSH_FX_OP_UNSUPPORTED gets the live file parked under the
// backup name, the upload renamed into place and the backup dropped, in that
// order.
func TestRenameReplaceFallsBackOnAFake(t *testing.T) {
	m := newMemFS()
	m.posixRename = &sftp.StatusError{Code: uint32(sftp.ErrSSHFxOpUnsupported)}
	m.dirs["/www"] = true
	m.files["/www/index.html"] = []byte("old")
	m.files["/www/upload.tmp"] = []byte("new")

	if err := renameReplace(m, "/www/upload.tmp", "/www/index.html"); err != nil {
		t.Fatal(err)
	}
	if got := string(m.files["/www/index.html"]); got != "new" {
		t.Fatalf("index.html = %q, want the upload", got)
	}
	if len(m.files) != 1 {
		t.Fatalf("files left behind: %v", slices.Sorted(maps.Keys(m.files)))
	}
	backup := "/www/index.html" + bakSuffix
	want := []string{
		"posix-rename /www/upload.tmp /www/index.html",
		"rename /www/index.html " + backup,
		"rename /www/upload.tmp /www/index.html",
		"remove " + backup,
	}
	if !slices.Equal(m.calls, want) {
		t.Fatalf("calls:\n  %s\nwant:\n  %s", strings.Join(m.calls, "\n  "), strings.Join(want, "\n  "))
	}
}

// A refusal is not a missing extension: a server that announced posix-rename
// and then fails one generically keeps its live file, and the error comes back.
func TestRenameReplaceKeepsTheLiveFileOnARefusal(t *testing.T) {
	m := newMemFS()
	m.posixRename = &sftp.StatusError{Code: uint32(sftp.ErrSSHFxFailure)}
	m.extensions[posixRenameExt] = true
	m.dirs["/www"] = true
	m.files["/www/index.html"] = []byte("old")
	m.files["/www/upload.tmp"] = []byte("new")

	if err := renameReplace(m, "/www/upload.tmp", "/www/index.html"); err == nil {
		t.Fatal("a refused posix-rename reported success")
	}
	if got := string(m.files["/www/index.html"]); got != "old" {
		t.Fatalf("index.html = %q after a refusal, want the live content kept", got)
	}
}

func TestManifestRoundTripsThroughAFake(t *testing.T) {
	m := newMemFS()
	m.dirs["/www"] = true
	in := manifest{Version: manifestVersion, Files: map[string]manifestEntry{
		"index.html": {Hash: "abc", Size: 3, MTime: 42},
	}}
	if err := writeManifest(m, "/www", manifestName, in); err != nil {
		t.Fatal(err)
	}
	out, err := readManifest(m, "/www", manifestName, nil, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if out.Files["index.html"] != in.Files["index.html"] {
		t.Fatalf("read back %+v, want %+v", out.Files, in.Files)
	}
	if _, err := readManifest(m, "/elsewhere", manifestName, nil, testLogger{t}); err != nil {
		t.Fatalf("a missing manifest is a first sync, not an error: %v", err)
	}
}
