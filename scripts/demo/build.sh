#!/bin/sh
# Builds the static demo of the web UI into $1 (default dist-demo): the UI as
# shipped, every language, the manual, the recording in scripts/demo/data.json
# and demo.js, which answers the UI's requests from it. Serve the directory as
# plain files (GitHub Pages).
#
# To record data.json again (on a machine where Go and Playwright run):
#   go run ./scripts/demo/recorder -data /tmp/demo-db -addr 127.0.0.1:18066 &
#   (wait for "serving", then about two minutes of live traffic)
#   node scripts/demo/record.cjs http://127.0.0.1:18066 /tmp/demo/data.json
# and drop the /api/manual answers (build.sh adds the manual itself).
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:-$root/dist-demo}
rm -rf "$out"; mkdir -p "$out/demo/manual/images"
cp -R "$root/internal/web/static/." "$out/"
cp "$here/demo.js" "$here/data.json" "$out/demo/"
cp "$root/docs/MANUAL.md" "$out/demo/manual/MANUAL.en.md"
cp "$root"/docs/images/*.png "$out/demo/manual/images/" 2>/dev/null || true
# load the demo before the UI, and keep the ribbon above the sticky header
python3 - "$out/index.html" <<'PY'
import sys
p = sys.argv[1]; s = open(p, encoding='utf-8').read()
a = '<link rel="stylesheet" href="app.css">'
assert a in s
s = s.replace(a, a + '\n<script src="demo/demo.js"></script>\n<style>.demo-ribbon{position:relative;z-index:100;padding:6px 12px;line-height:18px;text-align:center;font:13px system-ui,sans-serif;background:#2a78d6;color:#fff}.demo-ribbon a{color:#fff;text-decoration:underline}</style>', 1)
s = s.replace('src="/logo?wide=1"', 'src="logo-wide.svg?wide=1"').replace('src="/logo"', 'src="logo.svg"')
open(p, 'w', encoding='utf-8').write(s)
# the logo the server would send is the shipped file itself
t = p.replace('index.html', 'theme.js'); s = open(t, encoding='utf-8').read()
a, b = "var q = '/logo?dark=' + (DARK[x] ? 1 : 0);", "want = q + (w ? '&wide=1' : '')"
assert a in s and b in s
s = s.replace(a, "var q = 'logo.svg?dark=' + (DARK[x] ? 1 : 0);").replace(b, "want = w ? 'logo-wide.svg?wide=1&dark=' + (DARK[x] ? 1 : 0) : q")
open(t, 'w', encoding='utf-8').write(s)
PY
touch "$out/.nojekyll"
echo "demo built in $out"
