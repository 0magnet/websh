#!/bin/sh
# Builds the itch.io bundle in OUTDIR from docs/ (run build.sh first): no
# auto-update, no canonical or social meta, and the filesystem kept in memory.
# usage: scripts/itch.sh OUTDIR
set -eu
out=${1:?usage: scripts/itch.sh OUTDIR}
cd "$(dirname "$0")/.."

rm -rf "$out"
mkdir -p "$out/go"
for f in main.wasm wasm_exec.js jsfs.js proc.js vnet.js; do cp "docs/$f" "$out/$f"; done
cp docs/go/wasm_exec.js "$out/go/wasm_exec.js"

sed \
	-e 's#a filesystem that survives reloads#an in-memory filesystem#' \
	-e '/<link rel="canonical"/d' \
	-e '/<meta property="og:/d' \
	-e '/<meta name="twitter:/d' \
	-e '/<script type="application\/ld+json">/,/<\/script>/d' \
	-e '/<script src="update.js">/d' \
	-e 's#against an in-browser filesystem backed by IndexedDB — files you create survive a page reload#against an in-browser filesystem held in memory — nothing is stored in your browser, so files are gone when the page closes#' \
	-e '/^<div id="terminal"><\/div>$/a\
<script>\
  // Hosted on an origin other pages share: keep everything in memory.\
  window.WEBSH_PERSIST = false;\
</script>' \
	docs/index.html >"$out/index.html"
