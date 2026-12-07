#!/usr/bin/env node
'use strict';
// Real Linux UDP -> DuckDB -> authenticated HTTP/browser -> restart.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const h = require('./runtime-helpers.cjs');
async function main() {
  const binary = h.binaryArg(process.argv.slice(2), true);
  const password = h.password(), env = {...h.cleanEnv(), VYOS_SFLOW_PASSWORD: password};
  const webport = await h.port(), udpport = await h.port('udp'), base = `http://127.0.0.1:${webport}`;
  const get = route => h.request(base + route, {auth: h.basic(password)});
  fs.mkdirSync('evidence', {recursive: true});
  await h.withTemp('vyos-sflow-e2e-', async tmp => {
    const service = new h.Service(binary, ['serve', '-data', tmp, '-addr', `127.0.0.1:${webport}`, '-listen', `127.0.0.1:${udpport}`, '-db-threads', '1'], env, path.resolve('evidence/e2e-server.log'));
    const options = {alive: () => service.alive()};
    const start = async () => { service.start(); await h.waitHealth(base, options); };
    const total = async () => (await get('/api/overview?range=1h')).totals.wire;
    try {
      await start();
      await h.request(base + '/api/overview?range=1h', {expected: 401});
      await h.send(Array.from({length: 10}, (_, i) => h.sflow(i + 1)), udpport);
      await h.waitFor(async () => await total() === 10 * 78 * 100, 'sFlow persisted byte total mismatch', options);
      // the first device to send is the only one: this machine, 127.0.0.1
      assert.deepEqual((({enforced, configured, agent}) => ({enforced, configured, agent}))((await get('/api/sources')).stream), {enforced: true, configured: true, agent: '127.0.0.1'});
      // Reuse sequence numbers across identities, with distinct flows so cross-observer dedup does not apply.
      await h.send([h.sflow(1, '192.0.2.99', 0, 40001), h.sflow(1, '127.0.0.1', 1, 40002)], udpport);
      const expected = 12 * 78 * 100;
      await h.waitFor(async () => await total() === expected, 'Distinct valid sFlow identities were rejected or deduplicated together', options);
      const rejected = [];
      for (let i = 0; i < 5; i++) rejected.push(h.netflow(), h.ipfix(), Buffer.from([0, 0, 0, 5]));
      await h.send(rejected, udpport); await h.sleep(2000);
      assert.equal(await total(), expected, 'Malformed or non-sFlow datagrams changed totals');
      // a second device (another source address) is refused and counted
      await h.send([h.sflow(1, '192.0.2.77', 0, 40003)], udpport, '127.0.0.1', '127.0.0.2'); await h.sleep(1500);
      assert.equal(await total(), expected, 'A second device was counted');
      assert.ok((await get('/api/sources')).stream.rejected_streams >= 1, 'Refused datagrams not counted');
      if (process.argv.includes('--browser')) h.run(process.execPath, [path.join(__dirname, 'browser-e2e.cjs')], {env: {...env, E2E_URL: base, E2E_PASSWORD: password}, timeout: 120000});
      await service.stop();
      assert.ok(fs.readdirSync(tmp).some(name => name.endsWith('.duckdb')), 'DuckDB file absent');
      await start(); assert.equal(await total(), expected, 'Restart lost or duplicated history');
      assert.equal((await get('/api/overview?range=48h')).totals.wire, expected);
      await h.request(base + '/api/overview?range=72h', {auth:h.basic(password),expected:400});
      const stream = (await get('/api/sources')).stream;
      await h.request(base + '/api/cleanup', {auth:h.basic(password),payload:{all:true,confirm:true}});
      assert.equal(await total(),0,'Clear-all left recent history');
      assert.deepEqual((await get('/api/sources')).stream,stream,'Clear-all changed receiver policy');
      await service.stop(); await start();
      assert.equal(await total(),0,'Cleared history reappeared after restart');
      // The same account remains authorized and a new identity is still accepted after cleanup/restart.
      await h.send([h.sflow(1,'192.0.2.100',42)],udpport);
      await h.waitFor(async () => await total() === 78 * 100,'Receiver did not resume after cleanup/restart',options);
      // freeing the place lets the next device in, and it is kept across a restart
      assert.equal((await h.request(base + '/api/cleanup/device', {auth:h.basic(password),payload:{confirm:true}})).released, '127.0.0.1');
      await h.send([h.sflow(2,'192.0.2.101',43,40010)],udpport,'127.0.0.1','127.0.0.2');
      await h.waitFor(async () => await total() === 2 * 78 * 100,'The next device was not taken after release',options);
      await service.stop(); await start();
      assert.equal((await get('/api/sources')).stream.agent,'127.0.0.2','The device was not kept across a restart');
      await h.send([h.sflow(3,'192.0.2.100',44,40011)],udpport); await h.sleep(1500);
      assert.equal(await total(), 2 * 78 * 100, 'The old device was taken back after the place moved');
      await service.stop();
      console.log('PASS real one-device sFlow (first source taken, others refused, release, restart) -> DuckDB -> API; malformed/NetFlow/IPFIX/auth rejection; restart persistence' + (process.argv.includes('--browser') ? '; real browser' : ''));
    } finally { await service.cleanup(); }
  });
}
if (require.main === module) h.cli(main);
module.exports = {main, sflow: h.sflow};
