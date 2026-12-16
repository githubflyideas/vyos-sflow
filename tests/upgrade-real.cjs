#!/usr/bin/env node
'use strict';
// Real upgrade drill: a database written by an earlier release's own binary
// (not a seeded fixture) is opened by the binary under test.
// usage: node tests/upgrade-real.cjs OLD_BINARY OLD_LABEL NEW_BINARY
//   OLD_LABEL is "1.3.6" (can only run the default) or the version of any release from 1.5.1 on
//   (it also takes retention-days 2 or 6, which every one of them accepts).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {spawn} = require('node:child_process');
const h = require('./runtime-helpers.cjs');

const PACKETS = 10, TOTAL = PACKETS * 78 * 100;

// The earlier release writes a database; the binary under test opens it.
// expect: 'ok' (starts, history intact) or 'refuse' (exits, nothing changed, needs consent).
function matrix(label) {
  if (label === '1.3.6') return [
    {name: '1.3.6 -> default', old: [], now: [], expect: 'ok'},
    {name: '1.3.6 -> retention-days 7', old: [], now: ['-retention-days', '7'], expect: 'ok'},
    {name: '1.3.6 -> retention-days 3', old: [], now: ['-retention-days', '3'], expect: 'ok'},
  ];
  return [
    {name: `${label} default -> default`, old: [], now: [], expect: 'ok'},
    {name: `${label} default -> retention-days 4`, old: [], now: ['-retention-days', '4'], expect: 'ok'},
    {name: `${label} days 6 -> days 6`, old: ['-retention-days', '6'], now: ['-retention-days', '6'], expect: 'ok'},
    {name: `${label} days 6 -> days 7`, old: ['-retention-days', '6'], now: ['-retention-days', '7'], expect: 'ok'},
    {name: `${label} days 6 -> days 3 needs consent`, old: ['-retention-days', '6'], now: ['-retention-days', '3'], expect: 'refuse'},
    {name: `${label} days 6 -> days 3 with consent`, old: ['-retention-days', '6'], now: ['-retention-days', '3', '-accept-48h-retention'], expect: 'ok'},
    {name: `${label} days 6 -> default needs consent`, old: ['-retention-days', '6'], now: [], expect: 'refuse'},
    {name: `${label} days 6 -> days 8 is rejected`, old: ['-retention-days', '6'], now: ['-retention-days', '8'], expect: 'refuse'},
  ];
}

async function main() {
  const [oldBin, label, newBin] = process.argv.slice(2).map((a, i) => i === 1 ? a : path.resolve(a));
  assert.ok(oldBin && label && newBin, 'usage: upgrade-real.cjs OLD_BINARY OLD_LABEL NEW_BINARY');
  const password = h.password(), env = {...h.cleanEnv(), VYOS_SFLOW_PASSWORD: password};
  fs.mkdirSync('evidence', {recursive: true});
  const log = path.resolve('evidence/upgrade-real.log');
  for (const c of matrix(label)) {
    await h.withTemp('vyos-sflow-upgrade-', async tmp => {
      const webport = await h.port(), udpport = await h.port('udp'), base = `http://127.0.0.1:${webport}`;
      const common = port => ['serve', '-data', tmp, '-addr', `127.0.0.1:${webport}`, '-listen', `127.0.0.1:${udpport}`, '-db-threads', '1'];
      const get = route => h.request(base + route, {auth: h.basic(password)});
      // 1. the earlier release writes the history
      const first = new h.Service(oldBin, [...common(), ...c.old], env, log);
      try {
        first.start(); await h.waitHealth(base, {alive: () => first.alive()});
        await h.send(Array.from({length: PACKETS}, (_, i) => h.sflow(i + 1)), udpport);
        await h.waitFor(async () => (await get('/api/overview?range=1h')).totals.wire === TOTAL, c.name + ': the old release did not store the traffic', {alive: () => first.alive()});
        await first.stop();
      } finally { await first.cleanup(); }
      const before = fs.readdirSync(tmp).sort();
      // 2. the binary under test opens that database
      const second = new h.Service(newBin, [...common(), ...c.now], env, log);
      try {
        second.start();
        if (c.expect === 'ok') {
          await h.waitHealth(base, {alive: () => second.alive()});
          assert.equal((await get('/api/overview?range=1h')).totals.wire, TOTAL, c.name + ': history changed by the upgrade');
          const st = await get('/api/status');
          const want = c.now.includes('-retention-days') ? Number(c.now[c.now.indexOf('-retention-days') + 1]) : 2;
          assert.equal(st.history_days, want, c.name + ': history_days');
          await second.stop();
          // and it starts again, as a service is restarted
          second.start(); await h.waitHealth(base, {alive: () => second.alive()});
          assert.equal((await get('/api/overview?range=1h')).totals.wire, TOTAL, c.name + ': history lost on the next restart');
          await second.stop();
        } else {
          const code = await Promise.race([second.exited, h.sleep(20000).then(() => 'still running')]);
          assert.ok(code !== 'still running' && code !== 0, c.name + ': should have refused to start (exit ' + code + ')');
          second.child = null;
          assert.deepEqual(fs.readdirSync(tmp).sort(), before, c.name + ': a refused start changed the data directory');
        }
      } finally { await second.cleanup(); }
      console.log('ok   ' + c.name);
    });
  }
  console.log('PASS upgrade from ' + label + ' with its own binary');
}
h.cli(main);
