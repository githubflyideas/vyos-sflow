#!/bin/sh
# Builds the static demo of the web UI into $1 (default dist-demo): the UI as
# shipped, the manual, the recording in scripts/demo/data.json and demo.js,
# which answers the UI's requests from it. Serve the directory as plain files;
# the website publishes it at demo/ (.github/workflows/pages.yml).
#
# To record data.json again (on a machine where Go and Playwright run):
#   go run ./scripts/demo/recorder -data /tmp/demo-db -addr 127.0.0.1:18066 &
#   (wait for "serving", then about two minutes of live traffic)
#   node scripts/demo/record.cjs http://127.0.0.1:18066 /tmp/demo/data.json
# and drop the /api/manual answers from it (the build adds the manual).
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:-$root/dist-demo}
# $out is emptied first: never the root, the repository or the home directory
case ${out%/} in
  ""|.|..|"$root"|"${HOME%/}") echo "build.sh: refusing to empty '$out'" >&2; exit 1 ;;
esac
rm -rf "$out"; mkdir -p "$out/demo/manual/images"
cp -R "$root/internal/web/static/." "$out/"
cp "$here/demo.js" "$here/data.json" "$out/demo/"
cp "$root/docs/MANUAL.md" "$out/demo/manual/MANUAL.en.md"
cp "$root"/docs/images/*.png "$out/demo/manual/images/"
# load the demo before the UI; the light logo is the shipped file and the
# dark one is generated the same way the server generates it
node - "$out" <<'JS'
const fs = require('fs'), path = require('path'), out = process.argv[2];
const edit = (f, pairs) => {
  let s = fs.readFileSync(path.join(out, f), 'utf8');
  for (const [a, b] of pairs) { if (!s.includes(a)) throw new Error(f + ': ' + a); s = s.replace(a, b); }
  fs.writeFileSync(path.join(out, f), s);
};
const css = 'link rel="stylesheet" href="app.css">';
edit('index.html', [
  ['<' + css, '<' + css + '\n<script src="demo/demo.js"></script>\n<style>.demo-ribbon{position:relative;z-index:100;padding:6px 12px;line-height:18px;text-align:center;font:13px system-ui,sans-serif;background:#2a78d6;color:#fff}.demo-ribbon a{color:#fff;text-decoration:underline}</style>'],
  ['src="/logo?wide=1"', 'src="logo-wide.svg?wide=1"'],
  ['src="/logo"', 'src="logo.svg"'],
]);
edit('theme.js', [
  ["want = '/logo?dark=' + (w || DARK[x] ? 1 : 0) + (w ? '&wide=1' : '')",
   "want = w ? 'logo-wide-dark.svg?wide=1' : (DARK[x] ? 'logo-dark.svg' : 'logo.svg')"],
]);
// the shipped dark artwork wins; the filter only fills in a missing file,
// the same fallback the server uses
for (const [from, to] of [['logo.svg', 'logo-dark.svg'], ['logo-wide.svg', 'logo-wide-dark.svg']]) {
  if (fs.existsSync(path.join(out, to))) continue;
  const s = fs.readFileSync(path.join(out, from), 'utf8');
  const i = s.indexOf('>');
  if (i < 0) throw new Error(from + ': not an SVG');
  fs.writeFileSync(path.join(out, to), s.slice(0, i + 1) + '<style>image{filter:invert(1) hue-rotate(180deg)}</style>' + s.slice(i + 1));
}
JS
touch "$out/.nojekyll"
echo "demo built in $out"
