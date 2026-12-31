#!/usr/bin/env bash
# Put the release archives on the GitHub release of their tag, and never
# replace a file that is already there.
#
#   scripts/publish-release.sh [--dry-run] <folder>
#
# with TAG, SHA (the commit that was built), GITHUB_REPOSITORY and GH_TOKEN set.
#
# The folder holds what scripts/build-release.sh wrote for TAG. A file that is
# not on the release is uploaded and one that is there and the same is skipped.
# If one is there and is not the same, nothing is uploaded and nothing changes.
# With --dry-run it asks GitHub the same questions, prints what it would do and
# changes nothing. It never deletes.
set -euo pipefail

dry=""
if [ "${1:-}" = --dry-run ]; then
  dry=yes
  shift
fi
if [ "$#" -ne 1 ]; then
  echo "usage: scripts/publish-release.sh [--dry-run] <folder>" >&2
  exit 2
fi
folder="$1"
: "${TAG:?}" "${SHA:?}" "${GITHUB_REPOSITORY:?}"
export GH_REPO="$GITHUB_REPOSITORY"

refuse() {
  echo "::error::$*" >&2
  exit 1
}

archives=()
for target in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64; do
  archives+=("penciled_${TAG}_$target.tar.gz")
done
names=("${archives[@]}" checksums.txt)

# Exactly the files of a release, and the checksums are theirs.
want="$(printf '%s\n' "${names[@]}" | LC_ALL=C sort)"
found="$(find "$folder" -mindepth 1 -maxdepth 1 -exec basename {} \; | LC_ALL=C sort)"
[ "$found" = "$want" ] || refuse "$folder does not hold the files of $TAG, but: $(tr '\n' ' ' <<< "$found")"
listed="$(awk '{print $2}' "$folder/checksums.txt" | LC_ALL=C sort)"
[ "$listed" = "$(printf '%s\n' "${archives[@]}" | LC_ALL=C sort)" ] \
  || refuse "checksums.txt does not list the four archives"
(cd "$folder" && sha256sum --check --strict --quiet checksums.txt) \
  || refuse "checksums.txt is not of these archives"

# What was built is still what the tag names.
named="$(gh api "repos/$GITHUB_REPOSITORY/commits/refs/tags/$TAG" --jq .sha)"
[ "$named" = "$SHA" ] || refuse "$TAG names $named now, but $SHA was built. Nothing was uploaded."

# One line per release of the tag, drafts too, then one per file on it. Asked as
# a list, so that a failed question is an error and never "there is no release".
# shellcheck disable=SC2016 # $ENV is jq's
answer="$(gh api --paginate "repos/$GITHUB_REPOSITORY/releases?per_page=100" --jq '
  .[] | select(.tag_name == $ENV.TAG)
  | "release \(.id) \(.draft)", (.assets[] | "asset \(.id) \(.state) \(.size) \(.digest) \(.name)")')"
releases="$(grep -c '^release ' <<< "$answer" || true)"
[ "$releases" -le 1 ] || refuse "there are $releases releases for $TAG"
draft="$(awk '$1 == "release" { print $3 }' <<< "$answer")"

upload=()
differ=""
for name in "${names[@]}"; do
  read -r ours _ < <(sha256sum "$folder/$name")
  there="$(awk -v name="$name" '$1 == "asset" && $6 == name' <<< "$answer")"
  if [ -z "$there" ]; then
    upload+=("$folder/$name")
    echo "$name: not there yet"
    continue
  fi
  read -r _ id state size digest _ <<< "$there"
  if [ "$state" = uploaded ] && [ "$digest" = "sha256:$ours" ]; then
    echo "$name: already there, and the same"
    continue
  fi
  differ=yes
  bytes="$(wc -c < "$folder/$name" | tr -d ' ')"
  echo "$name: already there, and NOT the same"
  echo "  there: $state, $size bytes, $digest"
  echo "  ours:  $bytes bytes, sha256:$ours"
  # Only for a file that GitHub says is not whole. One that is smaller than ours
  # can be good: the tag may have been pushed again on another commit.
  if [ -z "$dry" ] && [ "$state" != uploaded ]; then
    echo "  Its upload broke off (AGENTS.md). Delete this one file by hand and re-run"
    echo "  the failed jobs:"
    echo "    gh api --method DELETE repos/$GITHUB_REPOSITORY/releases/assets/$id"
  fi
done
if [ -n "$differ" ]; then
  refuse "$TAG already has other files under these names. A published file is never replaced:" \
    "release a new version. Nothing was uploaded."
fi

if [ -n "$dry" ]; then
  if [ "$releases" -eq 0 ]; then echo "Would create the release $TAG, not marked Latest."; fi
  echo "Would upload ${#upload[@]} of ${#names[@]} files to $TAG. Nothing was changed."
  exit 0
fi
if [ "$releases" -eq 0 ]; then
  # Not Latest yet: the desktop installers come later. A person marks it after
  # the checks on the published files (AGENTS.md).
  gh release create "$TAG" --verify-tag --latest=false --generate-notes --title "penciled $TAG"
fi
if [ "${#upload[@]}" -gt 0 ]; then
  # Without --clobber: a name taken since the look above is an error.
  gh release upload "$TAG" "${upload[@]}"
fi
echo "Uploaded ${#upload[@]} of ${#names[@]} files to $TAG."
if [ "$draft" = true ]; then
  echo "::warning::The release $TAG is a draft, which nobody else can see and the desktop workflow waits for. A person has to publish it."
fi
