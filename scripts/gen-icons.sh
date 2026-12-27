#!/usr/bin/env bash
# Renders the app icon from the SVG sources in design/.
# Needs Google Chrome (or Chromium) and nothing else; the rendered PNGs are
# committed, so building the app never runs this script.
set -euo pipefail
cd "$(dirname "$0")/.."
chrome="${CHROME:-$(command -v google-chrome || command -v chromium || command -v chromium-browser || true)}"
if [ -z "$chrome" ]; then
  echo "gen-icons: install Google Chrome or Chromium, or set CHROME" >&2
  exit 1
fi
render() { # render <svg> <png> <width> <height> <transparent>
  local extra=()
  [ "$5" = transparent ] && extra+=(--default-background-color=00000000)
  "$chrome" --headless=new --no-sandbox --disable-gpu --hide-scrollbars \
    --force-device-scale-factor=1 "${extra[@]}" \
    --window-size="$3,$4" --screenshot="$2" "file://$(pwd)/$1" >/dev/null 2>&1
}
render design/app-icon.svg resources/icon.png 1024 1024 opaque
render design/app-icon-foreground.svg resources/icon-foreground.png 432 432 transparent
