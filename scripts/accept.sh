#!/usr/bin/env bash
# The acceptance for this repo. Worker, reviewer and CI run this exact script.
# Bash 3.2 compatible (macOS). Goldens and live checks are added by the
# milestone that makes them true.
set -eu

cd "$(dirname "$0")/.."
scratch="$(mktemp -d)"
web_pid=""
fake_pid=""
smtp_pid=""
cleanup() {
  if [ -n "$fake_pid" ]; then
    kill "$fake_pid" 2>/dev/null || true
  fi
  if [ -n "$web_pid" ]; then
    kill "$web_pid" 2>/dev/null || true
    wait "$web_pid" 2>/dev/null || true
  fi
  if [ -n "$smtp_pid" ]; then
    kill "$smtp_pid" 2>/dev/null || true
    wait "$smtp_pid" 2>/dev/null || true
  fi
  rm -rf "$scratch"
}
trap cleanup EXIT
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
  echo "  go install honnef.co/go/tools/cmd/staticcheck@v0.8.2" >&2
  exit 1
fi
echo "staticcheck: $(command -v staticcheck) ($(staticcheck -version))"
staticcheck ./...
bash scripts/unused-static.sh

echo "== build"
CGO_ENABLED=0 go build -trimpath -o "$bin" ./cmd/penciled
"$bin" version

echo "== fixture"
# Keep the Go caches where they are: the packaging checks build again after
# HOME moves, and must not download modules into the scratch folder.
GOMODCACHE="$(go env GOMODCACHE)"
GOCACHE="$(go env GOCACHE)"
GOPATH="$(go env GOPATH)"
export GOMODCACHE GOCACHE GOPATH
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

# Live HTTP check: serve on a free port, book, verify in CLI, 409 on double book, cancel and reopen.
web_data="$scratch/web-data"
cp -R testdata/data "$web_data"
"$bin" serve --data "$web_data" --addr 127.0.0.1:0 "$now" >"$scratch/serve.out" 2>"$scratch/serve.err" &
web_pid=$!

web_url=""
i=0
while [ "$i" -lt 50 ]; do
  web_url="$(sed -n 's/.*listening on \(http:\/\/[^ ]*\).*/\1/p' "$scratch/serve.err" | head -1)"
  if [ -n "$web_url" ]; then
    break
  fi
  sleep 0.1
  i=$((i + 1))
done
if [ -z "$web_url" ]; then
  echo "accept: serve did not report listening address" >&2
  cat "$scratch/serve.err" >&2
  exit 1
fi

curl -sf "$web_url/healthz" | grep -q '"status":"ok"' || {
  echo "accept: /healthz did not return ok" >&2
  exit 1
}
curl -sf "$web_url/" | grep -q 'intro-call' || {
  echo "accept: GET / missing intro-call" >&2
  exit 1
}
curl -sf "$web_url/intro-call?day=2027-03-17" | grep -q '2027-03-17T13:00:00Z' || {
  echo "accept: GET /intro-call missing expected slot" >&2
  exit 1
}

WS="2027-03-17T13:00:00Z"
code="$(curl -s -o /dev/null -D "$scratch/book.hdr" -w '%{http_code}' \
  --data-urlencode "start=$WS" \
  --data-urlencode "tz=America/New_York" \
  --data-urlencode "name=Web Visitor" \
  --data-urlencode "email=web@example.com" \
  "$web_url/intro-call")"
if [ "$code" != "303" ]; then
  echo "accept: POST /intro-call status=$code, want 303" >&2
  cat "$scratch/book.hdr" >&2
  exit 1
fi
loc="$(sed -n 's/^[Ll]ocation: *//p' "$scratch/book.hdr" | tr -d '\r' | head -1)"
case "$loc" in
  /b/*) ;;
  *)
    echo "accept: unexpected booking redirect location: $loc" >&2
    exit 1
    ;;
esac

curl -sf "$web_url$loc" | grep -q 'You are booked' || {
  echo "accept: confirmation page missing 'You are booked'" >&2
  exit 1
}
"$bin" bookings --data "$web_data" "$now" --json | grep -q '"name": "Web Visitor"' || {
  echo "accept: HTTP booking not found in penciled bookings --json" >&2
  exit 1
}

dup_code="$(curl -s -o /dev/null -w '%{http_code}' \
  --data-urlencode "start=$WS" \
  --data-urlencode "tz=America/New_York" \
  --data-urlencode "name=Second Visitor" \
  --data-urlencode "email=second@example.com" \
  "$web_url/intro-call")"
if [ "$dup_code" != "409" ]; then
  echo "accept: duplicate POST /intro-call status=$dup_code, want 409" >&2
  exit 1
fi

cancel_code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "$web_url$loc/cancel")"
if [ "$cancel_code" != "303" ]; then
  echo "accept: POST $loc/cancel status=$cancel_code, want 303" >&2
  exit 1
fi
curl -sf "$web_url$loc" | grep -q 'Booking cancelled' || {
  echo "accept: cancelled booking page missing 'Booking cancelled'" >&2
  exit 1
}
"$bin" slots intro-call --data "$web_data" --from 2027-03-17 --to 2027-03-17 "$now" --json | grep -q "\"start\": \"$WS\"" || {
  echo "accept: cancelled HTTP booking slot did not reopen" >&2
  exit 1
}

# Live API check: no token is 401; a read,book token books over /api/v1,
# a second book is 409 problem+json, and a read token cannot book.
api_code="$(curl -s -o /dev/null -w '%{http_code}' "$web_url/api/v1/types")"
if [ "$api_code" != "401" ]; then
  echo "accept: GET /api/v1/types without a token status=$api_code, want 401" >&2
  exit 1
fi
api_tok="$("$bin" tokens create --data "$web_data" --name accept --scope read,book --json | sed -n 's/.*"token": "\(pen_v1_[a-z2-7]*\)".*/\1/p')"
read_tok="$("$bin" tokens create --data "$web_data" --name accept-read --json | sed -n 's/.*"token": "\(pen_v1_[a-z2-7]*\)".*/\1/p')"
if [ -z "$api_tok" ] || [ -z "$read_tok" ]; then
  echo "accept: tokens create --json printed no token" >&2
  exit 1
fi
curl -sf -H "Authorization: Bearer $api_tok" "$web_url/api/v1/types/intro-call/slots?from=2027-03-17&to=2027-03-17" |
  grep -q "\"start\": \"$WS\"" || {
  echo "accept: GET /api/v1/types/intro-call/slots missing $WS" >&2
  exit 1
}
api_body="{\"event_type\":\"intro-call\",\"start\":\"$WS\",\"name\":\"Api Agent\",\"email\":\"agent@example.com\"}"
api_book() {
  curl -s -o "$scratch/api.out" -w '%{http_code}' -H "Authorization: Bearer $1" \
    -H "Content-Type: application/json" -H "Idempotency-Key: $2" --data "$api_body" "$web_url/api/v1/bookings"
}
api_code="$(api_book "$read_tok" k0)"
if [ "$api_code" != "403" ]; then
  echo "accept: POST /api/v1/bookings with a read token status=$api_code, want 403" >&2
  exit 1
fi
api_code="$(api_book "$api_tok" k1)"
if [ "$api_code" != "201" ]; then
  echo "accept: POST /api/v1/bookings status=$api_code, want 201" >&2
  cat "$scratch/api.out" >&2
  exit 1
fi
if grep -q 'token' "$scratch/api.out"; then
  echo "accept: API booking response carries a token" >&2
  exit 1
fi
api_code="$(api_book "$api_tok" k1)"
if [ "$api_code" != "201" ]; then
  echo "accept: replayed POST /api/v1/bookings status=$api_code, want 201" >&2
  exit 1
fi
api_code="$(api_book "$api_tok" k2)"
if [ "$api_code" != "409" ] || ! grep -q '"slot_taken"' "$scratch/api.out"; then
  echo "accept: second POST /api/v1/bookings status=$api_code, want 409 slot_taken" >&2
  cat "$scratch/api.out" >&2
  exit 1
fi
"$bin" bookings --data "$web_data" "$now" --json | grep -q '"name": "Api Agent"' || {
  echo "accept: API booking not found in penciled bookings --json" >&2
  exit 1
}

kill "$web_pid" 2>/dev/null || true
wait "$web_pid" 2>/dev/null || true
web_pid=""

echo "== mail live checks"
fakesmtp="$scratch/fakesmtp"
go build -trimpath -o "$fakesmtp" ./internal/testutil/fakesmtp/cmd/fakesmtp
mail_out="$scratch/mail-out"
mkdir -p "$mail_out"
"$fakesmtp" -addr 127.0.0.1:0 -dir "$mail_out" -user shop -pass test-pass -addr-file "$scratch/smtp.addr" &
smtp_pid=$!
i=0
while [ ! -s "$scratch/smtp.addr" ] && [ "$i" -lt 50 ]; do
  sleep 0.1
  i=$((i + 1))
done
if [ ! -s "$scratch/smtp.addr" ]; then
  echo "accept: fakesmtp did not write its listen address" >&2
  exit 1
fi
smtp_addr="$(tr -d '\r\n' < "$scratch/smtp.addr")"
smtp_port="${smtp_addr##*:}"

mail_data="$scratch/mail-data"
cp -R testdata/data "$mail_data"
mkdir -p "$mail_data/secrets"
printf '%s\n' "test-pass" > "$mail_data/secrets/smtp_password"
chmod 600 "$mail_data/secrets/smtp_password"
cat > "$mail_data/config.toml" <<EOF
[business]
name = "Fixture Plumbing & Heating"
time_zone = "America/New_York"

[server]
base_url = "https://book.example.com"

[mail]
host = "127.0.0.1"
port = $smtp_port
security = "none"
username = "shop"
password_file = "secrets/smtp_password"
from = "Fixture Plumbing <bookings@example.com>"
owner_to = "owner@example.com"
EOF

check_out="$("$bin" check --data "$mail_data")"
case "$check_out" in
  *"mail: ok"*) ;;
  *)
    echo "accept: check with mail configured did not say mail: ok:" >&2
    echo "$check_out" >&2
    exit 1
    ;;
esac

expect_exit 0 "mail test" "$bin" mail test --data "$mail_data"
if [ ! -f "$mail_out/0001.eml" ]; then
  echo "accept: mail test did not write 0001.eml" >&2
  exit 1
fi

# Book: writes visitor (0002.eml) and owner (0003.eml).
expect_exit 0 "mail book" "$bin" book --data "$mail_data" "$now" \
  estimate-visit 2027-03-12T13:00:00Z --name "Cal Cole" --email cal@example.com
if [ ! -f "$mail_out/0002.eml" ] || [ ! -f "$mail_out/0003.eml" ]; then
  echo "accept: book did not write two messages" >&2
  exit 1
fi
link_count="$(grep -c 'https://book.example.com/b/' "$mail_out/0002.eml" || true)"
if [ "$link_count" -lt 2 ]; then
  echo "accept: visitor mail missing cancel and reschedule links (found $link_count)" >&2
  exit 1
fi
grep -q 'METHOD:REQUEST' "$mail_out/0002.eml" || { echo "accept: visitor mail missing METHOD:REQUEST" >&2; exit 1; }
invite_uid="$(sed -n 's/^UID:\(.*\)/\1/p' "$mail_out/0002.eml" | tr -d '\r' | head -1)"
case "$invite_uid" in
  penciled-*@book.example.com) ;;
  *) echo "accept: visitor mail unexpected UID: '$invite_uid'" >&2; exit 1 ;;
esac
grep -q 'SEQUENCE:0' "$mail_out/0002.eml" || { echo "accept: visitor mail missing SEQUENCE:0" >&2; exit 1; }
if grep -q 'https://book.example.com/b/' "$mail_out/0003.eml"; then
  echo "accept: owner mail must not include cancel/reschedule links" >&2
  exit 1
fi

# Reschedule: same UID, SEQUENCE:1.
expect_exit 0 "mail reschedule" "$bin" reschedule --data "$mail_data" "$now" 1 2027-03-12T15:00:00Z
grep -q "UID:$invite_uid" "$mail_out/0004.eml" || { echo "accept: reschedule mail missing UID" >&2; exit 1; }
grep -q 'SEQUENCE:1' "$mail_out/0004.eml" || { echo "accept: reschedule mail missing SEQUENCE:1" >&2; exit 1; }
grep -q 'METHOD:REQUEST' "$mail_out/0004.eml" || { echo "accept: reschedule mail missing METHOD:REQUEST" >&2; exit 1; }

# Cancel: same UID, SEQUENCE:2, METHOD:CANCEL.
expect_exit 0 "mail cancel" "$bin" cancel --data "$mail_data" "$now" 1
grep -q "UID:$invite_uid" "$mail_out/0006.eml" || { echo "accept: cancel mail missing UID" >&2; exit 1; }
grep -q 'SEQUENCE:2' "$mail_out/0006.eml" || { echo "accept: cancel mail missing SEQUENCE:2" >&2; exit 1; }
grep -q 'METHOD:CANCEL' "$mail_out/0006.eml" || { echo "accept: cancel mail missing METHOD:CANCEL" >&2; exit 1; }

# With fakesmtp stopped, book still exits 0 and bookings flags mail as failed.
kill "$smtp_pid" 2>/dev/null || true
wait "$smtp_pid" 2>/dev/null || true
smtp_pid=""
expect_exit 0 "book with smtp down" "$bin" book --data "$mail_data" "$now" \
  intro-call 2027-03-12T14:00:00Z --name "Ann Avery" --email ann@example.com
"$bin" bookings --data "$mail_data" "$now" --json | grep -q '"mail": "failed"' || {
  echo "accept: bookings --json did not flag failed mail" >&2
  exit 1
}
"$bin" bookings --data "$mail_data" "$now" | grep -q 'failed (' || {
  echo "accept: bookings text did not show failed mail error" >&2
  exit 1
}
# Calendar: a local ICS feed server on a scratch port (testdata/feeds). The
# feed has a weekly 09:00-09:20 New York event from Wednesday 2027-03-17.
echo "== calendar"
go build -o "$scratch/fakeics" ./internal/testutil/fakeics/server
feeds="$scratch/feeds"
cp -R testdata/feeds "$feeds"
"$scratch/fakeics" -dir "$feeds" >"$scratch/fakeics.url" 2>"$scratch/fakeics.log" &
fake_pid=$!
i=0
while [ ! -s "$scratch/fakeics.url" ] && [ "$i" -lt 100 ]; do
  sleep 0.1
  i=$((i + 1))
done
ics_url="$(head -1 "$scratch/fakeics.url")"
case "$ics_url" in
  http://127.0.0.1:*) ;;
  *)
    echo "accept: fake ICS server did not start" >&2
    cat "$scratch/fakeics.log" >&2
    exit 1
    ;;
esac
export PENCILED_DATA="$scratch/cal-data"
export PENCILED_ALLOW_LOCAL_FEEDS=1
cp -R testdata/data "$PENCILED_DATA"
printf '\n[[calendar.ics]]\nname = "work"\nurl = "%s/work.ics"\n' "$ics_url" >>"$PENCILED_DATA/config.toml"
C1=2027-03-17T13:00:00Z # intro-call Wednesday 09:00 EDT, under the feed event
C2=2027-03-17T14:00:00Z # intro-call Wednesday 10:00 EDT, free
C3=2027-03-24T13:00:00Z # the next week's 09:00, under the recurrence

# A source that has never synced offers nothing, and check says why.
expect_exit 1 "slots before the first sync" "$bin" slots intro-call --from 2027-03-17 --to 2027-03-17 "$now"
grep -q "never synced" "$scratch/out" || {
  echo "accept: slots before the first sync did not say the calendar never synced" >&2
  cat "$scratch/out" >&2
  exit 1
}
expect_exit 1 "book before the first sync" "$bin" book intro-call "$C2" --name N --email n@example.com "$now"
expect_exit 1 "check before the first sync" "$bin" check "$now"
grep -q "calendar ics:work: never synced" "$scratch/out" || {
  echo "accept: check before the first sync:" >&2
  cat "$scratch/out" >&2
  exit 1
}

# After a sync the feed's events close the slots they overlap.
expect_exit 0 "sync" "$bin" sync "$now"
slots_has no intro-call 2027-03-17 "$C1"
slots_has yes intro-call 2027-03-17 "$C2"
slots_has no intro-call 2027-03-24 "$C3"
expect_exit 0 "check after sync" "$bin" check "$now"

# serve_on <data> <name>: start serve on a free port, set web_pid and web_url.
serve_on() {
  "$bin" serve --data "$1" --addr 127.0.0.1:0 "$now" >"$scratch/$2.out" 2>"$scratch/$2.err" &
  web_pid=$!
  web_url=""
  i=0
  while [ -z "$web_url" ] && [ "$i" -lt 400 ]; do
    web_url="$(sed -n 's/.*listening on \(http:\/\/[^ ]*\).*/\1/p' "$scratch/$2.err" | head -1)"
    if [ -z "$web_url" ]; then
      sleep 0.1
      i=$((i + 1))
    fi
  done
  if [ -z "$web_url" ]; then
    echo "accept: serve ($2) did not report its address" >&2
    cat "$scratch/$2.err" >&2
    exit 1
  fi
}
stop_serve() {
  kill "$web_pid" 2>/dev/null || true
  wait "$web_pid" 2>/dev/null || true
  web_pid=""
}

# serve syncs on its own: the feed's slot is gone from the type page and
# /healthz reports aggregate status ok without exposing source names.
serve_on "$PENCILED_DATA" cal-serve
curl -s "$web_url/intro-call?day=2027-03-17" >"$scratch/cal-page.html"
if grep -q "$C1" "$scratch/cal-page.html" || ! grep -q "$C2" "$scratch/cal-page.html"; then
  echo "accept: serve type page lists the busy slot or misses the free one" >&2
  exit 1
fi
curl -s "$web_url/healthz" >"$scratch/cal-health.json"
grep -q '"status":"ok"' "$scratch/cal-health.json" || {
  echo "accept: /healthz does not report status ok:" >&2
  cat "$scratch/cal-health.json" >&2
  exit 1
}
if grep -q 'ics:work' "$scratch/cal-health.json"; then
  echo "accept: public /healthz must not expose calendar source names:" >&2
  cat "$scratch/cal-health.json" >&2
  exit 1
fi
stop_serve

# A feed that cannot be reached and has never synced pauses booking.
dead_data="$scratch/dead-data"
cp -R testdata/data "$dead_data"
printf '\n[[calendar.ics]]\nname = "work"\nurl = "http://127.0.0.1:1/work.ics"\n' >>"$dead_data/config.toml"
serve_on "$dead_data" dead-serve
code="$(curl -s -o "$scratch/dead-page.html" -w '%{http_code}' "$web_url/intro-call")"
if [ "$code" != "503" ] || ! grep -q "Online booking is paused" "$scratch/dead-page.html"; then
  echo "accept: never-synced type page: status $code, want 503 with the paused page" >&2
  exit 1
fi
code="$(curl -s -o "$scratch/dead-health.json" -w '%{http_code}' "$web_url/healthz")"
if [ "$code" != "503" ] || ! grep -q '"status":"unavailable"' "$scratch/dead-health.json"; then
  echo "accept: never-synced /healthz: status $code" >&2
  cat "$scratch/dead-health.json" >&2
  exit 1
fi
stop_serve

# With the feed failing, the last busy time is kept and check reports it.
touch "$feeds/work.ics.fail"
expect_exit 1 "sync with a failing feed" "$bin" sync "$now"
slots_has no intro-call 2027-03-17 "$C1"
slots_has yes intro-call 2027-03-17 "$C2"
expect_exit 1 "check with a failing feed" "$bin" check "$now"
grep -q "calendar ics:work: failing: feed answered 503" "$scratch/out" || {
  echo "accept: check did not report the failing feed:" >&2
  cat "$scratch/out" >&2
  exit 1
}

# Service-business mode on its own fixture (testdata/service): a service
# area 321*, zones north (3210*) and south (3211*) 90 minutes apart, and a
# visit type with 08:00, 10:00 and 13:00 windows. Friday 2027-03-12 is EST.
echo "== service"
svc_data="$scratch/svc-data"
cp -R testdata/service "$svc_data"
V8=2027-03-12T13:00:00Z  # 08:00 to 10:00
V10=2027-03-12T15:00:00Z # 10:00 to 12:00
V13=2027-03-12T18:00:00Z # 13:00 to 15:00
visit() {
  "$bin" book --data "$svc_data" "$now" service-visit "$1" --name "$2" --email "$3" \
    --phone "(386) 555-0142" --street "$4" --city "$5" --postal "$6" --note "${7:-}" >/dev/null
}
visit "$V13" "Cy South" cy@example.com "9 Pine Rd" Southtown 32110
visit "$V8" "Ann North" ann@example.com "1 Main St" Northtown "32101-1234" "Gate code 12"
visit "$V10" "Ben North" ben@example.com "4 Elm St" Northtown 32102
visit "$V13" "Dee Edge" dee@example.com "7 Far Ln" Edgeville "321 99"
"$bin" book --data "$svc_data" "$now" intro-call 2027-03-12T21:00:00Z --name "Eve Call" --email eve@example.com >/dev/null
check_golden day "$bin" day 2027-03-12 --data "$svc_data" "$now" --json

# Out of the area: exit 1 with the owner's message, and nothing stored.
live_data="$scratch/svc-live"
cp -R testdata/service "$live_data"
expect_exit 1 "book outside the service area" "$bin" book --data "$live_data" "$now" service-visit "$V8" \
  --name F --email f@example.com --street "1 Main St" --city Town --postal 90210
grep -q "We do not travel to that area yet. Call us on 555 0142." "$scratch/out" || {
  echo "accept: out-of-area book did not print the owner's message:" >&2
  cat "$scratch/out" >&2
  exit 1
}
if [ "$("$bin" bookings --data "$live_data" "$now" --all --json | tr -d ' \n')" != "[]" ]; then
  echo "accept: out-of-area book stored a booking" >&2
  exit 1
fi

# After a north job at 08:00, the far (south) 10:00 window is gone and the
# near (north) one stays.
expect_exit 0 "book north" "$bin" book --data "$live_data" "$now" service-visit "$V8" \
  --name N --email n@example.com --phone 5551234567 --street "1 Main St" --city Town --postal 32101
window_listed() {
  if "$bin" slots service-visit --data "$live_data" --from 2027-03-12 --to 2027-03-12 \
    --postal "$1" "$now" --json 2>/dev/null | grep -q "\"start\": \"$2\""; then
    echo yes
  else
    echo no
  fi
}
if [ "$(window_listed 32110 "$V10")" != no ] || [ "$(window_listed 32101 "$V10")" != yes ] ||
  [ "$(window_listed 32110 "$V13")" != yes ]; then
  echo "accept: travel between zones: far 10:00 window must be gone, near 10:00 and far 13:00 listed" >&2
  exit 1
fi

# The old /day/<secret> route is gone; the day sheet lives behind /admin/day.
serve_on "$svc_data" svc-serve
code="$(curl -s -o /dev/null -w '%{http_code}' "$web_url/day/any-old-secret-0123456789")"
if [ "$code" != "404" ]; then
  echo "accept: old /day/<secret> route: status $code, want 404" >&2
  exit 1
fi
stop_serve

echo "== admin"
adm_data="$scratch/admin-data"
"$bin" init "$adm_data" >/dev/null
serve_on "$adm_data" adm-serve

# Before a password exists, /admin redirects 303 to /admin/setup.
code="$(curl -s -o /dev/null -D "$scratch/adm-redir.hdr" -w '%{http_code}' "$web_url/admin")"
loc="$(sed -n 's/^[Ll]ocation: *//p' "$scratch/adm-redir.hdr" | tr -d '\r' | head -1)"
if [ "$code" != "303" ] || [ "$loc" != "/admin/setup" ]; then
  echo "accept: GET /admin before setup: status=$code loc=$loc, want 303 /admin/setup" >&2
  exit 1
fi

# Complete first-run setup over HTTP with a cookie jar.
jar="$scratch/admin.cookies"
curl -sf -c "$jar" -b "$jar" "$web_url/admin/setup" > "$scratch/setup.html"
csrf="$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$scratch/setup.html" | head -1)"
adm_pw="accept-owner-password-123"

# Setup asks for the code serve printed in its log. Without it, or with a
# guess, nothing is saved.
setup_code=""
i=0
while [ -z "$setup_code" ] && [ "$i" -lt 50 ]; do
  setup_code="$(sed -n 's/.*admin setup is open at \/admin\/setup; setup code: \([a-z2-7-]*\).*/\1/p' "$scratch/adm-serve.err" | head -1)"
  if [ -z "$setup_code" ]; then
    sleep 0.1
    i=$((i + 1))
  fi
done
if [ -z "$setup_code" ]; then
  echo "accept: serve did not print a setup code:" >&2
  cat "$scratch/adm-serve.err" >&2
  exit 1
fi
for guess in "" "aaaa-aaaa-aaaa-aaaa"; do
  code="$(curl -s -o /dev/null -c "$jar" -b "$jar" -w '%{http_code}' \
    --data-urlencode "csrf_token=$csrf" \
    --data-urlencode "setup_code=$guess" \
    --data-urlencode "password=$adm_pw" \
    --data-urlencode "password_confirm=$adm_pw" \
    --data-urlencode "business_name=Accept Plumbing" \
    --data-urlencode "time_zone=America/New_York" \
    --data-urlencode "type_name=Estimate visit" \
    --data-urlencode "type_kind=window" \
    --data-urlencode "type_length=1h" \
    "$web_url/admin/setup")"
  if [ "$code" != "403" ] || [ -e "$adm_data/secrets/admin-password" ]; then
    echo "accept: POST /admin/setup with setup code '$guess': status=$code, want 403 and no password saved" >&2
    exit 1
  fi
done

code="$(curl -s -o /dev/null -c "$jar" -b "$jar" -w '%{http_code}' \
  --data-urlencode "csrf_token=$csrf" \
  --data-urlencode "setup_code=$setup_code" \
  --data-urlencode "password=$adm_pw" \
  --data-urlencode "password_confirm=$adm_pw" \
  --data-urlencode "business_name=Accept Plumbing" \
  --data-urlencode "time_zone=America/New_York" \
  --data-urlencode "type_name=Estimate visit" \
  --data-urlencode "type_kind=window" \
  --data-urlencode "type_length=1h" \
  --data-urlencode "needs_address=1" \
  "$web_url/admin/setup")"
if [ "$code" != "303" ]; then
  echo "accept: POST /admin/setup status=$code, want 303" >&2
  exit 1
fi

# Fetch dashboard and sign out.
curl -sf -c "$jar" -b "$jar" "$web_url/admin" > "$scratch/dash.html"
grep -q "Dashboard" "$scratch/dash.html" || { echo "accept: dashboard missing heading" >&2; exit 1; }
csrf="$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$scratch/dash.html" | head -1)"
code="$(curl -s -o /dev/null -c "$jar" -b "$jar" -w '%{http_code}' \
  --data-urlencode "csrf_token=$csrf" \
  "$web_url/admin/sign-out")"
if [ "$code" != "303" ]; then
  echo "accept: POST /admin/sign-out status=$code, want 303" >&2
  exit 1
fi

# Without a session cookie, a protected page is 303 to /admin/sign-in.
code="$(curl -s -o /dev/null -D "$scratch/unauth.hdr" -w '%{http_code}' "$web_url/admin/bookings")"
loc="$(sed -n 's/^[Ll]ocation: *//p' "$scratch/unauth.hdr" | tr -d '\r' | head -1)"
case "$code:$loc" in
  303:/admin/sign-in*) ;;
  *)
    echo "accept: unauthenticated /admin/bookings: status=$code loc=$loc" >&2
    exit 1
    ;;
esac

# Wrong password is refused (401).
jar2="$scratch/admin2.cookies"
curl -sf -c "$jar2" -b "$jar2" "$web_url/admin/sign-in" > "$scratch/signin.html"
csrf="$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$scratch/signin.html" | head -1)"
code="$(curl -s -o /dev/null -c "$jar2" -b "$jar2" -w '%{http_code}' \
  --data-urlencode "csrf_token=$csrf" \
  --data-urlencode "password=wrong-password-999" \
  "$web_url/admin/sign-in")"
if [ "$code" != "401" ]; then
  echo "accept: wrong password sign-in status=$code, want 401" >&2
  exit 1
fi

# Sign in with the right password; protected pages are 200.
code="$(curl -s -o /dev/null -c "$jar2" -b "$jar2" -w '%{http_code}' \
  --data-urlencode "csrf_token=$csrf" \
  --data-urlencode "password=$adm_pw" \
  "$web_url/admin/sign-in")"
if [ "$code" != "303" ]; then
  echo "accept: valid sign-in status=$code, want 303" >&2
  exit 1
fi
code="$(curl -s -o "$scratch/bookings.html" -b "$jar2" -w '%{http_code}' "$web_url/admin/bookings")"
if [ "$code" != "200" ]; then
  echo "accept: authenticated /admin/bookings status=$code, want 200" >&2
  exit 1
fi

# Create an arrival-window event type through the admin and verify it in CLI and public pages.
csrf="$(sed -n 's/.*name="csrf_token" value="\([^"]*\)".*/\1/p' "$scratch/bookings.html" | head -1)"
code="$(curl -s -o /dev/null -b "$jar2" -w '%{http_code}' \
  --data-urlencode "csrf_token=$csrf" \
  --data-urlencode "name=Boiler service" \
  --data-urlencode "kind=window" \
  --data-urlencode "length=1h" \
  --data-urlencode "minimum_notice=24h" \
  --data-urlencode "how_far_ahead=21" \
  --data-urlencode "enabled=1" \
  --data-urlencode "needs_address=1" \
  --data-urlencode "travel_buffer=30m" \
  --data-urlencode "hours_mon=08:00-16:00" \
  --data-urlencode "win_start=08:00" \
  --data-urlencode "win_end=10:00" \
  --data-urlencode "win_capacity=2" \
  "$web_url/admin/event-types")"
if [ "$code" != "303" ]; then
  echo "accept: POST /admin/event-types status=$code, want 303" >&2
  exit 1
fi
"$bin" types --data "$adm_data" --json | grep -q '"slug": "boiler-service"' || {
  echo "accept: boiler-service not found in penciled types --json" >&2
  exit 1
}
curl -sf "$web_url/" | grep -q "Boiler service" || {
  echo "accept: boiler-service not listed on public GET /" >&2
  exit 1
}

# penciled healthcheck: exit 0 against the running server, 1 against a dead port.
expect_exit 0 "healthcheck on the running server" "$bin" healthcheck --url "$web_url/healthz"
dead_port_url="http://127.0.0.1:1/healthz"
expect_exit 1 "healthcheck on a dead port" "$bin" healthcheck --url "$dead_port_url"
stop_serve

echo "== packaging"
bash scripts/notices.sh --check
bash scripts/accept-package.sh "$scratch"

echo "accept: ok"
