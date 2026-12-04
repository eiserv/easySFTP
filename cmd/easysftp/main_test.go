package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/internal/uploader"
)

func TestHelpRequested(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "long", args: []string{"--help"}, want: true},
		{name: "short", args: []string{"-h"}, want: true},
		{name: "none", args: nil, want: false},
		{name: "extra", args: []string{"--help", "unexpected"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := helpRequested(tt.args); got != tt.want {
				t.Fatalf("helpRequested(%q) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestBuildInfoLine(t *testing.T) {
	tests := []struct {
		name    string
		info    *debug.BuildInfo
		version string
		want    string
	}{
		{
			name: "version and revision",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v1.2.3"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "0123456789abcdef0123456789abcdef01234567"},
				},
			},
			want: "easySFTP v1.2.3 (0123456789ab)",
		},
		{
			name: "injected release version",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "0123456789abcdef"},
				},
			},
			version: "v1.2.3",
			want:    "easySFTP v1.2.3 (0123456789ab)",
		},
		{
			name: "short revision and unknown version",
			info: &debug.BuildInfo{
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc123"},
				},
			},
			want: "easySFTP (devel) (abc123)",
		},
		{
			name: "missing revision",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v1.2.3"},
			},
		},
		{
			name: "build info unavailable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildInfoLine(tt.info, tt.version); got != tt.want {
				t.Fatalf("buildInfoLine() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHumanBytes(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{n: 0, want: "0 B"},
		{n: 999, want: "999 B"},
		{n: 1023, want: "1023 B"},
		{n: 1024, want: "1.0 KiB (1,024 bytes)"},
		{n: 2048, want: "2.0 KiB (2,048 bytes)"},
		{n: 73_400_320, want: "70.0 MiB (73,400,320 bytes)"},
		{n: 1_099_511_627_776, want: "1.0 TiB (1,099,511,627,776 bytes)"},
	}

	for _, tt := range tests {
		if got := humanBytes(tt.n); got != tt.want {
			t.Errorf("humanBytes(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestReportStatsOnFailure(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "output")
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", outputPath)
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{
		FilesUploaded: 3,
		FilesDeleted:  1,
		DirsDeleted:   2,
		FilesSkipped:  4,
		BytesUploaded: 2048,
		Duration:      1500 * time.Millisecond,
	}
	cfg := &config.Config{HostKeyFingerprints: []string{"SHA256:abc"}}
	reportStats(cfg, stats, "uploaded", errors.New("upload failed"))

	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	got := parseGithubOutput(t, string(output))
	for name, want := range map[string]string{
		"files-uploaded": "3",
		"files-deleted":  "1",
		"dirs-deleted":   "2",
		"files-skipped":  "4",
		"bytes-uploaded": "2048",
		"duration-ms":    "1500",
	} {
		if got[name] != want {
			t.Errorf("output %q = %q, want %q:\n%s", name, got[name], want, output)
		}
	}

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| Status | ❌ Failed after 3 file(s), 2.0 KiB (2,048 bytes) |",
		"| Host key | ✅ pinned |",
		"| SSH algorithms | library defaults |",
		"| Configuration | inline inputs |",
		"| Files uploaded | 3 |",
		"| Files deleted | 1 |",
		"| Directories removed | 2 |",
		"| Files skipped (unchanged) | 4 |",
		"| Bytes transferred | 2.0 KiB (2,048 bytes) |",
	} {
		if !strings.Contains(string(summary), want) {
			t.Errorf("summary does not contain %q:\n%s", want, summary)
		}
	}
}

func TestAlgorithmStatusReportsInsecureAdditions(t *testing.T) {
	cfg := &config.Config{Algorithms: config.SSHAlgorithms{
		KeyExchanges: []string{"diffie-hellman-group1-sha1"},
		Insecure:     []string{"diffie-hellman-group1-sha1"},
	}}
	if got := algorithmStatus(cfg); !strings.Contains(got, "diffie-hellman-group1-sha1") || !strings.Contains(got, "insecure") {
		t.Fatalf("algorithm status: %q", got)
	}
}

func TestReportStatsMultiDeploymentBreakdown(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{
		FilesUploaded: 252,
		FilesDeleted:  217,
		FilesSkipped:  1988,
		BytesUploaded: 17_825_792,
		Duration:      2*time.Minute + 13*time.Second,
		Deployments: []uploader.DeploymentStats{
			{Name: "website", Local: "./dist/", Remote: "/var/www/html/", Strategy: "sync", FilesUploaded: 12, FilesDeleted: 3, DirsDeleted: 2, FilesSkipped: 1988, BytesUploaded: 4_297_523, Duration: time.Second},
			{Name: "documentation", Local: "./docs/", Remote: "/var/www/docs/", Strategy: "clean", FilesUploaded: 240, FilesDeleted: 214, FilesSkipped: 0, BytesUploaded: 13_528_269, Duration: 2 * time.Second},
		},
	}
	cfg := &config.Config{ConfigPath: ".github/easysftp.yml", KnownHosts: "line"}
	reportStats(cfg, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| Configuration | `.github/easysftp.yml` (version 3) |",
		"#### Deployments",
		"| Deployment | Source | Target | Mode | Uploaded | Deleted | Dirs removed | Skipped | Size | Duration |",
		"| website | `./dist/` | `/var/www/html/` | sync | 12 | 3 | 2 | 1988 | 4.1 MiB | 1s |",
		"| documentation | `./docs/` | `/var/www/docs/` | clean | 240 | 214 | 0 | 0 | 12.9 MiB | 2s |",
		"| **Total** | | | | **252** | **217** | **2** | **1988** | **17.0 MiB** | |",
	} {
		if !strings.Contains(string(summary), want) {
			t.Errorf("summary does not contain %q:\n%s", want, summary)
		}
	}
}

// The Configuration row renders the config path through mdCodeCell like the
// deployments table does (issue #358, item 5): a "|" in the path must not
// split the row, and a backtick must not end the code span early.
func TestReportStatsConfigPathCellIsEscaped(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{Duration: time.Second}
	reportStats(&config.Config{ConfigPath: "deploy|a`b.yml", KnownHosts: "line"}, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "| Configuration | ``deploy\\|a`b.yml`` (version 3) |"
	if !strings.Contains(string(summary), want) {
		t.Errorf("summary does not contain %q:\n%s", want, summary)
	}
}

func TestReportStatsSingleInlineDeploymentHasNoBreakdown(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{
		FilesUploaded: 3, BytesUploaded: 2048, Duration: time.Second,
		Deployments: []uploader.DeploymentStats{{Local: "./dist/", Remote: "/www/", Strategy: "overlay", FilesUploaded: 3, BytesUploaded: 2048}},
	}
	reportStats(&config.Config{AllowAnyHostKey: true}, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(summary), "#### Deployments") {
		t.Errorf("expected no per-deployment breakdown for a single inline deployment:\n%s", summary)
	}
	if !strings.Contains(string(summary), "| Host key | ❌ NOT verified (allow-any-host-key) |") {
		t.Errorf("expected the unverified host key status in the summary:\n%s", summary)
	}
}

func TestReportStatsSingleNamedDeploymentGetsBreakdown(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{
		FilesUploaded: 3, BytesUploaded: 2048, Duration: time.Second,
		Deployments: []uploader.DeploymentStats{{Name: "website", Local: "./dist/", Remote: "/www/", Strategy: "sync", FilesUploaded: 3, BytesUploaded: 2048}},
	}
	reportStats(&config.Config{ConfigPath: "x.yml", KnownHosts: "line"}, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(summary), "| website | `./dist/` | `/www/` | sync | 3 | 0 | 0 | 0 | 2.0 KiB | 0s |") {
		t.Errorf("expected the named deployment row in the summary:\n%s", summary)
	}
}

// A deployment name or path containing a pipe or a backtick must not break the
// job summary table: a pipe splits the row, a backtick inside a code span
// ends it. Both are legal in the user's own configuration (issue #287), and the
// summary must also keep showing the value the user configured: the paths
// render as code spans whose delimiter grows past any backtick run, so the
// characters on the page are the ones in the config (review of #298).
func TestReportStatsEscapesBreaksTableCharacters(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	stats := &uploader.Stats{
		FilesUploaded: 1, BytesUploaded: 1024, Duration: time.Second,
		Deployments: []uploader.DeploymentStats{
			{Name: "a|b", Local: "./dist|x/", Remote: "/www/`y`/", Strategy: "overlay", FilesUploaded: 1, BytesUploaded: 1024},
			{Name: "other", Local: "./src/", Remote: "/src/", Strategy: "overlay", FilesUploaded: 0, BytesUploaded: 0},
		},
	}
	reportStats(&config.Config{ConfigPath: "x.yml", KnownHosts: "line"}, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| a\\|b | `./dist\\|x/` | ``/www/`y`/`` | overlay |",
		"| other | `./src/` | `/src/` | overlay |",
	} {
		if !strings.Contains(string(summary), want) {
			t.Errorf("summary does not contain %q:\n%s", want, summary)
		}
	}
}

// TestReportStatsCodeSpansShowBacktickPathsVerbatim pins the property the
// review of #298 asked for: a path with a backtick in it is displayed
// unchanged, not substituted away. Each row must contain the path exactly as
// the user wrote it, inside a code span whose fence is longer than any
// backtick run in the value; a value that itself begins or ends with a
// backtick gets Markdown's required space padding, which the renderer
// strips from the display.
func TestReportStatsCodeSpansShowBacktickPathsVerbatim(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	t.Setenv("GITHUB_STEP_SUMMARY", summaryPath)

	mid := "./dist/release`2026/" // a backtick run in the middle of the value
	edged := "`/srv/www/v1"       // the value itself starts with a backtick
	stats := &uploader.Stats{
		FilesUploaded: 2, BytesUploaded: 2048, Duration: time.Second,
		Deployments: []uploader.DeploymentStats{
			{Name: "site", Local: mid, Remote: "/www/", Strategy: "sync", FilesUploaded: 1, BytesUploaded: 1024},
			{Name: "odd", Local: edged, Remote: "/www/", Strategy: "sync", FilesUploaded: 1, BytesUploaded: 1024},
		},
	}
	reportStats(&config.Config{ConfigPath: "x.yml", KnownHosts: "line"}, stats, "uploaded", nil)

	summary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	// No padding is needed here: the two-backtick fence outlives the single
	// backtick inside the value, so the path sits between the fences unchanged.
	if want := "| site | ``" + mid + "`` | `/www/` | sync |"; !strings.Contains(string(summary), want) {
		t.Errorf("summary must show the mid-backtick path verbatim:\n%s\nwant %s", summary, want)
	}
	// A value that starts or ends with a backtick needs the space padding; the
	// value itself is still byte for byte between the fences.
	if want := "| odd | `` " + edged + " `` | `/www/` | sync |"; !strings.Contains(string(summary), want) {
		t.Errorf("summary must pad, not rewrite, a value that starts with a backtick:\n%s\nwant %s", summary, want)
	}
	if strings.Contains(string(summary), "release'2026") {
		t.Errorf("summary rewrote the backtick in the path:\n%s", summary)
	}
}

// parseGithubOutput parses the file-based GITHUB_OUTPUT "name<<delimiter"
// heredoc format into a map, the same way the GitHub Actions runner does.
func parseGithubOutput(t *testing.T, raw string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		idx := strings.Index(line, "<<")
		if idx == -1 {
			continue
		}
		name := line[:idx]
		delimiter := line[idx+2:]
		var value []string
		i++
		for i < len(lines) && lines[i] != delimiter {
			value = append(value, lines[i])
			i++
		}
		out[name] = strings.Join(value, "\n")
	}
	return out
}
