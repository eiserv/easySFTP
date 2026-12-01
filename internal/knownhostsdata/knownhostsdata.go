// Package knownhostsdata turns raw OpenSSH known_hosts lines, passed as a
// string rather than as a file, into a host key callback. Both easySFTP
// (internal/uploader) and the benchmark's link probe (internal/linkprobe)
// verify servers this way, and the probe must not import the uploader, so the
// one copy lives here.
//
// x/crypto's parser reads files only, so the lines are staged in a temp file
// that is removed again before Callback returns.
//
// Every line that is neither blank nor a comment must parse. Since x/crypto
// v0.59.0 the library skips a line it cannot parse and only fails when no line
// is valid, which is what OpenSSH does with a ~/.ssh/known_hosts it shares
// with other tools. Pinned material handed to a deploy is different: it is a
// handful of lines pasted into a secret, so a line that does not parse is a
// mistake (a truncated paste, a wrapped line), and the host-key input already
// rejects any line it cannot read. Skipping it silently would turn the typo
// into a confusing host key mismatch later, or, for a malformed @revoked line,
// into a revocation that is not applied.
package knownhostsdata

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// stagedName replaces the temp file's path in parser errors: the path is gone
// by the time anybody reads the message, and it means nothing to the user.
const stagedName = "known-hosts"

// Callback builds a host key verifier from data, a set of known_hosts lines.
// tempPattern is the os.CreateTemp pattern for the staging file, so a leftover
// file (a killed process) still says which tool wrote it.
func Callback(data, tempPattern string) (ssh.HostKeyCallback, error) {
	f, err := os.CreateTemp("", tempPattern)
	if err != nil {
		return nil, fmt.Errorf("staging known-hosts: %w", err)
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("staging known-hosts: %w", err)
	}

	parse := func(content string) (ssh.HostKeyCallback, error) {
		if err := os.WriteFile(name, []byte(content+"\n"), 0o600); err != nil {
			return nil, fmt.Errorf("staging known-hosts: %w", err)
		}
		return knownhosts.New(name)
	}

	// One parse per entry, each staged at its own line number so the parser's
	// own message names the line the user wrote. The material is a few lines,
	// so the extra parses cost nothing measurable.
	lines := strings.Split(data, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		if _, err := parse(strings.Repeat("\n", i) + line); err != nil {
			return nil, fmt.Errorf("parsing known-hosts: line %d is not a valid known_hosts entry: %s",
				i+1, cause(err, name, i+1))
		}
	}

	cb, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("parsing known-hosts: %s", strings.ReplaceAll(err.Error(), name, stagedName))
	}
	return cb, nil
}

// cause strips the parser's own "file, line" prefix from err, which Callback
// already reports in its own words. x/crypto has used two shapes for it,
// "knownhosts: FILE:N: cause" up to v0.58.0 and "knownhosts: FILE: no valid
// entries, line N: cause" since; anything else keeps the whole message, with
// the staging path replaced.
func cause(err error, name string, line int) string {
	msg := err.Error()
	for _, prefix := range []string{
		fmt.Sprintf("%s: no valid entries, line %d: ", name, line),
		fmt.Sprintf("%s:%d: ", name, line),
	} {
		if _, rest, ok := strings.Cut(msg, prefix); ok {
			return rest
		}
	}
	return strings.ReplaceAll(msg, name, stagedName)
}
