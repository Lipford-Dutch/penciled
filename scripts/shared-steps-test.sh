#!/usr/bin/env bash
# Tests for steps that several callers share: how long accept.sh waits for a
# server, and which tag each desktop release job builds.
# Bash 3.2 compatible (macOS).
set -euo pipefail
cd "$(dirname "$0")/.."
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

fail() {
  echo "shared-steps-test: $*" >&2
  exit 1
}

# polls_until <n> [polls]: serve_on against a server that reports its address
# after n waits. Prints the address, or fails as serve_on does.
polls_until() (
  # shellcheck disable=SC2034 # read by serve_on
  bin=true now=""
  ready="$1"
  # shellcheck source=scripts/serve-helpers.sh
  . scripts/serve-helpers.sh
  waits=0
  sleep() {
    if [ "$waits" -eq 0 ]; then wait "$web_pid" || true; fi
    waits=$((waits + 1))
    if [ "$waits" -eq "$ready" ]; then
      echo "listening on http://127.0.0.1:1" >"$scratch/s.err"
    fi
  }
  serve_on data s ${2:+"$2"} 2>/dev/null
  echo "$web_url"
)
[ "$(polls_until 49 50)" = "http://127.0.0.1:1" ] || fail "50 polls: ready after 49 waits was refused"
if polls_until 60 50 >/dev/null; then fail "50 polls: ready after 60 waits was accepted"; fi
[ "$(polls_until 60)" = "http://127.0.0.1:1" ] || fail "default: ready after 60 waits was refused"
if polls_until 400 >/dev/null; then fail "default: ready after 400 waits was accepted"; fi
# The first server of accept.sh has always had 50.
# shellcheck disable=SC2016 # the text of accept.sh
grep -qxF 'serve_on "$web_data" serve 50' scripts/accept.sh || fail "accept.sh: the first server must get 50 polls"

# tag_step <job>: the script of that job's "Resolve tag" step.
workflow=.github/workflows/release-desktop.yml
tag_step() {
  awk -v job="  $1:" '
    /^  [a-z]+:$/ { on = ($0 == job); step = 0; body = 0 }
    on && /^      - name: / { step = ($0 ~ /Resolve tag$/); body = 0 }
    on && step && body { sub(/^          /, ""); print }
    on && step && /^        run: \|$/ { body = 1 }' "$workflow"
}
# want_tag <job> <shell>.<extension> <event> <input> <tag> <release_tag>
want_tag() {
  job="$1" run="$2" event="$3" input="$4" tag="$5" release="$6"
  tag_step "$job" >"$scratch/step.${run##*.}"
  [ -s "$scratch/step.${run##*.}" ] || fail "$job has no Resolve tag step"
  : >"$scratch/output"
  EVENT_NAME="$event" REF_NAME=v1.2.3 INPUT_TAG="$input" GITHUB_SHA=abcdef1234567 \
    GITHUB_OUTPUT="$scratch/output" "${run%%.*}" "$scratch/step.${run##*.}"
  printf 'tag=%s\nrelease_tag=%s\n' "$tag" "$release" >"$scratch/want"
  tr -d '\r' <"$scratch/output" | diff -u "$scratch/want" - || fail "$job: $event with input '$input'"
}
# macOS, Linux and publish read the meta job; Windows has its own step, where
# a tag of only spaces means no tag.
want_tag meta bash.sh push "" v1.2.3 v1.2.3
want_tag meta bash.sh workflow_dispatch v9 v9 v9
want_tag meta bash.sh workflow_dispatch "" dev-abcdef1 ""
want_tag meta bash.sh workflow_dispatch "  " "  " "  "
if command -v pwsh >/dev/null 2>&1; then
  want_tag windows pwsh.ps1 push "" v1.2.3 v1.2.3
  want_tag windows pwsh.ps1 workflow_dispatch v9 v9 v9
  want_tag windows pwsh.ps1 workflow_dispatch "" dev-abcdef1 ""
  want_tag windows pwsh.ps1 workflow_dispatch "  " dev-abcdef1 ""
elif [ -n "${CI:-}" ]; then
  fail "pwsh is missing, so the Windows tag step was not run"
else
  echo "shared-steps-test: pwsh not found; the Windows tag step was not run" >&2
fi
echo "shared-steps-test: ok"
