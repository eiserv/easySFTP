package sftptest_test

import (
	"errors"
	"io"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// dial connects with the given auth method and pins the server's host key, so
// the tests below exercise exactly the fields a client of this package reads.
func dial(t *testing.T, srv *sftptest.Server, auth ssh.AuthMethod) (*ssh.Client, error) {
	t.Helper()
	c, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{
		User:            sftptest.User,
		Auth:            []ssh.AuthMethod{auth},
		HostKeyCallback: ssh.FixedHostKey(srv.HostPubKey),
		Timeout:         5 * time.Second,
	})
	if err == nil {
		t.Cleanup(func() { c.Close() })
	}
	return c, err
}

func sftpClient(t *testing.T, srv *sftptest.Server) *sftp.Client {
	t.Helper()
	c, err := dial(t, srv, ssh.Password(sftptest.Password))
	if err != nil {
		t.Fatal(err)
	}
	client, err := sftp.NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func writeFile(t *testing.T, c *sftp.Client, path, content string) {
	t.Helper()
	f, err := c.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionsShareOneFilesystem(t *testing.T) {
	srv := sftptest.Start(t)

	writer := sftpClient(t, srv)
	if err := writer.MkdirAll("/www/sub"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, writer, "/www/sub/a.txt", "hello")

	f, err := srv.Client(t).Open("/www/sub/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello" {
		t.Fatalf("a second session read %q, want %q", got, "hello")
	}
	if srv.Accepted() != 2 {
		t.Fatalf("Accepted() = %d after two sessions, want 2", srv.Accepted())
	}
}

func TestClientKeyAndHostKeyFingerprint(t *testing.T) {
	srv := sftptest.Start(t)
	signer, err := ssh.ParsePrivateKey([]byte(srv.ClientKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	c, err := dial(t, srv, ssh.PublicKeys(signer))
	if err != nil {
		t.Fatalf("key authentication with ClientKeyPEM: %v", err)
	}
	if got := ssh.FingerprintSHA256(srv.HostPubKey); got != srv.HostKeySHA256 {
		t.Fatalf("HostKeySHA256 = %s, but the host key's fingerprint is %s", srv.HostKeySHA256, got)
	}
	if _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		t.Fatal(err)
	}
	if srv.Keepalives() != 1 {
		t.Fatalf("Keepalives() = %d, want 1", srv.Keepalives())
	}
}

func TestWithHostKeyReplacesTheFingerprint(t *testing.T) {
	first := sftptest.Start(t)
	signer, err := ssh.ParsePrivateKey([]byte(first.ClientKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	srv := sftptest.Start(t, sftptest.WithHostKey(signer))
	if srv.HostKeySHA256 != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatalf("HostKeySHA256 = %s, want the replacement key's fingerprint", srv.HostKeySHA256)
	}
	if _, err := dial(t, srv, ssh.Password(sftptest.Password)); err != nil {
		t.Fatalf("connecting with the replacement key pinned: %v", err)
	}
}

func TestWithMaxConnsRefusesTheRest(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithMaxConns(1))
	if _, err := dial(t, srv, ssh.Password(sftptest.Password)); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t, srv, ssh.Password(sftptest.Password)); err == nil {
		t.Fatal("a second connection got through WithMaxConns(1)")
	}
	if srv.Accepted() != 2 {
		t.Fatalf("Accepted() = %d, want 2: the refused attempt counts too", srv.Accepted())
	}
}

func TestWithFailPosixRenameKeepsPlainRename(t *testing.T) {
	sftptest.UnadvertisePosixRename(t)
	srv := sftptest.Start(t, sftptest.WithFailPosixRename(sftp.ErrSSHFxOpUnsupported))
	c := sftpClient(t, srv)
	if _, ok := c.HasExtension("posix-rename@openssh.com"); ok {
		t.Fatal("the server still announces posix-rename@openssh.com")
	}
	writeFile(t, c, "/a", "a")

	var se *sftp.StatusError
	if err := c.PosixRename("/a", "/b"); !errors.As(err, &se) || se.FxCode() != sftp.ErrSSHFxOpUnsupported {
		t.Fatalf("PosixRename error = %v, want SSH_FX_OP_UNSUPPORTED", err)
	}
	if err := c.Rename("/a", "/b"); err != nil {
		t.Fatalf("plain Rename: %v", err)
	}
}

func TestWithCoarseStatusHidesNotExist(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithCoarseStatus(sftp.ErrSSHFxFailure))
	_, err := sftpClient(t, srv).Stat("/missing")
	var se *sftp.StatusError
	if !errors.As(err, &se) || se.FxCode() != sftp.ErrSSHFxFailure {
		t.Fatalf("Stat of a missing path = %v, want SSH_FX_FAILURE", err)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatal("the coarse status still reads as os.ErrNotExist")
	}
}

func TestWithCaseInsensitiveFoldsNames(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithCaseInsensitive())
	c := sftpClient(t, srv)
	writeFile(t, c, "/README.md", "x")
	if _, err := c.Stat("/readme.MD"); err != nil {
		t.Fatalf("another spelling of the same name: %v", err)
	}
}

func TestFaultyPathCmdToggles(t *testing.T) {
	fault := &sftptest.FaultyPathCmd{Method: "Remove", Path: "/a"}
	srv := sftptest.Start(t, sftptest.WithFaultyPath(fault))
	c := sftpClient(t, srv)
	writeFile(t, c, "/a", "a")

	fault.Enabled.Store(true)
	if err := c.Remove("/a"); err == nil {
		t.Fatal("Remove succeeded while the fault was enabled")
	}
	fault.Enabled.Store(false)
	if err := c.Remove("/a"); err != nil {
		t.Fatalf("Remove after the fault cleared: %v", err)
	}
}

// A recorder given after a failing option sees the requests that option
// fails, which is the ordering rule the package documentation states.
func TestRecorderOrdering(t *testing.T) {
	fault := &sftptest.FaultyPathCmd{Method: "Setstat", Path: "/a"}
	fault.Enabled.Store(true)
	outer := &sftptest.SetstatRecorder{}
	inner := &sftptest.SetstatRecorder{}
	srv := sftptest.Start(t,
		sftptest.WithSetstatRecorder(inner),
		sftptest.WithFaultyPath(fault),
		sftptest.WithSetstatRecorder(outer),
	)
	c := sftpClient(t, srv)
	writeFile(t, c, "/a", "a")
	if err := c.Chmod("/a", 0o600); err == nil {
		t.Fatal("chmod succeeded through an enabled fault")
	}
	want := []sftptest.SetstatCall{{Path: "/a", Mode: 0o600}}
	if got := outer.Calls(); !slices.Equal(got, want) {
		t.Fatalf("outer recorder saw %+v, want %+v", got, want)
	}
	if got := inner.Calls(); len(got) != 0 {
		t.Fatalf("inner recorder saw %+v, want nothing: the fault failed the request first", got)
	}
	outer.Reset()
	if got := outer.Calls(); len(got) != 0 {
		t.Fatalf("Calls() after Reset = %+v", got)
	}
}

func TestOpCounterAndListRecorder(t *testing.T) {
	var ops sftptest.OpCounter
	var lists sftptest.ListRecorder
	srv := sftptest.Start(t, sftptest.WithOpCounter(&ops), sftptest.WithListRecorder(&lists))
	c := sftpClient(t, srv)
	if err := c.Mkdir("/d"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stat("/d"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadDir("/d"); err != nil {
		t.Fatal(err)
	}
	if ops.Mkdirs() != 1 || ops.Stats() != 1 {
		t.Fatalf("counted %d Mkdir and %d Stat, want 1 and 1", ops.Mkdirs(), ops.Stats())
	}
	ops.Reset()
	if ops.Mkdirs() != 0 || ops.Stats() != 0 {
		t.Fatal("Reset left a count behind")
	}
	if got := lists.Listed(); !slices.Equal(got, []string{"/d"}) {
		t.Fatalf("listed %v, want [/d]", got)
	}
}

func TestWithDropOnRequestKillsTheConnection(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithDropOnRequest("Remove", "/a"))
	c := sftpClient(t, srv)
	writeFile(t, c, "/a", "a")
	if err := c.Remove("/a"); err == nil {
		t.Fatal("the request that drops the connection succeeded")
	}
	// A fresh connection runs clean, and the dropped request never ran.
	if _, err := srv.Client(t).Stat("/a"); err != nil {
		t.Fatalf("the dropped Remove reached the filesystem: %v", err)
	}
}

func TestWithLyingListInjectsOnce(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithLyingList("/d", "ghost", false))
	c := sftpClient(t, srv)
	if err := c.Mkdir("/d"); err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		entries, err := c.ReadDir("/d")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"ghost"}) {
		t.Fatalf("first listing = %v, want [ghost]", got)
	}
	if got := names(); len(got) != 0 {
		t.Fatalf("second listing = %v, want it empty", got)
	}
}

func TestWithHandlersWrapsTheFilesystem(t *testing.T) {
	var reads atomic.Int64
	srv := sftptest.Start(t, sftptest.WithHandlers(func(h sftp.Handlers) sftp.Handlers {
		h.FileGet = countingReader{inner: h.FileGet, n: &reads}
		return h
	}))
	c := sftpClient(t, srv)
	writeFile(t, c, "/a", "a")
	f, err := c.Open("/a")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := reads.Load(); got != 1 {
		t.Fatalf("the wrapper saw %d reads, want 1", got)
	}
}

type countingReader struct {
	inner sftp.FileReader
	n     *atomic.Int64
}

func (r countingReader) Fileread(req *sftp.Request) (io.ReaderAt, error) {
	r.n.Add(1)
	return r.inner.Fileread(req)
}

// Client pins the server's own keys, all of them: a server with an extra
// ECDSA key (which Go's client prefers over Ed25519) is still accepted.
func TestClientVerifiesTheServersOwnKeys(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithExtraECDSAHostKey())
	if len(srv.ExtraHostKeys) != 1 {
		t.Fatalf("ExtraHostKeys = %d keys, want 1", len(srv.ExtraHostKeys))
	}
	if _, err := srv.Client(t).Getwd(); err != nil {
		t.Fatal(err)
	}
}
