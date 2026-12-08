// Records what the web UI asks the API for, for the static demo.
// node record.cjs http://127.0.0.1:18066 out/data.json
const {chromium} = require('playwright');
const fs = require('fs');
const [base, out] = process.argv.slice(2);
const keyOf = u => {
  const q = [...u.searchParams].filter(([k]) => !['tz', '_'].includes(k)).sort().map(([k, v]) => k + '=' + v).join('&');
  return u.pathname + (q ? '?' + q : '');
};
(async () => {
  const b = await chromium.launch();
  const ctx = await b.newContext({viewport: {width: 1440, height: 900}, timezoneId: 'UTC'});
  const p = await ctx.newPage();
  const responses = {};
  p.on('response', async r => {
    const u = new URL(r.url());
    if (!u.pathname.startsWith('/api/') || r.request().method() !== 'GET' || !r.ok()) return;
    if (u.searchParams.has('from')) return; // history windows are fetched below
    const ct = r.headers()['content-type'] || '';
    try { responses[keyOf(u)] = ct.includes('json') ? await r.json() : {__text: await r.text(), __type: ct}; } catch {}
  });
  const login = await p.request.post(base + '/api/login', {data: {user: 'demo', password: 'demo'}});
  if (!login.ok()) throw new Error('login ' + login.status());
  const seen = new Set();
  const visit = async h => { if (seen.has(h)) return; seen.add(h); await p.goto(base + '/' + h); await p.waitForTimeout(1500); };
  const R = ['15m', '30m', '1h', '2h', '4h', '6h', '8h', '12h', '18h', '1d', '2d'], D = ['host', 'app', 'proto', 'as'];
  for (const r of R) {
    await visit(`#v=overview&r=${r}`);
    await visit(`#v=topn&r=${r}`);
    for (const od of ['in', 'out']) await visit(`#v=topn&r=${r}&od=${od}`);
    for (const d of D) await visit(`#v=topn&r=${r}&dim=${d}&tm=table`);
    await visit(`#v=records&r=${r}`);
    await visit(`#v=sources&r=${r}`);
  }
  for (const v of ['history', 'help', 'account', 'cleanup']) await visit(`#v=${v}`);
  for (const lang of ['en', 'zh', 'ja', 'hi', 'es', 'ar', 'fr', 'bn', 'pt', 'ru', 'id', 'ur', 'de', 'vi', 'ko']) {
    const m = await p.request.get(base + '/api/manual?lang=' + lang);
    if (m.ok()) responses['/api/manual?lang=' + lang] = {__text: await m.text(), __type: m.headers()['content-type']};
  }
  // History day tabs: every two-hour window starting on each whole hour, so
  // any whole-hour time zone finds its stretches.
  const st = responses['/api/status'];
  const now = Date.now(), H = 36e5, top = Math.floor(now / H) * H;
  const windows = {};
  const dims = [['client', 33], ['server', 33], ['app', 66], ['proto', 66], ['as', 66]];
  for (let s = top - 8 * 24 * H; s <= top - 2 * 24 * H; s += H) {
    for (const [dim, limit] of dims) {
      const q = new URLSearchParams({range: '1h', from: String(s), to: String(s + 2 * H), dim, limit: String(limit), tz: '0'});
      const r = await p.request.get(base + '/api/topn?' + q);
      if (r.ok()) windows[`${dim}|${limit}|${(top - s) / H}`] = await r.json();
    }
  }
  const logos = {};
  for (const d of [0, 1]) for (const w of [0, 1]) {
    const r = await p.request.get(`${base}/logo?dark=${d}${w ? '&wide=1' : ''}`);
    fs.writeFileSync(require('path').join(require('path').dirname(out), `logo-d${d}w${w}` + (r.headers()['content-type'].includes('svg') ? '.svg' : '.png')), await r.body());
  }
  fs.writeFileSync(out, JSON.stringify({recorded_at: new Date(now).toISOString(), top_hour: top, responses, windows}));
  console.log(Object.keys(responses).length, 'answers,', Object.keys(windows).length, 'windows, history_days', st && st.history_days);
  await b.close();
})();
