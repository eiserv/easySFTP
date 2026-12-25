#!/usr/bin/env bash

# Points the rolling vX and vX.Y tags at a release that was just published.
# Called by the rolling-tags job of release-binaries.yml, after the upload.
#
#   move-rolling-tags.sh vX.Y.Z <commit>
#
# Forward only (issue #379). The job also runs for a repair of an older
# release, and moving "v3" to the release being repaired would hand every
# "uses: eiserv/easySFTP@v3" workflow the old version again, with nothing
# downstream to notice: the old binary, its checksum and its attestation are
# all genuine. So a tag that already names a newer release stays where it is.
#
# What a rolling tag names is read from the .easysftp-version file of the
# commit it points at, not from the list of exact tags: an exact tag exists
# before its binaries do, while a rolling tag only ever moves after an upload,
# so it is the record of what was really published.

set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=scripts/action-lib.sh
source "$script_dir/action-lib.sh"

tag=${1:?usage: move-rolling-tags.sh vX.Y.Z commit}
commit=${2:?usage: move-rolling-tags.sh vX.Y.Z commit}

if [[ ! "$tag" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
  easysftp_error "invalid exact release tag '$tag'"
fi
major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}
patch=${BASH_REMATCH[3]}

# is_older_than succeeds when the release being published is older than $1.
# Numeric per component: v3.10.0 is newer than v3.9.0. 10# keeps a component
# from being read as octal.
is_older_than() {
  local other_major other_minor other_patch
  IFS=. read -r other_major other_minor other_patch <<< "${1#v}"
  if (( 10#$major != 10#$other_major )); then
    (( 10#$major < 10#$other_major ))
  elif (( 10#$minor != 10#$other_minor )); then
    (( 10#$minor < 10#$other_minor ))
  else
    (( 10#$patch < 10#$other_patch ))
  fi
}

# The checkout may be minutes old, and another release may have finished since.
git fetch --quiet --force --tags origin

version_file=$(mktemp)
trap 'rm -f "$version_file"' EXIT

moved=()
for rolling in "v$major" "v$major.$minor"; do
  if git show-ref --verify --quiet "refs/tags/$rolling"; then
    # Short name on purpose: Git Bash rewrites an argument that contains both
    # a slash and a colon as a Windows path list, and the tests run there too.
    git show "$rolling:.easysftp-version" > "$version_file"
    current=$(read_release_version "$version_file")
    if is_older_than "$current"; then
      echo "::notice::$rolling stays on $current: $tag is an older release, and a rolling tag only moves forward"
      continue
    fi
  fi
  git tag -f "$rolling" "$commit"
  moved+=("refs/tags/$rolling")
done

if (( ${#moved[@]} > 0 )); then
  git push --force origin "${moved[@]}"
fi
