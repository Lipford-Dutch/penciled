#!/usr/bin/env bash
# Starts the penciled server from an installed copy of the desktop app, with
# the environment the app gives it, on an empty data folder: first run, stop,
# start again. The release workflow runs it on every installer.
# Usage: boot-check.sh <folder that holds resources/>
set -euo pipefail
server="$1/resources/bin/penciled"
[ -e "$server" ] || server="$server.exe"
addr=127.0.0.1:45317
data="$(mktemp -d)"
page="$(mktemp)"
pid=
finished=
# The bash of macOS ends with 0 when a variable is not set and there is a trap,
# so only a run that got to the last line has passed.
on_exit() {
  local status=$?
  kill "$pid" 2>/dev/null || true
  rm -rf "$data" "$page"
  [ -n "$finished" ] || [ "$status" -ne 0 ] || status=1
  exit "$status"
}
trap on_exit EXIT

start() {
  PENCILED_DATA="$data" PENCILED_ADDR="$addr" PENCILED_BASE_URL="http://$addr" \
    PENCILED_SETUP_CODE=boot-check PENCILED_SETUP_PREFILL=1 \
    "$server" serve --data "$data" --addr "$addr" &
  pid=$!
}
answers() { # <path> <text the page must have>
  curl -fsSL --retry 20 --retry-delay 1 --retry-connrefused --max-time 30 -o "$page" "http://$addr$1"
  grep -qi -- "$2" "$page" || {
    echo "boot-check.sh: $1 has no \"$2\"" >&2
    exit 1
  }
}

start
answers "/admin/setup?code=boot-check" password
test -s "$data/penciled.db"
kill "$pid"
wait "$pid" || true
start
answers / "<html"
kill "$pid"
wait "$pid" || true
echo "boot-check.sh: passed"
finished=yes
