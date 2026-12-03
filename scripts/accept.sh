#!/usr/bin/env bash
# The acceptance for this repo. Worker, reviewer and CI run this exact script.
# Bash 3.2 compatible (macOS). Goldens and live checks are added by the
# milestone that makes them true.
set -eu

cd "$(dirname "$0")/.."
scratch="$(mktemp -d)"
trap 'rm -r "$scratch"' EXIT
bin="$scratch/penciled"

echo "== gate"
go test -race ./...
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "accept: gofmt needed on:" >&2
  echo "$unformatted" >&2
  exit 1
fi
go vet ./...
if ! command -v staticcheck >/dev/null 2>&1; then
  echo "accept: staticcheck not found on PATH; install it with" >&2
  echo "  go install honnef.co/go/tools/cmd/staticcheck@2026.2.2" >&2
  exit 1
fi
echo "staticcheck: $(command -v staticcheck) ($(staticcheck -version))"
staticcheck ./...

echo "== build"
go build -trimpath -o "$bin" ./cmd/penciled
"$bin" version

echo "== fixture"
# Isolate everything that could touch real user data.
export HOME="$scratch/home" XDG_CACHE_HOME="$scratch/cache" XDG_CONFIG_HOME="$scratch/config"
export PENCILED_DATA="$scratch/data"
mkdir -p "$HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"

echo "== goldens"
# M1 onward: one line per read command, diffed against testdata/golden/<name>.json.

echo "== live checks"
# M2 onward: double booking refused (exit 4), cancelled slot reopens, DST booking.

echo "accept: ok"
