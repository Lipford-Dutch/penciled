#!/usr/bin/env bash
# Starts the desktop app's Linux packages in plain containers and compares each
# result with what docs/install.md tells people. Needs Docker. Nothing starts it
# by itself: run it on a dry run's files before the tag, and on the published
# ones when all five desktop files are on the release page.
#   gh run download <dry run> -n desktop-linux -D files
#   gh release download <tag> -p '*Linux*' -D files
# Usage: linux-starts.sh <folder with one .deb and one .AppImage> [system]
# STARTS_LIMIT: seconds for each case (1200).
#
# Not to keep: once the pinned goc-desktop-kit starts both packages in Ubuntu
# itself (its #39), cut this to Debian 13 or remove it in that pin's pull request.
#
# Every case ends with one of three results:
#   starts          The window runs, and its server's first page, redirects
#                   followed, ends at the setup page with 200, the right title,
#                   and 200 for every style, script and picture that it names.
#   does not start  The program ended, or one of those things is not so. It says
#                   which.
#   no result       The app was not tried to the end, such as when a download broke
#                   off or no time was left. It is never taken for another one.
# It is red if a case has no result, or another one than is written below.
set -euo pipefail

# system, package, result, and for "no" what the reason must name
expected='
ubuntu:24.04 deb      yes
ubuntu:24.04 appimage no  GLIBC_2\.[0-9]+.*not.found
ubuntu:26.04 deb      yes
ubuntu:26.04 appimage yes
debian:13    deb      yes
debian:13    appimage no  GLIBC_2\.[0-9]+.*not.found|libgpg-error
'

# ---- In the container: <deb|appimage> <with|without> time zone files --------
inside() {
  local kind=$1 zones=$2 app address page pid url
  say() { echo "RESULT $*"; exit 0; }
  stage() { echo "STAGE $*"; }
  must() { "$@" > /tmp/step 2>&1 || say "no result: $1 $2 failed: $(tail -1 /tmp/step)"; }
  export DEBIAN_FRONTEND=noninteractive HOME=/root/home
  mkdir -p "$HOME" /work

  stage "installing what a desktop has"
  must apt-get update
  must apt-get install -y --no-install-recommends xvfb xauth dbus-x11 curl procps iproute2 \
    libgtk-3-0t64 libegl1 libgl1 libgles2 libfontconfig1 fonts-dejavu-core ca-certificates tzdata

  stage "installing the package"
  if [ "$kind" = deb ]; then
    must apt-get install -y --no-install-recommends /files/*.deb
    app=/usr/bin/penciled-desktop
  else
    # Unpacked, because a container has no FUSE.
    cp /files/*.AppImage /work/app && chmod +x /work/app
    (cd /work && must ./app --appimage-extract)
    app=/work/squashfs-root/AppRun
  fi
  [ -x "$app" ] || say "no result: the package has no $app"
  [ "$zones" = with ] || rm -rf /usr/share/zoneinfo

  stage "starting the app"
  dbus-run-session -- xvfb-run -a "$app" > /tmp/app 2>&1 &
  pid=$!
  address=
  for _ in $(seq 120); do
    address="$(ss -ltnpH | awk '/"penciled"/ { print $4; exit }')"
    [ -z "$address" ] || break
    kill -0 "$pid" 2> /dev/null ||
      say "does not start: $(grep -E 'error|not found|cannot' /tmp/app | head -1 | grep . || echo "it ended without a reason")"
    sleep 0.5
  done
  [ -n "$address" ] || say "does not start: the app runs, but its server did not listen within a minute"

  stage "asking for the first page"
  page="$(curl -sSL --max-time 30 -o /tmp/page -w '%{http_code} %{url_effective}' "http://$address/admin/" 2>&1)" || true
  [ "$page" = "200 http://$address/admin/setup" ] || say "does not start: the first page ended with: $page"
  grep -q '<title>Set up penciled' /tmp/page || say "does not start: the first page is not the setup page"
  grep -oE '(href|src)="/[^"]*\.(css|js|svg|png|ico|woff2)[^"]*"' /tmp/page | sed 's/^[^"]*"//; s/"$//' | sort -u > /tmp/parts
  [ -s /tmp/parts ] || say "does not start: the first page names no style or script"
  while read -r url; do
    [ "$(curl -s --max-time 30 -o /dev/null -w '%{http_code}' "http://$address$url")" = 200 ] ||
      say "does not start: the first page's $url does not load"
  done < /tmp/parts
  sleep 4
  pgrep -f WebKitWebProcess > /dev/null || say "does not start: the server answers, but there is no window"
  say "starts: 200 at /admin/setup, with $(wc -l < /tmp/parts) files of its own"
}

if [ "${1:-}" = --inside ]; then
  inside "$2" "$3"
fi

# ---- On this machine --------------------------------------------------------
files="$(cd "$1" && pwd)"
only="${2:-}"
limit="${STARTS_LIMIT:-1200}"
self="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
for kind in deb AppImage; do
  [ "$(find "$files" -maxdepth 1 -name "*.$kind" | wc -l)" = 1 ] || { echo "Need one .$kind in $files" >&2; exit 2; }
done
(cd "$files" && sha256sum ./*.deb ./*.AppImage)

failed=0 cases=0 log="$(mktemp)"
trap 'rm -f "$log"' EXIT
while read -r system kind want why; do
  [ -n "$system" ] || continue
  [ -z "$only" ] || [ "$only" = "$system" ] || continue
  for zones in without with; do
    cases=$((cases + 1)) status=0
    name="linux-starts-$$-$cases"
    timeout "$limit" docker run --rm --init --name "$name" -v "$files:/files:ro" -v "$self:/starts.sh:ro" \
      "$system" bash /starts.sh --inside "$kind" "$zones" > "$log" 2>&1 < /dev/null || status=$?
    docker rm -f "$name" > /dev/null 2>&1 || true
    result="$(sed -n 's/^RESULT //p' "$log" | head -1)"
    at="$(sed -n 's/^STAGE //p' "$log" | tail -1)"
    if [ "$status" = 124 ]; then
      result="no result: no time left after $limit seconds, while ${at:-getting the container}"
    elif [ -z "$result" ]; then
      result="no result: ended with $status while ${at:-getting the container}: $(tail -1 "$log")"
    fi
    case "$want:$result" in
      yes:starts:*) verdict=ok ;;
      no:"does not start:"*) if grep -qE "$why" <<< "$result"; then verdict=ok; else verdict="WRONG REASON"; fi ;;
      *:"no result:"*) verdict="NO RESULT" ;;
      *) verdict=SURPRISE ;;
    esac
    [ "$verdict" = ok ] || failed=$((failed + 1))
    printf '%-12s %-12s %-8s %-7s time zones  %s\n' "$verdict" "$system" "$kind" "$zones" "$result"
  done
done <<< "$expected"

[ "$cases" -gt 0 ] || { echo "No case for \"$only\"" >&2; exit 2; }
echo "$((cases - failed)) of $cases cases as docs/install.md says"
[ "$failed" = 0 ]
