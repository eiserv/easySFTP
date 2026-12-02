# Troubleshooting & FAQ

Common errors, what they mean and how to fix them. If your problem is not
listed, [open an issue](https://github.com/eiserv/easySFTP/issues), ideally
with the log of a `dry-run: true` run.

Ports, chrooted paths and "SSH has to be enabled first" are usually not
errors but provider quirks: see [Provider notes](providers.md), which also
explains how to find your own port, path and host key in three commands, and
lists [what easySFTP needs from a server](providers.md#what-easysftp-needs-from-a-server)
if yours is not OpenSSH.

## Action startup problems

### `the '<x>' input was ... in easySFTP v3`

You are passing a v2 input that was renamed or moved in v3 (e.g. `server`,
`uploads`, `strategy`, `ignore`, `host-key-fingerprint`, `config-file`, or an
advanced/proxy input). The error names the v3 replacement; the full mapping is
in the [migration guide](migration-v3.md).

### The build takes longer than expected on `@main` or a commit SHA

The build mode is chosen automatically from the action ref. Release tags
(`@v3`, `@v3.0`, `@v3.0.0`) and the exact release commit SHA download the
verified prebuilt binary; every other ref (`@main`, other commit SHAs, local
`uses: ./`) builds from source, which installs Go first. This is intended: it
avoids silently running the last published binary for newer source code. There
is no `build-mode` input in v3; setting it fails with a migration hint.

The source build keeps no Go module cache between runs, so every run pays the
full build. It also leaves easySFTP's Go version on `PATH` (and in `GOROOT`)
for the rest of the job: if a later step needs your own Go version, set it up
again after the deploy step, or pin a release tag to skip the build.

### `SHA-256 mismatch` or `checksums.txt has no SHA-256 entry`

The release is incomplete or an asset does not match its published checksum.
The binary is not executed. Retry after the maintainer repairs the exact
release; do not bypass checksum verification.

## Connection problems

### `ssh: handshake failed: no common algorithm ...`

The server and easySFTP could not agree on a key exchange, cipher, MAC, or
host-key signature algorithm. This commonly means the server offers only an
obsolete algorithm. Upgrading the SSH server is the safest fix. When that is
not possible, config mode has an explicit additive escape hatch:

```yaml
connection:
  algorithms:
    key_exchanges: [diffie-hellman-group1-sha1] # example only
```

The error normally names the missing category and the server's algorithm.
Configure only that category and value. Unknown algorithms are rejected;
algorithms classified as insecure by the bundled SSH library produce a
warning and are listed in the job summary. The same additions are offered to
an optional proxy hop, with modern algorithms retained ahead of them.

### `connecting to <host>:22: dial tcp ...: i/o timeout`

The runner cannot reach the server.

- Check `host` and `port`.
- Many hosters firewall SSH to allowlisted IPs. GitHub-hosted runners use
  [changing IP ranges](https://docs.github.com/en/actions/using-github-hosted-runners/about-github-hosted-runners#ip-addresses),
  so an IP allowlist usually requires a self-hosted runner or a relaxed rule.
- Raise the timeout (`advanced.timeout` in the config file, default 30 s) if
  the server is just slow to accept connections. The timeout covers the whole
  initial connection (TCP dial, SSH handshake, including through a jump host,
  and SFTP session setup), so a stalled handshake fails within it too.

### A large deploy dies partway through with an EOF or "connection lost"

`timeout` only bounds the initial connection, not the whole run. Once
connected, easySFTP sends an SSH keepalive every 30 seconds for the rest of
the run, so idle-looking connections survive NAT gateways/firewalls that
drop them, and the server's own `ClientAliveInterval` probes get answered.
This is automatic and not configurable. If transfers still die mid-run, the
connection itself is being reset (not just idled out); check for a very
short server-side session/idle limit, or a flaky network path.

### `the server would not open more than N SSH connection(s)`

easySFTP sizes its connection pool itself (see [transfer tuning](tuning.md)),
and this host allows fewer connections per account than it asked for. sshd's
`MaxStartups` and the per-account limits of shared hosting are the usual
reasons.

It is a degradation, not a failure: the deploy finishes on the connections it
has, and easySFTP stops asking for more for the rest of the run. If you see it
on every deploy, pin the number your host allows and the warning goes away:

```yaml
advanced:
  connections: 1
```

The other two settings stay adaptive; each one is resolved on its own.

### `connecting to <host>:22: ssh: handshake failed: ... unable to authenticate`

The server rejected the credentials. Windows OpenSSH servers refuse the
keyboard-interactive fallback without asking anything, which older easySFTP
versions reported as `ssh: unexpected message type 51 (expected 60)` and
retried; it is the same rejected password or key.

- Verify the secret names in your workflow match the configured secrets
  (a missing secret silently expands to an empty string).
- A configured password is offered through both SSH password authentication
  and a single hidden keyboard-interactive prompt. Servers that require an
  additional interactive secret such as a TOTP code cannot be used from an
  unattended job; use a deploy key or a dedicated CI account instead.
- Key auth: the key must be in OpenSSH or PEM format. If it is encrypted, set
  `passphrase`. Check that the *public* key is in the server's
  `authorized_keys`.

### `host key mismatch for <host>: got SHA256:..., want one of: ...`

The server presented a key that matches none of your pinned fingerprints.

- First check the key *type* named in the message. A server has one key of
  each type and presents whichever the client asks for, so if you pinned
  only one of its keys (say the Ed25519 one) and the message names another
  type, the server presented a different key of the same server, not an
  impostor: pin that one too, pin all of its keys, or use `known-hosts`,
  which asks the server for exactly the key types you pinned.
- If the server was migrated or its keys rotated, re-run
  `ssh-keyscan <server> | ssh-keygen -lf -` and update the secret.
- If you did **not** expect a key change, stop and investigate. This is
  exactly the man-in-the-middle situation pinning exists for.
- You can pin multiple fingerprints (one per line); the connection is accepted
  if any matches.

### `the identity of <host> cannot be verified: no host-key or known-hosts configured`

New in v3: a run without a pinned host key now fails instead of warning and
connecting anyway. Set `host-key` (SHA256 fingerprints) or `known-hosts`
(`ssh-keyscan` output). To connect without verification anyway (**not
recommended**, allows man-in-the-middle attacks), set `allow-any-host-key:
true`. In the config file the fields are `connection.host_key`,
`connection.known_hosts` and `connection.allow_any_host_key`.

### `host-key must be a SHA256 fingerprint like 'SHA256:...'`

The input reads one fingerprint per line. The output of
`ssh-keyscan <server> | ssh-keygen -lf -` works as-is (each of its lines is
`256 SHA256:... <host> (TYPE)` and only the fingerprint is read); so does a
bare `SHA256:...`. If you see this error anyway, the line is neither of
those:

- `That looks like a known_hosts line; use known-hosts instead`: you pasted
  raw `ssh-keyscan` output. Either move it to the `known-hosts` input, which
  takes it verbatim, or convert it first:
- `That looks like a public key line; convert it first`: you pasted an
  authorized_keys/public key. Run `ssh-keygen -lf <keyfile>` on it and store
  the `SHA256:...` field.
- `MD5 fingerprints are not accepted`: you ran `ssh-keygen -E md5`. Re-run
  with `ssh-keygen -E sha256 -lf` to get the SHA256 form.
- `takes one fingerprint per line`: two fingerprints ended up on one line.
  Store each `SHA256:...` on its own line.

## Upload problems

### `permission denied` while uploading

The SFTP user cannot write to the target directory. Check ownership and
permissions on the server. With chrooted SFTP setups remember that paths are
relative to the chroot: `/upload/...`, not `/home/user/upload/...`.

### Which upload failures easySFTP retries

A failure the server itself reported reads like
`sftp: "Disk quota exceeded" (SSH_FX_FAILURE)`. The quoted text is the server's
own explanation and is usually the only part worth reading; the `SSH_FX_*` name
after it is the protocol status code it sent, which decides whether easySFTP
tries again.

Codes that can only ever come back the same way fail the file immediately,
whatever `retries` is set to: `SSH_FX_NO_SUCH_FILE` and
`SSH_FX_PERMISSION_DENIED` (which reach you as `file does not exist` and
`permission denied`), plus `SSH_FX_OP_UNSUPPORTED` and `SSH_FX_BAD_MESSAGE`,
whose failures add `retrying would not have helped` so the skipped retries are
not a mystery.

`SSH_FX_FAILURE` is retried, because it is a catch-all: servers use it both for
permanent conditions (a disk quota, a full or read-only filesystem, a path
length limit) and for transient ones, and only the message text tells them
apart. easySFTP does not guess from that text, so a quota-exceeded deploy pays
the retry backoff for the files it has in flight when the quota runs out
(remaining files are not started once one fails). If you already know the cause
is permanent, `advanced.retries: 0` in the config file makes such a run fail
immediately.

### Site deploys "successfully" but returns 403s, or files land with the wrong owner-readable bits

Directories created by the run get whatever the server's umask produces, and
uploaded files mirror their local permission bits. On shared hosting where the
web server runs as a different user than your SFTP account, that default can
produce directories the web server can't read. Force a known-good permission
with the `dir-mode` and `file-mode` inputs:

```yaml
    dir-mode: "0755"
    file-mode: "0644"
```

In config mode the same settings are `permissions.directories` and
`permissions.files`. Both are best-effort; see
[configuration.md](configuration.md#permissions-inline-mode).

Deploying from a **Windows runner** makes this more likely: Windows has no
POSIX permission bits, so the mirrored local mode is `0666` for every writable
file (`0444` for read-only ones), and your files land world-writable. Setting
`file-mode` explicitly is the fix, and is worth doing even when the deploy
appears to work.

### `replacing "<path>": ...` or leftover `.easysftp-tmp` files

easySFTP uploads to a temporary sibling file (named `<path>.easysftp-tmp.<n>`)
and renames it over the target. On a server supporting the
`posix-rename@openssh.com` extension that rename is atomic. Without it, the
live file is first moved aside to `<path>.easysftp-tmp.bak`, the upload is
renamed into place, and the backup is removed; if the rename fails, the backup
is put back, so a failed publish never costs you the file it was replacing.
A hard kill mid-upload (a cancelled workflow past its grace period, a job
timeout, a reclaimed runner) can leave either file behind. A
`.easysftp-tmp.<n>` file is always safe to delete manually. A
`.easysftp-tmp.bak` file is safe to delete only while `<path>` itself exists;
if `<path>` is missing, the backup is your live file, so rename it back
instead (the next deploy does that for you).

If **every** overwrite fails this way while new files upload fine, the server
is refusing the rename rather than lacking the extension: easySFTP only falls
back to the move-aside path on a server that does not offer atomic rename, and
never removes a live file to retry a rename the server has already declined. Check
write permissions on the existing target files and any policy on the server
that forbids replacing them. See
[what easySFTP needs from a server](providers.md#what-easysftp-needs-from-a-server).

Later deploys clean these up automatically: before uploading, an `overlay`
or `sync` run sweeps every directory of the deployment's planned tree, plus
the deployment's target directory itself, and removes temp files older than
an hour (logged
as `removed stale temporary file ...`). The one exception is a
`*.easysftp-tmp.bak` whose original name is missing: that is a live file an
interrupted run had moved aside, and it is renamed back instead (logged as a
warning, `restored <path> from ...`). Nothing above the target directory
is ever listed or touched. The age margin keeps the sweep from deleting a
concurrently running deploy's in-progress upload. A `clean` run does not
sweep: it removes every file in the target before uploading, temp files
included. The sweep intentionally runs in `overlay` too, and is on by
default: even though
overlay never deletes your files, the sweep only ever removes the action's
own `*.easysftp-tmp` / `*.easysftp-tmp.<n>` / `*.easysftp-tmp.bak` debris,
never a file it did not name itself. A real file of yours that happens to carry such a name is part
of the deployment and is therefore never swept, in `sync` too, where it is
protected even on runs that leave it unchanged. An orphan in a directory
that is no longer part of any deployment's planned tree stays until it is
again, or until you delete it manually. If the target is a
public web root, also add a deny rule for these names next to the manifest
rule; see [security.md](security.md#temporary-upload-files-in-web-roots).

### Ignored files are uploaded anyway / patterns don't match

- Patterns match against the path **relative to the local root of each
  deployment**, not the repository root.
- Directory patterns need a trailing slash (`node_modules/`), just like
  gitignore.
- Test your patterns cheaply with `dry-run: true`.
- A pattern the matcher cannot parse (an unterminated `[...]` class, a lone
  trailing backslash) fails the run with the line named; it is never dropped
  silently.
- The matcher is pinned against real git by a differential test, and its rules
  are listed under [Exclude patterns](configuration.md#exclude-patterns) in
  the configuration reference.

### Symlinks are missing on the server

Symlinks, sockets and other non-regular files are skipped by design. SFTP
uploads regular file content. If your build output contains symlinks (e.g.
pnpm's `node_modules`), upload a bundled/dereferenced build instead.

That applies to entries *inside* the source tree. A `source` that is itself
a symlink to a directory (a nix `result`, a `bazel-bin`, or a Windows
junction) is followed and the directory it points at is uploaded. A
junction whose target cannot be resolved fails the run with an explicit
error instead of reporting a green, empty deployment.

When a deployment has any non-regular files, the log shows one aggregated
warning per deployment (not one per file), e.g.:

```
::warning::skipped 37 non-regular file(s) (symlinks, sockets, …) under ./dist/: SFTP uploads regular files only
```

No warning is logged when there is nothing to skip.

## Strategy questions

### `sync` did not delete a file I removed locally

`sync` only deletes files listed in its manifest: files it uploaded itself.
Files that were already on the server before your first sync are never
touched. Run `mode: clean` once for a fresh start, then continue with
`sync`. See [deployment modes](strategies.md#sync).

### What is `.easysftp-manifest.json` on my server?

The [sync manifest](strategies.md#sync): the list of files (with content
hashes) the last sync uploaded. Leave it in place. Without it, the next sync
re-uploads everything and deletes nothing. It is excluded from uploads and
never deleted by `sync` itself.

### `cannot turn the directory "<path>" into the file the plan uploads`

A path that was a directory on the server is now a single file in your build,
and the directory still holds files easySFTP did not upload. `sync` removed
what it owned and then refused to remove the rest, because the manifest only
ever lists files this deployment uploaded.

Delete the remaining files on the server yourself, or run `mode: clean` once
to take the whole directory out, then continue with `sync`. The bare
`is a directory` from the rename is gone: this message names what is in the
way and what to do.

### `refusing a destructive mode on remote root`

`sync` and `clean` refuse a remote target that resolves to `/`, `.`, `~` or
the empty string, and one that climbs above the directory the session starts
in (`..`, `../..`, `dist/../..`). Deploy into a specific subdirectory instead.

If you did not write `..` anywhere, check how the target is built: an
expression such as `${{ inputs.dir }}/..` lands here when `inputs.dir` is
empty, and so does a path whose last component was stripped by a shell.

This guard cannot be disabled; see
[delete guards](strategies.md#delete-guards).

### `refusing to delete N remote entries: exceeds safety.max_deletes`

Your run would remove more remote entries than `safety.max_deletes` allows.
Inspect the plan with `dry-run: true`; if the deletions are intended, raise
(or remove) the limit in the config file.

Two things count towards the limit that its name does not spell out:
**directories** as well as files, and **every deployment of the run**, not
each one on its own. A variant of the message that says "N more remote
entries: M were already deleted earlier in this run" is the second case: an
earlier deployment used part of the budget.

A `sync` type change (a directory becoming a file) can also hit the limit
after the files are gone: `refusing to remove the emptied directory
"<path>"` names a directory the run must take out to let the upload through,
which the earlier reservation could not count because its turn only came
once the stale files inside it were deleted.

## Configuration errors

### `when 'config' is set, all non-secret settings come from the config file`

You set `config` and also an inline connection/deployment input (like `host`,
`source`, `target`, `mode` or `exclude`). v3 has no mixed mode: remove the
inline input, or drop `config` and configure everything inline. Only
credentials, `dry-run` and `log-level` may be combined with `config`.

### `easySFTP could not determine what to deploy`

Inline mode needs both `source` and `target`. Add them, or switch to a config
file (`config`) for multiple deployments; the error spells out both fixes.

### `unknown option "<x>" at "<path>"; did you mean "<y>"?`

The config file rejects unknown keys instead of silently ignoring them,
usually a typo. The error gives the location and, when close enough, a
suggestion. Enable [editor validation](configuration.md#validation) via the
JSON Schema to catch these while typing.

### `'version' must be 3` / a v1 config file is rejected

v3 changed the config file format (named deployments, connection in the file).
Convert your `version: 1` file following the
[migration guide](migration-v3.md#migrating-a-v1-config-file).

### `mode "sync" requires a directory, but local path ... is a single file`

`sync` and `clean` reconcile a directory tree; for single files use `overlay`
(the default).

### `deployments "<a>" and "<b>" both run 'mode: sync' into target "<t>"`

Two deployments in `sync` mode share one target. The sync manifest is named
by the run-wide `sync.manifest` setting and lives in the target, so both
deployments read and write the same manifest and delete each other's files
in a run that finishes green. To deploy several sources into one place,
merge them into one directory in the build step and sync that, or give each
deployment its own subdirectory of the target (both stay plain `sync`
deployments). See [strategies](strategies.md#sync).
