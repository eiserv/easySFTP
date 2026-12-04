package sftptest

import (
	"sync"
	"sync/atomic"

	"github.com/pkg/sftp"
)

// SetstatCall is one chmod request: a Setstat carrying permission bits.
type SetstatCall struct {
	Path string
	Mode uint32 // as sent: permission bits, possibly with file-type bits
}

// SetstatRecorder records every Setstat request that carries permission bits,
// so a test can assert which paths a client chmod'd and to what mode. The
// in-memory filesystem ignores the bits themselves, so the request is the only
// thing there is to assert on. Install it with WithSetstatRecorder; it is safe
// for concurrent use.
type SetstatRecorder struct {
	inner sftp.FileCmder
	mu    sync.Mutex
	calls []SetstatCall
}

// WithSetstatRecorder installs rec. Give it after an option that fails
// requests if rec should also see the requests that option fails; see the
// package documentation on ordering.
func WithSetstatRecorder(rec *SetstatRecorder) Option {
	return func(s *Server) {
		rec.inner = s.handlers.FileCmd
		s.handlers.FileCmd = rec
	}
}

// Calls returns a copy of the requests recorded so far, in arrival order.
func (r *SetstatRecorder) Calls() []SetstatCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]SetstatCall(nil), r.calls...)
}

// Reset forgets every request recorded so far.
func (r *SetstatRecorder) Reset() {
	r.mu.Lock()
	r.calls = nil
	r.mu.Unlock()
}

func (r *SetstatRecorder) Filecmd(req *sftp.Request) error {
	if req.Method == "Setstat" && req.AttrFlags().Permissions {
		r.mu.Lock()
		r.calls = append(r.calls, SetstatCall{Path: req.Filepath, Mode: req.Attributes().Mode})
		r.mu.Unlock()
	}
	return r.inner.Filecmd(req)
}

func (r *SetstatRecorder) PosixRename(req *sftp.Request) error {
	return PosixRenamePassthrough(r.inner, req)
}

// ChtimesCall is one request to set a modification time: a Setstat carrying
// access and modification times.
type ChtimesCall struct {
	Path  string
	Mtime int64 // Unix seconds, the resolution the protocol carries
}

// ChtimesRecorder records every Setstat request that carries times, so a test
// can assert which paths a client asked to have which modification time. The
// in-memory filesystem ignores the times themselves. Install it with
// WithChtimesRecorder; it is safe for concurrent use.
type ChtimesRecorder struct {
	inner sftp.FileCmder
	mu    sync.Mutex
	calls []ChtimesCall
}

// WithChtimesRecorder installs rec. The ordering rule of WithSetstatRecorder
// applies.
func WithChtimesRecorder(rec *ChtimesRecorder) Option {
	return func(s *Server) {
		rec.inner = s.handlers.FileCmd
		s.handlers.FileCmd = rec
	}
}

// Calls returns a copy of the requests recorded so far, in arrival order.
func (r *ChtimesRecorder) Calls() []ChtimesCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ChtimesCall(nil), r.calls...)
}

func (r *ChtimesRecorder) Filecmd(req *sftp.Request) error {
	if req.Method == "Setstat" && req.AttrFlags().Acmodtime {
		r.mu.Lock()
		r.calls = append(r.calls, ChtimesCall{Path: req.Filepath, Mtime: int64(req.Attributes().Mtime)})
		r.mu.Unlock()
	}
	return r.inner.Filecmd(req)
}

func (r *ChtimesRecorder) PosixRename(req *sftp.Request) error {
	return PosixRenamePassthrough(r.inner, req)
}

// ListRecorder records the path of every directory listing ("List" request),
// so a test can assert which directories a client actually read. Install it
// with WithListRecorder; it is safe for concurrent use.
type ListRecorder struct {
	inner sftp.FileLister
	mu    sync.Mutex
	dirs  []string
}

// WithListRecorder installs rec.
func WithListRecorder(rec *ListRecorder) Option {
	return func(s *Server) {
		rec.inner = s.handlers.FileList
		s.handlers.FileList = rec
	}
}

// Listed returns a copy of the directory paths listed so far, in arrival
// order.
func (r *ListRecorder) Listed() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.dirs...)
}

func (r *ListRecorder) Filelist(req *sftp.Request) (sftp.ListerAt, error) {
	if req.Method == "List" {
		r.mu.Lock()
		r.dirs = append(r.dirs, req.Filepath)
		r.mu.Unlock()
	}
	return r.inner.Filelist(req)
}

// OpCounter counts the Mkdir and Stat requests a client issues, so a test can
// assert how many directory round-trips an operation costs. Install it with
// WithOpCounter; it is safe for concurrent use.
type OpCounter struct {
	cmd   sftp.FileCmder
	list  sftp.FileLister
	mkdir atomic.Int64
	stat  atomic.Int64
}

// WithOpCounter installs c.
func WithOpCounter(c *OpCounter) Option {
	return func(s *Server) {
		c.cmd = s.handlers.FileCmd
		c.list = s.handlers.FileList
		s.handlers.FileCmd = c
		s.handlers.FileList = c
	}
}

// Mkdirs reports the Mkdir requests counted since the start or the last Reset.
func (c *OpCounter) Mkdirs() int64 { return c.mkdir.Load() }

// Stats reports the Stat requests counted since the start or the last Reset.
func (c *OpCounter) Stats() int64 { return c.stat.Load() }

// Reset sets both counts back to zero.
func (c *OpCounter) Reset() {
	c.mkdir.Store(0)
	c.stat.Store(0)
}

func (c *OpCounter) Filecmd(r *sftp.Request) error {
	if r.Method == "Mkdir" {
		c.mkdir.Add(1)
	}
	return c.cmd.Filecmd(r)
}

func (c *OpCounter) PosixRename(r *sftp.Request) error {
	return PosixRenamePassthrough(c.cmd, r)
}

func (c *OpCounter) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Stat" {
		c.stat.Add(1)
	}
	return c.list.Filelist(r)
}
