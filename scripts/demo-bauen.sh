#!/usr/bin/env bash
# Baut die Online-Demo nach ZIEL (Standard: _site/demo): das Programm als WebAssembly, die unveränderte Oberfläche
# aus web/ und die Demo-Teile aus demo/. Aufruf aus dem Projektordner: scripts/demo-bauen.sh [ZIEL]
# Läuft unter Linux (GNU sed), z. B. in GitHub Actions.
set -euo pipefail
cd "$(dirname "$0")/.."
ziel="${1:-_site/demo}"
rm -rf "$ziel"
mkdir -p "$ziel"

# Oberfläche übernehmen. Absolute Adressen (/api/…, /bilder/…, /lageplan3d.js) werden relativ, weil die Demo in
# einem Unterordner liegt und der Service Worker nur Anfragen in seinem Ordner abfangen kann.
cp -r web/. "$ziel/"
for f in "$ziel"/*.js; do
  sed -i -E "s#(['\"\`])/(api|bilder)/#\1\2/#g; s#import\('/#import('./#g" "$f"
done
if grep -nE "(['\"\`])/[a-z]" "$ziel"/*.js | grep -vE "(['\"\`])/(/|\*)" | grep -E "(['\"\`])/(api|bilder|[a-z0-9]+\.(js|css|svg|png))" ; then
  echo "Absolute Adressen übrig (siehe oben) – bitte in scripts/demo-bauen.sh ergänzen" >&2
  exit 1
fi

# index.html: Die Oberflächen-Skripte lädt demo-start.js, sobald das Programm bereit ist.
skripte=$(grep -o '<script src="[^"]*"></script>' web/index.html | sed -E 's#<script src="([^"]*)"></script>#"\1"#' | paste -sd, -)
grep -v '<script src="' web/index.html \
  | sed -e 's#<title>Kleingarten-Manager</title>#<title>Kleingarten-Manager – Online-Demo</title>\n<meta name="description" content="Online-Demo des Kleingarten-Managers mit einem erfundenen Verein. Nichts wird gespeichert.">#' \
        -e 's#</head>#<style>button.quit { display: none !important; } /* »Beenden« gibt es in der Demo nicht */</style>\n</head>#' \
        -e "s#</body>#<script>window.DEMO_SKRIPTE = [${skripte}];</script>\n<script src=\"demo-fs.js\"></script>\n<script src=\"wasm_exec.js\"></script>\n<script src=\"demo-start.js\"></script>\n</body>#" \
  > "$ziel/index.html"

cp demo/demo-fs.js demo/demo-start.js demo/sw.js "$ziel/"
wasm_exec="$(go env GOROOT)/lib/wasm/wasm_exec.js"
[ -f "$wasm_exec" ] || wasm_exec="$(go env GOROOT)/misc/wasm/wasm_exec.js"
cp "$wasm_exec" "$ziel/"
GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o "$ziel/km.wasm" .
echo "Demo gebaut: $ziel ($(du -sh "$ziel" | cut -f1))"
