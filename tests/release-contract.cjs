const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {execFileSync} = require('node:child_process');
const root = path.resolve(__dirname, '..');
const files = [...new Set(execFileSync('git', ['ls-files', '-c', '-o', '--exclude-standard', '-z'], {cwd: root, encoding: 'utf8'}).split('\0').filter(f => f && fs.existsSync(path.join(root, f))))];
// The project website is the one legitimate Python user in this repo:
// site/build.py and site/mdlite.py build the GitHub Pages site and the
// pages workflow runs them. They never ship in the release archive, so
// the interpreter ban below exempts the website machinery (site/ and
// .github/workflows/pages.yml) and covers everything else.
const isWebsite = f => f.startsWith('site/') || f === '.github/workflows/pages.yml';
assert.deepEqual(files.filter(f => !isWebsite(f) && /\.(py|pyc|pyo|pyw)$/i.test(f)), [], 'obsolete interpreter files remain');
for (const f of files.filter(f => !isWebsite(f) && /^(packaging|scripts|\.github\/workflows)\//.test(f))) {
  if (!fs.statSync(path.join(root, f)).isFile()) continue;
  assert.doesNotMatch(fs.readFileSync(path.join(root, f), 'utf8'), /\bpython(?:2|3)?\b/i, `obsolete interpreter call in ${f}`);
}
const readme = fs.readFileSync(path.join(root, 'README.md'), 'utf8');
assert.deepEqual([...readme.matchAll(/^### (\d)\./gm)].map(m => m[1]), ['1', '2', '3']);
assert.match(readme, /^\.\/vyos-sflow serve$/m);
assert.match(readme, /\.\/vyso_sflow_data/);
assert.doesNotMatch(readme, /-agent\b|-sub-agent\b|v1\.0\.[01]/);
// VERSION is the single source of truth for the release version:
// the newest CHANGELOG section names the same version, the binary
// embeds the file, and scripts/version.sh check (run in CI) holds
// every static copy to it.
const release = fs.readFileSync(path.join(root, 'VERSION'), 'utf8').trim();
assert.match(release, /^\d+\.\d+\.\d+$/, 'VERSION is not X.Y.Z');
const changelog = fs.readFileSync(path.join(root, 'CHANGELOG.md'), 'utf8');
assert.equal(changelog.match(/^## (\d+\.\d+\.\d+)\s*$/m)?.[1], release, 'newest changelog version differs from VERSION');
const archiveRoot = `vyos-sflow-${release}-linux-amd64`;
const quickStart = readme.split('### 2. Download and run')[1]?.match(/```sh\r?\n([\s\S]*?)```/)?.[1];
assert.ok(quickStart, 'beginner download block is missing');
function verifyDownloads(text, artifact) {
  const downloads = [...text.matchAll(/https:\/\/github\.com\/githubflyideas\/vyos-sflow\/releases\/download\/v([^/\s]+)\/([^\s]+)/g)];
  assert.equal(downloads.length, 2, 'expected explicit artifact and checksum downloads');
  for (const [, tag] of downloads) assert.equal(tag, release, 'download version differs from VERSION');
  assert.deepEqual(downloads.map(m => m[2]), [artifact, 'SHA256SUMS']);
  assert.match(text, /sha256sum --ignore-missing -c SHA256SUMS/);
}
verifyDownloads(quickStart, `${archiveRoot}.tar.gz`);
assert.ok(quickStart.includes(`tar -xzf ${archiveRoot}.tar.gz &&`), 'extraction filename differs from download');
assert.ok(quickStart.includes(`cd ${archiveRoot} &&`), 'working directory differs from archive root');
assert.match(quickStart, /\.\/vyos-sflow serve\s*$/);
const installGuide = fs.readFileSync(path.join(root, 'docs/VYOS.md'), 'utf8');
const installBlock = installGuide.match(/```(?:sh|bash)\r?\n([\s\S]*?)```/)?.[1];
assert.ok(installBlock, 'service installation block is missing');
verifyDownloads(installBlock, `${archiveRoot}.run`);
assert.ok(installBlock.includes(`sudo bash ${archiveRoot}.run`), 'installer invocation differs from download');
const versionGo = fs.readFileSync(path.join(root, 'version.go'), 'utf8');
assert.match(versionGo, /\/\/go:embed VERSION/, 'binary version does not embed the VERSION file');
const startup = fs.readFileSync(path.join(root, 'cmd/vyos-sflow/startup.go'), 'utf8');
assert.doesNotMatch(startup, /var version = "/, 'default binary version is a literal, not the VERSION file');
// Dynamic files read VERSION; none carries a version literal of its
// own. The systemd unit cannot read it, so it carries none at all.
for (const file of ['packaging/setup.sh', 'packaging/install.sh', 'scripts/build-self-installer.sh', 'Dockerfile', '.github/workflows/ci.yml', '.github/workflows/docker.yml', '.github/workflows/readme-screenshots.yml']) {
  const text = fs.readFileSync(path.join(root, file), 'utf8');
  assert.ok(text.includes('VERSION'), `${file} does not read VERSION`);
  assert.doesNotMatch(text, /vyos-sflow(?:-|: | v?)\d+\.\d+\.\d+/, `version literal in ${file}`);
}
assert.doesNotMatch(fs.readFileSync(path.join(root, 'packaging/vyos-sflow.service'), 'utf8'), /\d+\.\d+\.\d+/, 'systemd unit carries a version');
for (const f of ['README.md', ...fs.readdirSync(root).filter(f => /^README\..+\.md$/.test(f)), ...fs.readdirSync(path.join(root, 'docs')).filter(f => f.endsWith('.md')).map(f => `docs/${f}`)]) {
  const text = fs.readFileSync(path.join(root, f), 'utf8');
  for (const m of text.matchAll(/\]\(([^)]+)\)/g)) {
    if (/^(?:https?:|#)/.test(m[1])) continue;
    assert.ok(fs.existsSync(path.resolve(root, path.dirname(f), m[1].split('#')[0])), `broken link in ${f}: ${m[1]}`);
  }
}
assert.ok(fs.existsSync(path.join(root, 'docs/images/vyos-sflow-logo.png')));
// Licensing: Apache-2.0 only, with NOTICE and trademark reservation shipped in the release archive.
const license = fs.readFileSync(path.join(root, 'LICENSE'), 'utf8');
assert.match(license, /^\s*Apache License\s+Version 2\.0, January 2004/, 'LICENSE is not the Apache-2.0 text');
assert.ok(license.includes('END OF TERMS AND CONDITIONS'), 'LICENSE text is incomplete');
for (const f of ['LICENSE.md', 'ADDITIONAL-USE-GRANT.md', 'ADDITIONAL_TERMS.md']) assert.ok(!files.includes(f), `conflicting license file ${f} is tracked`);
for (const f of ['NOTICE', 'TRADEMARKS.md', 'THIRD_PARTY_NOTICES.md']) assert.ok(files.includes(f), `${f} is missing`);
for (const f of files.filter(f => f !== 'CHANGELOG.md' && f !== 'tests/release-contract.cjs' && fs.statSync(path.join(root, f)).isFile() && /\.(md|go|js|cjs|sh|yml|html|json)$|^NOTICE$/.test(f))) {
  assert.doesNotMatch(fs.readFileSync(path.join(root, f), 'utf8'), /PolyForm|Additional Use Grant|Registration License/i, `non-Apache license terms referenced in ${f}`);
}
assert.match(readme, /Apache License 2\.0\]\(LICENSE\)/);
assert.match(readme, /TRADEMARKS\.md/);
const packageStep = fs.readFileSync(path.join(root, '.github/workflows/ci.yml'), 'utf8').match(/^\s*cp README\.md (.*) "\$target\/"$/m)?.[1].split(/\s+/);
assert.ok(packageStep, 'release packaging copy step is missing');
for (const f of ['LICENSE', 'NOTICE', 'TRADEMARKS.md', 'THIRD_PARTY_NOTICES.md', 'VERSION']) assert.ok(packageStep.includes(f), `${f} is not packaged`);
for (const f of ['LICENSE.md', 'ADDITIONAL-USE-GRANT.md']) assert.ok(!packageStep.includes(f), `${f} is still packaged`);
// Baseline x86-64 promise: GOAMD64 pinned to v1 in the release build
// and the Docker image, the build runner pinned (never ubuntu-latest,
// whose precompiled libraries can move above baseline), and the exact
// binary run on an emulated qemu64 CPU before it is packaged.
const ci = fs.readFileSync(path.join(root, '.github/workflows/ci.yml'), 'utf8');
assert.match(ci, /^\s*GOAMD64: v1$/m, 'release build does not pin GOAMD64=v1');
assert.match(ci, /qemu-x86_64 -cpu qemu64/, 'release build has no qemu64 baseline guard');
assert.doesNotMatch(ci, /runs-on: ubuntu-latest/, 'release build runner is not pinned');
const dockerfile = fs.readFileSync(path.join(root, 'Dockerfile'), 'utf8');
assert.match(dockerfile, /GOAMD64=v1/, 'Docker image build does not pin GOAMD64=v1');
console.log('PASS release source layout, runnable quick start, logo, documentation links and Apache-2.0 license/package consistency');
