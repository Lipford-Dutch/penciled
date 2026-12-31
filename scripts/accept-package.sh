#!/usr/bin/env bash
# The packaging part of the acceptance, run by scripts/accept.sh:
#
#   scripts/accept-package.sh <scratch dir>
#
# Builds the release archives for this platform and one cross target, checks
# their contents, checksums and version, and, when Docker is usable, builds
# the image and runs it on a mounted scratch data folder until /healthz
# answers. Bash 3.2 compatible (macOS).
set -eu
cd "$(dirname "$0")/.."
scratch="$1"
version="v0.0.0-accept"
rel="$scratch/release"

host="$(go env GOOS)/$(go env GOARCH)"
cross=linux/amd64
if [ "$host" = "$cross" ]; then
  cross=darwin/arm64
fi
bash scripts/build-release.sh "$version" "$rel" "$host" "$cross" >/dev/null
# Built again it is the same, so a release that ran twice has nothing to replace.
bash scripts/build-release.sh "$version" "$rel-again" "$host" "$cross" >/dev/null
cmp "$rel/checksums.txt" "$rel-again/checksums.txt" || {
  echo "accept: two builds of the release archives differ" >&2
  exit 1
}

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$rel" && sha256sum -c checksums.txt >/dev/null)
else
  (cd "$rel" && shasum -a 256 -c checksums.txt >/dev/null)
fi
for t in "$host" "$cross"; do
  name="penciled_${version}_${t%/*}_${t#*/}.tar.gz"
  grep -q " $name\$" "$rel/checksums.txt" || {
    echo "accept: checksums.txt does not list $name" >&2
    exit 1
  }
  got="$(tar -tzf "$rel/$name" | LC_ALL=C sort | tr '\n' ' ')"
  # Linux archives also carry the systemd unit docs/install.md installs.
  want="LICENSE README.md THIRD_PARTY_NOTICES.md penciled "
  case "$t" in linux/*) want="${want}penciled.service " ;; esac
  if [ "$got" != "$want" ]; then
    echo "accept: $name holds '$got'" >&2
    exit 1
  fi
done
if [ "$(wc -l < "$rel/checksums.txt" | tr -d ' ')" != 2 ]; then
  echo "accept: checksums.txt should have 2 lines:" >&2
  cat "$rel/checksums.txt" >&2
  exit 1
fi
mkdir -p "$rel/x"
tar -xzf "$rel/penciled_${version}_${host%/*}_${host#*/}.tar.gz" -C "$rel/x"
got="$("$rel/x/penciled" version)"
if [ "$got" != "penciled $version" ]; then
  echo "accept: release binary says '$got', want 'penciled $version'" >&2
  exit 1
fi
# Else the program would differ from clone to clone, by the tags that it has.
if go version -m "$rel/x/penciled" | grep -Eq 'vcs|penciled[[:space:]]+v'; then
  echo "accept: the release binary holds a version from git" >&2
  exit 1
fi
echo "release archives: ok ($host, $cross)"

if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
  echo "accept: docker not available, skipping image check"
  exit 0
fi
image="penciled:accept-$$"
container="penciled-accept-$$"
# The bash of macOS ends with 0 when a variable is not set and there is a trap,
# so only a script that got to its last line has passed.
finished=""
cleanup() {
  local status=$?
  docker rm -f "$container" >/dev/null 2>&1 || true
  docker rmi -f "$image" >/dev/null 2>&1 || true
  [ -n "$finished" ] || [ "$status" -ne 0 ] || status=1
  exit "$status"
}
trap cleanup EXIT
docker build -q --build-arg VERSION="$version" -t "$image" . >/dev/null
got="$(docker run --rm "$image" version)"
if [ "$got" != "penciled $version" ]; then
  echo "accept: image says '$got', want 'penciled $version'" >&2
  exit 1
fi
# A fresh, empty data folder from the host, owned by the caller.
data="$scratch/docker-data"
mkdir -p "$data"
docker run -d --name "$container" --user "$(id -u):$(id -g)" \
  -v "$data:/data" -p 127.0.0.1::3003 "$image" >/dev/null
port=""
i=0
while [ "$i" -lt 100 ]; do
  port="$(docker port "$container" 3003/tcp 2>/dev/null | head -1 | sed 's/.*://')"
  if [ -n "$port" ] && curl -sf "http://127.0.0.1:$port/healthz" 2>/dev/null | grep -q '"status":"ok"'; then
    break
  fi
  port=""
  sleep 0.2
  i=$((i + 1))
done
if [ -z "$port" ]; then
  echo "accept: container did not answer /healthz" >&2
  docker logs "$container" >&2 || true
  exit 1
fi
docker exec "$container" /penciled healthcheck >/dev/null
if [ ! -f "$data/config.toml" ] || [ ! -f "$data/penciled.db" ]; then
  echo "accept: container did not write config.toml and penciled.db to the mounted folder" >&2
  ls -la "$data" >&2
  exit 1
fi
echo "image: ok (healthz answered on a mounted data folder)"
finished=yes
