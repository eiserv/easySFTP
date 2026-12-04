package sftptest_test

import (
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// A test starts a server with the faults it needs, points the code under test
// at it, and inspects the result through a second session.
func ExampleStart() {
	var t *testing.T // the test's own *testing.T

	// Drop the first connection after 64 KiB; a reconnect runs clean.
	srv := sftptest.Start(t, sftptest.WithDropFirstConnAfter(64<<10))

	config := &ssh.ClientConfig{
		User:            sftptest.User,
		Auth:            []ssh.AuthMethod{ssh.Password(sftptest.Password)},
		HostKeyCallback: ssh.FixedHostKey(srv.HostPubKey),
	}
	_ = config // hand srv.Addr and config to the code under test

	if _, err := srv.Client(t).Stat("/uploaded.bin"); err != nil {
		t.Fatal(err)
	}
}
