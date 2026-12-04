package benchmark

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/eiserv/easySFTP/v3/internal/benchmark/schema"
	"github.com/eiserv/easySFTP/v3/internal/benchmark/stats"
)

func durations(xs ...float64) schema.Result {
	return schema.Result{DurationsMS: xs, MedianMS: stats.MedianOf(xs)}
}

// The stored example from issue #319. The old rule called the "large" row a
// measurable slowdown although the two builds' repeats interleave completely;
// the "mixed" row (-22%, disjoint ranges) is a real effect under any
// reasonable test and must stay one.
func TestWithinNoiseOnTheStoredExample(t *testing.T) {
	var stored struct {
		Benchmark schema.Standard `json:"benchmark"`
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "benchmarks", "archive", "manual", "manual-20260827T211904Z-pr-258.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	results := stored.Benchmark.Results
	want := map[string]bool{"large": true, "mixed": false, "small": true}
	got := map[string]bool{}
	for _, c := range standardComparison(results, "baseline") {
		if c.WithinNoise == nil {
			t.Fatalf("%s: within_noise is null with three repeats on each side", c.Scenario)
		}
		if c.NoiseRule != schema.NoiseRuleSeparated {
			t.Errorf("%s: noise_rule = %q", c.Scenario, c.NoiseRule)
		}
		got[c.Scenario] = *c.WithinNoise
	}
	for scenario, w := range want {
		if g, ok := got[scenario]; !ok || g != w {
			t.Errorf("%s: within_noise = %v (present %v), want %v", scenario, g, ok, w)
		}
	}
}

func TestWithinNoiseRules(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cand, ref schema.Result
		want      *bool
	}{
		{"one repeat on a side has no spread", durations(10), durations(10, 11, 12), nil},
		{"overlapping repeats are noise however large the median gap",
			durations(100, 101, 200), durations(150, 300, 301), boolPtr(true)},
		{"separated, far apart", durations(100, 101, 102), durations(200, 201, 202), boolPtr(false)},
		{"separated, but inside twice the combined spread",
			durations(100, 110, 120), durations(121, 131, 141), boolPtr(true)},
		{"separated, zero spread on both sides", durations(100, 100, 100), durations(101, 101, 101), boolPtr(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := withinNoise(tc.cand, tc.ref)
			switch {
			case tc.want == nil && got != nil:
				t.Errorf("want null, got %v", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Errorf("want %v, got %v", *tc.want, got)
			}
		})
	}
}

// The property the issue measured, kept as a regression test: two builds
// drawn from the same distribution must rarely be called different. The old
// rule did that 66% of the time at three repeats and 50% at five. A fixed
// seed keeps this deterministic.
func TestWithinNoiseRarelySeparatesIdenticalBuilds(t *testing.T) {
	r := rand.New(rand.NewPCG(319, 319))
	draw := func(n int) schema.Result {
		xs := make([]float64, n)
		for i := range xs {
			xs[i] = 50000 + 400*r.NormFloat64()
		}
		return durations(xs...)
	}
	for _, tc := range []struct {
		repeats int
		maxRate float64
	}{{3, 0.07}, {5, 0.02}} {
		const trials = 20000
		different := 0
		for range trials {
			if w := withinNoise(draw(tc.repeats), draw(tc.repeats)); w != nil && !*w {
				different++
			}
		}
		if rate := float64(different) / trials; rate > tc.maxRate {
			t.Errorf("%d repeats: identical builds called different %.1f%% of the time, want at most %.0f%%",
				tc.repeats, 100*rate, 100*tc.maxRate)
		}
	}
}

func boolPtr(b bool) *bool { return &b }
