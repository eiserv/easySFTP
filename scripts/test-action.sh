#!/usr/bin/env bash

set -euo pipefail

repo_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
# shellcheck source=scripts/action-lib.sh
source "$repo_root/scripts/action-lib.sh"

failures=0

expect_failure() {
  local description=$1
  shift
  if "$@" >/dev/null 2>&1; then
    echo "FAIL: $description unexpectedly succeeded" >&2
    failures=$((failures + 1))
  else
    echo "PASS: $description"
  fi
}

expect_equal() {
  local description=$1 expected=$2 actual=$3
  if [[ "$actual" != "$expected" ]]; then
    echo "FAIL: $description: expected '$expected', got '$actual'" >&2
    failures=$((failures + 1))
  else
    echo "PASS: $description"
  fi
}

expect_equal 'major tag detects prebuilt' 'prebuilt' "$(detect_build_mode v1 v1.2.3)"
expect_equal 'minor tag detects prebuilt' 'prebuilt' "$(detect_build_mode v1.2 v1.2.3)"
expect_equal 'exact tag detects prebuilt' 'prebuilt' "$(detect_build_mode v1.2.3 v1.2.3)"
expect_equal 'branch ref detects source' 'source' "$(detect_build_mode main v1.2.3)"
expect_equal 'empty ref detects source' 'source' "$(detect_build_mode '' v1.2.3)"
expect_equal 'mismatched tag detects source' 'source' "$(detect_build_mode v2 v1.2.3)"
release_sha=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
expect_equal 'release commit detects prebuilt' 'prebuilt' "$(detect_build_mode "$release_sha" v1.2.3 "$release_sha")"
expect_equal 'other commit detects source' 'source' "$(detect_build_mode bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb v1.2.3 "$release_sha")"
expect_equal 'commit without resolved release detects source' 'source' "$(detect_build_mode "$release_sha" v1.2.3 '')"

expect_equal 'Linux x64 mapping' 'easysftp_linux_x64' "$(resolve_release_asset Linux X64)"
expect_equal 'Linux arm64 mapping' 'easysftp_linux_arm64' "$(resolve_release_asset Linux ARM64)"
expect_equal 'macOS x64 mapping' 'easysftp_macos_x64' "$(resolve_release_asset macOS X64)"
expect_equal 'macOS arm64 mapping' 'easysftp_macos_arm64' "$(resolve_release_asset macOS ARM64)"
expect_equal 'Windows x64 mapping' 'easysftp_windows_x64.exe' "$(resolve_release_asset Windows X64)"
expect_equal 'Windows arm64 mapping' 'easysftp_windows_arm64.exe' "$(resolve_release_asset Windows ARM64)"
expect_failure 'unsupported OS' resolve_release_asset FreeBSD X64
expect_failure 'unsupported architecture' resolve_release_asset Linux RISCV64

# Credential masking (issue #149). The runner masks secrets.* by itself; these
# cover the values it does not, and the encoding that keeps a multi-line
# credential from ending the workflow command and printing itself in clear.
expect_equal 'masks a plain value' '::add-mask::hunter2' "$(easysftp_add_mask hunter2)"
expect_equal 'escapes a percent sign' '::add-mask::p%25ss' "$(easysftp_add_mask 'p%ss')"
multiline_value=$'two\nlines'
crlf_value=$'two\r\nlines'
expect_equal 'escapes a newline instead of ending the command' '::add-mask::two%0Alines' "$(easysftp_add_mask "$multiline_value")"
expect_equal 'escapes a carriage return' '::add-mask::two%0D%0Alines' "$(easysftp_add_mask "$crlf_value")"
expect_equal 'skips an empty value' '' "$(easysftp_add_mask '')"
expect_equal 'skips a whitespace-only value' '' "$(easysftp_add_mask '  ')"

masked=$(
  EASYSFTP_PASSWORD=direct-pass \
  EASYSFTP_PASSPHRASE=key-pass \
  EASYSFTP_PROXY_PASSWORD=jump-pass \
  EASYSFTP_PROXY_PASSPHRASE=jump-key-pass \
  EASYSFTP_PRIVATE_KEY='-----BEGIN OPENSSH PRIVATE KEY-----' \
    mask_credentials
)
expect_equal 'masks every password and passphrase' \
  '::add-mask::direct-pass
::add-mask::key-pass
::add-mask::jump-pass
::add-mask::jump-key-pass' "$masked"
expect_equal 'leaves private key material unmasked' '' "$(EASYSFTP_PRIVATE_KEY=secret-key mask_credentials)"
expect_equal 'masks nothing when no credential is set' '' "$(mask_credentials)"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/action" "$tmp/assets" "$tmp/bin" "$tmp/runner"
cp "$repo_root/.easysftp-version" "$tmp/action/.easysftp-version"
# The prebuilt launcher rejects a ref that disagrees with .easysftp-version, so the
# ref has to follow the release-please bump instead of being pinned to one release.
release_version=$(read_release_version "$repo_root/.easysftp-version")
printf '#!/usr/bin/env bash\necho prebuilt-ok\n' > "$tmp/assets/easysftp_linux_x64"
chmod +x "$tmp/assets/easysftp_linux_x64"
hash=$(sha256_file "$tmp/assets/easysftp_linux_x64")
printf '%s  %s\n' "$hash" 'easysftp_linux_x64' > "$tmp/assets/checksums.txt"

cat > "$tmp/bin/curl" <<'MOCK_CURL'
#!/usr/bin/env bash
set -euo pipefail
output=''
url=''
saw_connect_timeout=0
saw_max_time=0
saw_retry_max_time=0
while (( $# )); do
  case "$1" in
    --output)
      output=$2
      shift 2
      ;;
    --max-redirs | --retry | --max-filesize)
      shift 2
      ;;
    --connect-timeout)
      saw_connect_timeout=1
      shift 2
      ;;
    --max-time)
      saw_max_time=1
      shift 2
      ;;
    --retry-max-time)
      saw_retry_max_time=1
      shift 2
      ;;
    --proto | --proto-redir)
      shift 2
      ;;
    --location | --fail | --silent | --show-error | --retry-all-errors)
      shift
      ;;
    *)
      url=$1
      shift
      ;;
  esac
done
# Issue #236: curl has no default timeouts, so a release fetch that stalls
# after connecting hangs the step instead of failing it, and the job then
# runs to the workflow timeout (six hours by default). A stalling stub
# server is more machinery than the fix is worth; what can regress is
# someone deleting a flag, and that is what this asserts.
if (( ! saw_connect_timeout || ! saw_max_time || ! saw_retry_max_time )); then
  printf 'mock curl: download_release_file must pass --connect-timeout, --max-time and --retry-max-time (issue #236)\n' >&2
  exit 1
fi
cp "$MOCK_ASSET_DIR/${url##*/}" "$output"
MOCK_CURL
chmod +x "$tmp/bin/curl"

cat > "$tmp/bin/git" <<'MOCK_GIT'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" != 'ls-remote' ]]; then
  exit 2
fi
# Issue #236: the same hang through git. resolve_release_commit runs on
# every SHA-pinned job and talks to github.com with no bound of its own.
if [[ "${GIT_TERMINAL_PROMPT:-}" != '0' ]] ||
  [[ -z "${GIT_HTTP_LOW_SPEED_LIMIT:-}" ]] ||
  [[ -z "${GIT_HTTP_LOW_SPEED_TIME:-}" ]]; then
  printf 'mock git: resolve_release_commit must bound ls-remote with GIT_TERMINAL_PROMPT and the low-speed pair (issue #236)\n' >&2
  exit 1
fi
# Answer with the refs actually asked for (issue #284): resolve_release_commit
# runs for tag refs too now, so the mock has to serve the version the action
# resolves, not only v1.2.3. The direct resolution test below still asks for
# v1.2.3 and still gets it. The peeled commit is fixed so tests can compare
# against $release_sha.
for arg in "$@"; do
  case "$arg" in
    refs/tags/*'^{}')
      printf '%s\t%s\n' \
        'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' "$arg"
      ;;
    refs/tags/*)
      printf '%s\t%s\n' \
        '1111111111111111111111111111111111111111' "$arg"
      ;;
  esac
done
MOCK_GIT
chmod +x "$tmp/bin/git"

output_file="$tmp/prebuilt-output"
PATH="$tmp/bin:$PATH" \
MOCK_ASSET_DIR="$tmp/assets" \
ACTION_PATH="$tmp/action" \
ACTION_REF="$release_version" \
RUNNER_OS=Linux \
RUNNER_ARCH=X64 \
RUNNER_TEMP="$tmp/runner" \
GITHUB_OUTPUT="$output_file" \
  bash "$repo_root/scripts/prepare-action.sh"
prepared_binary=$(sed -n 's/^binary=//p' "$output_file")
prebuilt_result=$("$prepared_binary")
expect_equal 'prebuilt execution' 'prebuilt-ok' "$prebuilt_result"

source_output="$tmp/source-output"
source_action_path="$tmp/action"
source_runner_temp="$tmp/runner"
source_github_output="$source_output"
source_runner_os=Linux
if [[ "${RUNNER_OS:-}" == 'Windows' ]] && command -v cygpath >/dev/null 2>&1; then
  source_action_path=$(cygpath -w "$source_action_path")
  source_runner_temp=$(cygpath -w "$source_runner_temp")
  source_github_output=$(cygpath -w "$source_github_output")
  source_runner_os=Windows
fi
ACTION_PATH="$source_action_path" \
ACTION_REF=main \
RUNNER_OS="$source_runner_os" \
RUNNER_ARCH=X64 \
RUNNER_TEMP="$source_runner_temp" \
GITHUB_OUTPUT="$source_github_output" \
  bash "$repo_root/scripts/prepare-action.sh"
expect_equal 'source preparation' 'source' "$(sed -n 's/^build-mode=//p' "$source_output")"

# The build-mode input became a tombstone in v3: setting it must fail with a
# migration hint instead of being honored or ignored.
expect_failure 'removed build-mode input' env \
  INPUT_BUILD_MODE=source \
  ACTION_PATH="$source_action_path" \
  ACTION_REF=main \
  RUNNER_OS="$source_runner_os" \
  RUNNER_ARCH=X64 \
  RUNNER_TEMP="$source_runner_temp" \
  GITHUB_OUTPUT="$tmp/tombstone-output" \
  bash "$repo_root/scripts/prepare-action.sh"

printf '%s\n' '# x-release-please-start-version' '1.2.3' '# x-release-please-end' > "$tmp/bad-version"
expect_failure 'invalid version file' read_release_version "$tmp/bad-version"
expect_equal 'annotated release commit resolution' "$release_sha" "$(PATH="$tmp/bin:$PATH" resolve_release_commit v1.2.3)"

: > "$tmp/missing-checksum"
expect_failure 'missing checksum entry' verify_release_checksum "$tmp/assets/easysftp_linux_x64" "$tmp/missing-checksum" 'easysftp_linux_x64'
printf '%064d  easysftp_linux_x64\n' 0 > "$tmp/wrong-checksum"
expect_failure 'wrong checksum' verify_release_checksum "$tmp/assets/easysftp_linux_x64" "$tmp/wrong-checksum" 'easysftp_linux_x64'

# Build provenance (issue #146). The SHA-256 check alone proves transport
# integrity only, because checksums.txt comes from the same mutable release as
# the binary it describes. These cover the three answers the check can give,
# with a mock gh: verified, ran and failed, and could not run.
mkdir -p "$tmp/ghbin"
cat > "$tmp/ghbin/gh" <<'MOCK_GH'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" != 'attestation' || "${2:-}" != 'verify' ]]; then
  exit 2
fi
if [[ "${3:-}" == '--help' ]]; then
  exit 0
fi
# The identity of the signer is the whole point: a run must not accept an
# attestation from another repository or another workflow.
saw_repo=0
saw_workflow=0
saw_source_digest=0
previous=''
for arg in "$@"; do
  case "$arg" in
    eiserv/easySFTP) saw_repo=1 ;;
    eiserv/easySFTP/.github/workflows/release-binaries.yml) saw_workflow=1 ;;
  esac
  if [[ "$previous" == '--source-digest' && "$arg" == "${EXPECTED_SOURCE_DIGEST:-}" ]]; then
    saw_source_digest=1
  fi
  previous=$arg
done
if (( ! saw_repo || ! saw_workflow )); then
  printf 'mock gh: verify_release_provenance must pin --repo and --signer-workflow\n' >&2
  exit 1
fi
if [[ -n "${EXPECTED_SOURCE_DIGEST:-}" && "$saw_source_digest" != 1 ]]; then
  printf 'mock gh: verify_release_provenance must pin --source-digest to the action commit\n' >&2
  exit 1
fi
if [[ -z "${GH_TOKEN:-}" ]]; then
  printf 'mock gh: no token was passed through\n' >&2
  exit 1
fi
exit "${MOCK_GH_EXIT:-0}"
MOCK_GH
chmod +x "$tmp/ghbin/gh"

# The three cases differ only in the environment the check runs in. The
# failing one is a function because expect_failure takes a command, and its
# body is a subshell so the environment it sets does not leak into the rest of
# this script.
provenance_asset="$tmp/assets/easysftp_linux_x64"

provenance_ok=$(PATH="$tmp/ghbin:$PATH" GH_TOKEN=mock-token \
  EXPECTED_SOURCE_DIGEST="$release_sha" \
  verify_release_provenance "$provenance_asset" easysftp_linux_x64 v1.2.3 "$release_sha")
expect_equal 'verified provenance is reported' \
  "Verified build provenance for easysftp_linux_x64 (v1.2.3, built by eiserv/easySFTP/.github/workflows/release-binaries.yml from source commit $release_sha)" \
  "$provenance_ok"

failing_provenance() (
  PATH="$tmp/ghbin:$PATH" GH_TOKEN=mock-token MOCK_GH_EXIT=1 \
    verify_release_provenance "$provenance_asset" easysftp_linux_x64 v1.2.3
)
expect_failure 'a failed provenance check fails the run' failing_provenance

# A runner without the tooling keeps working on the checksum alone and says so.
# Tampering fails closed; a missing prerequisite does not break a deploy. Both
# ways of missing it are covered: no gh on PATH, and no token to read the
# attestation with.
mkdir -p "$tmp/nogh"
no_gh_warning=$(PATH="$tmp/nogh" \
  verify_release_provenance "$provenance_asset" easysftp_linux_x64 v1.2.3)
no_token_warning=$(PATH="$tmp/ghbin:$PATH" GH_TOKEN='' GITHUB_TOKEN='' \
  verify_release_provenance "$provenance_asset" easysftp_linux_x64 v1.2.3)
# A tag ref must get the same source-digest pin as a full-SHA ref (issue
# #284). The mock gh fails when EXPECTED_SOURCE_DIGEST is set but the digest
# was not passed, so this only passes if the launcher resolved the exact
# release commit for the rolling major tag and handed it to the verification.
tag_ver=${release_version#v}
tag_ref="v${tag_ver%%.*}"
tag_output="$tmp/tag-prebuilt-output"
tag_status=0
PATH="$tmp/bin:$tmp/ghbin:$PATH" \
MOCK_ASSET_DIR="$tmp/assets" \
GH_TOKEN=mock-token \
EXPECTED_SOURCE_DIGEST="$release_sha" \
ACTION_PATH="$tmp/action" \
ACTION_REF="$tag_ref" \
RUNNER_OS=Linux \
RUNNER_ARCH=X64 \
RUNNER_TEMP="$tmp/runner" \
GITHUB_OUTPUT="$tag_output" \
  bash "$repo_root/scripts/prepare-action.sh" >"$tmp/tag-run.log" 2>&1 || tag_status=$?
expect_equal 'a tag ref resolves and pins the release commit' 0 "$tag_status"
tag_binary=$(sed -n 's/^binary=//p' "$tag_output")
expect_equal 'tag ref prebuilt execution' 'prebuilt-ok' "$("$tag_binary")"
expect_equal 'tag ref still reports the source commit' \
  "$release_version, built by eiserv/easySFTP/.github/workflows/release-binaries.yml from source commit $release_sha" \
  "$(sed -n 's/^Verified build provenance for easysftp_linux_x64 (\(.*\))$/\1/p' "$tmp/tag-run.log")"
expect_equal 'a resolved tag ref does not warn' 0 \
  "$(grep -c 'could not resolve the exact' "$tmp/tag-run.log")"

# And the degradation the issue asks to keep: a tag ref whose release commit
# cannot be resolved (network hiccup, missing tag) still deploys the release
# binary, warns that the provenance check lost its source-digest pin, and the
# check itself runs and passes on the repository and workflow alone.
mkdir -p "$tmp/nogit"
printf '#!/usr/bin/env bash\nexit 3\n' > "$tmp/nogit/git"
chmod +x "$tmp/nogit/git"
unresolved_output="$tmp/unresolved-prebuilt-output"
unresolved_status=0
PATH="$tmp/nogit:$tmp/bin:$tmp/ghbin:$PATH" \
MOCK_ASSET_DIR="$tmp/assets" \
GH_TOKEN=mock-token \
ACTION_PATH="$tmp/action" \
ACTION_REF="$tag_ref" \
RUNNER_OS=Linux \
RUNNER_ARCH=X64 \
RUNNER_TEMP="$tmp/runner" \
GITHUB_OUTPUT="$unresolved_output" \
  bash "$repo_root/scripts/prepare-action.sh" >"$tmp/unresolved-run.log" 2>&1 || unresolved_status=$?
expect_equal 'an unresolvable tag ref still deploys prebuilt' 0 "$unresolved_status"
unresolved_binary=$(sed -n 's/^binary=//p' "$unresolved_output")
expect_equal 'unresolved tag ref prebuilt execution' 'prebuilt-ok' "$("$unresolved_binary")"
case "$(cat "$tmp/unresolved-run.log")" in
  *'could not resolve the exact '"$release_version"' release commit'*)
    echo 'PASS: an unresolved tag ref warns about the missing digest pin'
    ;;
  *)
    echo "FAIL: an unresolved tag ref should warn about the missing digest pin" >&2
    failures=$((failures + 1))
    ;;
esac
expect_equal 'the unresolved tag ref verified without a pin' 1 \
  "$(grep -c 'Verified build provenance for easysftp_linux_x64 ('"$release_version"', built by eiserv/easySFTP/.github/workflows/release-binaries.yml)' "$tmp/unresolved-run.log")"

# is_release_tag_ref is the half of detect_build_mode's case arm that decides
# whether a tag ref resolves its release commit. Pin both sides of it.
expect_equal 'major tag is a release tag ref' 'yes' "$(is_release_tag_ref v1 v1.2.3 && echo yes)"
expect_equal 'minor tag is a release tag ref' 'yes' "$(is_release_tag_ref v1.2 v1.2.3 && echo yes)"
expect_equal 'exact tag is a release tag ref' 'yes' "$(is_release_tag_ref v1.2.3 v1.2.3 && echo yes)"
expect_equal 'full SHA is not a tag ref' '' "$(is_release_tag_ref aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa v1.2.3 && echo yes)"
expect_equal 'unrelated tag is not a release tag ref' '' "$(is_release_tag_ref v2 v1.2.3 && echo yes)"
expect_equal 'branch is not a release tag ref' '' "$(is_release_tag_ref main v1.2.3 && echo yes)"

for warning in "$no_gh_warning" "$no_token_warning"; do
  case "$warning" in
    '::warning::easySFTP action: could not verify the build provenance'*)
      echo 'PASS: an unavailable provenance check warns instead of failing'
      ;;
    *)
      echo "FAIL: an unavailable provenance check should warn, got '$warning'" >&2
      failures=$((failures + 1))
      ;;
  esac
done

# Rolling tags move forward only (issue #379). A real repository, because what
# is being tested is which commit "v3" names on the remote afterwards.
rolling="$tmp/rolling"
mkdir -p "$rolling"
git init --quiet --bare "$rolling/origin.git"
git init --quiet "$rolling/work"
(
  cd "$rolling/work"
  git config user.name test
  git config user.email test@example.invalid
  git config commit.gpgsign false
  git config core.autocrlf false
  git remote add origin "$rolling/origin.git"
  for version in v3.8.0 v3.8.1 v3.9.0 v3.10.0; do
    printf '# x-release-please-start-version\n%s\n# x-release-please-end\n' "$version" > .easysftp-version
    git add .easysftp-version
    git commit --quiet -m "$version"
    git tag "$version"
  done
  git push --quiet origin v3.8.0 v3.8.1 v3.9.0 v3.10.0
)

# publish_release runs the script the way the workflow does for tag $1, and
# rolling_release prints the exact release a rolling tag names on the remote.
publish_release() {
  (
    cd "$rolling/work"
    bash "$repo_root/scripts/move-rolling-tags.sh" "$1" "$(git rev-parse "$1^{commit}")" 2>&1
  )
}
rolling_release() {
  (cd "$rolling/origin.git" && git show "$1:.easysftp-version" 2>/dev/null | sed -n 2p) || true
}

publish_release v3.8.0 > /dev/null
expect_equal 'a first release creates the major tag' 'v3.8.0' "$(rolling_release v3)"
expect_equal 'a first release creates the minor tag' 'v3.8.0' "$(rolling_release v3.8)"
publish_release v3.9.0 > /dev/null
expect_equal 'a newer release moves the major tag' 'v3.9.0' "$(rolling_release v3)"
expect_equal 'a newer release leaves the older minor tag' 'v3.8.0' "$(rolling_release v3.8)"
publish_release v3.10.0 > /dev/null
expect_equal 'versions compare numerically, not as text' 'v3.10.0' "$(rolling_release v3)"

publish_release v3.8.1 > /dev/null
expect_equal 'an older minor leaves the major tag alone' 'v3.10.0' "$(rolling_release v3)"
expect_equal 'the newest patch of an older minor moves its own tag' 'v3.8.1' "$(rolling_release v3.8)"
repair_log=$(publish_release v3.8.0)
expect_equal 'repairing an older patch leaves the major tag alone' 'v3.10.0' "$(rolling_release v3)"
expect_equal 'repairing an older patch leaves its minor tag alone' 'v3.8.1' "$(rolling_release v3.8)"
expect_equal 'the log says why neither tag moved' 2 "$(grep -c '^::notice::.*only moves forward$' <<< "$repair_log")"
publish_release v3.10.0 > /dev/null
expect_equal 'repairing the newest release keeps the major tag on it' 'v3.10.0' "$(rolling_release v3)"
expect_failure 'a tag that is not an exact release' publish_release v3

if (( failures != 0 )); then
  echo "$failures action test(s) failed" >&2
  exit 1
fi

echo 'All action launcher tests passed.'
