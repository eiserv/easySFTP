package sftptest

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/text/unicode/norm"
)

// PosixRenamePassthrough forwards a posix-rename request to inner. Every
// wrapper that replaces the FileCmd handler needs a PosixRename method that
// ends in this call; see the package documentation for why.
func PosixRenamePassthrough(inner sftp.FileCmder, req *sftp.Request) error {
	if pr, ok := inner.(sftp.PosixRenameFileCmder); ok {
		return pr.PosixRename(req)
	}
	return inner.Filecmd(req)
}

// WithFailOpen rejects reads ("Get" requests) of one exact path while every
// other request reaches the filesystem.
func WithFailOpen(path string) Option {
	return func(s *Server) {
		s.handlers.FileGet = &faultyOpen{inner: s.handlers.FileGet, path: path}
	}
}

type faultyOpen struct {
	inner sftp.FileReader
	path  string
}

func (f *faultyOpen) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	if r.Filepath == f.path {
		return nil, errors.New("injected open failure")
	}
	return f.inner.Fileread(r)
}

// WithFailList rejects directory listings ("List" requests) of one exact path
// while everything else, Stat included, reaches the filesystem.
func WithFailList(path string) Option {
	return func(s *Server) {
		s.handlers.FileList = &faultyList{inner: s.handlers.FileList, path: path}
	}
}

type faultyList struct {
	inner sftp.FileLister
	path  string
}

func (f *faultyList) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "List" && r.Filepath == f.path {
		return nil, errors.New("injected list failure")
	}
	return f.inner.Filelist(r)
}

// WithStatusOnPut answers every write-open of a path starting with prefix
// with one fixed SFTP status, code being one of the sftp.ErrSSHFx* values.
// The request server puts such a value on the wire as exactly that status
// code, and the client turns it back into a *sftp.StatusError, so this is a
// server answering a write with a considered protocol-level refusal rather
// than dropping the connection.
func WithStatusOnPut(prefix string, code error) Option {
	return func(s *Server) {
		s.handlers.FilePut = &statusOnPut{inner: s.handlers.FilePut, prefix: prefix, code: code}
	}
}

type statusOnPut struct {
	inner  sftp.FileWriter
	prefix string
	code   error
}

func (w *statusOnPut) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	if strings.HasPrefix(r.Filepath, w.prefix) {
		return nil, w.code
	}
	return w.inner.Filewrite(r)
}

// WithFailRename makes the server reject every rename and posix-rename,
// simulating a server that lets a temporary upload through but cannot move it
// into place. It wraps outermost, whatever order it is given in.
func WithFailRename() Option { return func(s *Server) { s.failRename = true } }

type faultyRename struct{ inner sftp.FileCmder }

func (f *faultyRename) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" || r.Method == "PosixRename" {
		return errors.New("injected rename failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultyRename) PosixRename(*sftp.Request) error {
	return errors.New("injected rename failure")
}

// WithFailSetstat makes the server reject every Setstat request (chmod,
// chtimes, truncate), simulating a server that refuses SETSTAT. It wraps
// outermost, whatever order it is given in.
func WithFailSetstat() Option { return func(s *Server) { s.failSetstat = true } }

type faultySetstat struct{ inner sftp.FileCmder }

func (f *faultySetstat) Filecmd(r *sftp.Request) error {
	if r.Method == "Setstat" {
		return errors.New("injected setstat failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultySetstat) PosixRename(r *sftp.Request) error {
	return PosixRenamePassthrough(f.inner, r)
}

// WithFailPosixRename answers every posix-rename request with code (one of the
// sftp.ErrSSHFx* values) while plain Rename keeps working, simulating a server
// that does not implement posix-rename@openssh.com. Combine it with
// UnadvertisePosixRename for a server that also does not announce it.
func WithFailPosixRename(code error) Option {
	return func(s *Server) {
		s.handlers.FileCmd = &faultyPosixRename{inner: s.handlers.FileCmd, code: code}
	}
}

type faultyPosixRename struct {
	inner sftp.FileCmder
	code  error
}

func (f *faultyPosixRename) Filecmd(r *sftp.Request) error { return f.inner.Filecmd(r) }

func (f *faultyPosixRename) PosixRename(*sftp.Request) error { return f.code }

// UnadvertisePosixRename drops posix-rename@openssh.com from the extension
// list servers announce in their SSH_FXP_VERSION packet, which is how a client
// learns the extension is missing, and restores pkg/sftp's default list when
// the test ends. pkg/sftp keeps that list in a package-level variable, so this
// affects every server in the process: only call it from a test that does not
// run in parallel with another one using this package. The extension is still
// served either way, so a test also needs WithFailPosixRename to simulate a
// server that really lacks it.
func UnadvertisePosixRename(t testing.TB) {
	t.Helper()
	if err := sftp.SetSFTPExtensions("hardlink@openssh.com", "statvfs@openssh.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sftp.SetSFTPExtensions("hardlink@openssh.com", "posix-rename@openssh.com", "statvfs@openssh.com"); err != nil {
			t.Errorf("restoring the advertised SFTP extensions: %v", err)
		}
	})
}

// WithCoarseStatus answers every "not there" with code, one generic
// sftp.ErrSSHFx* status, instead of SSH_FX_NO_SUCH_FILE. That is a server
// that does not map its errors onto the specific version-3 status codes the
// way OpenSSH does. It wraps all four handler roles, so a missing path looks
// the same whether the client listed it, stat'd it, removed it or opened it.
// Only errors satisfying os.ErrNotExist are replaced; a real refusal passes
// through untouched. Give it before WithFailOpen or WithFailList when a test
// needs both.
func WithCoarseStatus(code error) Option {
	return func(s *Server) {
		c := &coarseStatus{
			cmd:  s.handlers.FileCmd,
			list: s.handlers.FileList,
			get:  s.handlers.FileGet,
			put:  s.handlers.FilePut,
			code: code,
		}
		s.handlers.FileCmd = c
		s.handlers.FileList = c
		s.handlers.FileGet = c
		s.handlers.FilePut = c
	}
}

type coarseStatus struct {
	cmd  sftp.FileCmder
	list sftp.FileLister
	get  sftp.FileReader
	put  sftp.FileWriter
	code error
}

func (c *coarseStatus) coarsen(err error) error {
	if err != nil && errors.Is(err, os.ErrNotExist) {
		return c.code
	}
	return err
}

func (c *coarseStatus) Filecmd(r *sftp.Request) error { return c.coarsen(c.cmd.Filecmd(r)) }

func (c *coarseStatus) PosixRename(r *sftp.Request) error {
	return c.coarsen(PosixRenamePassthrough(c.cmd, r))
}

func (c *coarseStatus) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	l, err := c.list.Filelist(r)
	return l, c.coarsen(err)
}

func (c *coarseStatus) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	f, err := c.get.Fileread(r)
	return f, c.coarsen(err)
}

func (c *coarseStatus) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	f, err := c.put.Filewrite(r)
	return f, c.coarsen(err)
}

// FaultyPathCmd fails one SFTP command method on one exact path while Enabled
// is set. Toggle Enabled between runs to simulate a fault that later clears.
type FaultyPathCmd struct {
	// Method is the request method, for example "Remove", "Rmdir", "Mkdir",
	// "Setstat", "Rename" or "PosixRename".
	Method string
	// Path is matched against the request's target for renames and against
	// its path otherwise.
	Path    string
	Enabled atomic.Bool

	inner sftp.FileCmder
}

// WithFaultyPath installs f.
func WithFaultyPath(f *FaultyPathCmd) Option {
	return func(s *Server) {
		f.inner = s.handlers.FileCmd
		s.handlers.FileCmd = f
	}
}

func (f *FaultyPathCmd) match(method, path string) bool {
	return f.Enabled.Load() && method == f.Method && path == f.Path
}

func (f *FaultyPathCmd) Filecmd(r *sftp.Request) error {
	p := r.Filepath
	if r.Method == "Rename" || r.Method == "PosixRename" {
		p = r.Target
	}
	if f.match(r.Method, p) {
		return fmt.Errorf("injected %s failure on %s", f.Method, f.Path)
	}
	return f.inner.Filecmd(r)
}

func (f *FaultyPathCmd) PosixRename(r *sftp.Request) error {
	if f.match("PosixRename", r.Target) {
		return fmt.Errorf("injected %s failure on %s", f.Method, f.Path)
	}
	return PosixRenamePassthrough(f.inner, r)
}

// FaultyNthCmd fails the FailAt-th request of one command method, counting
// from 1 the requests that arrive while Enabled is set. The requests before
// it still reach the filesystem, which makes partial-progress assertions
// independent of goroutine completion order.
type FaultyNthCmd struct {
	Method  string
	FailAt  int64
	Enabled atomic.Bool

	seen  atomic.Int64
	inner sftp.FileCmder
}

// WithFaultyNthCmd installs f.
func WithFaultyNthCmd(f *FaultyNthCmd) Option {
	return func(s *Server) {
		f.inner = s.handlers.FileCmd
		s.handlers.FileCmd = f
	}
}

// Reset restarts the count, so the next FailAt-th request fails again.
func (f *FaultyNthCmd) Reset() { f.seen.Store(0) }

func (f *FaultyNthCmd) Filecmd(r *sftp.Request) error {
	if f.Enabled.Load() && r.Method == f.Method && f.seen.Add(1) == f.FailAt {
		return fmt.Errorf("injected failure on %s request %d", f.Method, f.FailAt)
	}
	return f.inner.Filecmd(r)
}

func (f *FaultyNthCmd) PosixRename(r *sftp.Request) error {
	return PosixRenamePassthrough(f.inner, r)
}

// WithSlowCmd delays every request of one command method by delay and then
// lets it succeed: a server that makes steady progress, only slowly.
func WithSlowCmd(method string, delay time.Duration) Option {
	return func(s *Server) {
		s.handlers.FileCmd = &slowCmd{inner: s.handlers.FileCmd, method: method, delay: delay}
	}
}

type slowCmd struct {
	inner  sftp.FileCmder
	method string
	delay  time.Duration
}

func (s *slowCmd) Filecmd(r *sftp.Request) error {
	if r.Method == s.method {
		time.Sleep(s.delay)
	}
	return s.inner.Filecmd(r)
}

func (s *slowCmd) PosixRename(r *sftp.Request) error {
	return PosixRenamePassthrough(s.inner, r)
}

// WithDropOnRequest closes every live connection the first time a request of
// method ("Remove", "List", "Stat", "Mkdir", "PosixRename", ...) arrives for
// exactly path, simulating a drop outside a transfer: during a delete sweep, a
// remote scan or a metadata write. The matched request never completes, like
// a real drop between request and response; later connections run clean.
func WithDropOnRequest(method, path string) Option {
	return func(s *Server) {
		d := &dropOnRequest{
			inner:  s.handlers.FileCmd,
			list:   s.handlers.FileList,
			method: method,
			path:   path,
			kill:   s.CloseConns,
		}
		s.handlers.FileCmd = d
		s.handlers.FileList = d
	}
}

type dropOnRequest struct {
	inner  sftp.FileCmder
	list   sftp.FileLister
	method string
	path   string
	kill   func()
	fired  atomic.Bool
}

func (d *dropOnRequest) trip(method, path string) bool {
	if method == d.method && path == d.path && !d.fired.Swap(true) {
		d.kill()
		return true
	}
	return false
}

func (d *dropOnRequest) Filecmd(r *sftp.Request) error {
	if d.trip(r.Method, r.Filepath) {
		// The connection is already dead; the client never sees this error.
		return errors.New("injected connection drop")
	}
	return d.inner.Filecmd(r)
}

func (d *dropOnRequest) PosixRename(r *sftp.Request) error {
	if d.trip("PosixRename", r.Target) {
		return errors.New("injected connection drop")
	}
	return PosixRenamePassthrough(d.inner, r)
}

func (d *dropOnRequest) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if d.trip(r.Method, r.Filepath) {
		return nil, errors.New("injected connection drop")
	}
	return d.list.Filelist(r)
}

// WithStallOnRequest blocks the first command request of method on exactly
// path without answering it: a server that is alive but hangs outside a
// transfer. The block ends after 30 seconds, with an error, so an abandoned
// handler goroutine cannot outlive the test binary for long.
func WithStallOnRequest(method, path string) Option {
	return func(s *Server) {
		s.handlers.FileCmd = &stallOnRequest{inner: s.handlers.FileCmd, method: method, path: path}
	}
}

type stallOnRequest struct {
	inner  sftp.FileCmder
	method string
	path   string
	fired  atomic.Bool
}

func (f *stallOnRequest) Filecmd(r *sftp.Request) error {
	if r.Method == f.method && r.Filepath == f.path && !f.fired.Swap(true) {
		time.Sleep(30 * time.Second)
		return errors.New("stalled request finally failed")
	}
	return f.inner.Filecmd(r)
}

func (f *stallOnRequest) PosixRename(r *sftp.Request) error {
	return PosixRenamePassthrough(f.inner, r)
}

// WithStallOnStat blocks the first Stat of exactly path without answering
// it: a server that completes the SSH handshake and the SFTP session and
// then hangs the moment a request lands on it. Like WithStallOnRequest, the
// block ends after 30 seconds.
func WithStallOnStat(path string) Option {
	return func(s *Server) {
		s.handlers.FileList = &stallOnStat{inner: s.handlers.FileList, path: path}
	}
}

type stallOnStat struct {
	inner sftp.FileLister
	path  string
	fired atomic.Bool
}

func (f *stallOnStat) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Stat" && r.Filepath == f.path && !f.fired.Swap(true) {
		time.Sleep(30 * time.Second)
		return nil, errors.New("stalled stat finally failed")
	}
	return f.inner.Filelist(r)
}

// WithLyingList adds one synthetic entry, once, to the listing of exactly dir:
// a server answering a listing with a name the client should never trust,
// such as one that climbs out of the directory it listed. The entry has size
// zero and a modification time at the Unix epoch.
//
// pkg/sftp's client reduces every listed name to its last component and drops
// the entries "." and "..", so to deliver a name of ".." a test injects one
// whose last component is "..", for example "sub/..". Injecting only once
// keeps a client that follows the name and lists the result terminating.
func WithLyingList(dir, name string, isDir bool) Option {
	return func(s *Server) {
		s.handlers.FileList = &lyingList{inner: s.handlers.FileList, dir: dir, name: name, isDir: isDir}
	}
}

type lyingList struct {
	inner sftp.FileLister
	dir   string
	name  string
	isDir bool
	once  sync.Once
}

func (l *lyingList) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	lister, err := l.inner.Filelist(r)
	if err != nil || r.Method != "List" || r.Filepath != l.dir {
		return lister, err
	}
	injected := false
	l.once.Do(func() { injected = true })
	if !injected {
		return lister, nil
	}
	return sliceLister(append(drainLister(lister), fakeFileInfo{name: l.name, dir: l.isDir})), nil
}

// drainLister reads a ListerAt fully into a slice.
func drainLister(l sftp.ListerAt) []os.FileInfo {
	var all []os.FileInfo
	buf := make([]os.FileInfo, 16)
	for off := int64(0); ; {
		n, err := l.ListAt(buf, off)
		all = append(all, buf[:n]...)
		off += int64(n)
		if err != nil {
			return all
		}
	}
}

// sliceLister serves a fixed slice of entries as a sftp.ListerAt.
type sliceLister []os.FileInfo

func (l sliceLister) ListAt(f []os.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(f, l[off:])
	if off+int64(n) >= int64(len(l)) {
		return n, io.EOF
	}
	return n, nil
}

// fakeFileInfo is a minimal os.FileInfo for an entry the server invents.
type fakeFileInfo struct {
	name string
	dir  bool
}

func (f fakeFileInfo) Name() string { return f.name }
func (f fakeFileInfo) Size() int64  { return 0 }
func (f fakeFileInfo) Mode() os.FileMode {
	if f.dir {
		return os.ModeDir | 0o755
	}
	return 0o644
}
func (f fakeFileInfo) ModTime() time.Time { return time.Unix(0, 0) }
func (f fakeFileInfo) IsDir() bool        { return f.dir }
func (f fakeFileInfo) Sys() any           { return nil }

// WithCaseInsensitive models a server whose filesystem treats names that
// differ only by case, or by Unicode normalization form, as the same file:
// Windows OpenSSH on NTFS, macOS servers on default APFS, and many NAS
// appliances. Every path the filesystem stores or resolves is case-folded
// first, so an upload of README.md lands on the entry an earlier Readme.md
// created, and a Remove of either spelling removes it. Listings show the
// folded names.
func WithCaseInsensitive() Option {
	return func(s *Server) {
		folding := caseInsensitive{inner: s.handlers}
		s.handlers = sftp.Handlers{
			FileGet:  folding,
			FilePut:  folding,
			FileCmd:  folding,
			FileList: folding,
		}
	}
}

// foldPath case-folds and Unicode-normalizes every path segment, which is the
// comparison rule of a case-insensitive filesystem.
func foldPath(p string) string {
	folded := make([]string, 0, strings.Count(p, "/")+1)
	for _, seg := range strings.Split(p, "/") {
		folded = append(folded, strings.ToLower(norm.NFKC.String(seg)))
	}
	return strings.Join(folded, "/")
}

// caseInsensitive folds the request fields in place before delegating. The
// request server builds one Request per packet, so that is sufficient.
type caseInsensitive struct {
	inner sftp.Handlers
}

func (h caseInsensitive) fold(req *sftp.Request) *sftp.Request {
	req.Filepath = foldPath(req.Filepath)
	if req.Target != "" {
		req.Target = foldPath(req.Target)
	}
	return req
}

func (h caseInsensitive) Fileread(req *sftp.Request) (io.ReaderAt, error) {
	return h.inner.FileGet.Fileread(h.fold(req))
}

func (h caseInsensitive) Filewrite(req *sftp.Request) (io.WriterAt, error) {
	return h.inner.FilePut.Filewrite(h.fold(req))
}

func (h caseInsensitive) Filecmd(req *sftp.Request) error {
	return h.inner.FileCmd.Filecmd(h.fold(req))
}

func (h caseInsensitive) PosixRename(req *sftp.Request) error {
	return PosixRenamePassthrough(h.inner.FileCmd, h.fold(req))
}

func (h caseInsensitive) Filelist(req *sftp.Request) (sftp.ListerAt, error) {
	return h.inner.FileList.Filelist(h.fold(req))
}
