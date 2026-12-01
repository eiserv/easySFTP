package uploader

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/text/unicode/norm"
)

// testServer is an in-process SSH server exposing an in-memory SFTP root,
// shared across all connections so tests can verify uploads with a second
// client session.
type testServer struct {
	Addr          string
	Host          string
	Port          int
	HostKeySHA256 string
	HostPubKey    ssh.PublicKey
	// ExtraHostKeys, filled by withExtraECDSAHostKey, are the public halves
	// of the additional host keys, in the order they were added.
	ExtraHostKeys []ssh.PublicKey
	ClientKeyPEM  string
	handlers      sftp.Handlers
	sshConfig     *ssh.ServerConfig
	hostSigner    ssh.Signer
	extraSigners  []ssh.Signer // additional host keys of other types, like a stock OpenSSH server
	listener      net.Listener

	// Fault injection (set via options before the accept loop starts).
	failRename    bool  // make every rename fail with a non-transient error
	failSetstat   bool  // make every chmod (Setstat) fail
	dropAfter     int64 // if >0, kill each connection after it reads this many bytes
	dropFirstOnly bool  // with dropAfter: apply the drop to the first accepted connection only
	dropped       int32 // whether the first connection was already wrapped
	stallAfter    int64 // if >0, stop reading (but stay connected) after this many bytes
	refuseFirst   int32 // if >0, close this many first accepted connections immediately
	maxConns      int32 // if >0, close every connection accepted beyond this many
	hangAfter     int32 // if >0, accept but never serve connections beyond this many
	hangFrom      int32 // if >0, also never serve connections from this one on, the first included
	maxLive       int32 // if >0, close connections accepted while this many are live
	liveCount     int32 // live connections, for withMaxLiveConns
	accepted      int32 // total connections accepted, for asserting attempt counts

	keepalives *int64 // if set, counts "keepalive@openssh.com" global requests received

	// Live connections, tracked so request-triggered fault injection
	// (withDropOnRequest) can kill them from inside a handler.
	connMu    sync.Mutex
	liveConns []net.Conn
}

// closeLiveConns closes every currently accepted connection, simulating a
// server-side drop that hits mid-request.
func (s *testServer) closeLiveConns() {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	for _, c := range s.liveConns {
		c.Close()
	}
	s.liveConns = nil
}

// serverOption tweaks a testServer before it starts serving.
type serverOption func(*testServer)

// withKeyboardInteractiveOnly models the common sshd configuration with
// PasswordAuthentication disabled and KbdInteractiveAuthentication enabled.
// The server accepts exactly one hidden password prompt.
func withKeyboardInteractiveOnly() serverOption {
	return func(s *testServer) {
		s.sshConfig.PasswordCallback = nil
		s.sshConfig.PublicKeyCallback = nil
		s.sshConfig.KeyboardInteractiveCallback = func(conn ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if conn.User() != testUser {
				return nil, errors.New("access denied")
			}
			answers, err := challenge("easySFTP test", "Password authentication", []string{"Password: "}, []bool{false})
			if err != nil {
				return nil, err
			}
			if len(answers) != 1 || answers[0] != testPassword {
				return nil, errors.New("access denied")
			}
			return nil, nil
		}
	}
}

// withKeyboardInteractiveRefused models Windows OpenSSH, which lists
// keyboard-interactive among the methods that can continue but answers a
// keyboard-interactive request with an immediate failure, before any prompt.
// Password authentication stays as it is.
func withKeyboardInteractiveRefused() serverOption {
	return func(s *testServer) {
		s.sshConfig.KeyboardInteractiveCallback = func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			return nil, errors.New("keyboard-interactive is not available")
		}
	}
}

// withExtraECDSAHostKey adds an ECDSA P-256 host key next to the server's
// default Ed25519 one, modelling a stock OpenSSH server that has one key of
// each type. Go's default client preference picks ECDSA before Ed25519, so a
// client that pinned the Ed25519 key alone sees a mismatch against such a
// server (issue #282).
func withExtraECDSAHostKey() serverOption {
	return func(s *testServer) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			panic(err)
		}
		signer, err := ssh.NewSignerFromKey(key)
		if err != nil {
			panic(err)
		}
		s.extraSigners = append(s.extraSigners, signer)
	}
}

// faultyOpen rejects reads of one exact path while delegating every other
// request to the in-memory handler.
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

func withFailOpen(path string) serverOption {
	return func(s *testServer) {
		s.handlers.FileGet = &faultyOpen{inner: s.handlers.FileGet, path: path}
	}
}

// faultyList rejects directory listings ("List" requests) of one exact path
// while delegating everything else, Stat included, to the in-memory handler.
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

func withFailList(path string) serverOption {
	return func(s *testServer) {
		s.handlers.FileList = &faultyList{inner: s.handlers.FileList, path: path}
	}
}

// statusOnPut answers every write-open of a path starting with prefix (the
// upload's temp file is prefix + tmpSuffix + index, so the prefix is the
// target path) with one fixed SFTP status code, delegating everything else to
// the in-memory handler.
//
// pkg/sftp's statusFromError puts an sftp.ErrSSHFx* value on the wire as that
// exact status code, which is how a test simulates a server answering an
// upload with a considered protocol-level refusal rather than dropping the
// connection. The client turns it back into a *sftp.StatusError, which is what
// isPermanentStatus classifies.
type statusOnPut struct {
	inner  sftp.FileWriter
	prefix string
	code   error // an sftp.ErrSSHFx* code
}

func (w *statusOnPut) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	if strings.HasPrefix(r.Filepath, w.prefix) {
		return nil, w.code
	}
	return w.inner.Filewrite(r)
}

func withStatusOnPut(prefix string, code error) serverOption {
	return func(s *testServer) {
		s.handlers.FilePut = &statusOnPut{inner: s.handlers.FilePut, prefix: prefix, code: code}
	}
}

// listRecorder records the path of every directory listing ("List") request
// while delegating everything else to the in-memory handler, so a test can
// assert which directories a run actually read (the stale-temp sweep's scope
// guarantee needs exactly that).
type listRecorder struct {
	mu    sync.Mutex
	inner sftp.FileLister
	dirs  []string
}

func (l *listRecorder) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "List" {
		l.mu.Lock()
		l.dirs = append(l.dirs, r.Filepath)
		l.mu.Unlock()
	}
	return l.inner.Filelist(r)
}

// listed returns a copy of the directory paths listed so far.
func (l *listRecorder) listed() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.dirs...)
}

func withListRecorder(rec *listRecorder) serverOption {
	return func(s *testServer) {
		rec.inner = s.handlers.FileList
		s.handlers.FileList = rec
	}
}

// withFailRename makes the server reject every (Posix)Rename, simulating a
// server that lets the temp upload through but cannot swap it into place.
func withFailRename() serverOption { return func(s *testServer) { s.failRename = true } }

// withDropAfter closes each connection once it has read n bytes from the
// client, simulating a mid-transfer connection drop.
func withDropAfter(n int64) serverOption { return func(s *testServer) { s.dropAfter = n } }

// withDropFirstConnAfter kills only the first accepted connection after n
// bytes; later connections (reconnects) run clean. Simulates a one-off
// mid-run drop (NAT reset, server restart) that a redial recovers from.
func withDropFirstConnAfter(n int64) serverOption {
	return func(s *testServer) {
		s.dropAfter = n
		s.dropFirstOnly = true
	}
}

// withStallAfter makes each connection stop reading (while staying open) once
// it has read n bytes from the client, simulating a server that is alive but
// makes no progress: the SSH transport stays up, but transfers starve.
func withStallAfter(n int64) serverOption { return func(s *testServer) { s.stallAfter = n } }

// withFailSetstat makes the server reject every chmod (Setstat) request,
// simulating a server that refuses SETSTAT.
func withFailSetstat() serverOption { return func(s *testServer) { s.failSetstat = true } }

// withRefuseFirstConns closes the first n accepted connections before any SSH
// handshake, simulating a transient outage (restarting sshd, network blip)
// that clears after a moment.
func withRefuseFirstConns(n int32) serverOption { return func(s *testServer) { s.refuseFirst = n } }

// withMaxConns closes every connection accepted beyond the first n,
// simulating a server that caps concurrent connections (sshd's MaxStartups,
// or a per-account limit on shared hosting).
func withMaxConns(n int32) serverOption { return func(s *testServer) { s.maxConns = n } }

// liveConn decrements the server's live-connection count when it is closed,
// so withMaxLiveConns sees connections leave as well as arrive; the once is
// because a connection can be closed more than once (closeLiveConns and the
// SSH handshake's own teardown both reach the socket).
type liveConn struct {
	net.Conn
	once sync.Once
	live *int32
}

func (c *liveConn) Close() error {
	c.once.Do(func() { atomic.AddInt32(c.live, -1) })
	return c.Conn.Close()
}

// withMaxLiveConns closes every connection accepted while n connections are
// already live, simulating a server whose limit is concurrent (sshd's
// MaxSessions, or a per-account limit on shared hosting): once one run's
// connections are closed the next run's are welcome again, which is the
// difference between this and withMaxConns' lifetime budget.
func withMaxLiveConns(n int32) serverOption { return func(s *testServer) { s.maxLive = n } }

// withHangHandshakeAfter accepts connections beyond the first n but never
// serves them, so the client hangs in the SSH handshake instead of failing.
// That is what an overloaded or half-dead server looks like, and it is the one
// shape a request-level fault (withStallOnRequest) cannot produce: the stall
// happens before there is a session to send a request on. Close the sockets
// with closeLiveConns to let the test finish.
func withHangHandshakeAfter(n int32) serverOption {
	return func(s *testServer) { s.hangAfter = n }
}

// withHangHandshakeFrom never serves connections from the n-th on either, the
// first included when n is 1: the run meets a server that was already dead
// before it started, not one that dies after serving the first connection.
// That is the shape the initial connect and the jump-host tunnel see
// (issue #277); withHangHandshakeAfter covers pooled dials and redials.
func withHangHandshakeFrom(n int32) serverOption {
	return func(s *testServer) { s.hangFrom = n }
}

// withKeepaliveCounter makes the server tally every "keepalive@openssh.com"
// global request it receives into c, instead of just discarding it.
func withKeepaliveCounter(c *int64) serverOption { return func(s *testServer) { s.keepalives = c } }

// setstatCall records one chmod request the server received.
type setstatCall struct {
	path string
	mode uint32
}

// setstatRecorder delegates to the real in-memory handlers while recording
// every Setstat request that carries permission bits, so tests can assert
// which remote paths were chmod'd and to what mode.
type setstatRecorder struct {
	inner sftp.FileCmder
	mu    sync.Mutex
	calls []setstatCall
}

func (r *setstatRecorder) Filecmd(req *sftp.Request) error {
	if req.Method == "Setstat" && req.AttrFlags().Permissions {
		r.mu.Lock()
		r.calls = append(r.calls, setstatCall{path: req.Filepath, mode: req.Attributes().Mode})
		r.mu.Unlock()
	}
	return r.inner.Filecmd(req)
}

func (r *setstatRecorder) PosixRename(req *sftp.Request) error {
	return posixRenamePassthrough(r.inner, req)
}

// posixRenamePassthrough forwards posix-rename to the wrapped handler. Every
// FileCmder wrapper in this file needs a PosixRename method calling this:
// pkg/sftp only serves posix-rename when the outermost FileCmder implements
// PosixRenameFileCmder, and otherwise silently downgrades it to plain
// "Rename", which unlike posix-rename fails when the target exists. Without
// the passthrough, wrapping the server makes every overwriting rename (e.g. a
// manifest rewrite) fail with "file already exists".
func posixRenamePassthrough(inner sftp.FileCmder, req *sftp.Request) error {
	if pr, ok := inner.(sftp.PosixRenameFileCmder); ok {
		return pr.PosixRename(req)
	}
	return inner.Filecmd(req)
}

// chtimesCall records one modification-time (Setstat with Acmodtime) request
// the server received.
type chtimesCall struct {
	path  string
	mtime int64
}

// chtimesRecorder delegates to the real in-memory handlers while recording
// every Setstat request that carries modification times, so tests can assert
// which remote paths got which mtime requested. The in-memory server ignores
// the times themselves (see CLAUDE.md), so recording the request is the only
// way to assert preserve-times behavior.
type chtimesRecorder struct {
	inner sftp.FileCmder
	mu    sync.Mutex
	calls []chtimesCall
}

func (r *chtimesRecorder) Filecmd(req *sftp.Request) error {
	if req.Method == "Setstat" && req.AttrFlags().Acmodtime {
		r.mu.Lock()
		r.calls = append(r.calls, chtimesCall{path: req.Filepath, mtime: int64(req.Attributes().Mtime)})
		r.mu.Unlock()
	}
	return r.inner.Filecmd(req)
}

func (r *chtimesRecorder) PosixRename(req *sftp.Request) error {
	return posixRenamePassthrough(r.inner, req)
}

// withChtimesRecorder records modification-time requests. Like
// withSetstatRecorder, give it before any fault-injecting option.
func withChtimesRecorder(rec *chtimesRecorder) serverOption {
	return func(s *testServer) {
		rec.inner = s.handlers.FileCmd
		s.handlers.FileCmd = rec
	}
}

// withSetstatRecorder records chmod requests. It must be given before any
// fault-injecting option so the recorder observes the request regardless of
// whether a later wrapper then fails it.
func withSetstatRecorder(rec *setstatRecorder) serverOption {
	return func(s *testServer) {
		rec.inner = s.handlers.FileCmd
		s.handlers.FileCmd = rec
	}
}

// withOpCounter wraps the in-memory handlers so the given counter tallies the
// SFTP methods (Mkdir, Stat) a run issues, letting tests assert how many
// directory round-trips it makes.
func withOpCounter(c *opCounter) serverOption {
	return func(s *testServer) {
		c.cmd = s.handlers.FileCmd
		c.list = s.handlers.FileList
		s.handlers.FileCmd = c
		s.handlers.FileList = c
	}
}

// opCounter delegates to the real in-memory handlers while counting the
// directory-related methods that flow through them.
type opCounter struct {
	cmd   sftp.FileCmder
	list  sftp.FileLister
	mkdir int64
	stat  int64
}

func (c *opCounter) Filecmd(r *sftp.Request) error {
	if r.Method == "Mkdir" {
		atomic.AddInt64(&c.mkdir, 1)
	}
	return c.cmd.Filecmd(r)
}

func (c *opCounter) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(c.cmd, r)
}

func (c *opCounter) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Stat" {
		atomic.AddInt64(&c.stat, 1)
	}
	return c.list.Filelist(r)
}

const (
	testUser     = "testuser"
	testPassword = "testpass"
)

func startTestServer(t *testing.T, opts ...serverOption) *testServer {
	t.Helper()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientPEM, err := ssh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatal(err)
	}
	clientSSHPub, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatal(err)
	}
	authorizedKey := string(clientSSHPub.Marshal())

	sshConfig := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() == testUser && string(password) == testPassword {
				return nil, nil
			}
			return nil, errors.New("access denied")
		},
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == testUser && string(key.Marshal()) == authorizedKey {
				return nil, nil
			}
			return nil, errors.New("access denied")
		},
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	srv := &testServer{
		Addr:          listener.Addr().String(),
		HostKeySHA256: ssh.FingerprintSHA256(hostSigner.PublicKey()),
		HostPubKey:    hostSigner.PublicKey(),
		ClientKeyPEM:  string(pem.EncodeToMemory(clientPEM)),
		handlers:      sftp.InMemHandler(),
		sshConfig:     sshConfig,
		hostSigner:    hostSigner,
		listener:      listener,
	}
	for _, opt := range opts {
		opt(srv)
	}
	for _, signer := range srv.extraSigners {
		srv.ExtraHostKeys = append(srv.ExtraHostKeys, signer.PublicKey())
	}
	sshConfig.AddHostKey(srv.hostSigner)
	for _, signer := range srv.extraSigners {
		sshConfig.AddHostKey(signer)
	}
	if srv.failRename {
		srv.handlers.FileCmd = &faultyRename{inner: srv.handlers.FileCmd}
	}
	if srv.failSetstat {
		srv.handlers.FileCmd = &faultySetstat{inner: srv.handlers.FileCmd}
	}
	tcpAddr := listener.Addr().(*net.TCPAddr)
	srv.Host = tcpAddr.IP.String()
	srv.Port = tcpAddr.Port

	go srv.acceptLoop()
	return srv
}

// foldServerPath case-folds and Unicode-normalizes every path segment, which
// is the comparison rule of a case-insensitive filesystem: two spellings that
// differ only by case (or by NFC/NFD form) are one entry. Used by
// withCaseInsensitive to model NTFS, default APFS, and the many NAS appliances
// whose names fold the same way.
func foldServerPath(p string) string {
	folded := make([]string, 0, strings.Count(p, "/")+1)
	for _, seg := range strings.Split(p, "/") {
		folded = append(folded, strings.ToLower(norm.NFKC.String(seg)))
	}
	return strings.Join(folded, "/")
}

// caseInsensitiveHandlers wraps an in-memory SFTP backend so every path it
// stores or looks up is case-folded first, which is the whole emulation of a
// filesystem whose directory entries are case-insensitive: two spellings that
// differ only by case (or by NFC/NFD form) resolve to one entry, whichever
// spelling created it. The request server builds one Request per packet, so
// folding the request fields in place before delegating is sufficient.
//
// Like every other FileCmder wrapper in this file, it needs the PosixRename
// method: without it pkg/sftp silently downgrades posix-rename to plain
// "Rename", which fails whenever the target exists, and every overwriting
// rename (each manifest rewrite) would die with "file already exists".
type caseInsensitiveHandlers struct {
	inner sftp.Handlers
}

func (h caseInsensitiveHandlers) fold(req *sftp.Request) *sftp.Request {
	req.Filepath = foldServerPath(req.Filepath)
	if req.Target != "" {
		req.Target = foldServerPath(req.Target)
	}
	return req
}

func (h caseInsensitiveHandlers) Fileread(req *sftp.Request) (io.ReaderAt, error) {
	return h.inner.FileGet.Fileread(h.fold(req))
}

func (h caseInsensitiveHandlers) Filewrite(req *sftp.Request) (io.WriterAt, error) {
	return h.inner.FilePut.Filewrite(h.fold(req))
}

func (h caseInsensitiveHandlers) Filecmd(req *sftp.Request) error {
	return h.inner.FileCmd.Filecmd(h.fold(req))
}

func (h caseInsensitiveHandlers) PosixRename(req *sftp.Request) error {
	return posixRenamePassthrough(h.inner.FileCmd, h.fold(req))
}

func (h caseInsensitiveHandlers) Filelist(req *sftp.Request) (sftp.ListerAt, error) {
	return h.inner.FileList.Filelist(h.fold(req))
}

// withCaseInsensitive models a server whose filesystem treats names that
// differ only by case (or Unicode normalization form) as the same file:
// Windows OpenSSH on NTFS, macOS servers on default APFS, and many NAS
// appliances. Every path the in-memory backend stores or resolves is
// case-folded first, so an upload of README.md lands on the entry an old
// Readme.md created, and a Remove of either spelling removes it.
func withCaseInsensitive() serverOption {
	return func(s *testServer) {
		folding := caseInsensitiveHandlers{inner: s.handlers}
		s.handlers = sftp.Handlers{
			FileGet:  folding,
			FilePut:  folding,
			FileCmd:  folding,
			FileList: folding,
		}
	}
}

// faultyRename wraps a FileCmder and fails every rename, delegating everything
// else to the real in-memory handler.
type faultyRename struct{ inner sftp.FileCmder }

func (f *faultyRename) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" || r.Method == "PosixRename" {
		return errors.New("injected rename failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultyRename) PosixRename(r *sftp.Request) error {
	return errors.New("injected rename failure")
}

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
// coming from the backup name. Give it after withFailPosixRename so the server
// reaches the fallback in the first place.
func withFailPublishRename(target string) serverOption {
	return func(s *testServer) {
		s.handlers.FileCmd = &faultyPublishRename{inner: s.handlers.FileCmd, target: target}
	}
}

func (f *faultyPublishRename) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" && r.Target == f.target && !strings.HasSuffix(r.Filepath, bakSuffix) {
		return errors.New("injected publish rename failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultyPublishRename) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(f.inner, r)
}

// faultyPosixRename wraps a FileCmder and answers every posix-rename request
// with one fixed error while leaving plain "Rename" working, simulating a
// server that does not implement posix-rename@openssh.com. The request server
// maps a returned sftp.ErrSSHFx* value onto exactly that status code, so a
// test can pick which answer a non-OpenSSH server gives (issue #152).
type faultyPosixRename struct {
	inner sftp.FileCmder
	code  error
}

func withFailPosixRename(code error) serverOption {
	return func(s *testServer) {
		s.handlers.FileCmd = &faultyPosixRename{inner: s.handlers.FileCmd, code: code}
	}
}

func (f *faultyPosixRename) Filecmd(r *sftp.Request) error {
	return f.inner.Filecmd(r)
}

func (f *faultyPosixRename) PosixRename(r *sftp.Request) error {
	return f.code
}

// unadvertisePosixRename drops posix-rename@openssh.com from the extension
// list servers announce in their SSH_FXP_VERSION packet, which is how a client
// learns the extension is missing. pkg/sftp keeps that list in a package-level
// variable, so this is process-global: only call it from a test that does not
// run in parallel (no test in this package does), and note that the extension
// is still *served* either way, so a test also needs withFailPosixRename to
// simulate a server that really lacks it.
func unadvertisePosixRename(t *testing.T) {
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

// coarseStatus answers every "not there" with one fixed generic status code
// instead of SSH_FX_NO_SUCH_FILE, simulating a server that does not map its
// errors onto the specific version-3 status codes the way OpenSSH does. It
// wraps all four handler roles, so a missing path looks the same whether the
// run listed it, stat'd it, removed it or opened it (issue #152).
//
// pkg/sftp's statusFromError puts an sftp.ErrSSHFx* value on the wire as that
// exact code, and the in-memory handler reports every missing path with an
// error satisfying os.ErrNotExist, which is what this intercepts. Everything
// else, including a real refusal, passes through untouched.
type coarseStatus struct {
	cmd  sftp.FileCmder
	list sftp.FileLister
	get  sftp.FileReader
	put  sftp.FileWriter
	code error // an sftp.ErrSSHFx* code
}

func withCoarseStatus(code error) serverOption {
	return func(s *testServer) {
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

// coarsen replaces a "no such file" with the generic status this server gives.
func (c *coarseStatus) coarsen(err error) error {
	if err != nil && errors.Is(err, os.ErrNotExist) {
		return c.code
	}
	return err
}

func (c *coarseStatus) Filecmd(r *sftp.Request) error { return c.coarsen(c.cmd.Filecmd(r)) }

func (c *coarseStatus) PosixRename(r *sftp.Request) error {
	return c.coarsen(posixRenamePassthrough(c.cmd, r))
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

// faultySetstat wraps a FileCmder and fails every chmod (Setstat) request,
// simulating a server that rejects SETSTAT, delegating everything else to the
// real in-memory handler.
type faultySetstat struct{ inner sftp.FileCmder }

func (f *faultySetstat) Filecmd(r *sftp.Request) error {
	if r.Method == "Setstat" {
		return errors.New("injected setstat failure")
	}
	return f.inner.Filecmd(r)
}

func (f *faultySetstat) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(f.inner, r)
}

// faultyPathCmd fails one SFTP method on one exact path while enabled,
// delegating everything else to the real in-memory handler. Tests toggle
// enabled between runs to simulate a fault that later clears.
type faultyPathCmd struct {
	inner   sftp.FileCmder
	method  string // e.g. "PosixRename", "Remove"
	path    string // the request Target for renames, the Filepath otherwise
	enabled atomic.Bool
}

// faultyNthCmd fails the nth matching command while enabled. The commands
// before it still reach the in-memory filesystem, which makes partial-progress
// accounting tests independent of goroutine completion order.
type faultyNthCmd struct {
	inner   sftp.FileCmder
	method  string
	failAt  int64
	seen    atomic.Int64
	enabled atomic.Bool
}

func withFaultyNthCmd(f *faultyNthCmd) serverOption {
	return func(s *testServer) {
		f.inner = s.handlers.FileCmd
		s.handlers.FileCmd = f
	}
}

func (f *faultyNthCmd) Filecmd(r *sftp.Request) error {
	if f.enabled.Load() && r.Method == f.method && f.seen.Add(1) == f.failAt {
		return fmt.Errorf("injected failure on %s request %d", f.method, f.failAt)
	}
	return f.inner.Filecmd(r)
}

func (f *faultyNthCmd) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(f.inner, r)
}

// slowCmd delays matching commands but lets them succeed, simulating a server
// that makes steady progress more slowly than a whole parallel phase lasts.
type slowCmd struct {
	inner  sftp.FileCmder
	method string
	delay  time.Duration
}

func withSlowCmd(slow *slowCmd) serverOption {
	return func(s *testServer) {
		slow.inner = s.handlers.FileCmd
		s.handlers.FileCmd = slow
	}
}

func (s *slowCmd) Filecmd(r *sftp.Request) error {
	if r.Method == s.method {
		time.Sleep(s.delay)
	}
	return s.inner.Filecmd(r)
}

func (s *slowCmd) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(s.inner, r)
}

// withFaultyPath installs f as the FileCmd handler (wrapping the real one).
func withFaultyPath(f *faultyPathCmd) serverOption {
	return func(s *testServer) {
		f.inner = s.handlers.FileCmd
		s.handlers.FileCmd = f
	}
}

func (f *faultyPathCmd) match(method, path string) bool {
	return f.enabled.Load() && method == f.method && path == f.path
}

func (f *faultyPathCmd) Filecmd(r *sftp.Request) error {
	p := r.Filepath
	if r.Method == "Rename" || r.Method == "PosixRename" {
		p = r.Target
	}
	if f.match(r.Method, p) {
		return fmt.Errorf("injected %s failure on %s", f.method, f.path)
	}
	return f.inner.Filecmd(r)
}

// PosixRename must be forwarded explicitly: pkg/sftp only serves posix-rename
// when the outermost FileCmder implements PosixRenameFileCmder, and otherwise
// downgrades it to plain Rename, which fails whenever the target exists.
func (f *faultyPathCmd) PosixRename(r *sftp.Request) error {
	if f.match("PosixRename", r.Target) {
		return fmt.Errorf("injected %s failure on %s", f.method, f.path)
	}
	return posixRenamePassthrough(f.inner, r)
}

// dropOnRequest kills the client's connection the first time a matching SFTP
// request arrives, simulating a connection drop during a non-transfer phase
// (a delete sweep, a remote scan, a manifest write) rather than mid-upload.
// The matched request never completes on the server, exactly like a real drop
// between request and response; later connections (reconnects) run clean.
type dropOnRequest struct {
	inner  sftp.FileCmder
	list   sftp.FileLister
	method string // e.g. "Remove", "List"
	path   string
	kill   func()
	fired  atomic.Bool
}

// withDropOnRequest installs a dropOnRequest for the given method and exact
// path, wrapping both the command and list handlers.
func withDropOnRequest(method, path string) serverOption {
	return func(s *testServer) {
		d := &dropOnRequest{
			inner:  s.handlers.FileCmd,
			list:   s.handlers.FileList,
			method: method,
			path:   path,
			kill:   s.closeLiveConns,
		}
		s.handlers.FileCmd = d
		s.handlers.FileList = d
	}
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
	return posixRenamePassthrough(d.inner, r)
}

func (d *dropOnRequest) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if d.trip(r.Method, r.Filepath) {
		return nil, errors.New("injected connection drop")
	}
	return d.list.Filelist(r)
}

// stallOnRequest blocks the first matching SFTP request without responding,
// simulating a server that is alive but hangs during a non-transfer phase.
// The block releases after a generous safety timeout so an abandoned handler
// goroutine cannot outlive the test binary for long (same pattern as
// stallConn).
type stallOnRequest struct {
	inner  sftp.FileCmder
	method string
	path   string
	fired  atomic.Bool
}

func withStallOnRequest(method, path string) serverOption {
	return func(s *testServer) {
		s.handlers.FileCmd = &stallOnRequest{inner: s.handlers.FileCmd, method: method, path: path}
	}
}

func (f *stallOnRequest) Filecmd(r *sftp.Request) error {
	if r.Method == f.method && r.Filepath == f.path && !f.fired.Swap(true) {
		time.Sleep(30 * time.Second)
		return errors.New("stalled request finally failed")
	}
	return f.inner.Filecmd(r)
}

func (f *stallOnRequest) PosixRename(r *sftp.Request) error {
	return posixRenamePassthrough(f.inner, r)
}

// stallOnStat blocks the first Stat of one exact path without responding,
// simulating a server that completes the SSH handshake and the SFTP session
// and then hangs the moment a request lands on it. The skip_unchanged
// decision waits on exactly that stat (issue #277), which is the window the
// fix moves inside the stall watchdog's active one. The block releases after
// a generous safety timeout so an abandoned handler goroutine cannot outlive
// the test binary for long (same pattern as stallOnRequest).
type stallOnStat struct {
	inner sftp.FileLister
	path  string
	fired atomic.Bool
}

func withStallOnStat(path string) serverOption {
	return func(s *testServer) {
		s.handlers.FileList = &stallOnStat{inner: s.handlers.FileList, path: path}
	}
}

func (f *stallOnStat) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Stat" && r.Filepath == f.path && !f.fired.Swap(true) {
		time.Sleep(30 * time.Second)
		return nil, errors.New("stalled stat finally failed")
	}
	return f.inner.Filelist(r)
}

// dropConn closes the connection once it has read limit bytes, simulating a
// network drop partway through a transfer.
type dropConn struct {
	net.Conn
	limit int64
	read  int64
}

func (c *dropConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if atomic.AddInt64(&c.read, int64(n)) > c.limit {
		c.Conn.Close()
	}
	return n, err
}

// stallConn stops reading (but keeps the connection open) once it has read
// limit bytes, simulating a server that is alive but stops making progress.
// A blocked read is released when the connection closes, or after a generous
// safety timeout so an abandoned server goroutine cannot outlive the test
// binary for long.
type stallConn struct {
	net.Conn
	limit int64
	read  int64
	stall chan struct{}
	once  sync.Once
}

func (c *stallConn) Read(p []byte) (int, error) {
	if atomic.LoadInt64(&c.read) > c.limit {
		select {
		case <-c.stall:
		case <-time.After(30 * time.Second):
		}
		return 0, net.ErrClosed
	}
	n, err := c.Conn.Read(p)
	atomic.AddInt64(&c.read, int64(n))
	return n, err
}

func (c *stallConn) Close() error {
	c.once.Do(func() { close(c.stall) })
	return c.Conn.Close()
}

func (s *testServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		n := atomic.AddInt32(&s.accepted, 1)
		if n <= s.refuseFirst {
			conn.Close()
			continue
		}
		if s.maxConns > 0 && n-s.refuseFirst > s.maxConns {
			conn.Close()
			continue
		}
		if s.maxLive > 0 {
			if atomic.LoadInt32(&s.liveCount) >= s.maxLive {
				conn.Close()
				continue
			}
			conn = &liveConn{Conn: conn, live: &s.liveCount}
			atomic.AddInt32(&s.liveCount, 1)
		}
		if (s.hangAfter > 0 && n > s.hangAfter) || (s.hangFrom > 0 && n >= s.hangFrom) {
			// Accepted and then ignored: the client blocks in the SSH
			// handshake with no deadline of its own. Kept in liveConns so
			// closeLiveConns can end the test.
			s.connMu.Lock()
			s.liveConns = append(s.liveConns, conn)
			s.connMu.Unlock()
			continue
		}
		if s.dropAfter > 0 &&
			(!s.dropFirstOnly || atomic.CompareAndSwapInt32(&s.dropped, 0, 1)) {
			conn = &dropConn{Conn: conn, limit: s.dropAfter}
		}
		if s.stallAfter > 0 {
			conn = &stallConn{Conn: conn, limit: s.stallAfter, stall: make(chan struct{})}
		}
		s.connMu.Lock()
		s.liveConns = append(s.liveConns, conn)
		s.connMu.Unlock()
		go s.handleConn(conn)
	}
}

func (s *testServer) handleConn(conn net.Conn) {
	sshConn, chans, reqs, err := ssh.NewServerConn(conn, s.sshConfig)
	if err != nil {
		// A handshake that never completed still holds a live-connection
		// slot in withMaxLiveConns' count; give it back.
		conn.Close()
		return
	}
	defer sshConn.Close()
	go func() {
		for req := range reqs {
			if s.keepalives != nil && req.Type == "keepalive@openssh.com" {
				atomic.AddInt64(s.keepalives, 1)
			}
			if req.WantReply {
				req.Reply(false, nil)
			}
		}
	}()

	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			newChannel.Reject(ssh.UnknownChannelType, "unsupported channel type")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			for req := range requests {
				// Only the "sftp" subsystem is served; payload is an SSH
				// string: 4 length bytes followed by the subsystem name.
				ok := req.Type == "subsystem" && len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp"
				req.Reply(ok, nil)
				if ok {
					server := sftp.NewRequestServer(channel, s.handlers)
					_ = server.Serve()
					server.Close()
					return
				}
			}
		}()
	}
}

// verifyClient opens an independent SFTP session for inspecting server state.
func (s *testServer) verifyClient(t *testing.T) *sftp.Client {
	t.Helper()
	sshClient, err := ssh.Dial("tcp", s.Addr, &ssh.ClientConfig{
		User:            testUser,
		Auth:            []ssh.AuthMethod{ssh.Password(testPassword)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sshClient.Close() })
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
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

// lyingList adds one synthetic entry, once, to the listing of one exact
// directory, so a test can play a server that answers a listing with a name
// that points out of the directory it listed. No real server does this; the
// point is that easySFTP must not join it into a delete path (issue #223).
//
// The name to inject is ".." rather than "../victim.txt", because pkg/sftp's
// client reduces every listed name to its last component (path.Base, see
// client.go's ReadDir) and drops the two entries a server sends literally
// ("." and ".."). What survives that is a name whose *base* climbs, e.g.
// "sub/..", which reaches the caller as "..". That is the whole remaining
// escape on this path, and it is enough: joined onto the target it is the
// target's parent, which the clean scan would then walk and empty.
//
// Injecting only once keeps an unfixed run terminating: the parent's listing
// contains the target again, so a permanent injection would loop forever
// instead of failing.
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

func withLyingList(dir, name string, isDir bool) serverOption {
	return func(s *testServer) {
		s.handlers.FileList = &lyingList{inner: s.handlers.FileList, dir: dir, name: name, isDir: isDir}
	}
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

// fakeFileInfo is a minimal os.FileInfo for an entry the server invents. Its
// ModTime is the epoch, so the stale-temp sweep considers it old enough to
// remove and the name is the only thing standing between it and a Remove.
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
