// Package gha writes GitHub Actions workflow commands, step outputs and job
// summaries from Go.
//
// Every Go program that runs as an action needs these, and the escaping is
// easy to get wrong. This package gets three things right:
//
//   - Warningf, Errorf and Group percent-encode their payload ("%", CR and
//     LF), so a message can neither end its annotation early nor start a new
//     workflow command.
//   - Infof prints plain text that the runner cannot read as a workflow
//     command, whatever is interpolated into it (a file name, say): line
//     breaks are folded into spaces, and both command spellings the runner
//     knows, "::error::" at the start of a line and the older "##[error]"
//     anywhere in one, are broken up with a space.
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
	"regexp"
	"strings"
)

// escapeData escapes a value for use in a workflow command payload.
func escapeData(s string) string {
	r := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	return r.Replace(s)
}

var (
	// lineBreaks folds a value onto one physical log line.
	lineBreaks = strings.NewReplacer("\r", " ", "\n", " ")

	// leadingCommand and legacyCommand match the two command markers the way
	// the runner finds them; see sanitizeLine. Between the characters of a
	// marker they accept anything that is not printable ASCII, because the
	// runner compares strings by .NET's linguistic rules, which skip some 960
	// characters without a weight of their own: control characters, zero-width
	// joiners, variation selectors, many combining marks. "#", U+200D, "#[" is
	// a marker to it. Accepting too much here costs a space in an odd log
	// line; a list of exactly those characters would age with ICU.
	leadingCommand = regexp.MustCompile(`^([^\x21-\x7e]*):([^\x20-\x7e]*):`)
	legacyCommand  = regexp.MustCompile(`#([^\x20-\x7e]*)#([^\x20-\x7e]*)\[`)
)

// sanitizeLine makes s safe to print as an ordinary log line: whatever was
// interpolated into it (for example a local file name), the runner must not
// find a workflow command such as "::error::" or "::add-mask::" there.
//
// The runner accepts two spellings (ActionCommand.cs in actions/runner), and
// they need different treatment:
//
//   - "::name::data" counts only at the start of a line, after optional
//     whitespace. Folding line breaks into spaces, which file names on Linux
//     may legally contain, keeps a value from starting a line of its own; a
//     message that itself begins with "::" gets a space between the colons.
//   - "##[name]data", the older spelling, is searched for anywhere in the
//     line, so every "##[" gets a space before the bracket (issue #378).
func sanitizeLine(s string) string {
	s = lineBreaks.Replace(s)
	s = legacyCommand.ReplaceAllString(s, "#${1}#${2} [")
	return leadingCommand.ReplaceAllString(s, "${1}: ${2}:")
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
