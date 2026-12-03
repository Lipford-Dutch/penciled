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
cp -R testdata/data "$PENCILED_DATA"

echo "== goldens"
check_golden() {
  name="$1"
  shift
  "$@" > "$scratch/got-$name.json"
  diff -u "testdata/golden/$name.json" "$scratch/got-$name.json"
}

check_golden types "$bin" types --json
check_golden slots-estimate-visit "$bin" slots estimate-visit \
  --from 2027-03-12 --to 2027-03-16 --now 2027-03-01T12:00:00Z --json
check_golden slots-intro-call "$bin" slots intro-call \
  --from 2027-03-12 --to 2027-03-16 --now 2027-03-01T12:00:00Z --json

echo "== live checks"
"$bin" check

set +e
"$bin" slots nope >/dev/null 2>&1
code=$?
set -e
if [ "$code" -ne 3 ]; then
  echo "accept: expected exit 3 for unknown event type, got $code" >&2
  exit 1
fi

# Broken copy of an event-type file: check must exit 1 and name file and key.
broken="$scratch/broken-data"
cp -R testdata/data "$broken"
sed 's/length = "30m"/length = "0m"/' "$broken/types/intro-call.toml" > "$broken/types/intro-call.toml.tmp"
mv "$broken/types/intro-call.toml.tmp" "$broken/types/intro-call.toml"
set +e
err_out="$("$bin" check --data "$broken" 2>&1)"
code=$?
set -e
if [ "$code" -ne 1 ]; then
  echo "accept: expected exit 1 on broken type file, got $code" >&2
  exit 1
fi
case "$err_out" in
  *"types/intro-call.toml: length:"*) ;;
  *)
    echo "accept: broken check output missing file and key:" >&2
    echo "$err_out" >&2
    exit 1
    ;;
esac

# init into a fresh scratch dir, then check must exit 0; second init must exit 1.
init_dir="$scratch/init-data"
"$bin" init "$init_dir"
"$bin" check --data "$init_dir"
set +e
"$bin" init "$init_dir" >/dev/null 2>&1
code=$?
set -e
if [ "$code" -ne 1 ]; then
  echo "accept: expected exit 1 on init of non-empty dir, got $code" >&2
  exit 1
fi

echo "accept: ok"
