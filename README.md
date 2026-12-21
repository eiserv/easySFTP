# easySFTP

**SFTP deploys for GitHub Actions, with pinned host keys, atomic uploads and rsync-like modes.**

[![CI](https://github.com/eiserv/easySFTP/actions/workflows/ci.yml/badge.svg)](https://github.com/eiserv/easySFTP/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/eiserv/easySFTP?sort=semver)](https://github.com/eiserv/easySFTP/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/eiserv/easySFTP)](go.mod)
[![Runners](https://img.shields.io/badge/runners-Linux%20%7C%20macOS%20%7C%20Windows-informational)](#features)
[![Conventional Commits](https://img.shields.io/badge/Conventional%20Commits-1.0.0-informational)](https://www.conventionalcommits.org)
[![Docs](https://img.shields.io/badge/docs-eiserv.github.io%2FeasySFTP-blue)](https://eiserv.github.io/easySFTP/)
[![License](https://img.shields.io/github/license/eiserv/easySFTP)](LICENSE)

## Contents

- [Quick start](#quick-start)
- [Features](#features)
- [Inputs and outputs](#inputs-and-outputs)
- [Deployment modes](#deployment-modes)
- [Config file](#config-file)
- [Security](#security)
- [Versioning](#versioning)
- [Documentation](#documentation)
- [Go packages](#go-packages)
- [Contributing](#contributing)
- [License](#license)

## Quick start

Store the credentials and the server's host key as repository secrets, then
add one step:

```yaml
- name: Deploy
  uses: eiserv/easySFTP@v3
  with:
    host: sftp.example.com
    username: ${{ secrets.SFTP_USERNAME }}
    password: ${{ secrets.SFTP_PASSWORD }}
    host-key: ${{ secrets.SFTP_HOST_KEY }}
    source: dist
    target: /var/www/html
```

Obtain the host key fingerprints once and store the output as
`SFTP_HOST_KEY`:

```sh
ssh-keyscan sftp.example.com | ssh-keygen -lf -
```

A deploy without a pinned host key fails instead of trusting an unverified
server. `allow-any-host-key: true` opts out, at the cost of exposing the
connection to man-in-the-middle attacks.

## Features

- **Verified connections.** Pinned `SHA256` fingerprints or a `known_hosts`
  file; password, key or key-with-passphrase authentication; proxy and bastion
  hosts.
- **Safe writes.** Each file is uploaded to a temporary name and renamed into
  place, so a reader never sees a partial file.
- **Three deployment modes.** `overlay`, manifest-based `sync` and `clean`,
  with delete guards and a dry run for all of them.
- **Adaptive transfers.** Connection count, parallel files and request
  pipelining are derived per deployment from the workload and the measured
  link. Every value can be overridden. See [transfer tuning](docs/tuning.md).
- **Runs anywhere.** A static binary on Linux, macOS and Windows runners. No
  Node.js, Python or Docker required.
- **Verified releases.** Release tags download a prebuilt binary whose
  SHA-256 digest is checked before it runs.
- **Observable.** Step outputs, a job summary and annotations; partial
  progress is reported when a transfer fails midway.

How this compares to other SFTP actions: [docs/comparison.md](docs/comparison.md).

## Inputs and outputs

| Input | Default | Description |
|---|---|---|
| `host`, `port`, `username` | `22` for `port` | Server address and account. |
| `password`, `private-key`, `passphrase` | | Authentication; at least one of password or key. Use secrets. |
| `host-key`, `known-hosts` | | Host key pinning. Required unless `allow-any-host-key` is set. |
| `source`, `target` | | Local path to upload and its remote destination. |
| `mode` | `overlay` | `overlay`, `sync` or `clean`. |
| `exclude` | | Gitignore-style patterns, one per line. |
| `config` | | Path to a YAML config file; replaces the inline connection and deployment inputs. |
| `dry-run` | `false` | Report what would change without changing anything. |
| `log-level` | `normal` | `normal`, `verbose` or `debug`. |

Outputs: `files-uploaded`, `files-deleted`, `dirs-deleted`, `files-skipped`,
`bytes-uploaded` and `duration-ms`.

The complete reference is in [docs/configuration.md](docs/configuration.md).

## Deployment modes

| Mode | Uploads | Deletes | Use for |
|---|---|---|---|
| `overlay` (default) | all files | nothing | adding and updating files, leaving the rest in place |
| `sync` | new and changed files | files a previous sync uploaded that no longer exist locally | keeping the target an exact mirror of the build |
| `clean` | all files | everything in the target first | a guaranteed fresh deploy |

`sync` skips unchanged files by content hash and only ever deletes files it
uploaded itself. Destructive modes are protected by
[delete guards](docs/strategies.md#delete-guards): the remote root is always
refused, and `max_deletes` caps how many entries a run may remove.

Details: [docs/strategies.md](docs/strategies.md).

## Config file

For multiple targets or advanced settings, point `config` at a YAML file. In
config mode every non-secret setting lives in that file; only credentials,
`dry-run` and `log-level` remain in the workflow, so there is no precedence
between the two to reason about.

```yaml
- uses: eiserv/easySFTP@v3
  with:
    config: .github/easysftp.yml
    private-key: ${{ secrets.SFTP_PRIVATE_KEY }}
```

```yaml
# .github/easysftp.yml
version: 3
connection:
  host: sftp.example.com
  username: deploy
  host_key: |
    SHA256:nThbg6kXUpJWGl7E1IGOCspRomTxdCARLviKw6E5SY8
defaults:
  mode: sync
  exclude:
    - "*.map"
safety:
  max_deletes: 500
deployments:
  website:
    source: dist
    target: /var/www/html
  documentation:
    source: docs/build
    target: /var/www/docs
    mode: clean
```

The file also covers proxy connections, permissions, retries and timeouts,
transfer tuning and the sync manifest. A JSON Schema is bundled for editor
validation; the [example config](docs/easysftp.example.yml) documents every
key. Upgrading from v2: [docs/migration-v3.md](docs/migration-v3.md).

## Security

- Pin the host key. It is required by default since v3.
- Keep credentials in encrypted secrets, prefer key-based authentication, and
  deploy with a least-privilege account.
- For maximum supply-chain assurance, pin the action to a full commit SHA.

The [security guide](docs/security.md) covers key setup, chroot and pinning.
Report vulnerabilities as described in [SECURITY.md](SECURITY.md).

## Versioning

easySFTP follows [Semantic Versioning](https://semver.org).

```yaml
uses: eiserv/easySFTP@v3        # latest 3.x, receives fixes and features
uses: eiserv/easySFTP@v3.9.0    # exact, immutable
```

Release refs download the binary for the version recorded in
`.easysftp-version` from this repository's GitHub Release and verify it
against `checksums.txt` before running it. `v3` and `v3.x` are rolling tags;
exact tags never move. Development refs (`@main`, other commit SHAs, local
`uses: ./`) build from source instead.

Releases and the [changelog](CHANGELOG.md) are generated by Release Please
from Conventional Commits; see [docs/RELEASING.md](docs/RELEASING.md).

## Documentation

| Guide | Contents |
|---|---|
| [Configuration](docs/configuration.md) | Every input and output, exclude patterns, the config file. |
| [Deployment modes](docs/strategies.md) | `overlay`, `sync` and `clean`, the manifest, delete guards, dry runs. |
| [Transfer tuning](docs/tuning.md) | How `auto` picks connections and concurrency, and when to override it. |
| [Examples](docs/examples.md) | Recipes for static sites, mirroring, multi-target deploys and previews. |
| [Security](docs/security.md) | Host key pinning, credentials, least privilege, supply chain. |
| [Provider notes](docs/providers.md) | Host-specific ports, paths and quirks. |
| [Troubleshooting](docs/troubleshooting.md) | Common errors and their fixes. |
| [Benchmarks](benchmarks/README.md) | Stored throughput measurements per release. |

## Go packages

Two packages are maintained as public API and versioned with the action:

| Package | Purpose |
|---|---|
| [`pkg/gha`](pkg/gha) | GitHub Actions workflow commands, step outputs and job summaries with correct escaping. Standard library only. |
| [`pkg/sftptest`](pkg/sftptest) | An in-process SSH/SFTP server for tests, with fault injection for dropped, stalled and refused connections and atypical servers. |

```sh
go get github.com/eiserv/easySFTP/v3/pkg/gha
go get github.com/eiserv/easySFTP/v3/pkg/sftptest
```

Everything under `internal/` may change between releases.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development setup, the test
suite and pull request conventions. Issues labelled
[good first issue](https://github.com/eiserv/easySFTP/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22)
are a good place to start. This project follows a
[Code of Conduct](CODE_OF_CONDUCT.md).

## License

[MIT](LICENSE)
