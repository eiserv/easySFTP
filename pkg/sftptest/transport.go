package sftptest

import (
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// WithDropAfter closes each connection once it has read n bytes from the
// client, simulating a connection drop partway through a transfer.
func WithDropAfter(n int64) Option { return func(s *Server) { s.dropAfter = n } }

// WithDropFirstConnAfter closes only the first accepted connection after n
// bytes; later connections (reconnects) run clean. It simulates a one-off
// drop (a NAT reset, a server restart) that a redial recovers from.
func WithDropFirstConnAfter(n int64) Option {
	return func(s *Server) {
		s.dropAfter = n
		s.dropFirstOnly = true
	}
}

// WithStallAfter makes each connection stop reading, while staying open, once
// it has read n bytes from the client. That is a server that is alive but
// makes no progress: the SSH transport stays up and transfers starve. A
// blocked read is released when the connection closes, or after 30 seconds so
// an abandoned server goroutine cannot outlive the test binary for long.
func WithStallAfter(n int64) Option { return func(s *Server) { s.stallAfter = n } }

// WithRefuseFirstConns closes the first n accepted connections before any SSH
// handshake, simulating a transient outage (a restarting sshd, a network
// blip) that clears after a moment.
func WithRefuseFirstConns(n int32) Option { return func(s *Server) { s.refuseFirst = n } }

// WithMaxConns closes every connection accepted beyond the first n (not
// counting the ones WithRefuseFirstConns refused), simulating a server that
// caps connections over its lifetime: sshd's MaxStartups, or a per-account
// limit on shared hosting.
func WithMaxConns(n int32) Option { return func(s *Server) { s.maxConns = n } }

// WithMaxLiveConns closes every connection accepted while n connections are
// already live, simulating a server whose limit is concurrent (sshd's
// MaxSessions, or a per-account limit on shared hosting): once one client's
// connections are closed the next client's are welcome again, which is the
// difference between this and WithMaxConns' lifetime budget.
func WithMaxLiveConns(n int32) Option { return func(s *Server) { s.maxLive = n } }

// WithHangHandshakeAfter accepts connections beyond the first n but never
// serves them, so the client hangs in the SSH handshake instead of failing.
// That is what an overloaded or half-dead server looks like, and it is the one
// shape a request-level fault (WithStallOnRequest) cannot produce: the stall
// happens before there is a session to send a request on. Close the sockets
// with CloseConns to let the test finish.
func WithHangHandshakeAfter(n int32) Option { return func(s *Server) { s.hangAfter = n } }

// WithHangHandshakeFrom never serves connections from the n-th on, the first
// included when n is 1: the client meets a server that was already dead before
// it started, not one that dies after serving the first connection.
func WithHangHandshakeFrom(n int32) Option { return func(s *Server) { s.hangFrom = n } }

// liveConn decrements the server's live-connection count when it is closed,
// so LiveConns and WithMaxLiveConns see connections leave as well as arrive.
// The once is there because a connection can be closed more than once
// (CloseConns and the SSH handshake's own teardown both reach the socket).
type liveConn struct {
	net.Conn
	once sync.Once
	live *atomic.Int32
}

func (c *liveConn) Close() error {
	c.once.Do(func() { c.live.Add(-1) })
	return c.Conn.Close()
}

// dropConn closes the connection once it has read limit bytes.
type dropConn struct {
	net.Conn
	limit int64
	read  atomic.Int64
}

func (c *dropConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.read.Add(int64(n)) > c.limit {
		c.Conn.Close()
	}
	return n, err
}

// stallConn stops reading, but keeps the connection open, once it has read
// limit bytes.
type stallConn struct {
	net.Conn
	limit int64
	read  atomic.Int64
	stall chan struct{}
	once  sync.Once
}

func (c *stallConn) Read(p []byte) (int, error) {
	if c.read.Load() > c.limit {
		select {
		case <-c.stall:
		case <-time.After(30 * time.Second):
		}
		return 0, net.ErrClosed
	}
	n, err := c.Conn.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func (c *stallConn) Close() error {
	c.once.Do(func() { close(c.stall) })
	return c.Conn.Close()
}
