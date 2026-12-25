package uploader

import (
	"context"
	"strings"
	"testing"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// openPool returns a session with n live connections, and those connections.
func openPool(t *testing.T, srv *sftptest.Server, n, retries int) (*session, []*conn) {
	t.Helper()
	cfg := baseConfig(srv)
	cfg.Connections, cfg.Concurrency, cfg.Retries = n, n, retries
	sess, err := newSession(context.Background(), cfg, newTuning(cfg), testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.close)
	sess.setSpread(n)
	conns := make([]*conn, n)
	for i := range conns {
		_, conns[i], _ = sess.acquire(i)
	}
	if got, refused := sess.granted(); got != n || refused {
		t.Fatalf("the pool has %d connection(s) (refused: %v), want %d", got, refused, n)
	}
	return sess, conns
}

// redialAll reconnects every connection at once, like the workers of a pool
// that just died, and returns the errors in connection order.
func redialAll(sess *session, conns []*conn) []error {
	errs := make([]error, len(conns))
	done := make(chan struct{})
	for i, c := range conns {
		_, gen := sess.connection(c)
		go func() {
			_, errs[i] = sess.reconnect(context.Background(), c, gen, nil)
			done <- struct{}{}
		}()
	}
	for range conns {
		<-done
	}
	return errs
}

func (s *session) spentReconnects() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reconnects
}

// One outage that kills the whole pool is one unit of the budget, whatever the
// size of the pool (issue #380). The next one is another unit, and when none is
// left the run stops.
func TestPoolOutageCostsOneReconnect(t *testing.T) {
	srv := sftptest.Start(t)
	sess, conns := openPool(t, srv, 4, 1)

	srv.CloseConns()
	for i, err := range redialAll(sess, conns) {
		if err != nil {
			t.Errorf("connection %d was not redialed after the first outage: %v", i, err)
		}
	}
	if got := sess.spentReconnects(); got != 1 {
		t.Errorf("one outage spent %d reconnects, want 1", got)
	}

	srv.CloseConns()
	for i, err := range redialAll(sess, conns) {
		if err == nil || !strings.Contains(err.Error(), "budget is spent") {
			t.Errorf("connection %d after the second outage: got %v, want the spent budget", i, err)
		}
	}
}

// The free redial is a share in an outage somebody paid for, so a connection
// gets it once per unit spent. Without that bound a server that keeps killing
// one connection of a pool would be redialed forever.
func TestPooledConnectionRedialsForFreeOncePerOutage(t *testing.T) {
	srv := sftptest.Start(t)
	sess, conns := openPool(t, srv, 2, 2)

	drop := func(c *conn) error {
		_, gen := sess.connection(c)
		c.ssh.Close()
		_, err := sess.reconnect(context.Background(), c, gen, nil)
		return err
	}
	for _, step := range []struct {
		name  string
		conn  *conn
		spent int
	}{
		{"the first drop is charged", conns[0], 1},
		{"the other connection shares it", conns[1], 1},
		{"its next drop is charged again", conns[1], 2},
	} {
		if err := drop(step.conn); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := sess.spentReconnects(); got != step.spent {
			t.Fatalf("%s: spent %d, want %d", step.name, got, step.spent)
		}
	}
	if err := drop(conns[1]); err == nil || !strings.Contains(err.Error(), "budget is spent") {
		t.Errorf("a fourth drop with nothing left to share: got %v, want the spent budget", err)
	}
}

// A connection the pool opens after an outage was not part of it.
func TestConnectionOpenedAfterAnOutageIsCharged(t *testing.T) {
	srv := sftptest.Start(t)
	sess, conns := openPool(t, srv, 1, 1)

	conns[0].ssh.Close()
	if err := redialAll(sess, conns)[0]; err != nil {
		t.Fatal(err)
	}
	sess.mu.Lock()
	sess.conns = append(sess.conns, nil)
	sess.dialing = append(sess.dialing, nil)
	sess.spread = 2
	sess.mu.Unlock()
	_, late, gen := sess.acquire(1)
	if late == conns[0] {
		t.Fatal("the second slot was not dialed")
	}
	late.ssh.Close()
	if _, err := sess.reconnect(context.Background(), late, gen, nil); err == nil || !strings.Contains(err.Error(), "budget is spent") {
		t.Errorf("got %v, want the spent budget: the connection is younger than the outage", err)
	}
}

// End to end: a server that drops every connection once, in the middle of an
// upload over six of them, on the default budget of two.
func TestRunSurvivesADropOfTheWholePool(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithDropOnRequest("PosixRename", "/www/file30.txt"))
	local := t.TempDir()
	poolTree(t, local, 48)

	cfg := baseConfig(srv)
	cfg.Concurrency, cfg.Connections, cfg.Retries = 24, 6, 2
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatalf("one drop of all connections must not fail the run: %v", err)
	}
	if stats.FilesUploaded != 48 {
		t.Errorf("uploaded %d of 48 files", stats.FilesUploaded)
	}
}
