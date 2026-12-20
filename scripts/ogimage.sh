#!/usr/bin/env bash
# Draw the share image of the repository (GitHub's social preview) from
# scripts/ogimage/og.html with headless Chrome, 1280x640, into OUT
# (dist/ogimage.png). Upload it in the repository's settings, under Social
# preview.
#
# Usage: ogimage.sh [OUT]
# CHROME names the Chrome or Chromium to run when it is not found.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/dist/ogimage.png}"

chrome="${CHROME:-}"
if [[ -z "$chrome" ]]; then
  for c in "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
    "/Applications/Chromium.app/Contents/MacOS/Chromium" \
    google-chrome chromium chromium-browser; do
    if command -v "$c" >/dev/null 2>&1 || [[ -x "$c" ]]; then
      chrome="$c"
      break
    fi
  done
fi
if [[ -z "$chrome" ]]; then
  echo "ogimage: no Chrome found; set CHROME to the browser to run" >&2
  exit 1
fi

# a profile of its own, so that a Chrome already open does not take the run
profile="$(mktemp -d)"
trap 'rm -rf "$profile"' EXIT
mkdir -p "$(dirname "$out")"

# the time budget lets the web fonts come in
"$chrome" --headless=new --disable-gpu --hide-scrollbars --no-first-run \
  --user-data-dir="$profile" --force-device-scale-factor=1 \
  --window-size=1280,640 --timeout=25000 --virtual-time-budget=6000 \
  --screenshot="$out" \
  "file://$root/scripts/ogimage/og.html" 2>/dev/null
echo "ogimage: wrote $out"
