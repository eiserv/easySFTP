package uploader

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/eiserv/easySFTP/v3/internal/config"
)

// writeTree creates files under root; keys are slash-separated relative paths.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func baseConfig(srv *testServer) *config.Config {
	return &config.Config{
		Server:                 srv.Host,
		Port:                   srv.Port,
		Username:               testUser,
		Password:               testPassword,
		Concurrency:            4,
		SftpRequestConcurrency: 16,
		Retries:                0,
		Timeout:                10 * time.Second,
		// The in-process test server's host key is not pinned; opt out of
		// verification like a directly constructed config must in v3.
		AllowAnyHostKey: true,
	}
}

func readRemote(t *testing.T, srv *testServer, path string) string {
	t.Helper()
	client := srv.verifyClient(t)
	f, err := client.Open(path)
	if err != nil {
		t.Fatalf("opening remote file %s: %v", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func remoteExists(t *testing.T, srv *testServer, path string) bool {
	t.Helper()
	client := srv.verifyClient(t)
	_, err := client.Stat(path)
	return err == nil
}

// remoteHasTmpFile reports whether dir contains any leftover temp upload file
// for base, i.e. an entry named "<base><tmpSuffix>" or "<base><tmpSuffix>.N".
func remoteHasTmpFile(t *testing.T, srv *testServer, dir, base string) bool {
	t.Helper()
	client := srv.verifyClient(t)
	entries, err := client.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	prefix := base + tmpSuffix
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			return true
		}
	}
	return false
}

func TestUploadDirectoryWithIgnore(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html":          "<h1>hello</h1>",
		"assets/style.css":    "body{}",
		"assets/deep/app.js":  "console.log(1)",
		"debug.log":           "ignore me",
		"node_modules/x/y.js": "ignore me too",
	})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	cfg.IgnoreLines = []string{"*.log", "node_modules/"}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 3 {
		t.Errorf("expected 3 uploads, got %d", stats.FilesUploaded)
	}
	if got := readRemote(t, srv, "/www/index.html"); got != "<h1>hello</h1>" {
		t.Errorf("unexpected content: %q", got)
	}
	if got := readRemote(t, srv, "/www/assets/deep/app.js"); got != "console.log(1)" {
		t.Errorf("unexpected content: %q", got)
	}
	if remoteExists(t, srv, "/www/debug.log") {
		t.Error("ignored file debug.log was uploaded")
	}
	if remoteExists(t, srv, "/www/node_modules/x/y.js") {
		t.Error("ignored directory node_modules was uploaded")
	}
}

func TestMultiDeploymentStatsBreakdown(t *testing.T) {
	srv := startTestServer(t)

	siteLocal := t.TempDir()
	writeTree(t, siteLocal, map[string]string{
		"index.html": "<h1>hi</h1>",
		"style.css":  "body{}",
	})
	docsLocal := t.TempDir()
	writeTree(t, docsLocal, map[string]string{
		"readme.md": "# docs",
	})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{
		{Local: siteLocal, Remote: "/www/site", Strategy: config.StrategyOverlay},
		{Local: docsLocal, Remote: "/www/docs", Strategy: config.StrategyOverlay},
	}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}

	if len(stats.Deployments) != 2 {
		t.Fatalf("expected 2 deployment entries, got %d: %+v", len(stats.Deployments), stats.Deployments)
	}

	site, docs := stats.Deployments[0], stats.Deployments[1]
	if site.Local != siteLocal || site.Remote != "/www/site" || site.Strategy != config.StrategyOverlay {
		t.Errorf("unexpected site deployment stats: %+v", site)
	}
	if site.FilesUploaded != 2 {
		t.Errorf("expected 2 files uploaded for site, got %d", site.FilesUploaded)
	}
	if docs.Local != docsLocal || docs.Remote != "/www/docs" {
		t.Errorf("unexpected docs deployment stats: %+v", docs)
	}
	if docs.FilesUploaded != 1 {
		t.Errorf("expected 1 file uploaded for docs, got %d", docs.FilesUploaded)
	}

	// Per-deployment totals must sum to the run-wide totals.
	var sumUploaded int
	var sumBytes int64
	for _, ds := range stats.Deployments {
		sumUploaded += ds.FilesUploaded
		sumBytes += ds.BytesUploaded
	}
	if sumUploaded != stats.FilesUploaded {
		t.Errorf("deployment FilesUploaded sum %d != total %d", sumUploaded, stats.FilesUploaded)
	}
	if sumBytes != stats.BytesUploaded {
		t.Errorf("deployment BytesUploaded sum %d != total %d", sumBytes, stats.BytesUploaded)
	}
}

func TestSingleDeploymentStatsAreRecorded(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "hi"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Name: "website", Local: local, Remote: "/www"}}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Deployments) != 1 || stats.Deployments[0].Name != "website" || stats.Deployments[0].FilesUploaded != 1 {
		t.Errorf("expected one named deployment entry with 1 upload, got %+v", stats.Deployments)
	}
}

// A clean deployment that removes directories must not read as "deleted 0":
// the per-deployment stats carry the removed-directory count next to the
// deleted-files count, and the one-line summary names it (issue #287, item 6).
func TestCleanDeploymentStatsRecordRemovedDirectories(t *testing.T) {
	srv := startTestServer(t)

	// Pre-populate the target with stale content in two directories.
	client := srv.verifyClient(t)
	for _, d := range []string{"/www/old", "/www/other"} {
		if err := client.MkdirAll(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"/www/stale.html", "/www/old/stale.js", "/www/other/stale.css"} {
		f, err := client.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("stale")); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}

	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "fresh"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Name: "website", Local: local, Remote: "/www", Strategy: config.StrategyClean}}

	// The dry run's line names them as well, so the preview's log and its
	// own job summary agree (issue #358, item 4).
	dry := *cfg
	dry.DryRun = true
	dryLog := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), &dry, dryLog); err != nil {
		t.Fatal(err)
	}
	dryFound := false
	for _, line := range dryLog.infos {
		if strings.Contains(line, "2 director(y/ies) to remove") && strings.Contains(line, "(dry-run)") {
			dryFound = true
		}
	}
	if !dryFound {
		t.Errorf("expected the dry-run summary to name the directories it would remove, got %v", dryLog.infos)
	}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatal(err)
	}

	if len(stats.Deployments) != 1 {
		t.Fatalf("expected 1 deployment entry, got %d", len(stats.Deployments))
	}
	ds := stats.Deployments[0]
	if ds.FilesDeleted != 3 {
		t.Errorf("expected 3 deleted files in the deployment stats, got %d", ds.FilesDeleted)
	}
	if ds.DirsDeleted != 2 {
		t.Errorf("expected 2 removed directories in the deployment stats, got %d", ds.DirsDeleted)
	}
	if stats.DirsDeleted != ds.DirsDeleted {
		t.Errorf("deployment DirsDeleted %d must add up to the run total %d", ds.DirsDeleted, stats.DirsDeleted)
	}
	// The one-line summary must name the removed directories, not fold them
	// into "deleted 0".
	found := false
	for _, line := range log.infos {
		if strings.Contains(line, "removed 2 director(y/ies)") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the one-line summary to name the removed directories, got %v", log.infos)
	}
}

func TestUploadDirectoryFailsWhenRemoteDirIsFile(t *testing.T) {
	srv := startTestServer(t)
	client := srv.verifyClient(t)
	f, err := client.Create("/www")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("not a directory")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html": "fresh",
	})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	_, err = Run(context.Background(), cfg, testLogger{t})
	if err == nil {
		t.Fatal("expected remote file conflict error")
	}
	if got, want := err.Error(), `remote path "/www" exists but is not a directory`; !strings.Contains(got, want) {
		t.Fatalf("expected error containing %q, got %q", want, got)
	}
}

func TestUploadSingleFile(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"config.json": `{"a":1}`})
	src := filepath.Join(local, "config.json")

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{
		{Local: src, Remote: "/etc/app/renamed.json"}, // exact target path
		{Local: src, Remote: "/etc/dir/"},             // into directory
		// A trailing backslash means the same as a trailing slash, like
		// everywhere else a remote path's "\" is a "/" (issue #358).
		{Local: src, Remote: `\etc\win\`},
	}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/etc/app/renamed.json"); got != `{"a":1}` {
		t.Errorf("unexpected content: %q", got)
	}
	if got := readRemote(t, srv, "/etc/dir/config.json"); got != `{"a":1}` {
		t.Errorf("unexpected content: %q", got)
	}
	if got := readRemote(t, srv, "/etc/win/config.json"); got != `{"a":1}` {
		t.Errorf("trailing backslash: unexpected content: %q", got)
	}
}

func TestCleanStrategy(t *testing.T) {
	srv := startTestServer(t)

	// Pre-populate the remote target with stale content.
	client := srv.verifyClient(t)
	if err := client.MkdirAll("/www/old"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/www/stale.html", "/www/old/stale.js"} {
		f, err := client.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("stale")); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}

	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "fresh"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www", Strategy: config.StrategyClean}}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesDeleted != 2 {
		t.Errorf("expected 2 deleted files, got %d", stats.FilesDeleted)
	}
	if remoteExists(t, srv, "/www/stale.html") || remoteExists(t, srv, "/www/old") {
		t.Error("stale remote content was not deleted")
	}
	if got := readRemote(t, srv, "/www/index.html"); got != "fresh" {
		t.Errorf("unexpected content: %q", got)
	}
}

func TestDryRun(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "a", "b/c.txt": "c"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	cfg.DryRun = true

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 2 {
		t.Errorf("expected 2 planned uploads, got %d", stats.FilesUploaded)
	}
	if stats.BytesUploaded != 2 {
		t.Errorf("expected 2 planned bytes, got %d", stats.BytesUploaded)
	}
	if remoteExists(t, srv, "/www") {
		t.Error("dry-run must not create remote directories")
	}
}

func TestPrivateKeyAuth(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "key-auth"})

	cfg := baseConfig(srv)
	cfg.Password = ""
	cfg.PrivateKey = srv.ClientKeyPEM
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}
	if got := readRemote(t, srv, "/www/a.txt"); got != "key-auth" {
		t.Errorf("unexpected content: %q", got)
	}
}

func TestHostKeyFingerprint(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "pinned"})

	t.Run("matching fingerprint succeeds", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{srv.HostKeySHA256}
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/pinned"}}
		if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("any of multiple fingerprints matches", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{
			"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
			srv.HostKeySHA256,
		}
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/pinned"}}
		if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("wrong fingerprint fails", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/pinned"}}
		_, err := Run(context.Background(), cfg, testLogger{t})
		if err == nil || !strings.Contains(err.Error(), "host key mismatch") {
			t.Fatalf("expected host key mismatch error, got %v", err)
		}
	})

	t.Run("malformed fingerprint fails", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{"md5:abcdef"}
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/pinned"}}
		_, err := Run(context.Background(), cfg, testLogger{t})
		if err == nil || !strings.Contains(err.Error(), "SHA256") {
			t.Fatalf("expected SHA256 format error, got %v", err)
		}
	})
}

func TestUnverifiedHostKeyRequiresOptIn(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "x"})

	t.Run("no pins and no opt-in fails", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.AllowAnyHostKey = false
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
		_, err := Run(context.Background(), cfg, testLogger{t})
		if err == nil || !strings.Contains(err.Error(), "allow-any-host-key") {
			t.Fatalf("expected an unverified-host-key error naming the opt-in, got %v", err)
		}
	})

	t.Run("opt-in connects but warns", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
		log := &recordingLogger{testLogger: testLogger{t}}
		if _, err := Run(context.Background(), cfg, log); err != nil {
			t.Fatal(err)
		}
		found := false
		log.mu.Lock()
		for _, w := range log.warnings {
			if strings.Contains(w, "allow-any-host-key") {
				found = true
			}
		}
		log.mu.Unlock()
		if !found {
			t.Errorf("expected an allow-any-host-key warning, got %v", log.warnings)
		}
	})

	t.Run("config-mode error names the config options", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.AllowAnyHostKey = false
		cfg.ConfigPath = ".github/easysftp.yml"
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
		_, err := Run(context.Background(), cfg, testLogger{t})
		if err == nil || !strings.Contains(err.Error(), "connection.allow_any_host_key") {
			t.Fatalf("expected the config-mode option name in the error, got %v", err)
		}
	})
}

func TestKnownHosts(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "known"})

	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
	// What "ssh-keyscan -p <port> <host>" would print for this server.
	keyscanLine := knownhosts.Line([]string{addr}, srv.HostPubKey)

	run := func(t *testing.T, cfg *config.Config) error {
		t.Helper()
		cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/known"}}
		_, err := Run(context.Background(), cfg, testLogger{t})
		return err
	}

	t.Run("matching keyscan line succeeds", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.KnownHosts = keyscanLine
		if err := run(t, cfg); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("hashed entry succeeds", func(t *testing.T) {
		cfg := baseConfig(srv)
		hashed := knownhosts.HashHostname(knownhosts.Normalize(addr))
		cfg.KnownHosts = hashed + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(srv.HostPubKey)))
		if err := run(t, cfg); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("entry for another key fails", func(t *testing.T) {
		_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		otherSigner, err := ssh.NewSignerFromKey(otherPriv)
		if err != nil {
			t.Fatal(err)
		}
		cfg := baseConfig(srv)
		cfg.KnownHosts = knownhosts.Line([]string{addr}, otherSigner.PublicKey())
		err = run(t, cfg)
		if err == nil || !strings.Contains(err.Error(), "host key mismatch") {
			t.Fatalf("expected host key mismatch error, got %v", err)
		}
	})

	t.Run("entry for another host fails", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.KnownHosts = knownhosts.Line([]string{"other.example.com:22"}, srv.HostPubKey)
		err := run(t, cfg)
		if err == nil || !strings.Contains(err.Error(), "host key mismatch") {
			t.Fatalf("expected host key mismatch error, got %v", err)
		}
	})

	t.Run("wrong fingerprint plus matching known-hosts succeeds", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
		cfg.KnownHosts = keyscanLine
		if err := run(t, cfg); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("matching fingerprint plus non-matching known-hosts succeeds", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.HostKeyFingerprints = []string{srv.HostKeySHA256}
		cfg.KnownHosts = knownhosts.Line([]string{"other.example.com:22"}, srv.HostPubKey)
		if err := run(t, cfg); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("garbage known-hosts fails to parse", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.KnownHosts = "not a known_hosts line"
		err := run(t, cfg)
		if err == nil || !strings.Contains(err.Error(), "known-hosts") {
			t.Fatalf("expected a known-hosts parse error, got %v", err)
		}
	})

	// x/crypto v0.59.0 skips a line it cannot parse as long as another one
	// parses. The matching line here would let the run through, so only the
	// per-line check in internal/knownhostsdata keeps the typo visible.
	t.Run("one broken line next to a matching one fails before connecting", func(t *testing.T) {
		cfg := baseConfig(srv)
		cfg.KnownHosts = keyscanLine + "\n" + addr + " ssh-ed25519 truncated-past"
		before := atomic.LoadInt32(&srv.accepted)
		err := run(t, cfg)
		if err == nil || !strings.Contains(err.Error(), "line 2 is not a valid known_hosts entry") {
			t.Fatalf("expected the broken line to be named, got %v", err)
		}
		var perm permanentError
		if !errors.As(err, &perm) {
			t.Errorf("a malformed known-hosts line must be a permanent error, got %v", err)
		}
		if got := atomic.LoadInt32(&srv.accepted) - before; got != 0 {
			t.Errorf("the run connected %d time(s) despite the broken line", got)
		}
	})
}

func TestDirModeChmodsEveryRemoteDirectory(t *testing.T) {
	var rec setstatRecorder
	srv := startTestServer(t, withSetstatRecorder(&rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"assets/deep/app.js": "x"})

	mode := fs.FileMode(0o700)
	cfg := baseConfig(srv)
	cfg.DirMode = &mode
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	want := map[string]uint32{"/www": 0o700, "/www/assets": 0o700, "/www/assets/deep": 0o700}
	got := map[string]uint32{}
	rec.mu.Lock()
	for _, c := range rec.calls {
		got[c.path] = c.mode & 0o777
	}
	rec.mu.Unlock()
	for path, mode := range want {
		if got[path] != mode {
			t.Errorf("expected %s chmod'd to %04o, got %04o (all calls: %+v)", path, mode, got[path], got)
		}
	}
}

func TestFileModeOverridesLocalPermissionBits(t *testing.T) {
	var rec setstatRecorder
	srv := startTestServer(t, withSetstatRecorder(&rec))
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "content"})

	mode := fs.FileMode(0o600)
	cfg := baseConfig(srv)
	cfg.FileMode = &mode
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatal(err)
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.calls) != 1 || rec.calls[0].mode&0o777 != 0o600 {
		t.Errorf("expected exactly one chmod to 0600, got %+v", rec.calls)
	}
}

func TestDirModeFailureWarnsOnceNotPerDirectory(t *testing.T) {
	srv := startTestServer(t, withFailSetstat())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"assets/deep/app.js": "x", "assets/other.js": "y"})

	mode := fs.FileMode(0o700)
	cfg := baseConfig(srv)
	cfg.DirMode = &mode
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatalf("a rejected dir-mode chmod must not fail the run: %v", err)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, w := range log.warnings {
		if strings.Contains(w, "dir-mode") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("expected exactly 1 dir-mode warning, got %d: %v", n, log.warnings)
	}
}

func TestFileModeFailureWarnsOnceNotPerFile(t *testing.T) {
	srv := startTestServer(t, withFailSetstat())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "b.txt": "2", "c.txt": "3"})

	mode := fs.FileMode(0o600)
	cfg := baseConfig(srv)
	cfg.FileMode = &mode
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("a rejected file-mode chmod must not fail the run: %v", err)
	}
	if stats.FilesUploaded != 3 {
		t.Errorf("expected all 3 files to still upload, got %d", stats.FilesUploaded)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, w := range log.warnings {
		if strings.Contains(w, "file-mode") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("expected exactly 1 file-mode warning, got %d: %v", n, log.warnings)
	}
}

// The two SETSTAT warn-once flags live in transferEnv, which is built per
// deployment, so a multi-deployment run warns once per affected deployment and
// the message says so instead of promising run-wide suppression (issue #121).
func TestSetstatWarningsAreScopedPerDeployment(t *testing.T) {
	srv := startTestServer(t, withFailSetstat())
	first, second := t.TempDir(), t.TempDir()
	writeTree(t, first, map[string]string{"a.txt": "1", "b.txt": "2"})
	writeTree(t, second, map[string]string{"c.txt": "3", "d.txt": "4"})

	mode := fs.FileMode(0o600)
	cfg := baseConfig(srv)
	cfg.FileMode = &mode
	cfg.PreserveTimes = true
	cfg.Uploads = []config.UploadPair{
		{Name: "one", Local: first, Remote: "/www/one"},
		{Name: "two", Local: second, Remote: "/www/two"},
	}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatalf("rejected SETSTAT requests must not fail the run: %v", err)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	counts := map[string]int{}
	for _, w := range log.warnings {
		switch {
		case strings.Contains(w, "file-mode"):
			counts["file-mode"]++
		case strings.Contains(w, "preserve the modification time"):
			counts["preserve-times"]++
		default:
			continue
		}
		if !strings.Contains(w, "not warning again for this deployment") {
			t.Errorf("warning must scope its suppression promise to the deployment, got: %s", w)
		}
	}
	for _, kind := range []string{"file-mode", "preserve-times"} {
		if counts[kind] != len(cfg.Uploads) {
			t.Errorf("expected %d %s warning(s) (one per deployment), got %d: %v",
				len(cfg.Uploads), kind, counts[kind], log.warnings)
		}
	}
}

func TestDefaultModeMirrorsLocalBitsSilentlyOnFailure(t *testing.T) {
	srv := startTestServer(t, withFailSetstat())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatalf("a rejected chmod must not fail the run: %v", err)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	for _, w := range log.warnings {
		if strings.Contains(w, "SETSTAT") {
			t.Errorf("expected no chmod warning when mirroring local mode (no explicit override), got %v", log.warnings)
		}
	}
}

func TestSymlinkSkipWarnsOncePerTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1", "b.txt": "2"})
	if err := os.Symlink(filepath.Join(local, "a.txt"), filepath.Join(local, "link1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(local, "b.txt"), filepath.Join(local, "link2")); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	log := &recordingLogger{testLogger: testLogger{t}}
	stats, err := Run(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("symlinks must be skipped, not fail the run: %v", err)
	}
	if stats.FilesUploaded != 2 {
		t.Errorf("expected the 2 regular files to upload, got %d", stats.FilesUploaded)
	}

	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, w := range log.warnings {
		if strings.Contains(w, "non-regular") {
			n++
			if !strings.Contains(w, "2") {
				t.Errorf("expected the warning to mention the count of 2, got %q", w)
			}
		}
	}
	if n != 1 {
		t.Errorf("expected exactly 1 non-regular-file warning, got %d: %v", n, log.warnings)
	}
}

func TestMissingLocalPathFailsBeforeConnecting(t *testing.T) {
	cfg := &config.Config{
		Server:      "unreachable.invalid",
		Port:        22,
		Username:    "u",
		Password:    "p",
		Concurrency: 1,
		Timeout:     time.Second,
		Uploads:     []config.UploadPair{{Local: filepath.Join(os.TempDir(), "easysftp-does-not-exist-xyz"), Remote: "/www"}},
	}
	_, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil || !strings.Contains(err.Error(), "local path") {
		t.Fatalf("expected local path error, got %v", err)
	}
}

func TestSendKeepalivesPingsUntilCanceled(t *testing.T) {
	var received int64
	srv := startTestServer(t, withKeepaliveCounter(&received))

	sshClient, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{
		User:            testUser,
		Auth:            []ssh.AuthMethod{ssh.Password(testPassword)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sshClient.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		sendKeepalives(ctx, func() []*ssh.Client { return []*ssh.Client{sshClient} }, 10*time.Millisecond)
		close(done)
	}()

	deadline := time.After(2 * time.Second)
	for atomic.LoadInt64(&received) < 3 {
		select {
		case <-deadline:
			t.Fatalf("expected at least 3 keepalives, got %d", atomic.LoadInt64(&received))
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sendKeepalives did not stop after context cancellation")
	}
}

// writeRemoteFiles pre-creates files on the server, so tests can shape the
// remote side an overlay run will encounter.
func writeRemoteFiles(t *testing.T, srv *testServer, files map[string]string) {
	t.Helper()
	client := srv.verifyClient(t)
	for name, content := range files {
		if err := client.MkdirAll(path.Dir(name)); err != nil {
			t.Fatal(err)
		}
		f, err := client.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

// With skip-unchanged, overlay skips a file whose remote counterpart has the
// same size, uploads size mismatches and missing files. The same-size skip
// deliberately ignores content: that is the documented size-only trade-off.
func TestOverlaySkipUnchanged(t *testing.T) {
	srv := startTestServer(t)
	writeRemoteFiles(t, srv, map[string]string{
		"/www/same.txt": "AAA",
		"/www/diff.txt": "AAAA",
	})

	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"same.txt": "BBB", // same size as remote: skipped
		"diff.txt": "BB",  // different size: uploaded
		"new.txt":  "n",   // missing remotely: uploaded
	})

	cfg := baseConfig(srv)
	cfg.SkipUnchanged = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 2 || stats.FilesSkipped != 1 {
		t.Fatalf("up=%d skip=%d, want 2/1", stats.FilesUploaded, stats.FilesSkipped)
	}
	if got := readRemote(t, srv, "/www/same.txt"); got != "AAA" {
		t.Errorf("same-size file was touched: %q", got)
	}
	if got := readRemote(t, srv, "/www/diff.txt"); got != "BB" {
		t.Errorf("size-changed file not uploaded: %q", got)
	}
	if got := readRemote(t, srv, "/www/new.txt"); got != "n" {
		t.Errorf("new file not uploaded: %q", got)
	}
}

// The skip stat is read-only, so dry-run performs it too and previews the
// same skips the real run would, without changing anything.
func TestOverlaySkipUnchangedDryRun(t *testing.T) {
	srv := startTestServer(t)
	writeRemoteFiles(t, srv, map[string]string{"/www/same.txt": "AAA"})

	local := t.TempDir()
	writeTree(t, local, map[string]string{"same.txt": "BBB", "new.txt": "n"})

	cfg := baseConfig(srv)
	cfg.SkipUnchanged = true
	cfg.DryRun = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 1 || stats.FilesSkipped != 1 {
		t.Fatalf("dry-run up=%d skip=%d, want 1/1", stats.FilesUploaded, stats.FilesSkipped)
	}
	if remoteExists(t, srv, "/www/new.txt") {
		t.Error("dry-run must not upload anything")
	}
}

// skip_unchanged only applies to overlay; other modes warn and ignore it.
func TestSkipUnchangedWarnsOnNonOverlay(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{"a.txt": "1"})

	cfg := baseConfig(srv)
	cfg.SkipUnchanged = true
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www", Strategy: config.StrategySync}}

	log := &recordingLogger{testLogger: testLogger{t}}
	if _, err := Run(context.Background(), cfg, log); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range log.warnings {
		if strings.Contains(w, "skip_unchanged only applies to the overlay mode") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a warning that skip_unchanged is ignored for sync, got %v", log.warnings)
	}
}

func TestIgnoredDirectoryIsPruned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 000 does not restrict directory reads on Windows")
	}
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html":          "x",
		"node_modules/x/y.js": "y",
	})
	// An unreadable ignored directory: descending into it would fail the walk,
	// so a successful plan proves it was pruned, not just filtered per file.
	if err := os.Chmod(filepath.Join(local, "node_modules"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(local, "node_modules"), 0o755) })

	matcher := mustCompileGitignore(t, "node_modules/")
	p, err := buildPlan(config.UploadPair{Local: local, Remote: "/www"}, config.StrategyOverlay, planOptions{matcher: matcher, pruneDirs: true, manifestName: manifestName})
	if err != nil {
		t.Fatalf("walk descended into the pruned directory: %v", err)
	}
	if len(p.files) != 1 || p.files[0].rel != "index.html" {
		t.Errorf("unexpected plan files: %+v", p.files)
	}
}

func TestIgnoreNegationReincludesBelowIgnoredDirectory(t *testing.T) {
	srv := startTestServer(t)
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html":            "x",
		"node_modules/keep.js":  "keep",
		"node_modules/other.js": "drop",
	})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	cfg.IgnoreLines = []string{"node_modules/", "!node_modules/keep.js"}

	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesUploaded != 2 {
		t.Errorf("expected 2 uploads, got %d", stats.FilesUploaded)
	}
	if got := readRemote(t, srv, "/www/node_modules/keep.js"); got != "keep" {
		t.Errorf("re-included file missing or wrong: %q", got)
	}
	if remoteExists(t, srv, "/www/node_modules/other.js") {
		t.Error("ignored file other.js was uploaded")
	}
}

func TestHasNegation(t *testing.T) {
	if hasNegation([]string{"*.log", "node_modules/"}) {
		t.Error("no negation expected")
	}
	if !hasNegation([]string{"*.log", "!important.log"}) {
		t.Error("negation expected")
	}
}

// BenchmarkBuildPlanIgnoredTree compares planning over a tree whose bulk sits
// in an ignored node_modules/ directory, with and without directory pruning.
func BenchmarkBuildPlanIgnoredTree(b *testing.B) {
	local := b.TempDir()
	for i := range 200 {
		dir := filepath.Join(local, "node_modules", "pkg"+strconv.Itoa(i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := range 10 {
			if err := os.WriteFile(filepath.Join(dir, "f"+strconv.Itoa(j)+".js"), []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(local, "index.html"), []byte("x"), 0o644); err != nil {
		b.Fatal(err)
	}
	matcher := mustCompileGitignoreB(b, "node_modules/")
	pair := config.UploadPair{Local: local, Remote: "/www"}
	for _, bench := range []struct {
		name  string
		prune bool
	}{{"pruned", true}, {"unpruned", false}} {
		b.Run(bench.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := buildPlan(pair, config.StrategyOverlay, planOptions{matcher: matcher, pruneDirs: bench.prune, manifestName: manifestName}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A source that is itself a symlink (or, on Windows, a junction) to a
// directory must be walked through, not skipped: os.Stat sees a directory
// but WalkDir starts from os.Lstat and saw only the link, so the plan was
// empty and clean/sync reconciled the target against nothing - wiping it
// while a green run uploaded zero files (issue #279).
func TestSymlinkedSourceDirectoryIsWalkedThrough(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink needs a privilege the CI runner does not grant; junctions are covered by the plan test below")
	}
	local := t.TempDir()
	writeTree(t, local, map[string]string{
		"index.html":       "x",
		"assets/app.js":    "y",
		"assets/style.css": "z",
	})

	link := filepath.Join(t.TempDir(), "result")
	if err := os.Symlink(local, link); err != nil {
		t.Skipf("cannot create a symlink on this machine: %v", err)
	}

	matcher := mustCompileGitignore(t)
	p, err := buildPlan(config.UploadPair{Local: link, Remote: "/www"}, config.StrategyClean, planOptions{matcher: matcher, pruneDirs: true, manifestName: manifestName})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.files) != 3 {
		t.Fatalf("expected the 3 files behind the symlink in the plan, got %d (%+v)", len(p.files), p.files)
	}
	if len(p.nonRegular) != 0 {
		t.Errorf("the linked root itself was counted as skipped non-regular: %v", p.nonRegular)
	}
	got := map[string]bool{}
	for _, f := range p.files {
		got[f.rel] = true
	}
	for _, want := range []string{"index.html", "assets/app.js", "assets/style.css"} {
		if !got[want] {
			t.Errorf("file %s missing from the plan of a linked source", want)
		}
	}
}

// The end-to-end consequence of the plan bug: with a linked source the
// plan was empty, so clean deleted the remote files and uploaded nothing,
// all green. A correct run uploads the file behind the link and deletes
// the remote-only file, which is clean's documented reconciliation.
func TestCleanWithSymlinkedSourceDeploysTheTargetDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs a privilege the CI runner does not grant")
	}
	srv := startTestServer(t)
	real := t.TempDir()
	writeTree(t, real, map[string]string{"index.html": "new content"})

	link := filepath.Join(t.TempDir(), "result")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create a symlink on this machine: %v", err)
	}

	client := srv.verifyClient(t)
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	// A remote-only file: clean's documented semantics delete it. The bug
	// this test pins is the other direction - the plan behind the link
	// coming back empty, so index.html was never uploaded.
	writeRemoteFile(t, client, "/www/old.html", "stale")

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: link, Remote: "/www", Strategy: config.StrategyClean}}
	res, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesUploaded != 1 {
		t.Fatalf("expected the file behind the link to be uploaded, got FilesUploaded=%d (FilesDeleted=%d)", res.FilesUploaded, res.FilesDeleted)
	}
	if !remoteExists(t, srv, "/www/index.html") {
		t.Fatal("the uploaded file is missing from the target - the plan behind the link was empty")
	}
	if remoteExists(t, srv, "/www/old.html") {
		t.Fatal("clean did not remove the remote-only file")
	}
}

// Windows junction reached through an 8.3 short path: EvalSymlinks returns
// the long form of the junction without resolving it (a different string),
// so string-comparison logic pointed the walk back at the junction and
// the plan came back empty - the exact CI failure the review found, since
// GitHub Windows runners put TEMP under RUNNER~1.
func TestShortNamedJunctionIsWalkedThrough(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions and 8.3 names are Windows concepts")
	}
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "x", "app.js": "y"})

	link := filepath.Join(t.TempDir(), "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, local).CombinedOutput(); err != nil {
		t.Skipf("cannot create a junction on this machine: %v (%s)", err, out)
	}
	shortParent, err := exec.Command("powershell", "-NoProfile", "-c",
		"(New-Object -ComObject Scripting.FileSystemObject).GetFolder('"+
			filepath.Dir(link)+"').ShortPath").CombinedOutput()
	if err != nil || strings.TrimSpace(string(shortParent)) == "" {
		t.Skipf("cannot determine the 8.3 short path on this machine: %v (%s)", err, shortParent)
	}
	shortLink := filepath.Join(strings.TrimSpace(string(shortParent)), filepath.Base(link))
	if shortLink == link {
		t.Skip("the temp path has no short form on this machine")
	}

	matcher := mustCompileGitignore(t)
	p, err := buildPlan(config.UploadPair{Local: shortLink, Remote: "/www"}, config.StrategyOverlay, planOptions{matcher: matcher, pruneDirs: true, manifestName: manifestName})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.files) != 2 {
		t.Fatalf("expected the 2 files behind the short-named junction, got %d (%+v)", len(p.files), p.files)
	}
	if len(p.nonRegular) != 0 {
		t.Errorf("the junction root itself was counted as skipped non-regular: %v", p.nonRegular)
	}
}

// Windows junction variant: same Stat/Lstat disagreement, same empty plan.
func TestJunctionedSourceDirectoryIsWalkedThrough(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are a Windows concept")
	}
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "x", "app.js": "y"})

	link := filepath.Join(t.TempDir(), "result")
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, local).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a junction on this machine: %v (%s)", err, out)
	}

	matcher := mustCompileGitignore(t)
	p, err := buildPlan(config.UploadPair{Local: link, Remote: "/www"}, config.StrategyOverlay, planOptions{matcher: matcher, pruneDirs: true, manifestName: manifestName})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.files) != 2 {
		t.Fatalf("expected the 2 files behind the junction in the plan, got %d (%+v)", len(p.files), p.files)
	}
	if len(p.nonRegular) != 0 {
		t.Errorf("the junction root itself was counted as skipped non-regular: %v", p.nonRegular)
	}
}

// A destructive deployment whose plan is empty removes the remote target's
// contents and finishes green; the (0 local files) in the group header is
// too quiet to catch, so clean and sync both warn explicitly before they
// delete (issue #317, the log line #279 item 3 proposed).
func TestEmptyPlanWarnsBeforeDestructiveDelete(t *testing.T) {
	srv := startTestServer(t)

	client := srv.verifyClient(t)
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	writeRemoteFile(t, client, "/www/index.html", "live content")

	// An empty local source: the common cause is a build that produced
	// nothing (misconfigured output path, exclude matching everything).
	emptyLocal := t.TempDir()

	cases := []struct {
		name     string
		strategy config.Strategy
	}{
		{"clean", config.StrategyClean},
		{"sync", config.StrategySync},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := &recordingLogger{testLogger: testLogger{t}}
			cfg := baseConfig(srv)
			cfg.Uploads = []config.UploadPair{{Local: emptyLocal, Remote: "/www", Strategy: tc.strategy}}
			_, err := Run(context.Background(), cfg, log)
			if err != nil {
				t.Fatal(err)
			}

			found := false
			for _, w := range log.warnings {
				if strings.Contains(w, "planned 0 files") && strings.Contains(w, "upload nothing") {
					found = true
				}
			}
			if !found {
				t.Errorf("expected a planned-0-files warning before the %s delete, got warnings %v", tc.strategy, log.warnings)
			}
		})
	}

	// And the overlay mode with an empty plan is a no-op: no deletes, so
	// no warning is warranted.
	t.Run("overlay empty plan does not warn", func(t *testing.T) {
		log := &recordingLogger{testLogger: testLogger{t}}
		cfg := baseConfig(srv)
		cfg.Uploads = []config.UploadPair{{Local: t.TempDir(), Remote: "/www", Strategy: config.StrategyOverlay}}
		_, err := Run(context.Background(), cfg, log)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range log.warnings {
			if strings.Contains(w, "planned 0 files") {
				t.Errorf("overlay must not warn: %s", w)
			}
		}
	})
}
