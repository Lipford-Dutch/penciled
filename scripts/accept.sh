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

# A scripted set of bookings at a fixed clock, in its own data folder.
now="--now=2027-03-01T12:00:00Z"
book_data="$scratch/book-data"
cp -R testdata/data "$book_data"
book() { "$bin" book --data "$book_data" "$now" "$@" >/dev/null; }
book intro-call 2027-03-12T14:00:00Z --name "Ann Avery" --email ann@example.com
book estimate-visit 2027-03-12T13:00:00Z --name "Cal Cole" --email cal@example.com \
  --zone Europe/London --note "Side door; dog is friendly"
book intro-call 2027-03-15T09:00:00-04:00 --name "Dee Dunn" --email dee@example.com
book intro-call 2027-03-12T15:00:00Z --name "Eli East" --email eli@example.com
"$bin" cancel --data "$book_data" "$now" 4 >/dev/null
check_golden bookings "$bin" bookings --data "$book_data" "$now" --json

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

# expect_exit <code> <description> <command...>
expect_exit() {
  want="$1"
  what="$2"
  shift 2
  set +e
  "$@" >"$scratch/out" 2>&1
  got=$?
  set -e
  if [ "$got" -ne "$want" ]; then
    echo "accept: $what: expected exit $want, got $got" >&2
    cat "$scratch/out" >&2
    exit 1
  fi
}

# slots_has <yes|no> <type> <date> <start>: is start listed among the open slots?
slots_has() {
  listed=no
  if "$bin" slots "$2" --from "$3" --to "$3" "$now" --json | grep -q "\"start\": \"$4\""; then
    listed=yes
  fi
  if [ "$listed" != "$1" ]; then
    echo "accept: slot $2 $4 listed=$listed, want $1" >&2
    exit 1
  fi
}

# Book, double book, cancel, reopen, rebook (default data folder).
S=2027-03-17T13:00:00Z # intro-call, Wednesday 09:00 EDT
slots_has yes intro-call 2027-03-17 "$S"
expect_exit 0 "first booking" "$bin" book intro-call "$S" --name A --email a@example.com "$now"
expect_exit 4 "double booking" "$bin" book intro-call "$S" --name B --email b@example.com "$now"
slots_has no intro-call 2027-03-17 "$S"
id="$("$bin" bookings "$now" --json | grep '"id"' | head -1 | tr -dc '0-9')"
expect_exit 0 "cancel" "$bin" cancel "$id" "$now"
expect_exit 0 "cancel twice" "$bin" cancel "$id" "$now"
expect_exit 3 "cancel unknown" "$bin" cancel 999 "$now"
slots_has yes intro-call 2027-03-17 "$S"
expect_exit 0 "rebook after cancel" "$bin" book intro-call "$S" --name C --email c@example.com "$now"

# A window takes exactly its capacity (estimate-visit 08:00-10:00 holds 2).
W=2027-03-16T12:00:00Z # Tuesday 08:00 EDT
expect_exit 0 "window place 1" "$bin" book estimate-visit "$W" --name W1 --email w1@example.com "$now"
expect_exit 0 "window place 2" "$bin" book estimate-visit "$W" --name W2 --email w2@example.com "$now"
expect_exit 4 "window over capacity" "$bin" book estimate-visit "$W" --name W3 --email w3@example.com "$now"
slots_has no estimate-visit 2027-03-16 "$W"

# Across the US spring-forward (2027-03-14), 09:00 local is 14:00Z before
# and 13:00Z after; a start given as a local offset lands on that instant.
"$bin" book intro-call 2027-03-18T09:00:00-04:00 --name D --email d@example.com "$now" --json > "$scratch/dst.json"
grep -q '"start": "2027-03-18T13:00:00Z"' "$scratch/dst.json" || {
  echo "accept: booking after DST change stored at the wrong instant" >&2
  cat "$scratch/dst.json" >&2
  exit 1
}
grep -q '"start": "2027-03-12T14:00:00Z"' "$scratch/got-bookings.json" || {
  echo "accept: booking before DST change stored at the wrong instant" >&2
  exit 1
}

# Deleting the database recreates it empty on the next command.
rm -f "$PENCILED_DATA/penciled.db" "$PENCILED_DATA/penciled.db-wal" "$PENCILED_DATA/penciled.db-shm"
expect_exit 0 "bookings on a deleted database" "$bin" bookings --json
if [ "$(tr -d ' \n' < "$scratch/out")" != "[]" ]; then
  echo "accept: bookings after delete is not an empty list" >&2
  cat "$scratch/out" >&2
  exit 1
fi

# A parallel burst of book processes at one slot: exactly one succeeds.
P=2027-03-19T14:00:00Z # intro-call, Friday 10:00 EDT
pids=""
i=0
while [ "$i" -lt 20 ]; do
  "$bin" book intro-call "$P" --name "P$i" --email "p$i@example.com" "$now" >/dev/null 2>"$scratch/burst-$i.err" &
  pids="$pids $!"
  i=$((i + 1))
done
won=0
lost=0
for pid in $pids; do
  set +e
  wait "$pid"
  code=$?
  set -e
  case "$code" in
    0) won=$((won + 1)) ;;
    4) lost=$((lost + 1)) ;;
    *)
      echo "accept: burst booking exited $code" >&2
      cat "$scratch"/burst-*.err >&2
      exit 1
      ;;
  esac
done
if [ "$won" -ne 1 ] || [ "$lost" -ne 19 ]; then
  echo "accept: burst: $won succeeded and $lost refused, want 1 and 19" >&2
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
