package uploader

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/internal/metrics"
)

// keepaliveInterval is how often sendKeepalives pings the connection. It is
// deliberately not configurable: it's cheap, harmless to send more often than
// strictly needed, and there's no evidence yet that any user needs a
// different value.
const keepaliveInterval = 30 * time.Second

// sendKeepalives periodically sends an SSH keepalive request on every live
// connection until ctx is canceled. This keeps long or idle-looking transfers
// alive across NAT gateways and firewalls that drop idle TCP connections, and
// answers sshd's own ClientAliveInterval probes so the server doesn't
// disconnect us first. clients is a getter (not a fixed slice) so one loop
// follows the session across reconnects and picks up connections the pool
// opens later; interval is a parameter so tests can drive it with a short tick
// instead of waiting 30s.
func sendKeepalives(ctx context.Context, clients func() []*ssh.Client, interval time.Duration) {
	keepaliveLoop(ctx, func() []keepaliveSender {
		live := clients()
		senders := make([]keepaliveSender, len(live))
		for i, client := range live {
			senders[i] = client
		}
		return senders
	}, interval)
}

type keepaliveSender interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
}

// keepaliveLoop decouples every connection from every other one. A keepalive
// is advisory and does not need a reply; sending concurrently means a wedged
// transport cannot prevent healthy pool members from being pinged. At most one
// request per connection may be in flight, which also bounds blocked workers.
func keepaliveLoop(ctx context.Context, clients func() []keepaliveSender, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	done := make(chan keepaliveSender)
	inFlight := make(map[keepaliveSender]struct{})
	for {
		select {
		case <-ctx.Done():
			return
		case client := <-done:
			delete(inFlight, client)
		case <-t.C:
			for _, client := range clients() {
				if _, busy := inFlight[client]; busy {
					continue
				}
				inFlight[client] = struct{}{}
				go func(client keepaliveSender) {
					_, _, _ = client.SendRequest("keepalive@openssh.com", false, nil)
					select {
					case done <- client:
					case <-ctx.Done():
					}
				}(client)
			}
		}
	}
}

// hopNames holds the user-facing option names of one hop's host key knobs,
// so warnings and errors point at what the user actually writes: inline
// input names for the primary hop in inline mode, config-file paths in
// config mode, and connection.proxy.* paths for the jump host (which only
// exists in config mode).
type hopNames struct {
	hostKey    string
	knownHosts string
	allowAny   string
	privateKey string
}

// hop carries the connection parameters of one SSH hop: the primary server,
// or the optional jump host in front of it.
type hop struct {
	addr            string
	user            string
	password        string
	privateKey      string
	passphrase      string
	fingerprints    []string
	knownHosts      string
	allowAnyHostKey bool
	algorithms      config.SSHAlgorithms
	names           hopNames
}

// clientConfig builds the ssh.ClientConfig for this hop, including its own
// host key verification.
func (h hop) clientConfig(timeout time.Duration, log Logger) (*ssh.ClientConfig, error) {
	// Auth and host key setup errors are local configuration problems, never
	// fixed by dialing again; tag them so the connect retry loop fails fast.
	auth, err := authMethods(h)
	if err != nil {
		return nil, permanentError{err}
	}
	cb, pinned, err := hostKeyCallback(h, log)
	if err != nil {
		return nil, permanentError{err}
	}
	client := &ssh.ClientConfig{
		User:            h.user,
		Auth:            auth,
		HostKeyCallback: cb,
		Timeout:         timeout,
	}
	applySSHAlgorithms(client, h.algorithms)
	// An explicit algorithms.host_key_algorithms list stays authoritative;
	// only without one do the known-hosts lines pick the types to offer (see
	// pinnedHostKeyAlgorithms).
	if client.HostKeyAlgorithms == nil && len(pinned) > 0 {
		client.HostKeyAlgorithms = pinned
	}
	return client, nil
}

// applySSHAlgorithms keeps x/crypto/ssh's defaults for every category the
// user did not mention. A mentioned category starts with every supported safe
// algorithm, in library preference order, and appends the requested values.
// The parser has already rejected unknown names and recorded insecure ones.
func applySSHAlgorithms(client *ssh.ClientConfig, additions config.SSHAlgorithms) {
	supported := ssh.SupportedAlgorithms()
	if len(additions.KeyExchanges) > 0 {
		client.KeyExchanges = appendAlgorithms(supported.KeyExchanges, additions.KeyExchanges)
	}
	if len(additions.Ciphers) > 0 {
		client.Ciphers = appendAlgorithms(supported.Ciphers, additions.Ciphers)
	}
	if len(additions.MACs) > 0 {
		client.MACs = appendAlgorithms(supported.MACs, additions.MACs)
	}
	if len(additions.HostKeyAlgorithms) > 0 {
		client.HostKeyAlgorithms = appendAlgorithms(supported.HostKeys, additions.HostKeyAlgorithms)
	}
}

func appendAlgorithms(base, additions []string) []string {
	out := append([]string(nil), base...)
	for _, addition := range additions {
		found := false
		for _, existing := range out {
			if existing == addition {
				found = true
				break
			}
		}
		if !found {
			out = append(out, addition)
		}
	}
	return out
}

// targetHop maps the primary connection settings onto a hop.
func targetHop(cfg *config.Config) hop {
	names := hopNames{hostKey: "host-key", knownHosts: "known-hosts", allowAny: "allow-any-host-key", privateKey: "private-key"}
	if cfg.ConfigPath != "" {
		names = hopNames{hostKey: "connection.host_key", knownHosts: "connection.known_hosts",
			allowAny: "connection.allow_any_host_key", privateKey: "private-key"}
	}
	return hop{
		addr:            net.JoinHostPort(cfg.Server, fmt.Sprintf("%d", cfg.Port)),
		user:            cfg.Username,
		password:        cfg.Password,
		privateKey:      cfg.PrivateKey,
		passphrase:      cfg.Passphrase,
		fingerprints:    cfg.HostKeyFingerprints,
		knownHosts:      cfg.KnownHosts,
		allowAnyHostKey: cfg.AllowAnyHostKey,
		algorithms:      cfg.Algorithms,
		names:           names,
	}
}

// jumpHop maps the connection.proxy settings onto a hop.
func jumpHop(p *config.Proxy, algorithms config.SSHAlgorithms) hop {
	return hop{
		addr:            net.JoinHostPort(p.Server, fmt.Sprintf("%d", p.Port)),
		user:            p.Username,
		password:        p.Password,
		privateKey:      p.PrivateKey,
		passphrase:      p.Passphrase,
		fingerprints:    p.HostKeyFingerprints,
		knownHosts:      p.KnownHosts,
		allowAnyHostKey: p.AllowAnyHostKey,
		algorithms:      algorithms,
		names: hopNames{hostKey: "connection.proxy.host_key", knownHosts: "connection.proxy.known_hosts",
			allowAny: "connection.proxy.allow_any_host_key", privateKey: "proxy-private-key"},
	}
}

// logHostKeyStatus reports one hop's successful verification. The unverified
// case already warned in hostKeyCallback; this line is the positive signal
// the compact default log promises ("Host key verified").
func logHostKeyStatus(h hop, log Logger) {
	if len(h.fingerprints) > 0 || h.knownHosts != "" {
		log.Infof("host key of %s verified against the pinned key(s)", h.addr)
	}
}

// connect dials the server, optionally through the configured jump host, and
// opens an SFTP session on top of SSH. It is where the transport is chosen:
// everything above it works on the returned remoteFS (see remotefs.go). The
// returned cleanup function closes the jump-host transport (it is a no-op for
// direct connections) and must be called after the SSH client is closed.
// requests is the resolved advanced.request_concurrency: pkg/sftp fixes it
// when the client is created, which is why it is a parameter here rather than
// read off the config (see internal/uploader/tuning.go).
func connect(cfg *config.Config, requests int, log Logger) (*ssh.Client, remoteFS, func(), error) {
	noop := func() {}
	target := targetHop(cfg)
	targetConfig, err := target.clientConfig(cfg.Timeout, log)
	if err != nil {
		return nil, nil, noop, err
	}

	var sshClient *ssh.Client
	cleanup := noop
	if cfg.Proxy == nil {
		log.Infof("connecting to %s as %s ...", target.addr, target.user)
		sshClient, err = dialSSH(target.addr, targetConfig)
		if err != nil {
			return nil, nil, noop, fmt.Errorf("connecting to %s: %w", target.addr, err)
		}
		logHostKeyStatus(target, log)
	} else {
		sshClient, cleanup, err = dialViaJump(cfg, target.addr, targetConfig, log)
		if err != nil {
			return nil, nil, noop, err
		}
	}

	// NewClient waits for the server's SSH_FXP_VERSION, which a dead or
	// tarpitted server never sends; it gets the same bound as the handshake
	// (issue #277). Closing the SSH client fails that wait, and the timer is
	// disarmed the moment the wait is over.
	disarm := armConnectDeadline(cfg.Timeout, func() { sshClient.Close() })
	sftpClient, err := sftp.NewClient(sshClient,
		sftp.UseConcurrentWrites(true),
		sftp.MaxConcurrentRequestsPerFile(requests),
	)
	disarm()
	if err != nil {
		sshClient.Close()
		cleanup()
		return nil, nil, noop, fmt.Errorf("opening SFTP session: %w", err)
	}
	return sshClient, sftpFS{sftpClient}, cleanup, nil
}

// dialSSH opens one SSH connection: TCP dial plus handshake, the same pair
// ssh.Dial performs. A benchmark run (metrics enabled) additionally gets the
// transport wrapped in a byte counter, which is the only way to see what the
// SSH framing adds on top of the payload; a normal run must not have that
// wrapper in every production transfer, so it stays unwrapped.
func dialSSH(addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	// Both paths below mirror ssh.Dial, split open here so the handshake can
	// run under the config's own timeout. ssh.Dial applies ClientConfig.Timeout
	// to the TCP dial alone, and a server that accepts and then goes silent (an
	// overloaded host, a firewall that completes the TCP handshake and drops
	// the rest, a tarpit in front of port 22) would hang NewClientConn forever:
	// the version exchange, key exchange and authentication have no deadline of
	// their own (issue #277). The deadline covers the handshake only; it is
	// cleared again below, since a deadline left on the connection would abort
	// every later transfer (the same shape internal/linkprobe works around).
	c, err := net.DialTimeout("tcp", addr, cfg.Timeout)
	if err != nil {
		return nil, err
	}
	if cfg.Timeout > 0 {
		_ = c.SetDeadline(time.Now().Add(cfg.Timeout))
	}
	var transport net.Conn = c
	if metrics.Enabled() {
		transport = metrics.CountConn(c)
	}
	ncc, chans, reqs, err := ssh.NewClientConn(transport, addr, cfg)
	if cfg.Timeout > 0 {
		_ = c.SetDeadline(time.Time{})
	}
	if err != nil {
		c.Close()
		return nil, explainAuthFailure(err, cfg.User)
	}
	return ssh.NewClient(ncc, chans, reqs), nil
}

// dialViaJump connects to the jump host with its own auth and host key
// verification, opens a TCP tunnel to the target through it, and runs the
// target's SSH handshake (with the target's own host key verification) over
// that tunnel. The returned cleanup closes the jump transport.
func dialViaJump(cfg *config.Config, targetAddr string, targetConfig *ssh.ClientConfig, log Logger) (*ssh.Client, func(), error) {
	jump := jumpHop(cfg.Proxy, cfg.Algorithms)
	jumpConfig, err := jump.clientConfig(cfg.Timeout, log)
	if err != nil {
		return nil, nil, err
	}
	log.Infof("connecting to jump host %s as %s ...", jump.addr, jump.user)
	jumpClient, err := dialSSH(jump.addr, jumpConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("connecting to jump host %s: %w", jump.addr, err)
	}
	logHostKeyStatus(jump, log)
	log.Infof("connecting to %s as %s through the jump host ...", targetAddr, targetConfig.User)
	// The tunnel's net.Conn is an SSH channel, which does not support
	// deadlines ("ssh: tcpChan: deadline not supported"), so the socket
	// deadline dialSSH uses is not available here. A timer that closes the
	// jump client is the only bound: closing it tears down the tunnel's
	// channel, which fails the dial and the handshake over it (issue #277).
	disarm := armConnectDeadline(cfg.Timeout, func() { jumpClient.Close() })
	conn, err := jumpClient.Dial("tcp", targetAddr)
	if err != nil {
		disarm()
		jumpClient.Close()
		return nil, nil, fmt.Errorf("dialing %s through jump host %s: %w", targetAddr, jump.addr, err)
	}
	ncc, chans, reqs, err := ssh.NewClientConn(conn, targetAddr, targetConfig)
	// Disarmed the moment the wait is over, not deferred: a timer left armed
	// past a successful handshake would close a healthy tunnel later, for no
	// reason. If it fires exactly as one of these calls completes, the client
	// is dead on arrival, which reads as a connection failure on first use and
	// takes the normal retry path.
	disarm()
	if err != nil {
		conn.Close()
		jumpClient.Close()
		return nil, nil, fmt.Errorf("connecting to %s through jump host %s: %w", targetAddr, jump.addr, explainAuthFailure(err, targetConfig.User))
	}
	logHostKeyStatus(targetHop(cfg), log)
	return ssh.NewClient(ncc, chans, reqs), func() { jumpClient.Close() }, nil
}

// kbdInteractiveRefused is what x/crypto/ssh reports when the server answers
// a keyboard-interactive request with SSH_MSG_USERAUTH_FAILURE (51) before
// sending any SSH_MSG_USERAUTH_INFO_REQUEST (60). RFC 4256 allows that answer,
// and Windows OpenSSH gives it whenever it lists keyboard-interactive but
// cannot run it. x/crypto treats it as a protocol error instead of a failed
// method, so it aborts authentication with this string rather than the usual
// "ssh: unable to authenticate".
const kbdInteractiveRefused = "ssh: unexpected message type 51 (expected 60)"

// explainAuthFailure turns kbdInteractiveRefused into the authentication
// failure it is. keyboard-interactive is the last method authMethods offers,
// so reaching it means every earlier method (the key, the password) was
// already refused. Left alone, a mistyped password against Windows OpenSSH
// read as an unexplained protocol error, and isRetryableConnect, which only
// knows x/crypto's own wording, retried it through the whole reconnect budget
// with backoff. The result is a permanentError that keeps the "unable to
// authenticate" wording every other path uses, with x/crypto's text at the end.
func explainAuthFailure(err error, user string) error {
	if err == nil || !strings.Contains(err.Error(), kbdInteractiveRefused) {
		return err
	}
	return permanentError{fmt.Errorf("ssh: unable to authenticate as %q: the server refused every method offered (check the password or key; keyboard-interactive was refused outright, which x/crypto reports as %q)", user, kbdInteractiveRefused)}
}

func authMethods(h hop) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if key := strings.TrimSpace(h.privateKey); key != "" {
		var signer ssh.Signer
		var err error
		if h.passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key+"\n"), []byte(h.passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(key + "\n"))
		}
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", h.names.privateKey, err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if h.password != "" {
		methods = append(methods, ssh.Password(h.password))
		methods = append(methods, ssh.KeyboardInteractive(passwordChallenge(h.password)))
	}
	return methods, nil
}

// passwordChallenge covers servers that disable the SSH "password" method
// but ask for the same password through keyboard-interactive. A single round
// may include visible informational questions; those receive an empty answer
// so a secret is never echoed. A second secret round is genuine interactive
// authentication (commonly a TOTP prompt), which an unattended action cannot
// satisfy safely.
func passwordChallenge(password string) ssh.KeyboardInteractiveChallenge {
	answeredSecret := false
	return func(_ string, _ string, questions []string, echos []bool) ([]string, error) {
		if len(questions) != len(echos) {
			return nil, fmt.Errorf("keyboard-interactive authentication returned %d questions and %d echo flags", len(questions), len(echos))
		}

		answers := make([]string, len(questions))
		secretQuestions := 0
		for _, echo := range echos {
			if !echo {
				secretQuestions++
			}
		}
		if secretQuestions == 0 {
			return answers, nil
		}
		if answeredSecret || secretQuestions > 1 {
			return nil, fmt.Errorf("server requested additional keyboard-interactive secrets; unattended easySFTP supports one password prompt only")
		}
		for i, echo := range echos {
			if !echo {
				answers[i] = password
			}
		}
		answeredSecret = true
		return answers, nil
	}
}

// armConnectDeadline arranges for kill to run after timeout and returns the
// disarm function. A timeout of zero (the documented no-timeout escape hatch
// for advanced.timeout) arms nothing and disarms nothing.
func armConnectDeadline(timeout time.Duration, kill func()) func() {
	if timeout <= 0 {
		return func() {}
	}
	t := time.AfterFunc(timeout, kill)
	return func() { t.Stop() }
}
