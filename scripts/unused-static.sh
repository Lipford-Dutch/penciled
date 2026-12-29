#!/usr/bin/env bash
# Fails when a stylesheet has a class no page uses, or an embedded icon is
# never drawn. A replacement deletes what it replaces.
# Bash 3.2 compatible (macOS).
set -euo pipefail
cd "$(dirname "$0")/.."

static=internal/web/static
templates="internal/web/templates internal/admin/templates"
found=0

# Every word on a line that sets a class, in the templates, the scripts and
# the Go code that builds the icons. Loose on purpose: a class this misses is
# only one that shares its name with another word on such a line.
# shellcheck disable=SC2086 # two folders
used="$(grep -rh 'class' $templates "$static"/*.js internal/web/assets.go |
  tr -c 'A-Za-z0-9_-' '\n' | sort -u)"

for css in "$static"/*.css; do
  classes="$(awk '
    {
      line = $0; out = ""
      while (line != "") {
        if (comment) {
          i = index(line, "*/")
          if (!i) break
          comment = 0; line = substr(line, i + 2)
        } else {
          i = index(line, "/*")
          if (!i) { out = out line; break }
          out = out substr(line, 1, i - 1); comment = 1; line = substr(line, i + 2)
        }
      }
      if (out !~ /url\(/) print out
    }' "$css" | grep -oE '\.[A-Za-z_][A-Za-z0-9_-]*' | cut -c2- | sort -u)"
  for class in $classes; do
    if ! grep -qxF -- "$class" <<<"$used"; then
      echo "unused-static: $css: .$class is on no page" >&2
      found=1
    fi
  done
done

for svg in "$static"/icons/*.svg; do
  name="$(basename "$svg" .svg)"
  # shellcheck disable=SC2086 # two folders
  if ! grep -rqE "icon(Sm)? \"$name\"" $templates; then
    echo "unused-static: $svg is never drawn" >&2
    found=1
  fi
done

exit "$found"
