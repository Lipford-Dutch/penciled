# Sourced by accept.sh. Uses its $bin, $now and $scratch.
# shellcheck shell=bash disable=SC2154

# serve_on <data> <name> [polls]: start serve on a free port, set web_pid and
# web_url. It looks for the address every 0.1 seconds, 400 times unless told.
serve_on() {
  "$bin" serve --data "$1" --addr 127.0.0.1:0 "$now" >"$scratch/$2.out" 2>"$scratch/$2.err" &
  web_pid=$!
  web_url=""
  i=0
  while [ -z "$web_url" ] && [ "$i" -lt "${3:-400}" ]; do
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
