#!/usr/bin/env bash
# Ask GitHub what publishing asks, before there is a tag to publish. A dry run
# of release.yml runs it with the archives it built:
#
#   scripts/rehearse-publish.sh <folder> <version of the archives in it>
#
# with GITHUB_REPOSITORY and GH_TOKEN (one that may only read) set. It plays two
# cases against the newest release and changes nothing: its own files again, which
# must all be skipped, and the archives of this build under its names, which must
# be refused.
set -euo pipefail
folder="$1"
version="$2"
: "${GITHUB_REPOSITORY:?}"
export GH_REPO="$GITHUB_REPOSITORY"
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"

TAG="$(gh api "repos/$GITHUB_REPOSITORY/releases?per_page=100" --jq '[.[] | select(.draft | not)][0].tag_name')"
export TAG
# The commit of the tag, found another way than publish-release.sh does. An
# annotated tag has a second line, which names the commit.
SHA="$(git ls-remote "https://github.com/$GITHUB_REPOSITORY" "refs/tags/$TAG" "refs/tags/$TAG^{}" | tail -1 | cut -f1)"
export SHA
echo "Rehearsing with $TAG at $SHA"

echo "== Its own files again: all are skipped"
gh release download "$TAG" --dir "$work/same" --pattern 'penciled_*.tar.gz' --pattern checksums.txt
bash "$here/publish-release.sh" --dry-run "$work/same" | tee "$work/same.txt"
grep -q '^Would upload 0 of 5 files' "$work/same.txt"

echo "== This build under its names: refused"
mkdir "$work/other"
for f in "$folder"/penciled_*.tar.gz; do
  name="$(basename "$f")"
  cp "$f" "$work/other/penciled_$TAG${name#"penciled_$version"}"
done
(cd "$work/other" && sha256sum penciled_*.tar.gz > checksums.txt)
if bash "$here/publish-release.sh" --dry-run "$work/other" > "$work/other.txt" 2>&1; then
  cat "$work/other.txt"
  echo "::error::other files under the names of $TAG were not refused" >&2
  exit 1
fi
# Not as an error of this run.
sed 's/^::error:://' "$work/other.txt"
[ "$(grep -c 'NOT the same$' "$work/other.txt")" = 5 ]
rm -r "$work"
echo "Rehearsed with $TAG. Nothing was uploaded or changed."
