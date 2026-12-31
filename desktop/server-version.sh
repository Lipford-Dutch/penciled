#!/usr/bin/env bash
# Asks the penciled server in an installed copy of the desktop app for its
# version and prints that, without the name: v1.2.3, or dev-1a2b3c4 in a dry run.
# The release workflow runs it on every installer.
# Usage: server-version.sh <folder that holds resources/>
set -euo pipefail
server="$1/resources/bin/penciled"
[ -e "$server" ] || server="$server.exe"
said="$("$server" version)"
[[ "$said" == "penciled "* ]] || {
  echo "server-version.sh: the server says '$said'" >&2
  exit 1
}
echo "${said#penciled }"
