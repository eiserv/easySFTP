package config

import (
	"strings"
	"testing"
)

// Issue #316: a clean deployment listed after another deployment whose target
// equals or lies inside the clean target wipes that deployment's upload, and
// the run still reports it as uploaded.
func TestTargetOverlapWarningsCleanAfterAnEarlierDeployment(t *testing.T) {
	cases := []struct {
		name    string
		uploads []UploadPair
		want    []string // substrings of the single expected warning; nil means no warning
	}{
		{
			name: "overlay into a subdirectory, then clean over the parent",
			uploads: []UploadPair{
				{Name: "blog", Local: "blog/dist", Remote: "/var/www/html/blog"},
				{Name: "site", Local: "dist", Remote: "/var/www/html", Strategy: StrategyClean},
			},
			want: []string{`deployment "site" runs 'mode: clean' over "/var/www/html"`, `deployment "blog" uploaded into "/var/www/html/blog"`, `list "blog" after "site"`},
		},
		{
			name: "overlay into exactly the clean target",
			uploads: []UploadPair{
				{Name: "stamp", Local: "stamp", Remote: "/var/www/html"},
				{Name: "site", Local: "dist", Remote: "/var/www/html/", Strategy: StrategyClean},
			},
			want: []string{`deployment "stamp" uploaded into "/var/www/html"`},
		},
		{
			name: "a single file deployed into the clean target",
			uploads: []UploadPair{
				{Name: "stamp", Local: "build-stamp.txt", Remote: "/var/www/html/stamp.txt"},
				{Name: "site", Local: "dist", Remote: "/var/www/html", Strategy: StrategyClean},
			},
			want: []string{`"stamp"`, `"site"`},
		},
		{
			name: "drive spellings are one target",
			uploads: []UploadPair{
				{Name: "blog", Local: "blog", Remote: "/C:/www/blog"},
				{Name: "site", Local: "dist", Remote: `C:\www`, Strategy: StrategyClean},
			},
			want: []string{`"blog"`, `"site"`},
		},
		{
			name: "clean the base first, then add the rest: the legitimate order",
			uploads: []UploadPair{
				{Name: "site", Local: "dist", Remote: "/var/www/html", Strategy: StrategyClean},
				{Name: "blog", Local: "blog/dist", Remote: "/var/www/html/blog"},
			},
		},
		{
			name: "a clean inside the earlier target removes part of it on purpose",
			uploads: []UploadPair{
				{Name: "site", Local: "dist", Remote: "/var/www/html"},
				{Name: "cache", Local: "empty", Remote: "/var/www/html/cache", Strategy: StrategyClean},
			},
		},
		{
			name: "a sibling with a shared prefix is not inside",
			uploads: []UploadPair{
				{Name: "blog", Local: "blog", Remote: "/var/www/html-blog"},
				{Name: "site", Local: "dist", Remote: "/var/www/html", Strategy: StrategyClean},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseSyncConfig()
			cfg.Uploads = tc.uploads
			warnings := cfg.TargetOverlapWarnings()
			if tc.want == nil {
				if len(warnings) != 0 {
					t.Errorf("expected no warning, got %v", warnings)
				}
				return
			}
			if len(warnings) != 1 {
				t.Fatalf("expected exactly 1 warning, got %d: %v", len(warnings), warnings)
			}
			for _, w := range tc.want {
				if !strings.Contains(warnings[0], w) {
					t.Errorf("warning lacks %q: %s", w, warnings[0])
				}
			}
		})
	}
}

// An earlier sync under a later clean is the #278 shape, already warned
// about with the manifest-specific explanation; it must not be warned about
// a second time by the #316 rule.
func TestTargetOverlapWarningsDoNotRepeatTheSyncCase(t *testing.T) {
	cfg := baseSyncConfig()
	cfg.Uploads = []UploadPair{
		{Name: "site", Local: "dist", Remote: "/var/www/html/app", Strategy: StrategySync},
		{Name: "reset", Local: "empty", Remote: "/var/www/html", Strategy: StrategyClean},
	}
	warnings := cfg.TargetOverlapWarnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0], "sync manifest") {
		t.Errorf("expected only the sync/clean warning, got %v", warnings)
	}
}
