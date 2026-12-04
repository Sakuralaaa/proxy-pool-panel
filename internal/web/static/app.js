/* 代理池面板前端：无构建步骤的原生 JS */
(function () {
  'use strict';

  const $app = document.getElementById('app');
  const state = { version: '', timer: null, page: '' };

  // ---------- 图标 ----------
  const svg = (d, s = 14) => `<svg width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`;
  const I = {
    refresh: svg('<path d="M20 11a8 8 0 0 0-14.9-3.5M4 4v4h4M4 13a8 8 0 0 0 14.9 3.5M20 20v-4h-4"/>'),
    plus: svg('<path d="M12 5v14M5 12h14"/>'),
    copy: svg('<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/>', 13),
    download: svg('<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>'),
    trash: svg('<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>'),
    edit: svg('<path d="M4 20h4L19 9l-4-4L4 16v4zM14 6l4 4"/>'),
    gauge: svg('<path d="M12 14l4-4M3.5 17a9 9 0 1 1 17 0"/>'),
    check: svg('<path d="M20 12a8 8 0 1 1-3-6.2M20 5l-8 8-3-3"/>'),
    x: svg('<path d="M6 6l12 12M18 6L6 18"/>', 16),
    left: svg('<path d="M15 6l-6 6 6 6"/>'),
    right: svg('<path d="M9 6l6 6-6 6"/>'),
    arrow: svg('<path d="M5 12h14M13 6l6 6-6 6"/>', 12),
    down: svg('<path d="M6 9l6 6 6-6"/>', 12),
    info: svg('<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>', 13),
    inbox: svg('<path d="M3 13h5l1.5 3h5L16 13h5M5 5h14l2 8v6H3v-6z"/>', 18),
    alert: svg('<circle cx="12" cy="12" r="9"/><path d="M12 8v5M12 16h.01"/>', 18),
    sun: svg('<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>', 15),
    moon: svg('<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>', 15),
    out: svg('<path d="M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10"/>', 15),
  };
  const tip = (t) => `<span class="info" data-tip="${esc(t)}">${I.info}</span>`;

  // ---------- 工具 ----------
  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const fmtNum = (n) => (n ?? 0).toLocaleString('en-US');
  const pct = (v) => Math.round(v * 100) + '%';
  function ago(ts) {
    if (!ts) return '—';
    const s = Math.floor(Date.now() / 1000 - ts);
    if (s < 0) return Math.abs(s) < 60 ? '即将' : fmtIn(-s);
    if (s < 60) return s + ' 秒前';
    if (s < 3600) return Math.floor(s / 60) + ' 分钟前';
    if (s < 86400) return Math.floor(s / 3600) + ' 小时前';
    return Math.floor(s / 86400) + ' 天前';
  }
  function fmtIn(s) {
    if (s < 60) return s + ' 秒后';
    if (s < 3600) return Math.floor(s / 60) + ' 分钟后';
    return Math.floor(s / 3600) + ' 小时后';
  }
  const p2 = (n) => String(n).padStart(2, '0');
  const fullTime = (ts) => {
    if (!ts) return '—';
    const d = new Date(ts * 1000);
    return `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}:${p2(d.getSeconds())}`;
  };
  const shortTime = (ts) => {
    if (!ts) return '—';
    const d = new Date(ts * 1000);
    return `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}`;
  };
  const fmtSpeed = (k) => (!k ? '—' : k >= 1024 ? (k / 1024).toFixed(2) + ' MB/s' : k.toFixed(0) + ' KB/s');
  const fmtLat = (ms) => (ms ? (ms >= 1000 ? (ms / 1000).toFixed(2) + ' s' : ms + ' ms') : '—');
  const fmtDur = (sec) => {
    const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60);
    if (h >= 24) return `${Math.floor(h / 24)} 天 ${h % 24} 小时`;
    return h ? `${h} 小时 ${m} 分` : `${m} 分钟`;
  };
  const dash = '<span class="faint">—</span>';
  const IPT = { residential: ['家宽', 't-res'], datacenter: ['机房', 't-dc'], mobile: ['移动', 't-mob'], unknown: ['未知', 't-unk'] };
  const NAT = { native: '原生', broadcast: '广播', unknown: '未知' };
  function typeCell(it) {
    const t = IPT[it.ip_type] || IPT.unknown;
    const tip = [`类型：${t[0]}`, it.ip_type_confidence ? `置信度 ${it.ip_type_confidence}` : '', it.ip_type_source ? `依据 ${it.ip_type_source}` : '',
      it.reg_country ? `注册地 ${it.reg_country}` : '', it.country ? `定位 ${it.country}` : ''].filter(Boolean).join(' · ');
    const n = it.native === true ? '<span class="tag t-nat">原生</span>' : it.native === false ? '<span class="tag t-bc">广播</span>' : '';
    return `<span class="types" title="${esc(tip)}"><span class="tag ${t[1]}">${t[0]}</span>${n}</span>`;
  }

  function toast(msg, err) {
    const el = document.createElement('div');
    el.className = 'toast ' + (err ? 'err' : 'ok');
    el.textContent = msg;
    const box = document.getElementById('toasts');
    box.appendChild(el);
    while (box.children.length > 4) box.firstChild.remove();
    setTimeout(() => { el.classList.add('out'); setTimeout(() => el.remove(), 220); }, err ? 4500 : 2600);
  }

  async function api(method, path, body) {
    const opt = { method, headers: { 'X-Requested-With': 'ppp' }, credentials: 'same-origin' };
    if (body !== undefined) {
      opt.headers['Content-Type'] = 'application/json';
      opt.body = JSON.stringify(body);
    }
    const r = await fetch(path, opt);
    if (r.status === 401 && path !== '/admin/api/login') {
      renderLogin();
      throw new Error('未登录');
    }
    const ct = r.headers.get('content-type') || '';
    const data = ct.includes('json') ? await r.json() : await r.text();
    if (!r.ok) throw new Error((data && data.error) || ('请求失败 ' + r.status));
    return data;
  }
  // 包一层：失败时弹出错误提示
  const run = (fn) => async (...a) => { try { return await fn(...a); } catch (e) { if (e.message !== '未登录') toast(e.message, true); } };

  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
    } catch (e) {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
  }

  // ---------- 弹窗 ----------
  const dlg = document.getElementById('dlg');
  const dlgBody = document.getElementById('dlg-body');
  let dlgOnClose = null;
  function openDialog(html, onMount, size) {
    if (dlgOnClose) { const f = dlgOnClose; dlgOnClose = null; f(); }
    dlg.className = size || '';
    dlgBody.innerHTML = html;
    if (!dlg.open) dlg.showModal();
    dlgBody.querySelectorAll('[data-close]').forEach((b) => b.addEventListener('click', () => dlg.close()));
    onMount && onMount(dlgBody);
  }
  dlg.addEventListener('click', (e) => { if (e.target === dlg) dlg.close(); });
  dlg.addEventListener('close', () => { if (dlgOnClose) { const f = dlgOnClose; dlgOnClose = null; f(); } });
  const dlgHead = (title, extra) => `<div class="dlg-h"><div class="title"><h2>${title}</h2>${extra || ''}</div><button type="button" class="ghost icon" data-close title="关闭">${I.x}</button></div>`;

  function confirmBox(title, msg, okText = '确定', danger = true) {
    return new Promise((resolve) => {
      let done = false;
      openDialog(`${dlgHead(title)}
        <div class="dlg-b"><p>${esc(msg)}</p></div>
        <div class="dlg-f"><button type="button" data-close>取消</button><button type="button" class="primary" id="cf-ok">${esc(okText)}</button></div>`, (root) => {
        dlgOnClose = () => { if (!done) resolve(false); };
        root.querySelector('#cf-ok').onclick = () => { done = true; resolve(true); dlg.close(); };
        root.querySelector('#cf-ok').focus();
      }, 'sm');
      void danger;
    });
  }
  function promptBox(title, label, value) {
    return new Promise((resolve) => {
      let done = false;
      openDialog(`<form id="pb">${dlgHead(title)}
        <div class="dlg-b"><label class="field"><span class="lbl">${esc(label)}</span><input name="v" value="${esc(value)}" required></label></div>
        <div class="dlg-f"><button type="button" data-close>取消</button><button class="primary" type="submit">保存</button></div></form>`, (root) => {
        dlgOnClose = () => { if (!done) resolve(null); };
        const f = root.querySelector('#pb');
        f.v.focus(); f.v.select();
        f.addEventListener('submit', (e) => { e.preventDefault(); done = true; resolve(f.v.value.trim()); dlg.close(); });
      }, 'sm');
    });
  }

  function setTheme(t) {
    document.documentElement.dataset.theme = t;
    localStorage.setItem('ppp-theme', t);
  }
  const themeIcon = () => (document.documentElement.dataset.theme === 'dark' ? I.sun : I.moon);

  const loading = () => '<div class="loading"><span class="spin"></span>加载中</div>';
  const emptyRow = (cols, title, sub) => `<tr><td colspan="${cols}" class="empty"><div class="ico">${I.inbox}</div><div class="t">${title}</div>${sub ? `<div>${sub}</div>` : ''}</td></tr>`;
  function errorState(main, msg, retry) {
    main.innerHTML = `<div class="card"><div class="empty"><div class="ico">${I.alert}</div><div class="t">加载失败</div><div>${esc(msg)}</div><button id="retry">${I.refresh}重试</button></div></div>`;
    document.getElementById('retry').onclick = retry;
  }

  // ---------- 登录 ----------
  function renderLogin() {
    clearInterval(state.timer);
    $app.innerHTML = `
      <div class="login">
        <div class="card">
          <div class="brand"><span class="dot"></span>代理池面板</div>
          <h1>登录</h1>
          <form id="login-form">
            <input type="password" name="password" placeholder="管理员密码" autocomplete="current-password" autofocus required>
            <button class="primary" type="submit">进入面板</button>
          </form>
        </div>
      </div>`;
    document.getElementById('login-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const btn = e.target.querySelector('button');
      btn.disabled = true;
      try {
        await api('POST', '/admin/api/login', { password: e.target.password.value });
        boot();
      } catch (err) {
        toast(err.message, true);
        btn.disabled = false;
      }
    });
  }

  // ---------- 框架 ----------
  const PAGES = [
    ['dashboard', '概览'],
    ['proxies', '代理列表'],
    ['sources', '订阅源'],
    ['keys', 'API 密钥'],
    ['settings', '设置'],
  ];

  function shell() {
    $app.innerHTML = `
      <header class="top"><div class="top-inner">
        <a class="brand" href="#/dashboard"><span class="dot"></span><span class="label">代理池面板</span></a>
        <nav class="tabs">${PAGES.map(([k, v]) => `<a href="#/${k}" data-p="${k}">${v}</a>`).join('')}</nav>
        <div class="top-actions">
          <button class="ghost icon" id="theme" title="切换明暗主题">${themeIcon()}</button>
          <button class="ghost icon" id="logout" title="退出登录">${I.out}</button>
        </div>
      </div></header>
      <main id="main"></main>
      <footer class="foot">proxy-pool-panel ${esc(state.version)}</footer>`;
    document.getElementById('theme').onclick = (e) => {
      setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');
      e.currentTarget.innerHTML = themeIcon();
    };
    document.getElementById('logout').onclick = async () => {
      await api('POST', '/admin/api/logout').catch(() => {});
      renderLogin();
    };
  }

  function route() {
    if (!document.getElementById('main')) return;
    const p = (location.hash.replace(/^#\//, '') || 'dashboard').split('?')[0];
    const page = PAGES.find(([k]) => k === p) ? p : 'dashboard';
    document.querySelectorAll('nav.tabs a').forEach((a) => a.classList.toggle('on', a.dataset.p === page));
    clearInterval(state.timer);
    state.page = page;
    const main = document.getElementById('main');
    main.innerHTML = loading();
    ({ dashboard: pageDashboard, proxies: pageProxies, sources: pageSources, keys: pageKeys, settings: pageSettings })[page](main);
  }

  async function boot() {
    try {
      const me = await api('GET', '/admin/api/me');
      state.version = me.version;
    } catch (e) {
      return;
    }
    shell();
    route();
  }
  window.addEventListener('hashchange', route);
  document.addEventListener('click', (e) => {
    document.querySelectorAll('.menu.open').forEach((m) => { if (!m.contains(e.target)) m.classList.remove('open'); });
  });

  // ---------- 概览 ----------
  async function pageDashboard(main) {
    let first = true;
    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/stats'); } catch (e) {
        if (first && e.message !== '未登录') errorState(main, e.message, () => { main.innerHTML = loading(); load(); });
        return;
      }
      first = false;
      if (state.page !== 'dashboard') return;
      const s = d.stats, rt = d.runtime;
      const rate = s.total ? s.alive / s.total : 0;
      const hist = s.latency_hist || [];
      const maxH = Math.max(1, ...hist.map((x) => x.count));
      const countries = (s.by_country || []).slice(0, 10);
      const maxC = Math.max(1, ...countries.map((x) => x.count));
      const srcs = (s.by_source || []).filter((x) => x.enabled || x.listed).sort((a, b) => b.alive - a.alive || b.listed - a.listed).slice(0, 10);
      const geo = rt.geo || {};
      const ipt = rt.ip_type || {};
      const types = s.by_ip_type || [];
      const maxT = Math.max(1, ...types.map((x) => x.alive || 0));
      const nats = s.by_native || [];
      const maxN = Math.max(1, ...nats.map((x) => x.alive || 0));
      const aliveBars = (list, max, label) => `<div class="hbars">${list.map((x) => `
                <div class="hbar"><span class="key">${label(x.key)}</span><div class="track"><div class="fill" style="width:${((x.alive || 0) / max) * 100}%"></div></div><span class="num">${fmtNum(x.alive || 0)}</span></div>`).join('')}</div>`;
      const yes = (b) => (b ? '<span class="status ok">已加载</span>' : '<span class="status dead">未加载</span>');
      main.innerHTML = `
        <div class="page-head">
          <div class="title"><h1>概览</h1></div>
          <div class="row">
            <button id="fetch-now" ${rt.fetching ? 'disabled' : ''}>${rt.fetching ? '<span class="spin"></span>抓取中' : I.refresh + '立即抓取'}</button>
            <a class="btn" href="#/proxies">查看代理${I.arrow}</a>
          </div>
        </div>
        <div class="stack">
          <div class="kpis">
            <div class="kpi"><div class="k">已收集</div><div class="v">${fmtNum(s.total)}</div><div class="s">归档 ${fmtNum(s.archived)}</div></div>
            <div class="kpi"><div class="k">存活</div><div class="v"><span class="accent">${fmtNum(s.alive)}</span><small>${pct(rate)}</small></div><div class="s">平均延迟 ${fmtLat(s.avg_latency)}</div></div>
            <div class="kpi"><div class="k">待检测</div><div class="v">${fmtNum(s.due)}</div><div class="s">从未检测 ${fmtNum(s.unchecked)}</div></div>
            <div class="kpi"><div class="k">检测中</div><div class="v">${fmtNum(rt.running)}</div><div class="s">本次已检测 ${fmtNum(rt.checks_done)}</div></div>
            <div class="kpi"><div class="k">最近检测</div><div class="v">${ago(s.last_check_at)}</div><div class="s">${shortTime(s.last_check_at)}</div></div>
            <div class="kpi"><div class="k">最近抓取</div><div class="v">${ago(s.last_fetch_at)}</div><div class="s">下次 ${rt.next_fetch_at ? ago(rt.next_fetch_at) : '—'}</div></div>
          </div>
          <div class="grid g2">
            <div class="card flex"><div class="card-h"><h2>延迟分布</h2></div>
              <div class="card-b">
                <div class="bars">${hist.map((x) => `<div class="bar" title="${esc(x.key)}：${x.count}"><span class="n">${fmtNum(x.count)}</span><div class="c" style="height:${Math.max(2, (x.count / maxH) * 196)}px"></div></div>`).join('')}</div>
                <div class="bar-labels">${hist.map((x) => `<span>${esc(x.key)}</span>`).join('')}</div>
              </div></div>
            <div class="card flex"><div class="card-h"><h2>国家 / 地区</h2></div>
              <div class="card-b">${countries.length ? `<div class="hbars">${countries.map((x) => `
                <div class="hbar"><span class="key">${esc(x.key)}</span><div class="track"><div class="fill" style="width:${(x.count / maxC) * 100}%"></div></div><span class="num">${fmtNum(x.count)}</span></div>`).join('')}</div>`
                : `<div class="empty"><div class="ico">${I.inbox}</div><div class="t">${geo.country_loaded ? '暂无存活代理' : '离线 IP 库未加载'}</div></div>`}
              </div></div>
          </div>
          <div class="grid g2">
            <div class="card flex"><div class="card-h"><h2>IP 类型</h2></div>
              <div class="card-b">${aliveBars(types, maxT, (k) => (IPT[k] || IPT.unknown)[0])}</div></div>
            <div class="card flex"><div class="card-h"><h2>原生 / 广播</h2></div>
              <div class="card-b">${aliveBars(nats, maxN, (k) => NAT[k] || k)}</div></div>
          </div>
          <div class="grid g3">
            <div class="card"><div class="card-h"><h2>按来源</h2><a class="link" href="#/sources">全部订阅源${I.arrow}</a></div>
              <div class="table-wrap"><table><thead><tr><th>来源</th><th class="right">收录</th><th class="right">存活</th><th style="width:36%">存活率</th></tr></thead><tbody>
              ${srcs.map((x) => { const r = x.listed ? x.alive / x.listed : 0; return `<tr><td><span class="row" style="flex-wrap:nowrap">${esc(x.name)}${x.enabled ? '' : '<span class="tag plain">已停用</span>'}</span></td><td class="num right">${fmtNum(x.listed)}</td><td class="num right">${fmtNum(x.alive)}</td>
                <td><div class="rate"><div class="track"><div class="fill" style="width:${r * 100}%"></div></div><span class="num">${pct(r)}</span></div></td></tr>`; }).join('') || emptyRow(4, '暂无数据')}
              </tbody></table></div></div>
            <div class="col">
              <div class="card"><div class="card-h"><h2>协议</h2></div><div class="card-b">
                ${(s.by_protocol || []).map((x) => `<div class="proto-row"><span class="tag">${esc(x.key)}</span><div class="track"><div class="fill" style="width:${x.count ? (x.alive / x.count) * 100 : 0}%"></div></div><span class="num">${fmtNum(x.alive)} / ${fmtNum(x.count)}</span></div>`).join('') || '<span class="muted">暂无</span>'}
              </div></div>
              <div class="card"><div class="card-h"><h2>运行状态</h2></div><div class="card-b">
                <dl class="kv">
                  <dt>已运行</dt><dd>${fmtDur(rt.uptime_sec)}</dd>
                  <dt>本次检测</dt><dd>${fmtNum(rt.checks_done)} 次，成功 ${fmtNum(rt.checks_ok)}</dd>
                  <dt>国家库</dt><dd>${yes(geo.country_loaded)}</dd>
                  <dt>ASN 库</dt><dd>${yes(geo.asn_loaded)}</dd>
                  <dt>IP 库更新</dt><dd>${geo.country_date ? shortTime(geo.country_date) : '—'}</dd>
                  <dt>类型数据</dt><dd>${yes(ipt.loaded)}</dd>
                  <dt>类型数据更新</dt><dd>${ipt.updated_at ? shortTime(ipt.updated_at) : '—'}</dd>
                </dl>
              </div></div>
            </div>
          </div>
        </div>`;
      const fb = document.getElementById('fetch-now');
      fb.onclick = run(async () => {
        fb.disabled = true;
        await api('POST', '/admin/api/sources/fetch-all');
        toast('已开始抓取全部启用的订阅源');
        setTimeout(load, 800);
      });
    }
    await load();
    state.timer = setInterval(() => { if (!document.hidden && !dlg.open) load(); }, 10000);
  }

  // ---------- 代理列表 ----------
  const pf = {
    protocol: '', country: '', max_latency: '', min_success: '', alive: '1', source: '', checked_within: '', archived: '', q: '', ip_type: [], native: '',
    sort: 'latency', order: 'asc', page: 1, page_size: 50,
  };
  const selected = new Set();

  function filterQuery(withPage) {
    const p = new URLSearchParams();
    for (const k of ['protocol', 'country', 'max_latency', 'min_success', 'source', 'checked_within', 'archived', 'native', 'q', 'sort', 'order']) {
      if (pf[k] !== '' && pf[k] != null) p.set(k, pf[k]);
    }
    if (pf.ip_type.length) p.set('ip_type', pf.ip_type.join(','));
    p.set('alive', pf.alive === '1' ? '1' : '0');
    if (withPage) { p.set('page', pf.page); p.set('page_size', pf.page_size); }
    return p.toString();
  }

  async function pageProxies(main) {
    let sources = [];
    try { sources = (await api('GET', '/admin/api/sources')).items; } catch (e) {
      if (e.message !== '未登录') errorState(main, e.message, () => { main.innerHTML = loading(); pageProxies(main); });
      return;
    }
    const sel = (name, opts) => `<select name="${name}">${opts.map(([v, l]) => `<option value="${esc(v)}" ${String(pf[name]) === String(v) ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>`;
    const lbl = (t, extra) => `<span class="lbl">${t}${extra || ''}</span>`;
    main.innerHTML = `
      <div class="page-head"><div class="title"><h1>代理列表</h1></div></div>
      <div class="card">
        <form class="filters" id="pf" autocomplete="off">
          <label class="field">${lbl('协议')}${sel('protocol', [['', '全部'], ['socks5', 'SOCKS5'], ['socks4', 'SOCKS4'], ['http', 'HTTP']])}</label>
          <label class="field">${lbl('国家', tip('ISO 代码，逗号分隔；前缀 ! 表示排除，如 !CN'))}<input name="country" value="${esc(pf.country)}" placeholder="US, JP"></label>
          <label class="field">${lbl('最大延迟（ms）')}<input name="max_latency" type="number" min="0" value="${esc(pf.max_latency)}" placeholder="不限"></label>
          <label class="field">${lbl('最低成功率')}${sel('min_success', [['', '不限'], ['0.3', '≥ 30%'], ['0.5', '≥ 50%'], ['0.6', '≥ 60%'], ['0.8', '≥ 80%'], ['1', '100%']])}</label>
          <label class="field">${lbl('来源')}${sel('source', [['', '全部来源'], ...sources.map((s) => [String(s.id), s.name])])}</label>
          <label class="field">${lbl('最近检测')}${sel('checked_within', [['', '不限'], ['10m', '10 分钟内'], ['30m', '30 分钟内'], ['1h', '1 小时内'], ['6h', '6 小时内'], ['24h', '24 小时内']])}</label>
          <div class="field span2">${lbl('IP 类型')}<div class="pills">${Object.entries(IPT).map(([k, [l]]) => `<label class="pill ${pf.ip_type.includes(k) ? 'on' : ''}"><input type="checkbox" name="ip_type" value="${k}" ${pf.ip_type.includes(k) ? 'checked' : ''}>${l}</label>`).join('')}</div></div>
          <label class="field">${lbl('原生 / 广播')}${sel('native', [['', '不限'], ['1', '原生'], ['0', '广播'], ['unknown', '未知']])}</label>
          <label class="field">${lbl('搜索')}<input name="q" value="${esc(pf.q)}" placeholder="IP / 运营商"></label>
          <div class="field span2">${lbl('范围')}<div class="checks">
            <label class="chk"><input type="checkbox" name="alive" ${pf.alive === '1' ? 'checked' : ''}>仅存活</label>
            <label class="chk"><input type="checkbox" name="archived" ${pf.archived === 'only' ? 'checked' : ''}>已归档</label>
          </div></div>
        </form>
        <div class="toolbar">
          <span class="meta"><span id="count">—</span><span id="selinfo"></span></span>
          <span class="grow"></span>
          <button id="b-recheck" disabled>${I.check}重新检测</button>
          <button id="b-speed">${I.gauge}测速</button>
          <button id="b-del" class="danger" disabled>${I.trash}删除</button>
          <span class="sep"></span>
          <button id="b-copy">${I.copy}复制结果</button>
          <div class="menu" id="m-export"><button id="b-export">${I.download}导出${I.down}</button>
            <div class="menu-list">
              <button data-f="txt">TXT<span>host:port</span></button>
              <button data-f="urls">URL 行<span>socks5://</span></button>
              <button data-f="json">JSON<span>.json</span></button>
              <button data-f="clash">Clash<span>.yaml</span></button>
            </div></div>
        </div>
        <div class="table-wrap" id="tbl">${loading()}</div>
        <div class="pager" id="pager"></div>
      </div>`;

    const form = document.getElementById('pf');
    let debounce;
    form.addEventListener('input', () => {
      clearTimeout(debounce);
      debounce = setTimeout(() => {
        const fd = new FormData(form);
        for (const k of ['protocol', 'country', 'max_latency', 'min_success', 'source', 'checked_within', 'native', 'q']) pf[k] = (fd.get(k) || '').trim();
        pf.ip_type = fd.getAll('ip_type');
        form.querySelectorAll('label.pill').forEach((l) => l.classList.toggle('on', l.querySelector('input').checked));
        pf.alive = form.alive.checked ? '1' : '0';
        pf.archived = form.archived.checked ? 'only' : '';
        pf.page = 1;
        selected.clear();
        load();
      }, 300);
    });
    form.addEventListener('submit', (e) => e.preventDefault());

    function syncSel() {
      const n = selected.size;
      document.getElementById('selinfo').innerHTML = n ? `已选 <b>${fmtNum(n)}</b>` : '';
      document.getElementById('b-recheck').disabled = !n;
      document.getElementById('b-del').disabled = !n;
      const all = document.getElementById('chk-all');
      if (all) {
        const boxes = [...document.querySelectorAll('tbody input[data-id]')];
        const c = boxes.filter((b) => b.checked).length;
        all.checked = boxes.length > 0 && c === boxes.length;
        all.indeterminate = c > 0 && c < boxes.length;
      }
    }

    const menu = document.getElementById('m-export');
    document.getElementById('b-export').onclick = (e) => { e.stopPropagation(); menu.classList.toggle('open'); };
    menu.querySelectorAll('[data-f]').forEach((b) => b.addEventListener('click', () => {
      menu.classList.remove('open');
      location.href = '/admin/api/export?download=1&format=' + b.dataset.f + '&' + filterQuery(false);
    }));
    document.getElementById('b-copy').onclick = run(async () => {
      const r = await fetch('/admin/api/export?format=urls&' + filterQuery(false), { credentials: 'same-origin' });
      if (!r.ok) throw new Error('复制失败 ' + r.status);
      const txt = await r.text();
      const n = txt.split('\n').filter(Boolean).length;
      await copyText(txt);
      toast(`已复制 ${fmtNum(n)} 条（socks5:// 格式）`);
    });
    const ids = () => [...selected];
    document.getElementById('b-recheck').onclick = run(async () => {
      const r = await api('POST', '/admin/api/proxies/recheck', { ids: ids() });
      toast(`已加入检测队列：${r.count} 条`);
      setTimeout(load, 3000);
    });
    document.getElementById('b-del').onclick = run(async () => {
      if (!(await confirmBox('删除代理', `确定删除选中的 ${selected.size} 条代理？若订阅源中仍有，会在下次抓取时重新加入。`, '删除'))) return;
      const r = await api('POST', '/admin/api/proxies/delete', { ids: ids() });
      selected.clear();
      toast(`已删除 ${r.count} 条`);
      load();
    });
    document.getElementById('b-speed').onclick = () => speedDialog(ids());

    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/proxies?' + filterQuery(true)); } catch (e) {
        if (e.message === '未登录') return;
        const t = document.getElementById('tbl');
        if (t && !t.querySelector('table')) {
          t.innerHTML = `<div class="empty"><div class="ico">${I.alert}</div><div class="t">加载失败</div><div>${esc(e.message)}</div><button id="retry">${I.refresh}重试</button></div>`;
          document.getElementById('retry').onclick = load;
        } else toast(e.message, true);
        return;
      }
      if (state.page !== 'proxies') return;
      document.getElementById('count').innerHTML = `共 <b>${fmtNum(d.total)}</b> 条`;
      const th = (key, label, cls) => {
        const on = pf.sort === key;
        return `<th class="sort ${cls || ''} ${on ? 'on' : ''}" data-sort="${key}">${label}<span class="ar">${on ? (pf.order === 'desc' ? '↓' : '↑') : ''}</span></th>`;
      };
      const rows = d.items.map((it) => {
        const hs = (it.history || '').slice(-10);
        const h = '<i></i>'.repeat(10 - hs.length) + hs.split('').map((c) => `<i class="${c === '1' ? 'y' : 'n'}"></i>`).join('');
        const st = it.archived ? '<span class="status dead">已归档</span>' : it.alive ? '<span class="status ok">存活</span>' : it.checks ? '<span class="status dead">失效</span>' : '<span class="status">待检测</span>';
        const srcTitle = it.sources.join('、');
        return `<tr>
          <td class="chk"><input type="checkbox" data-id="${it.id}" ${selected.has(it.id) ? 'checked' : ''} aria-label="选择"></td>
          <td class="addr" data-copy="${esc(it.url)}" title="点击复制 ${esc(it.url)}">${esc(it.host)}:${it.port}${it.username ? ' <span class="tag plain">认证</span>' : ''}</td>
          <td><span class="tag">${esc(it.protocol)}</span></td>
          <td>${st}</td>
          <td class="num right">${it.alive ? fmtLat(it.latency_ms) : dash}</td>
          <td><span class="succ"><span class="hist" title="最近 ${hs.length} 次检测">${h}</span><span class="num">${it.checks ? pct(it.success_rate) : ''}</span></span></td>
          <td>${esc(it.country) || dash}</td>
          <td>${typeCell(it)}</td>
          <td title="${esc(it.asn ? 'AS' + it.asn + ' ' + (it.as_org || '') : '')}"><span class="cell" style="max-width:160px">${it.asn ? 'AS' + it.asn + ' <span class="muted">' + esc(it.as_org || '') + '</span>' : dash}</span></td>
          <td class="mono" title="${esc(it.exit_ip)}"><span class="cell" style="max-width:130px">${esc(it.exit_ip) || dash}</span></td>
          <td class="num right">${it.speed_kbps ? fmtSpeed(it.speed_kbps) : dash}</td>
          <td title="${esc(srcTitle)}"><span class="cell" style="max-width:120px">${it.sources.length ? esc(it.sources[0]) + (it.sources.length > 1 ? `<span class="plus">+${it.sources.length - 1}</span>` : '') : dash}</span></td>
          <td class="right" title="${fullTime(it.last_check_at)}${it.last_error ? '\n' + esc(it.last_error) : ''}">${ago(it.last_check_at)}${it.consec_fail ? `<span class="fail">×${it.consec_fail}</span>` : ''}</td>
        </tr>`;
      }).join('');
      document.getElementById('tbl').innerHTML = `<table><thead><tr>
          <th class="chk"><input type="checkbox" id="chk-all" aria-label="全选"></th>
          ${th('host', '地址')}<th>协议</th><th>状态</th>${th('latency', '延迟', 'right')}${th('success', '成功率')}${th('country', '国家')}${th('ip_type', '类型')}<th>ASN</th><th>出口 IP</th>${th('speed', '速度', 'right')}${th('sources', '来源')}${th('last_check', '最近检测', 'right')}
        </tr></thead><tbody>${rows || emptyRow(13, '没有符合条件的代理', '调整筛选条件，或等待抓取与检测完成')}</tbody></table>`;
      const pages = Math.max(1, Math.ceil(d.total / pf.page_size));
      const from = d.total ? (pf.page - 1) * pf.page_size + 1 : 0, to = Math.min(d.total, pf.page * pf.page_size);
      document.getElementById('pager').innerHTML = `
        <span class="info-text">${fmtNum(from)}–${fmtNum(to)} / ${fmtNum(d.total)}</span>
        <div class="row">
          <select id="ps" aria-label="每页条数">${[20, 50, 100, 200].map((n) => `<option value="${n}" ${n === pf.page_size ? 'selected' : ''}>${n} 条/页</option>`).join('')}</select>
          <div class="pg"><button class="icon" id="pg-prev" title="上一页" ${pf.page <= 1 ? 'disabled' : ''}>${I.left}</button><span>${pf.page} / ${pages}</span><button class="icon" id="pg-next" title="下一页" ${pf.page >= pages ? 'disabled' : ''}>${I.right}</button></div>
        </div>`;
      document.getElementById('pg-prev').onclick = () => { pf.page--; load(); };
      document.getElementById('pg-next').onclick = () => { pf.page++; load(); };
      document.getElementById('ps').onchange = (e) => { pf.page_size = +e.target.value; pf.page = 1; load(); };
      document.querySelectorAll('th.sort').forEach((el) => el.addEventListener('click', () => {
        const k = el.dataset.sort;
        if (pf.sort === k) pf.order = pf.order === 'asc' ? 'desc' : 'asc';
        else { pf.sort = k; pf.order = ['success', 'speed', 'last_check', 'sources'].includes(k) ? 'desc' : 'asc'; }
        load();
      }));
      document.querySelectorAll('td.addr').forEach((el) => el.addEventListener('click', async () => { await copyText(el.dataset.copy); toast('已复制 ' + el.dataset.copy); }));
      const boxes = document.querySelectorAll('tbody input[data-id]');
      boxes.forEach((b) => b.addEventListener('change', () => {
        const id = +b.dataset.id;
        b.checked ? selected.add(id) : selected.delete(id);
        syncSel();
      }));
      document.getElementById('chk-all').addEventListener('change', (e) => {
        boxes.forEach((b) => { b.checked = e.target.checked; const id = +b.dataset.id; e.target.checked ? selected.add(id) : selected.delete(id); });
        syncSel();
      });
      syncSel();
    }
    await load();
    state.timer = setInterval(() => { if (!document.hidden && !dlg.open) load(); }, 15000);
  }

  // ---------- 测速 ----------
  function speedDialog(ids) {
    let t;
    openDialog(`
      ${dlgHead('测速')}
      <div class="dlg-b">
        <div class="speed-ctl">
          ${ids.length ? `<button class="primary" id="sp-sel">${I.gauge}测速选中的 ${ids.length} 条</button><span class="or">或</span>` : ''}
          <span class="muted">延迟最低的前</span>
          <input id="sp-n" type="number" value="10" min="1" max="200" aria-label="条数">
          <span class="muted">条</span>
          <button id="sp-top" class="${ids.length ? '' : 'primary'}">开始</button>
        </div>
        <div id="sp-status"></div>
      </div>
      <div class="dlg-f"><button data-close>关闭</button></div>`, (root) => {
      const start = async (body) => {
        try { await api('POST', '/admin/api/speedtest', body); } catch (e) { toast(e.message, true); }
        poll();
      };
      const s = root.querySelector('#sp-sel');
      if (s) s.onclick = () => start({ ids });
      root.querySelector('#sp-top').onclick = () => start({ top: +root.querySelector('#sp-n').value || 10 });
      dlgOnClose = () => clearTimeout(t);
      poll();
    });
    async function poll() {
      clearTimeout(t);
      if (!dlg.open) return;
      const d = await api('GET', '/admin/api/speedtest').catch(() => null);
      const el = document.getElementById('sp-status');
      if (!el || !d || !d.job) return;
      const j = d.job;
      el.innerHTML = `
        <div class="progress-row"><span class="row">${j.running ? '<span class="spin"></span>进行中' : '已完成'}</span><span>${j.done} / ${j.total}</span></div>
        <div class="progress"><i style="width:${j.total ? (j.done / j.total) * 100 : 0}%"></i></div>
        ${j.results.length ? `<div class="speed-table" style="margin-top:16px"><table><thead><tr><th>代理</th><th class="right">速度</th><th class="right">下载</th></tr></thead><tbody>
        ${j.results.map((r) => `<tr><td class="mono"><span class="cell" style="max-width:240px" title="${esc(r.url)}">${esc(r.url)}</span></td><td class="right num">${r.result.error && !r.result.bytes ? `<span class="err-text" title="${esc(r.result.error)}">失败</span>` : fmtSpeed(r.result.kbps)}</td><td class="right num muted">${(r.result.bytes / 1048576).toFixed(2)} MB</td></tr>`).join('')}
        </tbody></table></div>` : ''}`;
      if (j.running) t = setTimeout(poll, 1500);
    }
  }

  // ---------- 订阅源 ----------
  async function pageSources(main) {
    let first = true;
    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/sources'); } catch (e) {
        if (first && e.message !== '未登录') errorState(main, e.message, () => { main.innerHTML = loading(); load(); });
        return;
      }
      first = false;
      if (state.page !== 'sources') return;
      const items = d.items;
      const enabled = items.filter((x) => x.enabled).length;
      main.innerHTML = `
        <div class="page-head">
          <div class="title"><h1>订阅源</h1><span class="count-pill">${enabled} / ${items.length} 启用</span></div>
          <div class="row">
            <button id="restore" class="ghost">补回内置源</button>
            <button id="fetch-all" ${d.fetching ? 'disabled' : ''}>${d.fetching ? '<span class="spin"></span>抓取中' : I.refresh + '全部抓取'}</button>
            <button class="primary" id="add">${I.plus}添加订阅源</button>
          </div>
        </div>
        <div class="card"><div class="table-wrap"><table>
          <thead><tr><th style="width:64px">启用</th><th>名称</th><th>地址</th><th>协议</th><th>上游检测</th><th>最近抓取</th><th class="right">条目</th><th class="right">存活</th><th>状态</th><th class="right" style="width:120px">操作</th></tr></thead>
          <tbody>${items.map((s) => `
            <tr>
              <td><label class="switch" title="${s.enabled ? '停用' : '启用'}"><input type="checkbox" data-toggle="${s.id}" ${s.enabled ? 'checked' : ''}><span></span></label></td>
              <td${s.note ? ` title="${esc(s.note)}"` : ''}>${esc(s.name)}</td>
              <td><a class="url-cell" href="${esc(s.url)}" target="_blank" rel="noopener noreferrer" title="${esc(s.url)}">${esc(s.url)}</a></td>
              <td><span class="tag">${esc(s.protocol)}</span></td>
              <td>${s.upstream_checked ? '<span class="tag acc">已检测</span>' : '<span class="tag plain">未检测</span>'}</td>
              <td title="${fullTime(s.last_fetch_at)}${s.last_duration_ms ? ' · 耗时 ' + (s.last_duration_ms / 1000).toFixed(1) + ' s' : ''}">${ago(s.last_fetch_at)}</td>
              <td class="num right">${fmtNum(s.last_count)}${s.last_new ? `<span class="plus accent">+${fmtNum(s.last_new)}</span>` : ''}</td>
              <td class="num right">${fmtNum(s.alive)}<span class="plus">/ ${fmtNum(s.listed)}</span></td>
              <td>${s.last_error ? `<span class="err-text" title="${esc(s.last_error)}">${esc(s.last_error)}</span>` : s.last_fetch_at ? '<span class="status ok">正常</span>' : '<span class="status">未抓取</span>'}</td>
              <td class="right"><span class="btn-group">
                <button class="ghost sm icon" data-fetch="${s.id}" title="立即抓取">${I.refresh}</button>
                <button class="ghost sm icon" data-edit="${s.id}" title="编辑">${I.edit}</button>
                <button class="ghost sm icon danger" data-del="${s.id}" title="删除">${I.trash}</button>
              </span></td>
            </tr>`).join('') || emptyRow(10, '还没有订阅源', '点击“添加订阅源”或“补回内置源”')}
          </tbody></table></div></div>`;
      document.getElementById('add').onclick = () => editSource(null, load);
      document.getElementById('fetch-all').onclick = run(async () => { await api('POST', '/admin/api/sources/fetch-all'); toast('已开始抓取'); setTimeout(load, 1500); });
      document.getElementById('restore').onclick = run(async () => { const r = await api('POST', '/admin/api/sources/restore-defaults'); toast(r.added ? `已补回 ${r.added} 个内置源` : '内置源都在，无需补回'); load(); });
      main.querySelectorAll('[data-toggle]').forEach((el) => el.addEventListener('change', async () => {
        try { await api('PUT', '/admin/api/sources/' + el.dataset.toggle, { enabled: el.checked }); toast(el.checked ? '已启用' : '已停用'); } catch (e) { el.checked = !el.checked; toast(e.message, true); }
      }));
      main.querySelectorAll('[data-fetch]').forEach((el) => el.addEventListener('click', async () => {
        el.innerHTML = '<span class="spin"></span>';
        el.disabled = true;
        try {
          const r = await api('POST', '/admin/api/sources/' + el.dataset.fetch + '/fetch');
          r.ok ? toast(`抓取完成：${fmtNum(r.count)} 条，新增 ${fmtNum(r.new)}`) : toast('抓取失败：' + r.error, true);
        } catch (e) { toast(e.message, true); }
        load();
      }));
      main.querySelectorAll('[data-edit]').forEach((el) => el.addEventListener('click', () => editSource(items.find((x) => x.id === +el.dataset.edit), load)));
      main.querySelectorAll('[data-del]').forEach((el) => el.addEventListener('click', run(async () => {
        const s = items.find((x) => x.id === +el.dataset.del);
        if (!(await confirmBox('删除订阅源', `删除「${s.name}」？已收集的代理会保留，直到按规则清理。`, '删除'))) return;
        await api('DELETE', '/admin/api/sources/' + s.id);
        toast('已删除');
        load();
      })));
    }
    await load();
    state.timer = setInterval(() => { if (!document.hidden && !dlg.open) load(); }, 10000);
  }

  function editSource(s, done) {
    const x = s || { name: '', url: '', protocol: 'socks5', enabled: true, upstream_checked: false, note: '' };
    openDialog(`
      <form id="sf">
        ${dlgHead(s ? '编辑订阅源' : '添加订阅源')}
        <div class="dlg-b">
          <label class="field"><span class="lbl">名称</span><input name="name" value="${esc(x.name)}" placeholder="my-list"></label>
          <label class="field"><span class="lbl">地址</span><input name="url" value="${esc(x.url)}" placeholder="https://example.com/socks5.txt" required></label>
          <div class="grid g2">
            <label class="field"><span class="lbl">默认协议${tip('没有 scheme 前缀的行按此协议处理')}</span><select name="protocol">
              ${['socks5', 'socks4', 'http'].map((p) => `<option ${x.protocol === p ? 'selected' : ''}>${p}</option>`).join('')}
            </select></label>
            <label class="field"><span class="lbl">备注</span><input name="note" value="${esc(x.note)}"></label>
          </div>
          <div class="row" style="gap:24px">
            <label class="chk"><input type="checkbox" name="enabled" ${x.enabled ? 'checked' : ''}>启用</label>
            <label class="chk"><input type="checkbox" name="upstream_checked" ${x.upstream_checked ? 'checked' : ''}>上游已检测</label>
          </div>
        </div>
        <div class="dlg-f"><button type="button" data-close>取消</button><button class="primary" type="submit">保存</button></div>
      </form>`, (root) => {
      root.querySelector('#sf').addEventListener('submit', async (e) => {
        e.preventDefault();
        const f = e.target;
        const body = { name: f.name.value, url: f.url.value, protocol: f.protocol.value, note: f.note.value, enabled: f.enabled.checked, upstream_checked: f.upstream_checked.checked };
        try {
          if (s) await api('PUT', '/admin/api/sources/' + s.id, body);
          else await api('POST', '/admin/api/sources', body);
          dlg.close();
          toast(s ? '已保存' : '已添加，正在抓取');
          done();
        } catch (err) { toast(err.message, true); }
      });
    });
  }

  // ---------- API 密钥 ----------
  async function pageKeys(main) {
    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/keys'); } catch (e) {
        if (e.message !== '未登录') errorState(main, e.message, () => { main.innerHTML = loading(); load(); });
        return;
      }
      if (state.page !== 'keys') return;
      const origin = location.origin;
      const active = d.items.filter((k) => !k.revoked).length;
      const ref = [
        ['Resin 订阅', `${origin}/sub/resin?key=<密钥>&max_latency=1500&min_success=0.6`],
        ['JSON 列表', `curl -H "X-API-Key: <密钥>" "${origin}/api/proxies?country=us,jp&limit=50"`],
        ['随机一条', `curl "${origin}/api/proxy/random?key=<密钥>&country=us"`],
        ['Clash YAML', `${origin}/sub/clash?key=<密钥>&limit=100`],
      ];
      main.innerHTML = `
        <div class="page-head">
          <div class="title"><h1>API 密钥</h1>${d.items.length ? `<span class="count-pill">${active} 个有效</span>` : ''}</div>
          <button class="primary" id="new-key">${I.plus}新建密钥</button>
        </div>
        <div class="stack">
        <div class="card"><div class="table-wrap"><table>
          <thead><tr><th>备注</th><th>密钥</th><th>创建时间</th><th>最近使用</th><th class="right">调用次数</th><th>状态</th><th class="right" style="width:160px">操作</th></tr></thead>
          <tbody>${d.items.map((k) => `
            <tr>
              <td>${esc(k.label) || dash}</td>
              <td class="mono">${esc(k.prefix)}<span class="faint">••••</span></td>
              <td class="num">${fullTime(k.created_at)}</td>
              <td>${ago(k.last_used_at)}</td>
              <td class="num right">${fmtNum(k.uses)}</td>
              <td>${k.revoked ? '<span class="status dead">已吊销</span>' : '<span class="status ok">有效</span>'}</td>
              <td class="right"><span class="btn-group">
                <button class="ghost sm" data-rename="${k.id}">改备注</button>
                ${k.revoked ? `<button class="ghost sm danger" data-delete="${k.id}">删除</button>` : `<button class="ghost sm danger" data-revoke="${k.id}">吊销</button>`}
              </span></td>
            </tr>`).join('') || emptyRow(7, '还没有密钥', '新建一个，用于 Resin 订阅或脚本拉取')}
          </tbody></table></div></div>
        <div class="card"><div class="card-h"><h2>接口速查</h2></div><div class="card-b ref">
          ${ref.map(([l, c], i) => `<div class="item"><span>${l}</span><pre class="code"><code>${esc(c)}</code><button class="ghost sm icon" data-cp="${i}" title="复制">${I.copy}</button></pre></div>`).join('')}
        </div></div>
        </div>`;
      main.querySelectorAll('[data-cp]').forEach((b) => b.addEventListener('click', async () => { await copyText(ref[+b.dataset.cp][1]); toast('已复制'); }));
      document.getElementById('new-key').onclick = () => {
        openDialog(`
          <form id="kf">
            ${dlgHead('新建密钥')}
            <div class="dlg-b"><label class="field"><span class="lbl">备注</span><input name="label" placeholder="resin / 爬虫 A" autofocus></label></div>
            <div class="dlg-f"><button type="button" data-close>取消</button><button class="primary" type="submit">创建</button></div>
          </form>`, (root) => {
          root.querySelector('#kf').addEventListener('submit', async (e) => {
            e.preventDefault();
            try {
              const r = await api('POST', '/admin/api/keys', { label: e.target.label.value });
              const sub = `${origin}/sub/resin?key=${r.key}`;
              openDialog(`
                ${dlgHead('密钥已创建', '<span class="tag acc">仅显示一次</span>')}
                <div class="dlg-b">
                  <div class="field"><span class="lbl">密钥</span><div class="keybox hl"><code>${esc(r.key)}</code><button class="ghost sm icon" id="cp-key" title="复制密钥">${I.copy}</button></div></div>
                  <div class="field"><span class="lbl">Resin 订阅地址</span><div class="keybox"><code>${esc(sub)}</code><button class="ghost sm icon" id="cp-sub" title="复制订阅地址">${I.copy}</button></div></div>
                </div>
                <div class="dlg-f"><button class="primary" data-close>完成</button></div>`, (rt) => {
                rt.querySelector('#cp-key').onclick = async () => { await copyText(r.key); toast('已复制密钥'); };
                rt.querySelector('#cp-sub').onclick = async () => { await copyText(sub); toast('已复制订阅地址'); };
              });
              load();
            } catch (err) { toast(err.message, true); }
          });
        });
      };
      main.querySelectorAll('[data-revoke]').forEach((el) => el.addEventListener('click', run(async () => {
        if (!(await confirmBox('吊销密钥', '吊销后使用此密钥的订阅会立即失效。', '吊销'))) return;
        await api('POST', `/admin/api/keys/${el.dataset.revoke}/revoke`); toast('已吊销'); load();
      })));
      main.querySelectorAll('[data-delete]').forEach((el) => el.addEventListener('click', run(async () => {
        if (!(await confirmBox('删除密钥', '删除后记录将无法恢复。', '删除'))) return;
        await api('DELETE', `/admin/api/keys/${el.dataset.delete}`); toast('已删除'); load();
      })));
      main.querySelectorAll('[data-rename]').forEach((el) => el.addEventListener('click', run(async () => {
        const k = d.items.find((x) => x.id === +el.dataset.rename);
        const v = await promptBox('修改备注', '备注', k ? k.label : '');
        if (!v) return;
        await api('PUT', `/admin/api/keys/${el.dataset.rename}`, { label: v }); toast('已保存'); load();
      })));
    }
    await load();
  }

  // ---------- 设置 ----------
  // [键, 标签, 类型, 可选提示]；完整说明见 README「配置说明 / 字段说明」
  const SETTINGS = [
    ['抓取', [
      ['fetch_interval_min', '抓取间隔（分钟）', 'number'],
      ['fetch_timeout_sec', '抓取超时（秒）', 'number'],
    ]],
    ['检测', [
      ['check_concurrency', '并发数', 'number'],
      ['check_timeout_sec', '超时（秒）', 'number'],
      ['check_url', '检测地址', 'text', '通过代理请求的 HTTPS 地址，用于解析出口 IP'],
      ['recheck_alive_min', '存活复检间隔（分钟）', 'number'],
      ['recheck_dead_min', '失效复检间隔（分钟）', 'number', '按连续失败次数退避，最多 3 倍'],
      ['history_size', '成功率窗口（次）', 'number'],
    ]],
    ['淘汰', [
      ['max_consec_fail', '连续失败上限', 'number'],
      ['drop_mode', '淘汰方式', 'select:archive=归档,delete=删除'],
      ['archive_retry_hours', '归档恢复（小时）', 'number', '超过该时长且订阅源再次列出时恢复检测'],
      ['archive_keep_days', '归档保留（天）', 'number'],
    ]],
    ['测速', [
      ['speedtest_url', '测速地址', 'text'],
      ['speedtest_max_mb', '最大下载量（MB）', 'number'],
      ['speedtest_seconds', '最长时长（秒）', 'number'],
      ['speedtest_concurrency', '测速并发', 'number'],
    ]],
    ['其它', [
      ['geo_enabled', '离线 IP 库', 'bool', 'DB-IP Lite 国家 / ASN 库，每月自动更新'],
      ['default_min_success', '订阅默认最低成功率', 'number', '0–1，0 表示不限制'],
    ]],
  ];

  async function pageSettings(main) {
    let d;
    try { d = await api('GET', '/admin/api/settings'); } catch (e) {
      if (e.message !== '未登录') errorState(main, e.message, () => { main.innerHTML = loading(); pageSettings(main); });
      return;
    }
    if (state.page !== 'settings') return;
    const s = d.settings, geo = d.runtime.geo || {};
    const input = ([k, label, type, hint]) => {
      let ctl;
      if (type === 'bool') ctl = `<label class="chk"><span class="switch"><input type="checkbox" name="${k}" ${s[k] ? 'checked' : ''}><span></span></span>启用</label>`;
      else if (type.startsWith('select:')) ctl = `<select name="${k}">${type.slice(7).split(',').map((o) => { const [v, l] = o.split('='); return `<option value="${v}" ${s[k] === v ? 'selected' : ''}>${l}</option>`; }).join('')}</select>`;
      else ctl = `<input name="${k}" type="${type}" ${type === 'number' ? 'step="any"' : ''} value="${esc(s[k])}">`;
      const wide = '';
      return `<label class="field${wide}"><span class="lbl">${label}${hint ? tip(hint) : ''}</span>${ctl}</label>`;
    };
    const yes = (b) => (b ? '<span class="status ok">已加载</span>' : '<span class="status dead">未加载</span>');
    main.innerHTML = `
      <div class="page-head">
        <div class="title"><h1>设置</h1></div>
        <div class="row"><button class="ghost" id="reset">恢复默认</button><button class="primary" id="save" disabled>保存设置</button></div>
      </div>
      <form id="setf" class="stack" autocomplete="off">
        ${SETTINGS.map(([title, fields]) => `<div class="card"><div class="card-h"><h2>${title}</h2></div><div class="card-b form-grid">${fields.map(input).join('')}</div></div>`).join('')}
      </form>
      <div class="card" style="margin-top:16px"><div class="card-h"><h2>运行状态</h2><button id="recheck-all">${I.refresh}全部重新检测</button></div>
        <div class="card-b"><dl class="kv">
          <dt>版本</dt><dd>${esc(d.version)}</dd>
          <dt>监听地址</dt><dd><code>${esc(d.env.listen_addr)}</code></dd>
          <dt>数据目录</dt><dd><code>${esc(d.env.data_dir)}</code></dd>
          <dt>国家库</dt><dd>${yes(geo.country_loaded)}${geo.country_date ? `<span class="plus">${fullTime(geo.country_date)}</span>` : ''}</dd>
          <dt>ASN 库</dt><dd>${yes(geo.asn_loaded)}</dd>
          ${geo.last_error ? `<dt>IP 库错误</dt><dd class="accent" title="${esc(geo.last_error)}">${esc(geo.last_error)}</dd>` : ''}
          <dt>IP 数据</dt><dd><a href="https://db-ip.com" target="_blank" rel="noopener">DB-IP</a><span class="plus">CC BY 4.0</span></dd>
        </dl></div></div>`;
    const f = document.getElementById('setf');
    const saveBtn = document.getElementById('save');
    f.addEventListener('input', () => { saveBtn.disabled = false; });
    f.addEventListener('change', () => { saveBtn.disabled = false; });
    f.addEventListener('submit', (e) => e.preventDefault());
    saveBtn.onclick = async () => {
      const body = {};
      SETTINGS.forEach(([, fields]) => fields.forEach(([k, , type]) => {
        const el = f.elements[k];
        if (type === 'bool') body[k] = el.checked;
        else if (type === 'number') body[k] = Number(el.value);
        else body[k] = el.value;
      }));
      saveBtn.disabled = true;
      try { await api('PUT', '/admin/api/settings', body); toast('设置已保存'); pageSettings(main); } catch (e) { saveBtn.disabled = false; toast(e.message, true); }
    };
    document.getElementById('reset').onclick = run(async () => {
      if (!(await confirmBox('恢复默认', '所有设置将恢复为环境变量 / 内置默认值。', '恢复'))) return;
      await api('POST', '/admin/api/settings/reset'); toast('已恢复默认'); pageSettings(main);
    });
    document.getElementById('recheck-all').onclick = run(async () => {
      const r = await api('POST', '/admin/api/proxies/recheck', { all: true });
      toast(`已将 ${fmtNum(r.count)} 条代理加入检测队列`);
    });
  }

  // ---------- 启动 ----------
  (async function init() {
    try {
      const r = await fetch('/admin/api/me', { credentials: 'same-origin' });
      if (r.status === 401) return renderLogin();
    } catch (e) { /* 网络错误时仍尝试进入 */ }
    boot();
  })();
})();
