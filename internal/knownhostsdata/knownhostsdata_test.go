package knownhostsdata

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

var addr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 22}

func TestCallbackAcceptsKeyscanOutput(t *testing.T) {
	key, other := newKey(t), newKey(t)
	data := strings.Join([]string{
		"# sftp.example.com:22 SSH-2.0-OpenSSH_9.6",
		"",
		knownhosts.Line([]string{"sftp.example.com"}, key),
		"   ",
		knownhosts.Line([]string{knownhosts.HashHostname("other.example.com")}, other),
	}, "\n")
	cb, err := Callback(data, "knownhostsdata-test-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := cb("sftp.example.com:22", addr, key); err != nil {
		t.Errorf("the pinned key was rejected: %v", err)
	}
	if err := cb("other.example.com:22", addr, other); err != nil {
		t.Errorf("the hashed entry was not read: %v", err)
	}
	if err := cb("sftp.example.com:22", addr, other); err == nil {
		t.Error("a key pinned for a different host was accepted")
	}
}

// x/crypto v0.59.0 started skipping lines it cannot parse. A pasted secret
// with one broken line must still fail, before anything connects, and name
// the line.
func TestCallbackRejectsAMalformedLineAmongValidOnes(t *testing.T) {
	key := newKey(t)
	cases := map[string]struct {
		line string
		want string
	}{
		"bad base64":        {"sftp.example.com ssh-ed25519 not-base64", "illegal base64"},
		"no key at all":     {"garbage", "missing host pattern"},
		"truncated paste":   {"sftp.example.com ssh-ed25519", "missing key type pattern"},
		"malformed revoked": {"@revoked sftp.example.com ssh-ed25519 AAAA", ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			data := knownhosts.Line([]string{"sftp.example.com"}, key) + "\n\n" + tc.line
			_, err := Callback(data, "knownhostsdata-test-*")
			if err == nil {
				t.Fatalf("%q was accepted next to a valid line", tc.line)
			}
			msg := err.Error()
			if !strings.Contains(msg, "line 3 is not a valid known_hosts entry") {
				t.Errorf("the error does not name the line the user wrote: %v", err)
			}
			if tc.want != "" && !strings.Contains(msg, tc.want) {
				t.Errorf("the parser's reason was lost, want %q in: %v", tc.want, err)
			}
			if strings.Contains(msg, "no valid entries") || strings.Contains(msg, "line 1") {
				t.Errorf("the error repeats the parser's view of the staging file: %v", err)
			}
		})
	}
}

// The staging file's path is meaningless to anybody reading the error later,
// and it must not be left behind.
func TestCallbackNamesAndLeavesNoStagingFile(t *testing.T) {
	pattern := "knownhostsdata-leak-test-*"
	_, err := Callback("example.invalid ssh-ed25519 not-base64", pattern)
	if err == nil {
		t.Fatal("malformed material was accepted")
	}
	if strings.Contains(err.Error(), "knownhostsdata-leak-test-") {
		t.Errorf("the error names the staging file: %v", err)
	}
	if !strings.Contains(err.Error(), "line 1") {
		t.Errorf("the error lost which line failed: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(os.TempDir(), pattern))
	if len(left) != 0 {
		t.Errorf("staging files left behind: %v", left)
	}
}

func TestCauseKeepsUnknownShapes(t *testing.T) {
	name := filepath.Join(os.TempDir(), "x-123")
	for _, tc := range []struct{ msg, want string }{
		{"knownhosts: " + name + ":4: illegal base64 data", "illegal base64 data"},
		{"knownhosts: " + name + ": no valid entries, line 4: illegal base64 data", "illegal base64 data"},
		{"open " + name + ": access denied", "open known-hosts: access denied"},
	} {
		if got := cause(errString(tc.msg), name, 4); got != tc.want {
			t.Errorf("cause(%q) = %q, want %q", tc.msg, got, tc.want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
