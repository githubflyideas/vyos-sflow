'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
test('embedded Web logo is the unchanged vyos-sflow project artwork', () => {
  const svg=fs.readFileSync(path.join(__dirname,'static/logo.svg'),'utf8');
  const image=svg.match(/href="data:image\/png;base64,([A-Za-z0-9+/=]+)"/);
  assert.ok(image,'Web logo must embed the approved project PNG');
  assert.deepEqual(Buffer.from(image[1],'base64'),fs.readFileSync(path.join(__dirname,'../../docs/images/vyos-sflow-logo.png')));
  assert.match(svg,/<title>vyos-sflow<\/title>/);
  assert.doesNotMatch(svg,/traffic66/i);
});
test('the header logo is the same artwork laid out wide', () => {
  const svg=fs.readFileSync(path.join(__dirname,'static/logo-wide.svg'),'utf8');
  const image=svg.match(/href="data:image\/png;base64,([A-Za-z0-9+/=]+)"/);
  assert.ok(image,'the wide logo must embed the project PNG');
  assert.deepEqual(Buffer.from(image[1],'base64'),fs.readFileSync(path.join(__dirname,'../../docs/images/vyos-sflow-logo-wide.png')));
  assert.match(fs.readFileSync(path.join(__dirname,'static/index.html'),'utf8'),/class="logo" src="\/logo\?wide=1"/);
});

test('the logo artwork is transparent, with a dark variant and favicon', () => {
  // PNG IHDR colour type 6 is RGBA: no white or black box baked in
  for (const f of ['../../docs/images/vyos-sflow-logo.png',
                   '../../docs/images/vyos-sflow-logo-wide.png',
                   '../../docs/images/vyos-sflow-logo-dark.png',
                   'static/favicon.png']) {
    const png = fs.readFileSync(path.join(__dirname, f));
    assert.equal(png[25], 6, f + ' must carry an alpha channel');
  }
  for (const f of ['static/logo-dark.svg', 'static/logo-wide-dark.svg']) {
    const svg = fs.readFileSync(path.join(__dirname, f), 'utf8');
    const image = svg.match(/href="data:image\/png;base64,([A-Za-z0-9+/=]+)"/);
    assert.ok(image, f + ' must embed the dark project PNG');
    assert.deepEqual(Buffer.from(image[1], 'base64'),
      fs.readFileSync(path.join(__dirname, '../../docs/images/vyos-sflow-logo-dark.png')));
  }
  const light = fs.readFileSync(path.join(__dirname, '../../docs/images/vyos-sflow-logo.png'));
  const dark = fs.readFileSync(path.join(__dirname, '../../docs/images/vyos-sflow-logo-dark.png'));
  assert.notDeepEqual(dark, light, 'dark logo must differ from the light one');
  assert.match(fs.readFileSync(path.join(__dirname, 'static/index.html'), 'utf8'),
    /rel="icon" href="favicon\.png"/);
});
