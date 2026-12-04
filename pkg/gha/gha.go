// Package gha writes GitHub Actions workflow commands, step outputs and job
// summaries from Go.
//
// Every Go program that runs as an action needs these, and the escaping is
// easy to get wrong. This package gets three things right:
//
//   - Warningf, Errorf and Group percent-encode their payload ("%", CR and
//     LF), so a message can neither end its annotation early nor start a new
//     workflow command.
//   - Infof prints plain text but folds line breaks into spaces, so a value
//     interpolated into a log line (a file name may legally contain a newline
//     on Linux) can never begin a forged "::error::" or "::add-mask::" line.
//   - SetOutput writes $GITHUB_OUTPUT with the heredoc syntax and a delimiter
//     drawn from crypto/rand (drawn again if the value happens to contain
//     it), so any value, "%" and newlines included, round-trips exactly.
//
// Outside GitHub Actions, where GITHUB_OUTPUT and GITHUB_STEP_SUMMARY are
// unset, SetOutput and AppendSummary do nothing and the log functions print to
// stdout, so a program using the package runs unchanged on a workstation.
//
// The package depends on the standard library only. It is part of the
// easySFTP module and is versioned with it:
//
//	go get github.com/eiserv/easySFTP/v3/pkg/gha
package gha

import (
	"crypto/rand"
	"fmt"
	"os"
	"strings"
)

// escapeData escapes a value for use in a workflow command payload.
func escapeData(s string) string {
	r := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	return r.Replace(s)
}

// sanitizeLine replaces line breaks with spaces so an interpolated value (for
// example a local file name, which on Linux may legally contain newlines) can
// never start a new physical log line and forge a workflow command such as
// "::error::" or "::add-mask::". Mirrors easysftp_error in
// scripts/action-lib.sh, which does the same for the same reason.
func sanitizeLine(s string) string {
	r := strings.NewReplacer("\r", " ", "\n", " ")
	return r.Replace(s)
}

// Infof prints a plain log line. The formatted message is sanitized to a
// single physical line; see sanitizeLine.
func Infof(format string, args ...any) {
	fmt.Println(sanitizeLine(fmt.Sprintf(format, args...)))
}

// Warningf prints a warning annotation.
func Warningf(format string, args ...any) {
	fmt.Printf("::warning::%s\n", escapeData(fmt.Sprintf(format, args...)))
}

// Errorf prints an error annotation.
func Errorf(format string, args ...any) {
	fmt.Printf("::error::%s\n", escapeData(fmt.Sprintf(format, args...)))
}

// Group starts a collapsible log group.
func Group(name string) {
	fmt.Printf("::group::%s\n", escapeData(name))
}

// EndGroup closes the current log group.
func EndGroup() {
	fmt.Println("::endgroup::")
}

// SetOutput writes a step output. It is a no-op outside of GitHub Actions.
//
// $GITHUB_OUTPUT is a file-based protocol, not a workflow command: values are
// written verbatim using the "name<<delimiter" heredoc syntax so that any
// value (including one containing "%" or newlines) round-trips exactly,
// instead of the "::...::" workflow-command percent-encoding used elsewhere
// in this package, which does not apply here.
func SetOutput(name, value string) {
	path := os.Getenv("GITHUB_OUTPUT")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		Warningf("could not write output %s: %v", name, err)
		return
	}
	defer f.Close()

	delimiter := randomDelimiter()
	for strings.Contains(value, delimiter) {
		delimiter = randomDelimiter()
	}
	fmt.Fprintf(f, "%s<<%s\n%s\n%s\n", name, delimiter, value, delimiter)
}

// randomDelimiter returns a delimiter for the GITHUB_OUTPUT heredoc syntax
// that is vanishingly unlikely to collide with real output content.
func randomDelimiter() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("ghadelimiter_%x", b)
}

// AppendSummary appends markdown to the job summary. It is a no-op outside
// of GitHub Actions.
func AppendSummary(markdown string) {
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		Warningf("could not write job summary: %v", err)
		return
	}
	defer f.Close()
	fmt.Fprintln(f, markdown)
}
