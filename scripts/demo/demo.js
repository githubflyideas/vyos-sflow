// The static demo: the web UI served without a server. Every request the UI
// makes to /api/ is answered from data.json, recorded from the real program
// fed with simulated sFlow (see record.cjs and recorder/). Times in it move
// with the clock, so "now" stays now. Nothing is saved: a change is answered
// with a notice. Loaded before the UI (see build.sh); not part of the product.
(() => {
  const realFetch = window.fetch.bind(window);
  const H = 36e5;
  let data = null, windows = null, shift = 0, top = 0;
  const ready = realFetch('demo/data.json').then(r => r.json()).then(d => {
    data = d.responses; windows = d.windows; top = d.top_hour;
    shift = Date.now() - Date.parse(d.recorded_at);
  });
  // only these fields hold times; byte counts can look like times too
  const NUM = new Set(['now', 'oldest', 'from', 'to', 'peak_at', 'times', 'ts', 'settled_to', 'data_from']);
  const ISO = new Set(['last_seen', 'first_seen', 'from', 'to']);
  const iso = /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d/;
  const moved = (v, k) => {
    if (Array.isArray(v)) return v.map(x => moved(x, k));
    if (v && typeof v === 'object') { const o = {}; for (const kk in v) o[kk] = moved(v[kk], kk); return o; }
    if (typeof v === 'number' && NUM.has(k) && v > 1e12) return v + shift;
    if (typeof v === 'string' && ISO.has(k) && iso.test(v)) return new Date(Date.parse(v) + shift).toISOString();
    return v;
  };
  const zh = (navigator.language || '').startsWith('zh');
  const json = (status, body) => new Response(JSON.stringify(body), {status, headers: {'Content-Type': 'application/json'}});
  const NOT_SAVED = {error: 'demo', message: zh ? '这是演示站，修改不会保存。下载安装后即可使用全部功能。' : 'This is the demo: changes are not saved. Download it to use everything.'};
  // recordings made before the 2h/4h/8h/18h/1d/2d ranges answer those
  // from the nearest recorded range (1d and 2d are 24h and 48h exactly)
  const RANGE_ALIAS = {'2h': '1h', '4h': '6h', '8h': '6h', '18h': '12h', '1d': '24h', '2d': '48h'};
  const keyOf = url => {
    const q = [...url.searchParams].filter(([k]) => k !== 'tz' && k !== '_').map(([k, v]) => [k, k === 'range' ? (RANGE_ALIAS[v] || v) : v]).sort().map(([k, v]) => k + '=' + v).join('&');
    return url.pathname.slice(url.pathname.indexOf('/api/')) + (q ? '?' + q : '');
  };
  window.fetch = async (input, init) => {
    const u = typeof input === 'string' ? input : input.url;
    if (!u.includes('/api/')) return realFetch(input, init);
    await ready;
    const url = new URL(u, location.href), path = url.pathname.slice(url.pathname.indexOf('/api/'));
    const method = ((init && init.method) || 'GET').toUpperCase();
    if (method !== 'GET') return path === '/api/logout' ? json(200, {}) : json(403, NOT_SAVED);
    if (path === '/api/manual') {
      return realFetch('demo/manual/MANUAL.en.md');
    }
    if (path === '/api/status') return json(200, {...moved(data['/api/status']), now: Date.now()});
    // a History day tab: a two-hour stretch of a day 3 to 7 days ago
    const from = url.searchParams.get('from');
    if (path === '/api/topn' && from) {
      const back = Math.round((top - (+from - shift)) / H);
      const w = windows[`${url.searchParams.get('dim')}|${url.searchParams.get('limit')}|${back}`];
      return json(200, w || {dim: url.searchParams.get('dim'), rows: []});
    }
    const hit = data[keyOf(url)];
    if (hit !== undefined) return json(200, moved(hit));
    return json(404, {error: 'demo', message: zh ? '演示站没有这项数据（例如按条件筛选）。下载安装后可用。' : 'Not in the demo (filters, for example). Download it to try.'});
  };
  // the manual's screenshots, which the server would send
  const fix = img => {
    const s = img.getAttribute('src') || '';
    if (s.startsWith('/api/manual/images/')) img.setAttribute('src', 'demo/manual/images/' + s.slice(19));
  };
  new MutationObserver(ms => { for (const m of ms) {
    if (m.type === 'attributes') fix(m.target);
    else for (const n of m.addedNodes) if (n.nodeType === 1) { if (n.tagName === 'IMG') fix(n); n.querySelectorAll && n.querySelectorAll('img').forEach(fix); }
  } }).observe(document, {subtree: true, childList: true, attributes: true, attributeFilter: ['src']});
  addEventListener('DOMContentLoaded', () => {
    document.querySelectorAll('img').forEach(fix);
    const b = document.createElement('div');
    b.className = 'demo-ribbon';
    const rel = 'https://github.com/githubflyideas/vyos-sflow/releases/latest', repo = 'https://github.com/githubflyideas/vyos-sflow';
    b.innerHTML = zh
      ? `这是 vyos-sflow 的在线演示（只读，数据为模拟流量）。 <a href="${rel}">下载</a> · <a href="${repo}">GitHub</a>`
      : `This is the vyos-sflow demo (read-only, simulated traffic). <a href="${rel}">Download</a> · <a href="${repo}">GitHub</a>`;
    document.body.prepend(b);
  });
})();
