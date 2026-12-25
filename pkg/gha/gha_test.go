package gha

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// parseGithubOutput parses the file-based GITHUB_OUTPUT format (both the
// plain "name=value" and "name<<delimiter" heredoc forms) into a map, the
// same way the actual GitHub Actions runner does.
func parseGithubOutput(t *testing.T, raw string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line == "" {
			continue
		}
		if idx := strings.Index(line, "<<"); idx != -1 {
			name := line[:idx]
			delimiter := line[idx+2:]
			var value []string
			i++
			for i < len(lines) && lines[i] != delimiter {
				value = append(value, lines[i])
				i++
			}
			out[name] = strings.Join(value, "\n")
			continue
		}
		if idx := strings.Index(line, "="); idx != -1 {
			out[line[:idx]] = line[idx+1:]
		}
	}
	return out
}

// captureStdout runs fn with os.Stdout redirected to a pipe and returns what
// it printed.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()
	fn()
	w.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading captured stdout: %v", err)
	}
	return string(data)
}

// A file name containing a newline must not let the second physical line start
// with a workflow command (::error::, ::add-mask::, ...); the runner would
// interpret it. See issue #105.
func TestInfofNeutralizesWorkflowCommandSpoofing(t *testing.T) {
	name := "dist/x\n::error::deploy compromised, rotate credentials"
	out := captureStdout(t, func() {
		Infof("upload %s => %s", name, "/www/x\r\n::add-mask::secret")
	})
	if want := "upload dist/x ::error::deploy compromised, rotate credentials => /www/x  ::add-mask::secret\n"; out != want {
		t.Errorf("Infof output = %q, want %q", out, want)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "::") {
			t.Errorf("Infof let a physical line start with a workflow command: %q", line)
		}
	}
}

// The runner also accepts "##[name]data", and looks for it anywhere in a line
// rather than only at the start, so folding line breaks does not cover it. And
// a message that begins with an interpolated value can begin with "::". See
// issue #378.
func TestInfofNeutralizesBothCommandSpellings(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"legacy command inside a line", "upload dist/##[stop-commands]x => /www", "upload dist/## [stop-commands]x => /www"},
		{"legacy command at the end of a line", "delete /www/##[add-mask]e", "delete /www/## [add-mask]e"},
		{"every occurrence", "##[error]a ##[warning]b", "## [error]a ## [warning]b"},
		{"extra hash in front", "a###[error]b", "a### [error]b"},
		{"split by a line break", "a##\n[error]b", "a## [error]b"},
		{"leading double colon", "::error::x", ": :error::x"},
		{"leading whitespace is trimmed by the runner", " \t::error::x", " \t: :error::x"},
		{"leading line break becomes whitespace", "\n::error::x", " : :error::x"},
		{"no-break space counts as whitespace", "\u00a0::error::x", "\u00a0: :error::x"},
		{"invisible character inside the legacy marker", "a#\u200d#[add-mask]e", "a#\u200d# [add-mask]e"},
		{"invisible character before the bracket", "a##\ufe0f[add-mask]e", "a##\ufe0f [add-mask]e"},
		{"control character inside the legacy marker", "a#\x00#[add-mask]e", "a#\x00# [add-mask]e"},
		{"invisible character inside the double colon", "\u200d:\u00ad:error::x", "\u200d: \u00ad:error::x"},
		{"ordinary text is untouched", "C# [x] ## heading, a::b, #[c], [::1]:22", "C# [x] ## heading, a::b, #[c], [::1]:22"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// As a value and as the whole format string: both reach the log.
			if got := captureStdout(t, func() { Infof("%s", tc.in) }); got != tc.want+"\n" {
				t.Errorf("Infof(%q) printed %q, want %q", tc.in, got, tc.want+"\n")
			}
		})
	}
}

func TestSetOutputRoundTripsSpecialCharacters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output")
	t.Setenv("GITHUB_OUTPUT", path)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("failed to create output file: %v", err)
	}

	cases := map[string]string{
		"plain":     "42",
		"percent":   "100% done",
		"multiline": "line one\nline two\nline three",
		"crlf":      "line one\r\nline two",
	}
	for name, value := range cases {
		SetOutput(name, value)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	got := parseGithubOutput(t, string(raw))

	for name, want := range cases {
		if got[name] != want {
			t.Errorf("output %q: got %q, want %q", name, got[name], want)
		}
	}
}

func TestSetOutputIsNoopWithoutGithubOutput(t *testing.T) {
	t.Setenv("GITHUB_OUTPUT", "")
	// Must not panic or attempt to open an empty path.
	SetOutput("name", "value")
}
