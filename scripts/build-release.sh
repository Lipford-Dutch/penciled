#!/usr/bin/env bash
# Build the release archives the same way locally and in CI.
#
#   scripts/build-release.sh <version> <outdir> [<os>/<arch> ...]
#
# Without targets it builds linux/amd64, linux/arm64, darwin/amd64 and
# darwin/arm64. Each becomes <outdir>/penciled_<version>_<os>_<arch>.tar.gz
# holding the binary, LICENSE, README.md and THIRD_PARTY_NOTICES.md, and
# <outdir>/checksums.txt lists their SHA-256. Bash 3.2 compatible (macOS).
#
# The same commit gives the same archives, byte for byte: the Go is exactly the
# one on the toolchain line of go.mod (fetched if this machine has another),
# every file in an archive has the time of the commit, and the program holds
# nothing about the clone it was built in, whose tags may differ (-buildvcs).
set -eu

if [ "$#" -lt 2 ]; then
  echo "usage: scripts/build-release.sh <version> <outdir> [<os>/<arch> ...]" >&2
  exit 2
fi
version="$1"
outdir="$2"
shift 2
case "$version" in
  "" | *[!A-Za-z0-9._+-]*)
    echo "build-release: version must be letters, digits and . _ + - only: '$version'" >&2
    exit 2
    ;;
esac
targets="$*"
if [ -z "$targets" ]; then
  targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"
fi

cd "$(dirname "$0")/.."
root="$(pwd)"
mkdir -p "$outdir"
outdir="$(cd "$outdir" && pwd)"
stage="$(mktemp -d)"
# The bash of macOS ends with 0 when a variable is not set and there is a trap,
# so only a script that got to its last line has passed.
finished=""
cleanup() {
  local status=$?
  rm -rf "$stage"
  [ -n "$finished" ] || [ "$status" -ne 0 ] || status=1
  exit "$status"
}
trap cleanup EXIT

# A toolchain line alone only means "at least this one".
GOTOOLCHAIN="$(sed -n 's/^toolchain //p' go.mod)"
if [ -z "$GOTOOLCHAIN" ]; then
  echo "build-release: go.mod has no toolchain line to say which Go to build with" >&2
  exit 1
fi
export GOTOOLCHAIN

# Without a commit to ask, as in an unpacked source archive, it is now.
time="$(git log -1 --format=%ct 2>/dev/null || date +%s)"
if stamp="$(date -u -d "@$time" +%Y%m%d%H%M.%S 2>/dev/null)"; then :; else
  stamp="$(date -u -r "$time" +%Y%m%d%H%M.%S)" # macOS
fi

# Archive entries carry no local user or group name.
if tar --version 2>/dev/null | grep -q 'GNU tar'; then
  tar_owner="--owner=0 --group=0 --numeric-owner"
else
  tar_owner="--uid 0 --gid 0 --uname root --gname root"
fi

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$@"; }
else
  sha256() { shasum -a 256 "$@"; }
fi

archives=""
for target in $targets; do
  goos="${target%/*}"
  goarch="${target#*/}"
  if [ -z "$goos" ] || [ -z "$goarch" ] || [ "$goos" = "$target" ]; then
    echo "build-release: target must be <os>/<arch>: '$target'" >&2
    exit 2
  fi
  name="penciled_${version}_${goos}_${goarch}"
  dir="$stage/$name"
  mkdir -p "$dir"
  echo "build-release: $name"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$version" -o "$dir/penciled" ./cmd/penciled
  cp "$root/LICENSE" "$root/README.md" "$root/THIRD_PARTY_NOTICES.md" "$dir/"
  chmod 755 "$dir/penciled"
  chmod 644 "$dir/LICENSE" "$dir/README.md" "$dir/THIRD_PARTY_NOTICES.md"
  files="penciled LICENSE README.md THIRD_PARTY_NOTICES.md"
  # The systemd unit goes in the Linux archives, where docs/install.md
  # installs it from.
  if [ "$goos" = linux ]; then
    cp "$root/deploy/penciled.service" "$dir/"
    chmod 644 "$dir/penciled.service"
    files="$files penciled.service"
  fi
  (cd "$dir" && TZ=UTC touch -t "$stamp" ./*)
  # shellcheck disable=SC2086 # tar_owner and files are lists
  tar $tar_owner -cf "$stage/$name.tar" -C "$dir" $files
  gzip -n -c "$stage/$name.tar" > "$outdir/$name.tar.gz"
  archives="$archives $name.tar.gz"
done

# shellcheck disable=SC2086 # archives is a list of file names
(cd "$outdir" && sha256 $archives > checksums.txt)
echo "build-release: wrote$archives checksums.txt to $outdir"
finished=yes
