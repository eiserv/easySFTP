// Package config loads and validates the action configuration from
// environment variables set by action.yml, optionally from a YAML config file.
//
// v3 knows exactly two configuration modes and never mixes them:
//
//   - Inline mode: the connection and one deployment come from the action
//     inputs (host, username, source, target, ...).
//   - Config mode: the 'config' input points at a YAML file that holds every
//     non-secret setting (connection, deployments, safety, advanced tuning).
//     Only credentials (password, private-key, passphrase and their proxy-*
//     counterparts) and run-wide switches (dry-run, log-level) remain inputs.
package config

import (
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Strategy selects how a deployment's remote directory is reconciled with the
// local files. Its user-facing input name in v3 is "mode".
type Strategy string

const (
	// StrategyOverlay uploads files on top of whatever is already there and
	// never deletes anything (the default).
	StrategyOverlay Strategy = "overlay"
	// StrategySync uploads new/changed files and deletes remote files that are
	// no longer present locally, tracked via a per-deployment manifest.
	StrategySync Strategy = "sync"
	// StrategyClean wipes the remote target directory, then uploads.
	StrategyClean Strategy = "clean"
)

func (s Strategy) valid() bool {
	switch s {
	case StrategyOverlay, StrategySync, StrategyClean:
		return true
	}
	return false
}

// LogLevel selects how chatty the run's log output is.
type LogLevel string

const (
	// LogNormal is the default: connection status, one summary per
	// deployment, warnings and errors. No per-file lines, so a 20,000-file
	// deploy produces a readable log.
	LogNormal LogLevel = "normal"
	// LogVerbose additionally logs one line per uploaded, deleted or skipped
	// file (v2's "normal").
	LogVerbose LogLevel = "verbose"
	// LogDebug additionally explains internal decisions, most importantly
	// which exclude pattern excluded which file during planning.
	LogDebug LogLevel = "debug"
)

// resolveLogLevel maps the log-level input to a concrete level.
func resolveLogLevel(input string) (LogLevel, error) {
	switch l := LogLevel(input); l {
	case "":
		return LogNormal, nil
	case LogNormal, LogVerbose, LogDebug:
		return l, nil
	}
	return "", fmt.Errorf("input 'log-level' must be normal, verbose or debug, got %q", input)
}

// UploadPair maps a local path to a remote path with its own strategy. In
// config mode every pair carries its deployment name; inline mode's single
// pair has an empty name.
type UploadPair struct {
	Name     string
	Local    string
	Remote   string
	Strategy Strategy
	Ignore   []string // deployment-specific exclude patterns, additive to the global ones
}

// Label names the pair in logs and summaries: the deployment name from the
// config file, or the mapping itself in inline mode.
func (p UploadPair) Label() string {
	if p.Name != "" {
		return p.Name
	}
	return fmt.Sprintf("%s => %s", p.Local, p.Remote)
}

// Proxy holds the connection settings of an optional jump host (bastion)
// through which the SFTP server is reached. In v3 the non-secret parts come
// exclusively from the config file (connection.proxy); the credentials come
// from the proxy-password / proxy-private-key / proxy-passphrase inputs.
type Proxy struct {
	Server              string
	Port                int
	Username            string
	Password            string
	PrivateKey          string
	Passphrase          string
	HostKeyFingerprints []string
	// KnownHosts holds raw OpenSSH known_hosts lines for the jump host, an
	// alternative to fingerprints.
	KnownHosts string
	// AllowAnyHostKey explicitly opts out of host key verification for this
	// hop. Without pinned keys and without this opt-in, the run fails.
	AllowAnyHostKey bool
}

// SSHAlgorithms contains additive SSH negotiation choices from
// connection.algorithms. Empty slices preserve x/crypto/ssh's defaults for
// that category. Insecure records the explicitly requested algorithms which
// x/crypto/ssh classifies as insecure, so the uploader and job summary can
// report the security tradeoff without classifying the same input again.
type SSHAlgorithms struct {
	KeyExchanges      []string
	Ciphers           []string
	MACs              []string
	HostKeyAlgorithms []string
	Insecure          []string
}

// Configured reports whether any SSH algorithm category was explicitly set.
func (a SSHAlgorithms) Configured() bool {
	return len(a.KeyExchanges) > 0 || len(a.Ciphers) > 0 || len(a.MACs) > 0 || len(a.HostKeyAlgorithms) > 0
}

// Safety holds the safety limits applied before any destructive operation.
// The field and type names mirror the config file's "safety" section on
// purpose: a name that drifts from the YAML key leaks into error messages
// and sends users to a key that does not exist (issue #140).
type Safety struct {
	// MaxDeletes refuses a run that would delete more than this many files.
	// 0 means unlimited. The refusal to delete the remote root is always on.
	MaxDeletes int
}

// AutoSettings marks the transport settings whose value easySFTP works out
// for itself. They are independent on purpose: a run may pin connections and
// leave the other two adaptive, and the policy then optimizes within the
// constraint the pinned one imposes.
type AutoSettings struct {
	Connections        bool
	Concurrency        bool
	RequestConcurrency bool
}

// Config holds the fully parsed action configuration.
type Config struct {
	Server              string
	Port                int
	Username            string
	Password            string
	PrivateKey          string
	Passphrase          string
	HostKeyFingerprints []string
	// KnownHosts holds raw OpenSSH known_hosts lines (e.g. ssh-keyscan
	// output), an alternative to SHA256 fingerprints. When both are set, a
	// key matching either is accepted.
	KnownHosts string
	// AllowAnyHostKey explicitly opts out of host key verification. Without
	// pinned keys and without this opt-in, the run fails instead of talking
	// to an unverified server.
	AllowAnyHostKey bool
	// Algorithms adds explicitly requested SSH algorithms to the safe set for
	// both the target and an optional proxy hop. It is config-file-only.
	Algorithms SSHAlgorithms

	// Proxy, if non-nil, routes the connection through a jump host.
	Proxy *Proxy

	Uploads     []UploadPair
	IgnoreLines []string
	Safety      Safety

	// ConfigPath is the path of the loaded YAML config file, or "" in inline
	// mode. It drives config-mode error message wording and the job summary.
	ConfigPath string

	// DirMode, if set, chmods every remote directory the run creates or
	// touches to this permission, overriding the server's umask default.
	// FileMode, if set, chmods every uploaded file to this permission instead
	// of mirroring the local file's mode bits. Both are best-effort: a server
	// that rejects the chmod produces one warning per run, not a failure.
	DirMode  *fs.FileMode
	FileMode *fs.FileMode

	DryRun                 bool
	Concurrency            int
	SftpRequestConcurrency int

	// Connections is how many SSH connections a run may open, so uploads can
	// use more than one TCP flow and more than one cipher stream (issue #158).
	// 1 (the default) keeps the single-connection behavior. Never more than
	// Concurrency: a connection without a worker on it is a handshake for
	// nothing.
	Connections int

	// Auto records which of the three transport settings above the user left
	// at "auto" (or did not write at all), and is therefore easySFTP's to
	// choose. The int fields keep the historical fixed defaults so that code
	// which never consults the policy (and a Config built directly in a test)
	// behaves exactly as it did; internal/autotune replaces them per
	// deployment once the plan and the link are known. See docs/tuning.md and
	// issue #209.
	Auto AutoSettings

	// AutoCachePath, when set, is a local file where easySFTP remembers what
	// it measured about this server, so the next run can plan from a
	// measurement instead of its built-in assumption. Empty (the default)
	// switches the cache off entirely: nothing is read and nothing is
	// written.
	//
	// It only ever feeds settings left at "auto", and it only ever supplies
	// inputs; the policy still decides. See internal/autocache, docs/tuning.md
	// and issue #212.
	AutoCachePath string

	Retries      int
	Timeout      time.Duration
	SyncFastPath bool

	// StallTimeout, if positive, aborts the run when active transfers make
	// no progress for this long, instead of hanging until the job-level
	// timeout. 0 (the default) disables the check.
	StallTimeout time.Duration

	// SkipUnchanged makes the overlay strategy skip a file whose remote
	// counterpart already exists with the same size (one stat per file).
	// Deliberately coarse; sync's content hashes are the exact alternative.
	SkipUnchanged bool

	// LogLevel controls per-file log output; see the LogLevel constants.
	// The zero value behaves like LogNormal.
	LogLevel LogLevel

	// ManifestName is the file name the sync strategy uses for its manifest
	// in each remote target. Defaults to DefaultManifestName; a custom
	// (unguessable) name mitigates the manifest being publicly downloadable
	// from web-root deployments. Always a bare file name, never a path.
	ManifestName string

	// PreserveTimes keeps each uploaded file's local modification time on the
	// server instead of "now". Best-effort: a server that rejects the request
	// produces one warning per run, not a failure.
	PreserveTimes bool
}

// LogPerFile reports whether per-file operation lines (upload/delete/skip)
// should be logged. A dry run always logs them: inspecting the plan is its
// whole point, regardless of log-level.
func (c *Config) LogPerFile() bool {
	return c.LogLevel == LogVerbose || c.LogLevel == LogDebug || c.DryRun
}

// Debug reports whether debug-only diagnostics (exclude decisions) should be
// logged.
func (c *Config) Debug() bool {
	return c.LogLevel == LogDebug
}

// HostKeyPinned reports whether the primary connection verifies the server's
// host key against pinned keys.
func (c *Config) HostKeyPinned() bool {
	return len(c.HostKeyFingerprints) > 0 || c.KnownHosts != ""
}

// DefaultManifestName is the sync manifest file name used when sync.manifest
// is not configured.
const DefaultManifestName = ".easysftp-manifest.json"

// SyncManifestName returns the effective sync manifest file name, falling
// back to the default for directly constructed configs.
func (c *Config) SyncManifestName() string {
	if c.ManifestName == "" {
		return DefaultManifestName
	}
	return c.ManifestName
}

const envPrefix = "EASYSFTP_"

// Run-wide defaults. The three transport numbers are the values easySFTP used
// before the settings became adaptive; they are the fallback a Config carries
// while the policy has not run (and the value a directly constructed Config
// keeps), never a choice the policy makes. See AutoSettings.
const (
	defaultConcurrency        = 4
	defaultRequestConcurrency = 16
	defaultConnections        = 1
	defaultRetries            = 2
	defaultTimeoutSec         = 30
)

// MaxRetries bounds advanced.retries. The same number is each file's retry
// budget and the run's reconnect budget, and every retry waits up to about a
// minute (the backoff cap in internal/uploader), so 20 still means a quarter
// of an hour of waiting on a single file before it gives up (issue #323).
const MaxRetries = 20

// MaxRequestConcurrency bounds a pinned advanced.request_concurrency. pkg/sftp
// starts one worker goroutine per request slot for every file in flight,
// whatever the file's size, so the setting costs request_concurrency times
// concurrency goroutines: 64 x 4,096 is about 2 GiB of stack before a byte
// moves. Nothing past an SSH channel window of requests reaches the wire, and
// OpenSSH's window is 64 of pkg/sftp's 32 KiB packets, which is where the auto
// policy stops (autotune.MaxRequestConcurrency). 256 leaves four OpenSSH
// windows of room for a server that advertises a larger one, at a cost of 16
// MiB of stack per 64 files in flight (issue #357).
const MaxRequestConcurrency = 256

// Defaults returns the configuration a run starts from before a single input
// or config-file field is read.
//
// It exists so that anything needing to describe "the easySFTP defaults" reads
// them instead of restating them. The benchmark harness names them in every
// stored result, and because it restated them, two permanent documents claim a
// run at "concurrency 4, request_concurrency 16" that in fact resolved all
// three through the auto policy (issue #229).
func Defaults() *Config {
	return &Config{
		Concurrency:            defaultConcurrency,
		SftpRequestConcurrency: defaultRequestConcurrency,
		Connections:            defaultConnections,
		// Adaptive unless the config file pins a number. Inline mode has no
		// input for any of the three (every non-secret setting has exactly
		// one home in v3), so an inline run is always fully adaptive.
		Auto:         AutoSettings{Connections: true, Concurrency: true, RequestConcurrency: true},
		Retries:      defaultRetries,
		Timeout:      defaultTimeoutSec * time.Second,
		ManifestName: DefaultManifestName,
	}
}

// removedInput maps a v2 input's environment variable to its migration hint.
// The inputs stay declared in action.yml (without defaults) so a workflow
// still passing them fails loudly here instead of being silently ignored by
// the runner.
type removedInput struct{ env, hint string }

var removedInputs = []removedInput{
	{"SERVER", "the 'server' input was renamed to 'host'"},
	{"HOST_KEY_FINGERPRINT", "the 'host-key-fingerprint' input was renamed to 'host-key'"},
	{"UPLOADS", "the 'uploads' input was removed; replace a single 'local => remote' mapping with the 'source' and 'target' inputs, and move multiple mappings into a config file ('config' input)"},
	{"CONFIG_FILE", "the 'config-file' input was renamed to 'config', and the file format changed (version: 3, named deployments, connection settings in the file)"},
	{"STRATEGY", "the 'strategy' input was renamed to 'mode'"},
	{"IGNORE", "the 'ignore' input was renamed to 'exclude'"},
	{"IGNORE_FROM", "the 'ignore-from' input was removed; put the patterns in the 'exclude' input or in the config file"},
	{"MAX_DELETES", "the 'max-deletes' input moved to 'safety.max_deletes' in the config file"},
	{"DELETE", "the 'delete' input was removed in v2 already; use 'mode: clean'"},
	{"CONCURRENCY", "the 'concurrency' input moved to 'advanced.concurrency' in the config file"},
	{"SFTP_REQUEST_CONCURRENCY", "the 'sftp-request-concurrency' input moved to 'advanced.request_concurrency' in the config file"},
	{"RETRIES", "the 'retries' input moved to 'advanced.retries' in the config file"},
	{"TIMEOUT", "the 'timeout' input moved to 'advanced.timeout' in the config file"},
	{"STALL_TIMEOUT", "the 'stall-timeout' input moved to 'advanced.stall_timeout' in the config file"},
	{"SYNC_FAST_PATH", "the 'sync-fast-path' input moved to 'sync.fast_path' in the config file"},
	{"MANIFEST_NAME", "the 'manifest-name' input moved to 'sync.manifest' in the config file"},
	{"SKIP_UNCHANGED", "the 'skip-unchanged' input moved to 'advanced.skip_unchanged' in the config file"},
	{"PROXY_SERVER", "the 'proxy-server' input moved to 'connection.proxy.host' in the config file"},
	{"PROXY_PORT", "the 'proxy-port' input moved to 'connection.proxy.port' in the config file"},
	{"PROXY_USERNAME", "the 'proxy-username' input moved to 'connection.proxy.username' in the config file"},
	{"PROXY_HOST_KEY_FINGERPRINT", "the 'proxy-host-key-fingerprint' input moved to 'connection.proxy.host_key' in the config file"},
	{"PROXY_KNOWN_HOSTS", "the 'proxy-known-hosts' input moved to 'connection.proxy.known_hosts' in the config file"},
}

// checkRemovedInputs fails the run with a migration hint when a v2 input is
// still set.
func checkRemovedInputs() error {
	for _, r := range removedInputs {
		if strings.TrimSpace(os.Getenv(envPrefix+r.env)) != "" {
			return fmt.Errorf("%s in easySFTP v3; see docs/migration-v3.md", r.hint)
		}
	}
	return nil
}

// inlineOnlyInputs are the non-secret inputs that must stay empty in config
// mode: in v3 every non-secret setting has exactly one home, so there is no
// override or precedence between the workflow and the config file.
var inlineOnlyInputs = []struct{ env, input string }{
	{"HOST", "host"},
	{"PORT", "port"},
	{"USERNAME", "username"},
	{"HOST_KEY", "host-key"},
	{"KNOWN_HOSTS", "known-hosts"},
	{"ALLOW_ANY_HOST_KEY", "allow-any-host-key"},
	{"SOURCE", "source"},
	{"TARGET", "target"},
	{"MODE", "mode"},
	{"EXCLUDE", "exclude"},
	{"FILE_MODE", "file-mode"},
	{"DIR_MODE", "dir-mode"},
	{"PRESERVE_TIMES", "preserve-times"},
}

// Load reads the configuration from the environment and validates it.
func Load() (*Config, error) {
	if err := checkRemovedInputs(); err != nil {
		return nil, err
	}

	get := func(name string) string {
		return strings.TrimSpace(os.Getenv(envPrefix + name))
	}

	cfg := Defaults()
	cfg.Password = os.Getenv(envPrefix + "PASSWORD")
	cfg.PrivateKey = os.Getenv(envPrefix + "PRIVATE_KEY")
	cfg.Passphrase = os.Getenv(envPrefix + "PASSPHRASE")

	var err error
	if cfg.DryRun, err = parseBool(get("DRY_RUN"), false); err != nil {
		return nil, fmt.Errorf("invalid dry-run: %w", err)
	}
	if cfg.LogLevel, err = resolveLogLevel(get("LOG_LEVEL")); err != nil {
		return nil, err
	}

	proxyPassword := os.Getenv(envPrefix + "PROXY_PASSWORD")
	proxyPrivateKey := os.Getenv(envPrefix + "PROXY_PRIVATE_KEY")
	proxyPassphrase := os.Getenv(envPrefix + "PROXY_PASSPHRASE")
	haveProxyCreds := proxyPassword != "" || strings.TrimSpace(proxyPrivateKey) != "" || proxyPassphrase != ""

	if configPath := get("CONFIG"); configPath != "" {
		var set []string
		for _, in := range inlineOnlyInputs {
			if strings.TrimSpace(os.Getenv(envPrefix+in.env)) != "" {
				set = append(set, "'"+in.input+"'")
			}
		}
		if len(set) > 0 {
			return nil, fmt.Errorf("when 'config' is set, all non-secret settings come from the config file; "+
				"remove the %s input(s) from the workflow (only credentials, dry-run and log-level may be combined with a config file)",
				strings.Join(set, ", "))
		}
		if err := loadConfigFile(cfg, configPath); err != nil {
			return nil, err
		}
		cfg.ConfigPath = configPath
		if cfg.Proxy != nil {
			cfg.Proxy.Password = proxyPassword
			cfg.Proxy.PrivateKey = proxyPrivateKey
			cfg.Proxy.Passphrase = proxyPassphrase
		} else if haveProxyCreds {
			return nil, fmt.Errorf("proxy credential inputs are set but the config file defines no 'connection.proxy'; " +
				"add the proxy connection there or remove the proxy-* inputs")
		}
	} else {
		if haveProxyCreds {
			return nil, fmt.Errorf("proxy connections are configured in the config file in easySFTP v3 " +
				"(connection.proxy, with proxy-password / proxy-private-key as inputs); see docs/migration-v3.md")
		}
		if err := loadInline(cfg, get); err != nil {
			return nil, err
		}
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// loadInline reads the single-deployment inline configuration from the
// action inputs.
func loadInline(cfg *Config, get func(string) string) error {
	cfg.Server = get("HOST")
	cfg.Username = get("USERNAME")
	cfg.HostKeyFingerprints = splitLines(os.Getenv(envPrefix + "HOST_KEY"))
	cfg.KnownHosts = strings.TrimSpace(os.Getenv(envPrefix + "KNOWN_HOSTS"))

	var err error
	if cfg.Port, err = parseInt(get("PORT"), 22); err != nil {
		return fmt.Errorf("invalid port: %w", err)
	}
	if cfg.AllowAnyHostKey, err = parseBool(get("ALLOW_ANY_HOST_KEY"), false); err != nil {
		return fmt.Errorf("invalid allow-any-host-key: %w", err)
	}
	if cfg.FileMode, err = parseMode(get("FILE_MODE"), "input 'file-mode'"); err != nil {
		return err
	}
	if cfg.DirMode, err = parseMode(get("DIR_MODE"), "input 'dir-mode'"); err != nil {
		return err
	}
	if cfg.PreserveTimes, err = parseBool(get("PRESERVE_TIMES"), false); err != nil {
		return fmt.Errorf("invalid preserve-times: %w", err)
	}

	strategy := StrategyOverlay
	if mode := get("MODE"); mode != "" {
		strategy = Strategy(mode)
		if !strategy.valid() {
			return fmt.Errorf("input 'mode' must be overlay, sync or clean, got %q", mode)
		}
	}

	source, target := get("SOURCE"), get("TARGET")
	if source == "" || target == "" {
		return fmt.Errorf("easySFTP could not determine what to deploy.\n\nAdd both:\n\n  source: dist\n  target: /var/www/html\n\nFor multiple deployments, use a config file:\n\n  config: .github/easysftp.yml")
	}
	cfg.Uploads = []UploadPair{{Local: source, Remote: target, Strategy: strategy}}
	cfg.IgnoreLines = splitExcludeLines(os.Getenv(envPrefix + "EXCLUDE"))
	return nil
}

// splitExcludeLines splits the inline exclude input into one pattern per
// line. Unlike splitLines it leaves the end of every line alone, because
// trailing whitespace means something in gitignore syntax: an escaped
// trailing space is a literal one, a tab is a name character, and only an
// unescaped trailing space is dropped, which the matcher already does the
// way git does. Trimming here turned the documented "foo\ " into a lone
// trailing backslash that fails the run, and "bar<TAB>" into a pattern for
// a different file (issue #355); the config file's list entries never went
// through that trim. The start of a line is still trimmed, which is what a
// YAML block scalar's indentation leaves behind, and blank lines and
// comments are skipped as before.
func splitExcludeLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// validateHost catches connection details pasted into a host field without
// imposing DNS rules on local aliases. Never echo the value or a parse error
// because a URL can contain credentials.
func validateHost(server *string, prefix string) error {
	host := *server
	switch {
	case strings.ContainsAny(host, `/\?#`):
		return fmt.Errorf("'%shost' must be a bare hostname or IP address without a URL scheme or path. Set '%susername' and '%sport' separately", prefix, prefix, prefix)
	case strings.Contains(host, "@"):
		return fmt.Errorf("'%shost' must be a bare hostname or IP address. Put the user in '%susername'", prefix, prefix)
	case strings.ContainsAny(host, "[]:"):
		// JoinHostPort adds its own brackets. Preserve the spelling and zone
		// of an IPv6 literal, but don't let ParseAddr absorb a port into the zone.
		ip := host
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			ip = host[1 : len(host)-1]
		}
		if addr, err := netip.ParseAddr(ip); err == nil && addr.Is6() && !strings.ContainsAny(addr.Zone(), "[]:") {
			*server = ip
			return nil
		}
		if strings.ContainsAny(host, "[]") && !strings.Contains(host, "]:") {
			return fmt.Errorf("'%shost' must be a bare hostname or IP address. Use brackets only around a valid IPv6 address", prefix)
		}
		return fmt.Errorf("'%shost' must be a bare hostname or IP address. Put the port in '%sport'", prefix, prefix)
	case strings.IndexFunc(host, unicode.IsSpace) >= 0:
		return fmt.Errorf("'%shost' must be a bare hostname or IP address without spaces", prefix)
	}
	return nil
}

func (c *Config) validate() error {
	// requiredIn phrases a missing required setting for the active mode.
	requiredIn := func(input, field string) error {
		if c.ConfigPath != "" {
			return fmt.Errorf("config %q: '%s' is required", c.ConfigPath, field)
		}
		return fmt.Errorf("input '%s' is required", input)
	}
	if c.Server == "" {
		return requiredIn("host", "connection.host")
	}
	prefix := ""
	if c.ConfigPath != "" {
		prefix = "connection."
	}
	if err := validateHost(&c.Server, prefix); err != nil {
		return err
	}
	switch {
	case c.Username == "":
		return requiredIn("username", "connection.username")
	case c.Password == "" && strings.TrimSpace(c.PrivateKey) == "":
		return fmt.Errorf("either input 'password' or 'private-key' is required")
	case len(c.Uploads) == 0:
		return fmt.Errorf("no deployments configured")
	case c.Port < 1 || c.Port > 65535:
		return fmt.Errorf("port must be between 1 and 65535, got %d", c.Port)
	case c.Concurrency < 1:
		return fmt.Errorf("advanced.concurrency must be at least 1, got %d", c.Concurrency)
	case c.SftpRequestConcurrency < 1:
		return fmt.Errorf("advanced.request_concurrency must be at least 1, got %d", c.SftpRequestConcurrency)
	case c.SftpRequestConcurrency > MaxRequestConcurrency:
		return fmt.Errorf("advanced.request_concurrency must be at most %d, got %d: every file in flight starts one worker per request slot, and an OpenSSH channel window holds only 64 requests, so a larger number costs memory without moving more bytes", MaxRequestConcurrency, c.SftpRequestConcurrency)
	case c.Connections < 1:
		return fmt.Errorf("advanced.connections must be at least 1, got %d", c.Connections)
	case c.Retries < 0:
		return fmt.Errorf("advanced.retries must not be negative, got %d", c.Retries)
	case c.Retries > MaxRetries:
		return fmt.Errorf("advanced.retries must be at most %d, got %d: each retry waits up to a minute, so a larger budget only makes a dead server fail later", MaxRetries, c.Retries)
	case c.Timeout < 0:
		return fmt.Errorf("advanced.timeout must not be negative (use 0 to disable the timeout), got %d", int(c.Timeout/time.Second))
	case c.StallTimeout < 0:
		return fmt.Errorf("advanced.stall_timeout must not be negative (use 0 to disable the check), got %d", int(c.StallTimeout/time.Second))
	case c.Safety.MaxDeletes < 0:
		return fmt.Errorf("safety.max_deletes must not be negative, got %d", c.Safety.MaxDeletes)
	}
	if p := c.Proxy; p != nil {
		if err := validateHost(&p.Server, "connection.proxy."); err != nil {
			return err
		}
		switch {
		case p.Username == "":
			return fmt.Errorf("config %q: 'connection.proxy.username' is required", c.ConfigPath)
		case p.Password == "" && strings.TrimSpace(p.PrivateKey) == "":
			return fmt.Errorf("either input 'proxy-password' or 'proxy-private-key' is required when the config file defines connection.proxy")
		case p.Port < 1 || p.Port > 65535:
			return fmt.Errorf("connection.proxy.port must be between 1 and 65535, got %d", p.Port)
		}
	}

	// Two sync deployments into one target share one manifest, and each run
	// deletes the other deployment's files while finishing green; see the
	// syncSharedTargetError comment for what the user is told to do instead
	// (issue #278).
	if err := c.checkSyncTargets(); err != nil {
		return err
	}
	return nil
}

// checkSyncTargets refuses two sync deployments whose targets normalize to
// the same path. The sync manifest is named by the run-wide sync.manifest
// setting and lives in the target, so two sync deployments on one target
// read and write the same file: the second one reads the first one's
// freshly written manifest, finds every listed file "previously synced
// and now gone locally", deletes them, uploads its own tree and rewrites
// the manifest with only its own files. The next run repeats it with the
// roles reversed, and every run finishes green having deleted half the
// site. Config mode's named deployments are the documented way to
// express "several sources", so this is refused before the network is
// touched rather than warned about after the fact (issue #278).
func (c *Config) checkSyncTargets() error {
	seen := map[string]UploadPair{}
	for _, pair := range c.Uploads {
		if effectiveStrategy(pair) != StrategySync {
			continue
		}
		target := foldDriveSpelling(NormalizeRemote(pair.Remote))
		if first, ok := seen[target]; ok {
			return syncSharedTargetError(first, pair)
		}
		seen[target] = pair
	}
	return nil
}

// splitLines splits s into trimmed, non-empty, non-comment lines.
func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func parseInt(s string, def int) (int, error) {
	if s == "" {
		return def, nil
	}
	return strconv.Atoi(s)
}

func parseBool(s string, def bool) (bool, error) {
	if s == "" {
		return def, nil
	}
	return strconv.ParseBool(s)
}

// parseManifestName validates the sync manifest file name. It must be a bare
// file name (the manifest always lives directly in each sync target), so path
// separators and the "."/".." components are rejected.
func parseManifestName(s string) (string, error) {
	if s == "" {
		return DefaultManifestName, nil
	}
	if strings.ContainsAny(s, "/\\") || s == "." || s == ".." {
		return "", fmt.Errorf("sync.manifest must be a bare file name (no path separators), got %q", s)
	}
	return s, nil
}

// parseMode parses an octal permission string like "755" or "0755". An empty
// string means "unset" (nil), keeping the current default behavior.
func parseMode(s, name string) (*fs.FileMode, error) {
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseUint(s, 8, 32)
	if err != nil || v > 0o777 {
		return nil, fmt.Errorf("invalid %s: must be an octal permission like \"755\", got %q", name, s)
	}
	m := fs.FileMode(v)
	return &m, nil
}

// NormalizeRemote converts a remote path to a clean slash path: backslashes
// become slashes and path.Clean resolves ".", ".." and duplicate separators,
// so "C:\www", "C:/www/" and "C:/www/." are one path. The leading-slash
// drive spelling is the one form path.Clean does not unify: "/C:/www"
// keeps its slash and stays a different string, although it names the same
// directory on a Windows SFTP server as "C:/www". Comparisons that must
// treat the two drive spellings as one fold them with foldDriveSpelling,
// the same way the drive-root guard accepts both "X:" and "/X:"
// (isDriveRoot); the normalized string itself is what goes over the wire,
// so it keeps the spelling the configuration wrote.
func NormalizeRemote(remote string) string {
	return path.Clean(strings.ReplaceAll(remote, "\\", "/"))
}

// foldDriveSpelling collapses the leading-slash drive spelling "/C:/www"
// into "C:/www" for comparisons: a Windows SFTP server addresses a drive
// both ways, so two targets spelled one way each name the same directory.
// path.Clean keeps the leading slash, which is why the drive-root guard
// accepts both "X:" and "/X:" instead of normalizing; target comparisons
// fold here for the same reason. Only the comparison key changes: the
// normalized spelling itself is what goes over the wire.
func foldDriveSpelling(p string) string {
	if len(p) >= 3 && p[0] == '/' && isDriveLetter(p[1]) && p[2] == ':' {
		return p[1:]
	}
	return p
}

// isDriveLetter reports whether c is a single ASCII drive letter, either
// case, matching the drive-root guard's own check.
func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// syncSharedTargetError phrases the refusal for two sync deployments whose
// targets normalize to the same path, next to the check that produces it.
func syncSharedTargetError(a, b UploadPair) error {
	return fmt.Errorf("deployments %q and %q both run 'mode: sync' into target %q: they would read and write the same sync manifest and delete each other's files in a run that finishes green; merge the two sources into one directory before deploying, or give each deployment its own subdirectory",
		a.Label(), b.Label(), foldDriveSpelling(NormalizeRemote(a.Remote)))
}

// TargetOverlapWarnings returns one warning per target overlap in which one
// deployment of the run silently destroys what another one deploys. Two
// families:
//
// A sync and a clean deployment, in either nesting order. clean is documented to
// wipe everything under its target, so refusing these outright would outlaw
// a legitimate "clean the build dir, sync the site" setup; but each overlap
// silently destroys something the other deployment tracks, so it should be a
// decision rather than an accident (issue #278). Two shapes:
//
//   - the sync target is inside (or equal to) the clean target: the clean
//     deletes the sync manifest along with the files, so what the sync
//     re-uploads and what it deletes is decided by run order;
//   - the clean target is inside the sync target: the clean deletes files
//     the sync uploaded and still lists in its manifest, and a manifest-based
//     sync never re-uploads an unchanged file, so they stay missing until
//     their local content changes.
//
// A clean deployment listed after any other deployment whose target equals or
// lies inside the clean target (issue #316). Deployments run in the order they
// are listed, so the clean wipes what the earlier one just uploaded, and the
// job summary still counts that upload. Listing the clean first is the
// legitimate "clean the base, then add the rest" order and stays silent. An
// earlier sync is already covered by the first family, so it is not warned
// about twice. An earlier deployment into exactly the clean target can only
// ever be wasted work; it is still a warning rather than a refusal, because
// the run itself does what the configuration says.
func (c *Config) TargetOverlapWarnings() []string {
	var warnings []string
	for _, pair := range c.Uploads {
		for _, other := range c.Uploads {
			if pair.Name == other.Name && pair.Remote == other.Remote {
				continue
			}
			if effectiveStrategy(pair) != StrategySync || effectiveStrategy(other) != StrategyClean {
				continue
			}
			syncTarget, cleanTarget := foldDriveSpelling(NormalizeRemote(pair.Remote)), foldDriveSpelling(NormalizeRemote(other.Remote))
			switch {
			case syncTarget == cleanTarget || isUnder(syncTarget, cleanTarget):
				warnings = append(warnings, fmt.Sprintf("deployments %q (sync into %q) and %q (clean over %q) overlap: the clean deletes the sync manifest along with the files it lists, so what the sync keeps is decided by run order",
					pair.Label(), syncTarget, other.Label(), cleanTarget))
			case isUnder(cleanTarget, syncTarget):
				warnings = append(warnings, fmt.Sprintf("deployment %q runs 'mode: clean' over %q, inside the sync target %q of deployment %q: the clean deletes files the sync uploaded and still lists in its manifest, and a manifest-based sync never re-uploads an unchanged file, so they stay missing until their local content changes",
					other.Label(), cleanTarget, syncTarget, pair.Label()))
			}
		}
	}
	for i, later := range c.Uploads {
		if effectiveStrategy(later) != StrategyClean {
			continue
		}
		cleanTarget := foldDriveSpelling(NormalizeRemote(later.Remote))
		for _, earlier := range c.Uploads[:i] {
			if effectiveStrategy(earlier) == StrategySync {
				continue
			}
			target := foldDriveSpelling(NormalizeRemote(earlier.Remote))
			if !isUnder(target, cleanTarget) {
				continue
			}
			warnings = append(warnings, fmt.Sprintf("deployment %q runs 'mode: clean' over %q after deployment %q uploaded into %q: deployments run in the order they are listed, so the clean removes %q's files again although the run reports them as uploaded; list %q after %q to keep them",
				later.Label(), cleanTarget, earlier.Label(), target, earlier.Label(), earlier.Label(), later.Label()))
		}
	}
	return warnings
}

// effectiveStrategy mirrors uploader.effectiveStrategy for the two checks
// above: an empty strategy means the v3 default, overlay.
func effectiveStrategy(pair UploadPair) Strategy {
	if pair.Strategy != "" {
		return pair.Strategy
	}
	return StrategyOverlay
}

// isUnder reports whether sub is dir itself or inside it. The root "/" and the
// empty string never contain anything here: the delete guard refuses them as
// clean targets before any of this matters.
func isUnder(sub, dir string) bool {
	return dir != "" && dir != "/" && strings.HasPrefix(sub, dir) && (len(sub) == len(dir) || sub[len(dir)] == '/')
}
