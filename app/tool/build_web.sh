#!/bin/sh
# Builds the browser version for the /app/ address of the server, together with
# the fonts it needs, so that it runs where Google's servers are not reachable.
set -eu
cd "$(dirname "$0")/.."
flutter build web --release --base-href /app/ --no-web-resources-cdn
engine="$(dirname "$(readlink -f "$(command -v flutter)")")/cache/flutter_web_sdk/lib/_engine/engine"
{
  grep -ohE "(notosanssc|notosanssymbols|notosans)/v[0-9]+/[^']+\.woff2" "$engine/font_fallback_data.dart"
  grep -ohE "roboto/v[0-9]+/[^']+\.woff2" "$engine/canvaskit/fonts.dart"
} | sort -u > build/fonts.txt
while read -r f; do
  mkdir -p "build/fonts/$(dirname "$f")" "build/web/fonts/$(dirname "$f")"
  [ -s "build/fonts/$f" ] || printf 'url = "https://fonts.gstatic.com/s/%s"\noutput = "build/fonts/%s"\n' "$f" "$f"
done < build/fonts.txt > build/fonts.curl
[ ! -s build/fonts.curl ] || curl --fail --silent --show-error --parallel --config build/fonts.curl
while read -r f; do cp "build/fonts/$f" "build/web/fonts/$f"; done < build/fonts.txt
find build/web -name "*.symbols" -delete
find build/web \( -name "*.js" -o -name "*.wasm" -o -name "*.json" -o -name "*.otf" \) -exec gzip -9kf {} +
