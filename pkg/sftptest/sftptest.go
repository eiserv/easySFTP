// Package sftptest runs an in-process SSH server with an in-memory SFTP
// filesystem, for testing SFTP client code in Go without a network, a
// container or a real sshd.
//
// Start listens on a loopback port and returns a Server whose fields carry
// everything a client needs to connect: the address, the host key (with its
// SHA256 fingerprint), the account (User and Password) and a private key the
// server accepts. Every connection shares one filesystem, so Client opens an
// independent session a test can inspect the result with.
//
// What makes the package worth more than a bare server is fault injection.
// Options wrap the server before it starts serving and model the failures a
// deploy tool meets in the field:
//
//   - the transport: a connection dropped after n bytes (WithDropAfter,
//     WithDropFirstConnAfter), a server that stays connected and stops
//     reading (WithStallAfter), refused or capped connections
//     (WithRefuseFirstConns, WithMaxConns, WithMaxLiveConns), and handshakes
//     that never complete (WithHangHandshakeAfter, WithHangHandshakeFrom);
//   - single requests: a drop or a hang the moment one method reaches one
//     path (WithDropOnRequest, WithStallOnRequest, WithStallOnStat), a failure
//     on one path that a test can switch on and off (FaultyPathCmd), a failure
//     on the nth request of a method (FaultyNthCmd), slow requests
//     (WithSlowCmd);
//   - server dialects: no posix-rename@openssh.com (WithFailPosixRename with
//     UnadvertisePosixRename), generic status codes where OpenSSH sends
//     SSH_FX_NO_SUCH_FILE (WithCoarseStatus), a case-insensitive filesystem
//     (WithCaseInsensitive), SETSTAT refused (WithFailSetstat),
//     keyboard-interactive only (WithKeyboardInteractiveOnly);
//   - recorders, for assertions on what a client asked for rather than on the
//     state it left (SetstatRecorder, ChtimesRecorder, ListRecorder,
//     OpCounter).
//
// Options run in the order given and each wraps what the previous ones left,
// so the last one given sees a request first. A recorder given after an
// option that fails requests therefore also records the requests that option
// fails; one given before it records only those that got through.
// WithFailRename and WithFailSetstat are the exception: they always wrap
// outermost, so no recorder sees the requests they fail.
//
// # The in-memory filesystem
//
// The filesystem is pkg/sftp's InMemHandler, and three of its properties
// surprise people:
//
//   - Setstat ignores permission bits and modification times; it only
//     handles size truncation and always succeeds, and on a directory it
//     always returns os.ErrInvalid. A mode or mtime a client sets cannot be
//     read back with Stat. Assert on what was requested instead, with
//     SetstatRecorder or ChtimesRecorder.
//   - When a connection dies mid-write, the request server stores the
//     transfer error in the shared in-memory file, and every later write to
//     that file, from any connection, returns the stale error. Real servers do
//     not do this; a client that retries into a fresh temporary file (or
//     removes the old one first) is unaffected.
//   - posix-rename@openssh.com is served whether or not it is announced.
//
// # Writing an option
//
// WithHandlers is the extension point: it receives the current handler set
// and returns the one to serve. A wrapper that replaces the FileCmd handler
// must implement sftp.PosixRenameFileCmder and forward with
// PosixRenamePassthrough. pkg/sftp serves posix-rename only when the
// outermost FileCmder implements it, and otherwise downgrades it to a plain
// Rename, which fails when the target exists; a wrapper that forgets the
// method makes every overwriting rename fail with "file already exists", far
// from the wrapper's apparent concern.
//
// The package is part of the easySFTP module and is versioned with it:
//
//	go get github.com/eiserv/easySFTP/v3/pkg/sftptest
package sftptest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// The account the server accepts, by password or by ClientKeyPEM.
const (
	User     = "testuser"
	Password = "testpass"
)

// Server is an in-process SSH server exposing an in-memory SFTP root, shared
// across all connections so a test can verify what one session wrote with a
// second one.
type Server struct {
	// Addr is the listening address, "127.0.0.1:port".
	Addr string
	// Host and Port are Addr split.
	Host string
	Port int
	// HostPubKey is the public half of the server's host key and
	// HostKeySHA256 its fingerprint, in the "SHA256:..." form ssh-keygen
	// prints.
	HostPubKey    ssh.PublicKey
	HostKeySHA256 string
	// ExtraHostKeys holds the public halves of the additional host keys
	// WithExtraECDSAHostKey added, in the order they were added.
	ExtraHostKeys []ssh.PublicKey
	// ClientKeyPEM is an OpenSSH-format Ed25519 private key the server
	// accepts for User.
	ClientKeyPEM string

	handlers     sftp.Handlers
	sshConfig    *ssh.ServerConfig
	hostSigner   ssh.Signer
	extraSigners []ssh.Signer // additional host keys of other types, like a stock OpenSSH server
	listener     net.Listener

	// Fault injection, set by options before the accept loop starts.
	failRename    bool  // make every rename fail with a non-transient error
	failSetstat   bool  // make every chmod (Setstat) fail
	dropAfter     int64 // if >0, kill each connection after it reads this many bytes
	dropFirstOnly bool  // with dropAfter: apply the drop to the first accepted connection only
	stallAfter    int64 // if >0, stop reading (but stay connected) after this many bytes
	refuseFirst   int32 // if >0, close this many first accepted connections immediately
	maxConns      int32 // if >0, close every connection accepted beyond this many
	hangAfter     int32 // if >0, accept but never serve connections beyond this many
	hangFrom      int32 // if >0, also never serve connections from this one on, the first included
	maxLive       int32 // if >0, close connections accepted while this many are live

	dropped    atomic.Bool  // whether the first connection was already wrapped
	liveCount  atomic.Int32 // connections accepted and not yet closed
	accepted   atomic.Int32 // total connections accepted
	keepalives atomic.Int64 // "keepalive@openssh.com" global requests received

	// Live connections, tracked so request-triggered fault injection
	// (WithDropOnRequest) and CloseConns can kill them.
	connMu    sync.Mutex
	liveConns []net.Conn
}

// Option configures a Server before it starts serving.
type Option func(*Server)

// Start starts a server on a loopback port and stops it when the test ends.
// It accepts User with Password or with the key in ClientKeyPEM, and serves
// the "sftp" subsystem on session channels.
func Start(t testing.TB, opts ...Option) *Server {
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
			if conn.User() == User && string(password) == Password {
				return nil, nil
			}
			return nil, errors.New("access denied")
		},
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == User && string(key.Marshal()) == authorizedKey {
				return nil, nil
			}
			return nil, errors.New("access denied")
		},
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Addr:         listener.Addr().String(),
		ClientKeyPEM: string(pem.EncodeToMemory(clientPEM)),
		handlers:     sftp.InMemHandler(),
		sshConfig:    sshConfig,
		hostSigner:   hostSigner,
		listener:     listener,
	}
	t.Cleanup(func() {
		listener.Close()
		srv.CloseConns()
	})
	for _, opt := range opts {
		opt(srv)
	}
	srv.HostPubKey = srv.hostSigner.PublicKey()
	srv.HostKeySHA256 = ssh.FingerprintSHA256(srv.HostPubKey)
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

// Client opens an independent SFTP session, authenticated by password, for
// inspecting or seeding the server's filesystem. It is closed when the test
// ends. A request-triggered drop (WithDropOnRequest) closes every live
// connection, this one included, so open it after the run under test.
//
// The session verifies the host key like any client should: it accepts the
// server's own keys (HostPubKey and ExtraHostKeys) and nothing else.
func (s *Server) Client(t testing.TB) *sftp.Client {
	t.Helper()
	sshClient, err := ssh.Dial("tcp", s.Addr, &ssh.ClientConfig{
		User:            User,
		Auth:            []ssh.AuthMethod{ssh.Password(Password)},
		HostKeyCallback: s.hostKeyCallback,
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

// hostKeyCallback accepts exactly the host keys this server presents. Which
// one a handshake shows depends on the algorithms both sides prefer, so every
// key the server holds is accepted, not just HostPubKey.
func (s *Server) hostKeyCallback(_ string, _ net.Addr, key ssh.PublicKey) error {
	for _, k := range append([]ssh.PublicKey{s.HostPubKey}, s.ExtraHostKeys...) {
		if bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil
		}
	}
	return fmt.Errorf("sftptest: host key %s is not one of this server's keys", ssh.FingerprintSHA256(key))
}

// Accepted reports how many TCP connections the server has accepted so far,
// refused and hung ones included, which is what a test asserting on a
// client's connection attempts wants to count.
func (s *Server) Accepted() int { return int(s.accepted.Load()) }

// LiveConns reports how many accepted connections have not been closed yet,
// by either side. A test can wait for it to reach zero before starting a
// second client against WithMaxLiveConns.
func (s *Server) LiveConns() int { return int(s.liveCount.Load()) }

// Keepalives reports how many "keepalive@openssh.com" global requests the
// server has received.
func (s *Server) Keepalives() int64 { return s.keepalives.Load() }

// CloseConns closes every connection the server currently holds, simulating a
// server-side drop. It is also how a test ends a handshake that
// WithHangHandshakeAfter or WithHangHandshakeFrom left hanging.
func (s *Server) CloseConns() {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	for _, c := range s.liveConns {
		c.Close()
	}
	s.liveConns = nil
}

// WithHandlers replaces the SFTP handler set with what wrap returns, given the
// current one. It is the extension point for faults this package does not
// provide; see the package documentation for the rule a FileCmd wrapper must
// follow.
func WithHandlers(wrap func(sftp.Handlers) sftp.Handlers) Option {
	return func(s *Server) { s.handlers = wrap(s.handlers) }
}

// WithServerConfig lets fn change the SSH server configuration: restrict the
// key exchanges, ciphers or MACs offered, or replace the authentication
// callbacks.
func WithServerConfig(fn func(*ssh.ServerConfig)) Option {
	return func(s *Server) { fn(s.sshConfig) }
}

// WithHostKey replaces the server's Ed25519 host key. HostPubKey and
// HostKeySHA256 describe the replacement.
func WithHostKey(signer ssh.Signer) Option {
	return func(s *Server) { s.hostSigner = signer }
}

// WithExtraECDSAHostKey adds an ECDSA P-256 host key next to the default
// Ed25519 one, modelling a stock OpenSSH server that has one key of each
// type. Go's default client preference picks ECDSA before Ed25519, so a
// client that pinned the Ed25519 key alone sees a mismatch against such a
// server (easySFTP issue #282). The added key is in ExtraHostKeys.
func WithExtraECDSAHostKey() Option {
	return func(s *Server) {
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

// WithKeyboardInteractiveOnly models the common sshd configuration with
// PasswordAuthentication disabled and KbdInteractiveAuthentication enabled.
// The server accepts exactly one hidden password prompt, answered with
// Password.
func WithKeyboardInteractiveOnly() Option {
	return func(s *Server) {
		s.sshConfig.PasswordCallback = nil
		s.sshConfig.PublicKeyCallback = nil
		s.sshConfig.KeyboardInteractiveCallback = func(conn ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if conn.User() != User {
				return nil, errors.New("access denied")
			}
			answers, err := challenge("sftptest", "Password authentication", []string{"Password: "}, []bool{false})
			if err != nil {
				return nil, err
			}
			if len(answers) != 1 || answers[0] != Password {
				return nil, errors.New("access denied")
			}
			return nil, nil
		}
	}
}

// WithKeyboardInteractiveRefused models Windows OpenSSH, which lists
// keyboard-interactive among the methods that can continue but answers a
// keyboard-interactive request with an immediate failure, before any prompt.
// Password authentication stays as it is.
func WithKeyboardInteractiveRefused() Option {
	return func(s *Server) {
		s.sshConfig.KeyboardInteractiveCallback = func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			return nil, errors.New("keyboard-interactive is not available")
		}
	}
}

func (s *Server) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		n := s.accepted.Add(1)
		if n <= s.refuseFirst {
			conn.Close()
			continue
		}
		if s.maxConns > 0 && n-s.refuseFirst > s.maxConns {
			conn.Close()
			continue
		}
		if s.maxLive > 0 && s.liveCount.Load() >= s.maxLive {
			conn.Close()
			continue
		}
		conn = &liveConn{Conn: conn, live: &s.liveCount}
		s.liveCount.Add(1)
		if (s.hangAfter > 0 && n > s.hangAfter) || (s.hangFrom > 0 && n >= s.hangFrom) {
			// Accepted and then ignored: the client blocks in the SSH
			// handshake with no deadline of its own. Kept in liveConns so
			// CloseConns can end the test.
			s.track(conn)
			continue
		}
		if s.dropAfter > 0 && (!s.dropFirstOnly || s.dropped.CompareAndSwap(false, true)) {
			conn = &dropConn{Conn: conn, limit: s.dropAfter}
		}
		if s.stallAfter > 0 {
			conn = &stallConn{Conn: conn, limit: s.stallAfter, stall: make(chan struct{})}
		}
		s.track(conn)
		go s.handleConn(conn)
	}
}

func (s *Server) track(conn net.Conn) {
	s.connMu.Lock()
	s.liveConns = append(s.liveConns, conn)
	s.connMu.Unlock()
}

func (s *Server) handleConn(conn net.Conn) {
	sshConn, chans, reqs, err := ssh.NewServerConn(conn, s.sshConfig)
	if err != nil {
		// A handshake that never completed still holds a live-connection
		// slot in WithMaxLiveConns' count; give it back.
		conn.Close()
		return
	}
	defer sshConn.Close()
	go func() {
		for req := range reqs {
			if req.Type == "keepalive@openssh.com" {
				s.keepalives.Add(1)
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
				// Only the "sftp" subsystem is served; the payload is an SSH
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
