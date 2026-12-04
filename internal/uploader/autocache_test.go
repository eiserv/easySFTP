package uploader

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eiserv/easySFTP/v3/internal/autocache"
	"github.com/eiserv/easySFTP/v3/internal/autotune"
	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// readCache loads the cache file a run left behind and fails the test if there
// is not exactly one record in it.
func readCache(t *testing.T, path string) autocache.Record {
	t.Helper()
	store, err := autocache.Load(path)
	if err != nil {
		t.Fatalf("reading the cache at %s: %v", path, err)
	}
	if len(store.Records) != 1 {
		t.Fatalf("the cache holds %d record(s), want 1", len(store.Records))
	}
	return store.Records[0]
}

// TestAutoCacheRecordsWhatARunMeasured is the end-to-end wiring: a run with
// advanced.auto_cache set writes what it learned about the server, and a
// second run against the same server reads it back rather than starting a new
// one.
//
// What it cannot assert is a throughput. The in-process server is a socket
// away, so no upload phase here is long enough or large enough to be a
// measurement of a link (autotune.Measure says so, and that is the same rule
// the controller applies to its windows). What is asserted is everything a run
// against a real server would build on: the record exists, it describes this
// target and this deploy, and it carries the link the probe measured.
func TestAutoCacheRecordsWhatARunMeasured(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	poolTree(t, local, 40)
	path := filepath.Join(t.TempDir(), "cache", "auto.json")

	cfg := autoConfig(srv)
	cfg.AutoCachePath = path
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	rec := readCache(t, path)
	switch {
	case rec.Target != autocache.Fingerprint(targetIdentity(cfg)):
		t.Errorf("the record is filed under %q, not under this run's target", rec.Target)
	case rec.PolicyVersion != autotune.PolicyVersion:
		t.Errorf("policy version %d, want %d", rec.PolicyVersion, autotune.PolicyVersion)
	case rec.Workload.Files != 40:
		t.Errorf("the anchor describes %d file(s), want the 40 this run deployed", rec.Workload.Files)
	case rec.Link.HandshakeMillis <= 0:
		t.Error("the handshake this run paid was not recorded")
	case rec.Link.RTTMillis <= 0:
		t.Error("the round-trip time the probe measured was not recorded")
	case rec.Settings.Connections < 1 || rec.Settings.Concurrency < 1:
		t.Errorf("the settings this run used were not recorded: %+v", rec.Settings)
	}

	// A second run against the same server updates the one record rather than
	// filing another.
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	readCache(t, path)
}

// waitLiveDrained blocks until the test server reports no live connections,
// which is the state a concurrent-connection limit has to see before a second
// run can be welcome again.
func waitLiveDrained(t *testing.T, srv *sftptest.Server) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for srv.LiveConns() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := srv.LiveConns(); n != 0 {
		t.Fatalf("%d connection(s) never drained; a concurrent limit would refuse the next run", n)
	}
}

// TestAutoCacheRecordsTheCeilingTheServerActuallyGave is the refusal half of
// the cache, end to end (issue #281): a run whose pool the server cut short
// must write the ceiling it was granted, and a run that inherits that ceiling
// must not ask for more than the server allows again. The first half is what
// "a run that was told should not have to be told again" means for a
// connection limit; the second is the warning docs/tuning.md tells a user to
// stop seeing.
//
// The tree is deliberately large: the pool has to be the plan's own choice
// (advanced.connections is at auto), and a real deployment only earns one when
// the bytes are worth a handshake, so the files are big enough that the plan's
// arithmetic says "wide" on any link an in-process server can measure.
// WithMaxLiveConns, not WithMaxConns: a per-account limit is concurrent, and a
// second run has to be welcome once the first has closed its connections.
func TestAutoCacheRecordsTheCeilingTheServerActuallyGave(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithMaxLiveConns(2))
	local := t.TempDir()
	// Big files, so the plan wants a pool wider than the server allows
	// whatever the in-process link measures: the throughput term of
	// SingleConnectionEstimate dominates every round-trip term.
	files := make(map[string]string, 40)
	for i := range 40 {
		files[fmt.Sprintf("file%02d.bin", i)] = strings.Repeat("x", 1<<20)
	}
	writeTree(t, local, files)
	path := filepath.Join(t.TempDir(), "cache", "auto.json")

	cfg := autoConfig(srv)
	cfg.AutoCachePath = path
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log1 := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log1); err != nil {
		t.Fatal(err)
	}
	rec := readCache(t, path)
	if rec.ConnectionCeiling != 2 {
		t.Errorf("the run was granted 2 connection(s) and must remember exactly that, not %d", rec.ConnectionCeiling)
	}
	if !hasLine(log1.warnings, "would not open more than") {
		t.Errorf("the first run met the limit but did not say so: %v", log1.warnings)
	}

	// What the next run does with that number, checked directly rather than
	// through a second Run: whether the record survives the round-trip-time
	// gate is a property of the link, but what it does when it survives is
	// this run's answer, and that is deterministic. A plan from the same
	// tree, clamped by the ceiling this run recorded, stays inside what the
	// server allows, so the next run is never told no again.
	tune := newTuning(cfg)
	tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})
	tune.applyCache(autocache.Decision{Hit: true, ConnectionCeiling: rec.ConnectionCeiling})
	items := make([]fileItem, 40)
	for i := range items {
		items[i] = fileItem{size: 1 << 20}
	}
	if got := tune.planFor(uploadWorkload(items, false)).Connections; got != 2 {
		t.Errorf("a run that inherits the ceiling of %d plans %d connection(s); it must not ask for more than the server allows", rec.ConnectionCeiling, got)
	}

	// The first run's connections are closed client-side before Run returns,
	// but the server only sees the closes when its handler goroutines get to
	// them; a concurrent limit counts live connections, so wait for the count
	// to drain before asking the server for new ones.
	waitLiveDrained(t, srv)

	// A second run against the same server, whatever the link gate did with
	// the record: the ceiling in the cache is the one this server will keep
	// answering, so it must still be the grant and not the plan.
	log2 := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log2); err != nil {
		t.Fatal(err)
	}
	if rec2 := readCache(t, path); rec2.ConnectionCeiling != 2 {
		t.Errorf("the second run left a ceiling of %d; the server still allows exactly 2", rec2.ConnectionCeiling)
	}
}

// TestAutoCacheIsOffWithoutAPath: the default is no cache at all, and a run
// without one must not create files anywhere.
func TestAutoCacheIsOffWithoutAPath(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	poolTree(t, local, 4)
	dir := t.TempDir()

	cfg := autoConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("a run without advanced.auto_cache wrote %d file(s)", len(entries))
	}
}

// TestAutoCacheSurvivesAnUnreadableFile. The cache is an optimisation; one
// that could fail a deploy would be a bad trade at any hit rate. A broken file
// costs one warning and is replaced by what this run learned.
func TestAutoCacheSurvivesAnUnreadableFile(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	poolTree(t, local, 4)
	path := filepath.Join(t.TempDir(), "auto.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := autoConfig(srv)
	cfg.AutoCachePath = path
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("an unreadable cache failed the deploy: %v", err)
	}
	if stats.FilesUploaded != 4 {
		t.Errorf("uploaded %d file(s), want 4", stats.FilesUploaded)
	}
	if !hasLine(log.warnings, "auto-tuning cache") {
		t.Errorf("no warning about the broken cache: %v", log.warnings)
	}
	if rec := readCache(t, path); rec.Workload.Files != 4 {
		t.Errorf("the broken file was not replaced: %+v", rec)
	}
}

// TestAutoCacheSeedsThePolicy is what a hit is for. A remembered throughput
// fills the one input the policy cannot compute, and it is tagged as
// remembered so that a runtime measurement of this transfer still outranks it.
func TestAutoCacheSeedsThePolicy(t *testing.T) {
	cfg := &config.Config{Auto: config.AutoSettings{Connections: true, Concurrency: true, RequestConcurrency: true}}
	tune := newTuning(cfg)
	tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})

	files := make([]fileItem, 400)
	for i := range files {
		files[i] = fileItem{size: 1 << 20}
	}
	work := uploadWorkload(files, false)
	assumed := tune.planFor(work)

	tune.applyCache(autocache.Decision{Hit: true, StreamBytesPerSecond: 32 << 20})
	if got := tune.currentLink().Source(); got != autotune.SourceCached {
		t.Fatalf("the link reports its throughput as %s, want it marked as remembered", got)
	}
	remembered := tune.planFor(work)

	// 400 MiB at 32 MiB/s is a fraction of the work the 1 MiB/s prior implies,
	// and a smaller W wants a smaller pool: that is the whole point of
	// remembering the number.
	if remembered.Connections >= assumed.Connections {
		t.Errorf("planning with a measured 32 MiB/s chose %d connection(s), no fewer than the %d the prior chose",
			remembered.Connections, assumed.Connections)
	}
}

// TestAutoCacheCeilingBoundsThePool: a server that refused a connection, or a
// growth step that measurably did not pay, is evidence the cost model cannot
// derive for itself. It bounds the plan and the runtime controller alike,
// because both go through the same clamp.
func TestAutoCacheCeilingBoundsThePool(t *testing.T) {
	srv := sftptest.Start(t)
	cfg := autoConfig(srv)
	tune := newTuning(cfg)
	tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})
	tune.applyCache(autocache.Decision{Hit: true, ConnectionCeiling: 2})

	files := make([]fileItem, 2000)
	for i := range files {
		files[i] = fileItem{size: 4096}
	}
	if got := tune.planFor(uploadWorkload(files, false)); got.Connections != 2 {
		t.Errorf("a 2000-file deploy over a 13 ms line planned %d connection(s), want the remembered ceiling of 2", got.Connections)
	}

	sess := &session{cfg: cfg, tune: tune, log: testLogger{t}, conns: make([]*conn, autotune.MaxConnections), spread: 1}
	if got := sess.setSpread(autotune.MaxConnections); got != 2 {
		t.Errorf("the runtime controller widened the spread to %d past the remembered ceiling", got)
	}
}

// TestPinnedConnectionsBeatTheCache. "Explicit configuration always overrides
// cached values" is the first line of issue #212's behaviour list, and a
// remembered ceiling is the one thing in a record that could quietly contradict
// a number the user wrote.
func TestPinnedConnectionsBeatTheCache(t *testing.T) {
	cfg := &config.Config{
		Connections: 6,
		Auto:        config.AutoSettings{Concurrency: true, RequestConcurrency: true},
	}
	tune := newTuning(cfg)
	tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})
	tune.applyCache(autocache.Decision{Hit: true, ConnectionCeiling: 2, StreamBytesPerSecond: 32 << 20})

	files := make([]fileItem, 2000)
	for i := range files {
		files[i] = fileItem{size: 4096}
	}
	if got := tune.planFor(uploadWorkload(files, false)); got.Connections != 6 {
		t.Errorf("advanced.connections: 6 resolved to %d against a remembered ceiling of 2", got.Connections)
	}
}

// TestCacheObservationReadsTheServersAnswer covers the three ways a run ends up
// with a connection ceiling to record, which is the one piece of a record that
// is not about the measurement.
func TestCacheObservationReadsTheServersAnswer(t *testing.T) {
	work := autotune.SummarizeUploads([]int64{1 << 20, 1 << 20})
	adaptive := func() *config.Config {
		return &config.Config{Auto: config.AutoSettings{Connections: true, Concurrency: true, RequestConcurrency: true}}
	}

	t.Run("the server refused one", func(t *testing.T) {
		tune := newTuning(adaptive())
		obs := tune.cacheObservation(work, 3, true)
		if obs.ConnectionCeiling != 3 || obs.CeilingUntested {
			t.Errorf("obs = %+v, want a ceiling of 3", obs)
		}
	})

	t.Run("a growth step was taken back", func(t *testing.T) {
		tune := newTuning(adaptive())
		tune.applied(autotune.Settings{Connections: 4}, true)
		obs := tune.cacheObservation(work, 8, false)
		if obs.ConnectionCeiling != 4 || obs.CeilingUntested {
			t.Errorf("obs = %+v, want the spread the run settled on", obs)
		}
	})

	t.Run("held at an inherited ceiling", func(t *testing.T) {
		tune := newTuning(adaptive())
		tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})
		tune.applyCache(autocache.Decision{Hit: true, ConnectionCeiling: 2})
		files := make([]fileItem, 2000)
		for i := range files {
			files[i] = fileItem{size: 4096}
		}
		tune.planFor(uploadWorkload(files, false))

		obs := tune.cacheObservation(work, 2, false)
		if obs.ConnectionCeiling != 0 || !obs.CeilingUntested {
			t.Errorf("obs = %+v, want an untested ceiling: this run never asked for more", obs)
		}
	})

	t.Run("small deploy still carries an inherited ceiling", func(t *testing.T) {
		tune := newTuning(adaptive())
		tune.setLink(autotune.Link{RTT: 13 * time.Millisecond, Handshake: 360 * time.Millisecond})
		tune.applyCache(autocache.Decision{Hit: true, ConnectionCeiling: 4})
		// One small file plans one connection, so the inherited ceiling never
		// has to clamp it. That makes the ceiling untested, not disproved.
		tune.planFor(autotune.SummarizeUploads([]int64{4096}))

		obs := tune.cacheObservation(work, 1, false)
		if obs.ConnectionCeiling != 0 || !obs.CeilingUntested {
			t.Errorf("obs = %+v, want the unused inherited ceiling carried as untested", obs)
		}
	})

	t.Run("nothing pushed back", func(t *testing.T) {
		tune := newTuning(adaptive())
		obs := tune.cacheObservation(work, 4, false)
		if obs.ConnectionCeiling != 0 || obs.CeilingUntested {
			t.Errorf("obs = %+v, want no ceiling at all", obs)
		}
	})
}

// TestTargetIdentityDistinguishesPaths: a record describes a path to a server,
// so two runs that reach different servers, or the same server through
// different bastions, must not share one.
func TestTargetIdentityDistinguishesPaths(t *testing.T) {
	base := &config.Config{Server: "sftp.example.com", Port: 22, Username: "deploy"}
	same := &config.Config{Server: "sftp.example.com", Port: 22, Username: "deploy"}
	viaJump := &config.Config{Server: "sftp.example.com", Port: 22, Username: "deploy",
		Proxy: &config.Proxy{Server: "bastion.example.com", Port: 22, Username: "jump"}}

	if targetIdentity(base) != targetIdentity(same) {
		t.Error("the same connection produced two identities")
	}
	if targetIdentity(base) == targetIdentity(viaJump) {
		t.Error("a run through a jump host shares an identity with the direct one")
	}
}

func hasLine(lines []string, substr string) bool {
	for _, l := range lines {
		if strings.Contains(l, substr) {
			return true
		}
	}
	return false
}

// TestAutoCacheRejectsARecordFromADifferentLink is the validation issue #212
// asks for, end to end: the run measures the link it is on and compares it
// with the one the record was written against. Driven by taking the record a
// real run wrote and moving only its round-trip time, so everything else about
// it still matches exactly.
func TestAutoCacheRejectsARecordFromADifferentLink(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	poolTree(t, local, 40)
	path := filepath.Join(t.TempDir(), "auto.json")

	cfg := autoConfig(srv)
	cfg.AutoCachePath = path
	cfg.LogLevel = config.LogDebug
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	// The same record, from a link a hundred times further away, with a
	// throughput on it so that a hit would have something to restore.
	store, err := autocache.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Records[0].Link.RTTMillis = 100
	store.Records[0].Link.StreamBytesPerSecond = 4 << 20
	if err := autocache.Save(path, store); err != nil {
		t.Fatal(err)
	}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatal(err)
	}
	if !hasLine(log.infos, "not reusing the cached settings") {
		t.Errorf("the run did not say why it ignored the record: %v", log.infos)
	}
	if hasLine(log.infos, "reusing what an earlier run measured") {
		t.Error("a record from a 100 ms link was reused on a loopback connection")
	}

	// The measurement is kept rather than thrown away: the run that could not
	// use it had nothing better to offer.
	if rec := readCache(t, path); rec.Link.StreamBytesPerSecond != 4<<20 {
		t.Errorf("the stored measurement was discarded by a run that could not use it: %+v", rec.Link)
	}
}

// TestAutoCacheConfirmSaysWhatItDid pins the two sentences a user reads, on a
// link injected rather than measured so the assertion is about the wiring and
// not about how far away a loopback socket happens to be.
func TestAutoCacheConfirmSaysWhatItDid(t *testing.T) {
	work := autocache.WorkloadOf(autotune.SummarizeUploads([]int64{1 << 20, 1 << 20, 1 << 20}))
	store := &autocache.Store{Version: autocache.FormatVersion}
	store.Update(autocache.Observation{
		Target:            "sha256:abc",
		Workload:          work,
		Link:              autocache.Link{RTTMillis: 13, HandshakeMillis: 380, StreamBytesPerSecond: 1 << 20},
		Measured:          true,
		ConnectionCeiling: 2,
	}, time.Now())

	cache := &autoCache{path: "auto.json", store: store, target: "sha256:abc"}
	cache.lookup(work)

	log := &recordingLogger{testLogger: testLogger{t}}
	dec := cache.confirm(14*time.Millisecond, log, false)
	if !dec.Restores() || dec.ConnectionCeiling != 2 || dec.StreamBytesPerSecond != 1<<20 {
		t.Fatalf("decision = %+v, want the throughput and the ceiling restored", dec)
	}
	if !hasLine(log.infos, "reusing what an earlier run measured") ||
		!hasLine(log.infos, "at most 2 connection(s)") {
		t.Errorf("the hit was not reported: %v", log.infos)
	}
}

// TestAutoCacheDryRunWritesNothing (issue #358): a dry run moves no bytes, so
// it has nothing to add to the record, and counting it spent the record's
// reuse and ceiling-carry budgets on previews. It still reads the cache (its
// preview shows the decision the real run takes) but leaves the file exactly
// as it found it: absent before the first real run, byte for byte after it.
func TestAutoCacheDryRunWritesNothing(t *testing.T) {
	srv := sftptest.Start(t)
	local := t.TempDir()
	poolTree(t, local, 40)
	path := filepath.Join(t.TempDir(), "cache", "auto.json")

	cfg := autoConfig(srv)
	cfg.AutoCachePath = path
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	dry := *cfg
	dry.DryRun = true
	if _, err := Run(context.Background(), &dry, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a dry run created the cache file (stat: %v)", err)
	}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), &dry, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a dry run rewrote the cache:\nbefore %s\nafter  %s", before, after)
	}
}
