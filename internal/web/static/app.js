/* 代理池面板前端：无构建步骤的原生 JS */
(function () {
  'use strict';

  const $app = document.getElementById('app');
  const state = { version: '', timer: null, page: '' };

  // ---------- 工具 ----------
  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const fmtNum = (n) => (n ?? 0).toLocaleString('zh-CN');
  const pct = (v) => (v * 100).toFixed(0) + '%';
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
  const fullTime = (ts) => (ts ? new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false }) : '—');
  const fmtSpeed = (k) => (!k ? '—' : k >= 1024 ? (k / 1024).toFixed(2) + ' MB/s' : k.toFixed(0) + ' KB/s');
  const fmtLat = (ms) => (ms ? (ms >= 1000 ? (ms / 1000).toFixed(2) + ' s' : ms + ' ms') : '—');

  function toast(msg, err) {
    const el = document.createElement('div');
    el.className = 'toast' + (err ? ' err' : '');
    el.textContent = msg;
    document.getElementById('toasts').appendChild(el);
    setTimeout(() => el.remove(), err ? 4500 : 2600);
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

  const dlg = document.getElementById('dlg');
  const dlgBody = document.getElementById('dlg-body');
  function openDialog(html, onMount) {
    dlgBody.innerHTML = html;
    if (!dlg.open) dlg.showModal();
    dlgBody.querySelectorAll('[data-close]').forEach((b) => b.addEventListener('click', () => dlg.close()));
    onMount && onMount(dlgBody);
  }
  dlg.addEventListener('click', (e) => { if (e.target === dlg) dlg.close(); });

  function setTheme(t) {
    document.documentElement.dataset.theme = t;
    localStorage.setItem('ppp-theme', t);
  }
  const themeIcon = () => (document.documentElement.dataset.theme === 'dark'
    ? '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="12" cy="12" r="4.5"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>'
    : '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/></svg>');

  // ---------- 登录 ----------
  function renderLogin() {
    clearInterval(state.timer);
    $app.innerHTML = `
      <div class="login">
        <div class="card">
          <div class="brand"><span class="dot"></span>代理池面板</div>
          <h1>登录</h1>
          <p class="muted" style="margin:0">请输入管理员密码（环境变量 ADMIN_PASSWORD）。</p>
          <form id="login-form">
            <input type="password" name="password" placeholder="管理员密码" autocomplete="current-password" autofocus required>
            <button class="primary" type="submit">进入面板</button>
          </form>
        </div>
      </div>`;
    document.getElementById('login-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const pw = e.target.password.value;
      try {
        await api('POST', '/admin/api/login', { password: pw });
        boot();
      } catch (err) {
        toast(err.message, true);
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
        <a class="brand" href="#/dashboard"><span class="dot"></span>代理池面板</a>
        <nav class="tabs">${PAGES.map(([k, v]) => `<a href="#/${k}" data-p="${k}">${v}</a>`).join('')}</nav>
        <div class="top-actions">
          <button class="ghost icon" id="theme" title="切换明暗主题">${themeIcon()}</button>
          <button class="ghost" id="logout">退出</button>
        </div>
      </div></header>
      <main id="main"></main>
      <footer class="foot">proxy-pool-panel <span id="ver"></span> · 免费公开代理不可信，请勿传输敏感数据。</footer>`;
    document.getElementById('theme').onclick = (e) => {
      setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');
      e.currentTarget.innerHTML = themeIcon();
    };
    document.getElementById('logout').onclick = async () => {
      await api('POST', '/admin/api/logout').catch(() => {});
      renderLogin();
    };
    document.getElementById('ver').textContent = state.version;
  }

  function route() {
    if (!document.getElementById('main')) return;
    const p = (location.hash.replace(/^#\//, '') || 'dashboard').split('?')[0];
    const page = PAGES.find(([k]) => k === p) ? p : 'dashboard';
    document.querySelectorAll('nav.tabs a').forEach((a) => a.classList.toggle('on', a.dataset.p === page));
    clearInterval(state.timer);
    state.page = page;
    const main = document.getElementById('main');
    main.innerHTML = '<div class="empty"><span class="spin"></span></div>';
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
    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/stats'); } catch (e) { return; }
      if (state.page !== 'dashboard') return;
      const s = d.stats, rt = d.runtime;
      const rate = s.total ? s.alive / s.total : 0;
      const maxH = Math.max(1, ...s.latency_hist.map((x) => x.count));
      const maxC = Math.max(1, ...(s.by_country || []).map((x) => x.count));
      const srcs = (s.by_source || []).filter((x) => x.enabled || x.listed).sort((a, b) => b.alive - a.alive || b.listed - a.listed);
      const geo = rt.geo || {};
      main.innerHTML = `
        <div class="page-head">
          <div><h1>概览</h1><p>每 10 秒自动刷新 · 已运行 ${Math.floor(rt.uptime_sec / 3600)} 小时 ${Math.floor((rt.uptime_sec % 3600) / 60)} 分</p></div>
          <div class="row">
            <button id="fetch-now">${rt.fetching ? '<span class="spin"></span> 抓取中…' : '立即抓取'}</button>
            <a class="btn" href="#/proxies">查看代理</a>
          </div>
        </div>
        <div class="stack">
          <div class="kpis">
            <div class="kpi"><div class="k">已收集</div><div class="v">${fmtNum(s.total)}</div><div class="s">已归档 ${fmtNum(s.archived)}</div></div>
            <div class="kpi"><div class="k">存活</div><div class="v accent">${fmtNum(s.alive)}<small>${pct(rate)}</small></div><div class="s">平均延迟 ${fmtLat(s.avg_latency)}</div></div>
            <div class="kpi"><div class="k">待检测</div><div class="v">${fmtNum(s.due)}</div><div class="s">从未检测 ${fmtNum(s.unchecked)}</div></div>
            <div class="kpi"><div class="k">检测中</div><div class="v">${fmtNum(rt.running)}</div><div class="s">本次运行已检测 ${fmtNum(rt.checks_done)} · 成功 ${fmtNum(rt.checks_ok)}</div></div>
            <div class="kpi"><div class="k">最近检测</div><div class="v" style="font-size:18px;margin-top:8px">${ago(s.last_check_at)}</div><div class="s">${fullTime(s.last_check_at)}</div></div>
            <div class="kpi"><div class="k">最近抓取</div><div class="v" style="font-size:18px;margin-top:8px">${ago(s.last_fetch_at)}</div><div class="s">下次 ${rt.next_fetch_at ? ago(rt.next_fetch_at) : '—'}</div></div>
          </div>
          <div class="grid g2">
            <div class="card"><div class="card-h"><h2>延迟分布</h2><span class="muted small">仅存活代理</span></div>
              <div class="card-b"><div class="bars">${s.latency_hist.map((x) => `
                <div class="bar"><span class="n">${x.count}</span><div class="col" style="height:${(x.count / maxH) * 240}px"></div><span class="l">${x.key}</span></div>`).join('')}
              </div><div class="baseline"></div></div></div>
            <div class="card"><div class="card-h"><h2>国家 / 地区</h2><span class="muted small">存活数 Top 20</span></div>
              <div class="card-b">${(s.by_country || []).length ? `<div class="hbars">${s.by_country.slice(0, 12).map((x) => `
                <div class="hbar"><span>${esc(x.key)}</span><div class="track"><div class="fill" style="width:${(x.count / maxC) * 100}%"></div></div><span class="num">${x.count}</span></div>`).join('')}</div>`
                : `<div class="empty" style="padding:24px">${geo.country_loaded ? '暂无存活代理' : '离线 IP 库未加载' + (geo.last_error ? '：' + esc(geo.last_error) : '')}</div>`}
              </div></div>
          </div>
          <div class="grid g3">
            <div class="card"><div class="card-h"><h2>按来源</h2><a class="small" href="#/sources">管理订阅源 →</a></div>
              <div class="table-wrap"><table><thead><tr><th>来源</th><th class="right">收录</th><th class="right">存活</th><th style="width:34%">存活率</th></tr></thead><tbody>
              ${srcs.map((x) => { const r = x.listed ? x.alive / x.listed : 0; return `<tr><td>${esc(x.name)}${x.enabled ? '' : ' <span class="tag">已停用</span>'}</td><td class="num right">${fmtNum(x.listed)}</td><td class="num right">${fmtNum(x.alive)}</td>
                <td><div class="hbar" style="grid-template-columns:1fr 44px"><div class="track"><div class="fill" style="width:${r * 100}%"></div></div><span class="num">${pct(r)}</span></div></td></tr>`; }).join('') || '<tr><td colspan="4" class="empty">暂无数据</td></tr>'}
              </tbody></table></div></div>
            <div class="card"><div class="card-h"><h2>协议</h2></div><div class="card-b"><div class="hbars">
              ${(s.by_protocol || []).map((x) => `<div class="hbar" style="grid-template-columns:64px 1fr 90px"><span>${esc(x.key)}</span><div class="track"><div class="fill" style="width:${x.count ? (x.alive / x.count) * 100 : 0}%"></div></div><span class="num">${fmtNum(x.alive)} / ${fmtNum(x.count)}</span></div>`).join('') || '<span class="muted">暂无</span>'}
              </div>
              <div style="margin-top:22px" class="small muted">离线 IP 库：${geo.country_loaded ? '国家 ✓' : '国家 ✗'} · ${geo.asn_loaded ? 'ASN ✓' : 'ASN ✗'}<br>${esc(geo.source || '')}${geo.country_date ? ' · 更新于 ' + fullTime(geo.country_date) : ''}</div>
              </div></div>
          </div>
        </div>`;
      document.getElementById('fetch-now').onclick = async () => {
        await api('POST', '/admin/api/sources/fetch-all');
        toast('已开始抓取全部启用的订阅源');
        setTimeout(load, 800);
      };
    }
    await load();
    state.timer = setInterval(load, 10000);
  }

  // ---------- 代理列表 ----------
  const pf = {
    protocol: '', country: '', max_latency: '', min_success: '', alive: '1', source: '', checked_within: '', archived: '', q: '',
    sort: 'latency', order: 'asc', page: 1, page_size: 50,
  };
  let selected = new Set();

  function filterQuery(withPage) {
    const p = new URLSearchParams();
    for (const k of ['protocol', 'country', 'max_latency', 'min_success', 'source', 'checked_within', 'archived', 'q', 'sort', 'order']) {
      if (pf[k] !== '' && pf[k] != null) p.set(k, pf[k]);
    }
    p.set('alive', pf.alive === '1' ? '1' : '0');
    if (withPage) { p.set('page', pf.page); p.set('page_size', pf.page_size); }
    return p.toString();
  }

  async function pageProxies(main) {
    let sources = [];
    try { sources = (await api('GET', '/admin/api/sources')).items; } catch (e) { return; }
    const sel = (name, opts) => `<select name="${name}">${opts.map(([v, l]) => `<option value="${esc(v)}" ${String(pf[name]) === String(v) ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>`;
    main.innerHTML = `
      <div class="page-head"><div><h1>代理列表</h1><p>筛选、排序、复制和导出；点击地址可复制单条。</p></div></div>
      <div class="card">
        <form class="card-b filters" id="pf">
          <label class="field"><span>协议</span>${sel('protocol', [['', '全部'], ['socks5', 'SOCKS5'], ['socks4', 'SOCKS4'], ['http', 'HTTP']])}</label>
          <label class="field"><span>国家（逗号分隔，! 排除）</span><input name="country" value="${esc(pf.country)}" placeholder="US,JP 或 !CN"></label>
          <label class="field"><span>最大延迟 (ms)</span><input name="max_latency" type="number" min="0" value="${esc(pf.max_latency)}" placeholder="不限"></label>
          <label class="field"><span>最低成功率</span>${sel('min_success', [['', '不限'], ['0.3', '≥ 30%'], ['0.5', '≥ 50%'], ['0.6', '≥ 60%'], ['0.8', '≥ 80%'], ['1', '100%']])}</label>
          <label class="field"><span>来源</span>${sel('source', [['', '全部来源'], ...sources.map((s) => [String(s.id), s.name])])}</label>
          <label class="field"><span>最近检测于</span>${sel('checked_within', [['', '不限'], ['10m', '10 分钟内'], ['30m', '30 分钟内'], ['1h', '1 小时内'], ['6h', '6 小时内'], ['24h', '24 小时内']])}</label>
          <label class="field"><span>搜索</span><input name="q" value="${esc(pf.q)}" placeholder="IP / 运营商"></label>
          <div class="field wide"><span>&nbsp;</span><div class="row" style="height:32px;gap:18px">
            <label class="chk"><input type="checkbox" name="alive" ${pf.alive === '1' ? 'checked' : ''}> 仅存活</label>
            <label class="chk"><input type="checkbox" name="archived" ${pf.archived === 'only' ? 'checked' : ''}> 已归档</label>
          </div></div>
        </form>
        <div class="toolbar">
          <span class="muted small" id="count">—</span>
          <span class="grow"></span>
          <span class="muted small" id="selinfo"></span>
          <button id="b-recheck">重新检测</button>
          <button id="b-speed">测速</button>
          <button id="b-del" class="danger">删除</button>
          <button id="b-copy">复制结果</button>
          <div class="menu" id="m-export"><button id="b-export">导出 ▾</button>
            <div class="menu-list">
              <button data-f="txt">TXT（host:port）</button>
              <button data-f="urls">socks5:// 行（Resin）</button>
              <button data-f="json">JSON</button>
              <button data-f="clash">Clash YAML</button>
            </div></div>
        </div>
        <div class="table-wrap" id="tbl"></div>
        <div class="pager" id="pager"></div>
      </div>`;

    const form = document.getElementById('pf');
    let debounce;
    form.addEventListener('input', () => {
      clearTimeout(debounce);
      debounce = setTimeout(() => {
        const fd = new FormData(form);
        for (const k of ['protocol', 'country', 'max_latency', 'min_success', 'source', 'checked_within', 'q']) pf[k] = (fd.get(k) || '').trim();
        pf.alive = form.alive.checked ? '1' : '0';
        pf.archived = form.archived.checked ? 'only' : '';
        pf.page = 1;
        selected.clear();
        load();
      }, 300);
    });
    form.addEventListener('submit', (e) => e.preventDefault());

    const menu = document.getElementById('m-export');
    document.getElementById('b-export').onclick = (e) => { e.stopPropagation(); menu.classList.toggle('open'); };
    menu.querySelectorAll('[data-f]').forEach((b) => b.addEventListener('click', () => {
      menu.classList.remove('open');
      location.href = '/admin/api/export?download=1&format=' + b.dataset.f + '&' + filterQuery(false);
    }));
    document.getElementById('b-copy').onclick = async () => {
      const fmt = 'urls';
      const txt = await (await fetch('/admin/api/export?format=' + fmt + '&' + filterQuery(false), { credentials: 'same-origin' })).text();
      const n = txt.split('\n').filter(Boolean).length;
      await copyText(txt);
      toast(`已复制 ${n} 条（socks5:// 格式）`);
    };
    const ids = () => [...selected];
    document.getElementById('b-recheck').onclick = async () => {
      if (!selected.size) return toast('请先勾选代理', true);
      const r = await api('POST', '/admin/api/proxies/recheck', { ids: ids() });
      toast(`已加入检测队列：${r.count} 条`);
      setTimeout(load, 3000);
    };
    document.getElementById('b-del').onclick = async () => {
      if (!selected.size) return toast('请先勾选代理', true);
      if (!confirm(`确定删除选中的 ${selected.size} 条代理？若源中仍有，会在下次抓取时重新加入。`)) return;
      const r = await api('POST', '/admin/api/proxies/delete', { ids: ids() });
      selected.clear();
      toast(`已删除 ${r.count} 条`);
      load();
    };
    document.getElementById('b-speed').onclick = () => speedDialog(ids());

    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/proxies?' + filterQuery(true)); } catch (e) { toast(e.message, true); return; }
      if (state.page !== 'proxies') return;
      document.getElementById('count').textContent = `共 ${fmtNum(d.total)} 条`;
      document.getElementById('selinfo').textContent = selected.size ? `已选 ${selected.size}` : '';
      const th = (key, label, cls) => `<th class="sort ${cls || ''} ${pf.sort === key ? 'on' : ''} ${pf.sort === key && pf.order === 'desc' ? 'desc' : ''}" data-sort="${key}">${label}</th>`;
      const rows = d.items.map((it) => {
        const h = (it.history || '').split('').map((c) => `<i class="${c === '1' ? 'y' : ''}"></i>`).join('');
        return `<tr>
          <td><input type="checkbox" data-id="${it.id}" ${selected.has(it.id) ? 'checked' : ''}></td>
          <td class="addr" data-copy="${esc(it.url)}" title="点击复制 ${esc(it.url)}">${esc(it.host)}:${it.port}${it.username ? ' <span class="tag">认证</span>' : ''}</td>
          <td><span class="tag">${esc(it.protocol)}</span></td>
          <td>${it.archived ? '<span class="status dead">已归档</span>' : it.alive ? '<span class="status ok">存活</span>' : it.checks ? '<span class="status dead">失效</span>' : '<span class="status">待检测</span>'}</td>
          <td class="num">${fmtLat(it.alive ? it.latency_ms : 0)}</td>
          <td class="nowrap"><span class="hist" title="最近 ${(it.history || '').length} 次">${h}</span> <span class="num small muted">${it.checks ? pct(it.success_rate) : ''}</span></td>
          <td>${esc(it.country) || '<span class="faint">—</span>'}</td>
          <td class="small" title="${esc(it.as_org)}">${it.asn ? 'AS' + it.asn + ' <span class="muted">' + esc((it.as_org || '').slice(0, 22)) + '</span>' : '<span class="faint">—</span>'}</td>
          <td class="mono small">${esc(it.exit_ip) || '<span class="faint">—</span>'}</td>
          <td class="num small nowrap">${fmtSpeed(it.speed_kbps)}</td>
          <td class="small" title="${esc(it.sources.join('、'))}">${it.sources.length ? esc(it.sources[0]) + (it.sources.length > 1 ? ` <span class="muted">+${it.sources.length - 1}</span>` : '') : '<span class="faint">—</span>'}</td>
          <td class="small nowrap" title="${fullTime(it.last_check_at)}${it.last_error ? '\n' + esc(it.last_error) : ''}">${ago(it.last_check_at)}${it.consec_fail ? ` <span class="accent">×${it.consec_fail}</span>` : ''}</td>
        </tr>`;
      }).join('');
      document.getElementById('tbl').innerHTML = `<table><thead><tr>
          <th style="width:30px"><input type="checkbox" id="chk-all"></th>
          ${th('host', '地址')}<th>协议</th><th>状态</th>${th('latency', '延迟')}${th('success', '成功率')}${th('country', '国家')}<th>ASN</th><th>出口 IP</th>${th('speed', '速度')}${th('sources', '来源')}${th('last_check', '最近检测')}
        </tr></thead><tbody>${rows || '<tr><td colspan="12" class="empty">没有符合条件的代理。刚启动时需要等待抓取和检测完成。</td></tr>'}</tbody></table>`;
      const pages = Math.max(1, Math.ceil(d.total / pf.page_size));
      document.getElementById('pager').innerHTML = `
        <div class="row small muted">每页 <select id="ps">${[20, 50, 100, 200].map((n) => `<option ${n === pf.page_size ? 'selected' : ''}>${n}</option>`).join('')}</select></div>
        <div class="row"><button id="pg-prev" ${pf.page <= 1 ? 'disabled' : ''}>上一页</button><span class="small muted">第 ${pf.page} / ${pages} 页</span><button id="pg-next" ${pf.page >= pages ? 'disabled' : ''}>下一页</button></div>`;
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
        document.getElementById('selinfo').textContent = selected.size ? `已选 ${selected.size}` : '';
      }));
      document.getElementById('chk-all').addEventListener('change', (e) => {
        boxes.forEach((b) => { b.checked = e.target.checked; const id = +b.dataset.id; e.target.checked ? selected.add(id) : selected.delete(id); });
        document.getElementById('selinfo').textContent = selected.size ? `已选 ${selected.size}` : '';
      });
    }
    await load();
    state.timer = setInterval(() => { if (!document.hidden && !dlg.open) load(); }, 15000);
  }

  // ---------- 测速 ----------
  function speedDialog(ids) {
    openDialog(`
      <div class="dlg-h"><h2>测速</h2><button class="ghost icon" data-close>✕</button></div>
      <div class="dlg-b">
        <p class="muted" style="margin:0">通过代理下载测速地址（见设置），计算平均吞吐。会消耗代理与本机流量。</p>
        <div class="row">
          ${ids.length ? `<button class="primary" id="sp-sel">测速选中的 ${ids.length} 条</button>` : ''}
          <span class="muted small">或测速延迟最低的前</span>
          <input id="sp-n" type="number" value="10" min="1" max="200" style="width:72px">
          <span class="muted small">条</span>
          <button id="sp-top">开始</button>
        </div>
        <div id="sp-status"></div>
      </div>
      <div class="dlg-f"><button data-close>关闭</button></div>`, (root) => {
      const start = async (body) => {
        try { await api('POST', '/admin/api/speedtest', body); poll(); } catch (e) { toast(e.message, true); poll(); }
      };
      const s = root.querySelector('#sp-sel');
      if (s) s.onclick = () => start({ ids });
      root.querySelector('#sp-top').onclick = () => start({ top: +root.querySelector('#sp-n').value || 10 });
      poll();
    });
    let t;
    async function poll() {
      clearTimeout(t);
      if (!dlg.open) return;
      const d = await api('GET', '/admin/api/speedtest').catch(() => null);
      const el = document.getElementById('sp-status');
      if (!el || !d || !d.job) return;
      const j = d.job;
      el.innerHTML = `
        <div class="row small muted" style="margin-bottom:6px">${j.running ? '<span class="spin"></span> 进行中' : '已完成'} · ${j.done} / ${j.total}</div>
        <div class="progress"><i style="width:${j.total ? (j.done / j.total) * 100 : 0}%"></i></div>
        <table style="margin-top:10px"><thead><tr><th>代理</th><th class="right">速度</th><th class="right">下载</th></tr></thead><tbody>
        ${j.results.map((r) => `<tr><td class="mono small">${esc(r.url)}</td><td class="right num">${r.result.error && !r.result.bytes ? `<span class="err" title="${esc(r.result.error)}">失败</span>` : fmtSpeed(r.result.kbps)}</td><td class="right num small muted">${(r.result.bytes / 1048576).toFixed(2)} MB</td></tr>`).join('')}
        </tbody></table>`;
      if (j.running) t = setTimeout(poll, 1500);
    }
  }

  // ---------- 订阅源 ----------
  async function pageSources(main) {
    async function load() {
      let d;
      try { d = await api('GET', '/admin/api/sources'); } catch (e) { return; }
      if (state.page !== 'sources') return;
      const items = d.items;
      const enabled = items.filter((x) => x.enabled).length;
      main.innerHTML = `
        <div class="page-head">
          <div><h1>订阅源</h1><p>共 ${items.length} 个，启用 ${enabled} 个。所有抓取都在本机容器内进行。</p></div>
          <div class="row">
            <button id="restore" class="ghost">补回内置源</button>
            <button id="fetch-all">${d.fetching ? '<span class="spin"></span> 抓取中…' : '全部抓取'}</button>
            <button class="primary" id="add">添加订阅源</button>
          </div>
        </div>
        <div class="card"><div class="table-wrap"><table>
          <thead><tr><th style="width:52px">启用</th><th>名称</th><th>地址</th><th>默认协议</th><th>上游检测</th><th>最近抓取</th><th class="right">条目</th><th class="right">存活</th><th>状态</th><th></th></tr></thead>
          <tbody>${items.map((s) => `
            <tr>
              <td><label class="switch"><input type="checkbox" data-toggle="${s.id}" ${s.enabled ? 'checked' : ''}><span></span></label></td>
              <td>${esc(s.name)}${s.note ? `<div class="small faint">${esc(s.note)}</div>` : ''}</td>
              <td><div class="url-cell" title="${esc(s.url)}"><a href="${esc(s.url)}" target="_blank" rel="noopener noreferrer" style="color:inherit">${esc(s.url)}</a></div></td>
              <td><span class="tag">${esc(s.protocol)}</span></td>
              <td>${s.upstream_checked ? '<span class="tag acc">已检测</span>' : '<span class="tag">未检测</span>'}</td>
              <td class="small nowrap" title="${fullTime(s.last_fetch_at)}">${ago(s.last_fetch_at)}${s.last_duration_ms ? `<div class="faint">${(s.last_duration_ms / 1000).toFixed(1)} s</div>` : ''}</td>
              <td class="num right">${fmtNum(s.last_count)}${s.last_new ? `<div class="small accent">+${s.last_new}</div>` : ''}</td>
              <td class="num right">${fmtNum(s.alive)}<div class="small faint">/ ${fmtNum(s.listed)}</div></td>
              <td>${s.last_error ? `<span class="err" title="${esc(s.last_error)}">${esc(s.last_error)}</span>` : s.last_fetch_at ? '<span class="status ok">正常</span>' : '<span class="muted small">未抓取</span>'}</td>
              <td class="nowrap right">
                <button class="ghost" data-fetch="${s.id}">抓取</button>
                <button class="ghost" data-edit="${s.id}">编辑</button>
                <button class="ghost danger" data-del="${s.id}">删除</button>
              </td>
            </tr>`).join('') || '<tr><td colspan="10" class="empty">还没有订阅源</td></tr>'}
          </tbody></table></div></div>`;
      document.getElementById('add').onclick = () => editSource(null, load);
      document.getElementById('fetch-all').onclick = async () => { await api('POST', '/admin/api/sources/fetch-all'); toast('已开始抓取'); setTimeout(load, 1500); };
      document.getElementById('restore').onclick = async () => { const r = await api('POST', '/admin/api/sources/restore-defaults'); toast(`已补回 ${r.added} 个内置源`); load(); };
      main.querySelectorAll('[data-toggle]').forEach((el) => el.addEventListener('change', async () => {
        try { await api('PUT', '/admin/api/sources/' + el.dataset.toggle, { enabled: el.checked }); toast(el.checked ? '已启用' : '已停用'); } catch (e) { toast(e.message, true); }
      }));
      main.querySelectorAll('[data-fetch]').forEach((el) => el.addEventListener('click', async () => {
        el.innerHTML = '<span class="spin"></span>';
        el.disabled = true;
        try {
          const r = await api('POST', '/admin/api/sources/' + el.dataset.fetch + '/fetch');
          r.ok ? toast(`抓取完成：${r.count} 条，新增 ${r.new}`) : toast('抓取失败：' + r.error, true);
        } catch (e) { toast(e.message, true); }
        load();
      }));
      main.querySelectorAll('[data-edit]').forEach((el) => el.addEventListener('click', () => editSource(items.find((x) => x.id === +el.dataset.edit), load)));
      main.querySelectorAll('[data-del]').forEach((el) => el.addEventListener('click', async () => {
        const s = items.find((x) => x.id === +el.dataset.del);
        if (!confirm(`删除订阅源「${s.name}」？已收集的代理会保留，直到按规则清理。`)) return;
        await api('DELETE', '/admin/api/sources/' + s.id);
        toast('已删除');
        load();
      }));
    }
    await load();
    state.timer = setInterval(() => { if (!document.hidden && !dlg.open) load(); }, 10000);
  }

  function editSource(s, done) {
    const x = s || { name: '', url: '', protocol: 'socks5', enabled: true, upstream_checked: false, note: '' };
    openDialog(`
      <form id="sf">
        <div class="dlg-h"><h2>${s ? '编辑订阅源' : '添加订阅源'}</h2><button type="button" class="ghost icon" data-close>✕</button></div>
        <div class="dlg-b">
          <label class="field"><span>名称</span><input name="name" value="${esc(x.name)}" placeholder="例如 my-list"></label>
          <label class="field"><span>地址（返回纯文本代理列表）</span><input name="url" value="${esc(x.url)}" placeholder="https://raw.githubusercontent.com/.../socks5.txt" required></label>
          <label class="field"><span>默认协议</span><select name="protocol">
            ${['socks5', 'socks4', 'http'].map((p) => `<option ${x.protocol === p ? 'selected' : ''}>${p}</option>`).join('')}
          </select><span class="hint">没有 scheme 前缀的行（如 1.2.3.4:1080）按此协议处理；带前缀的行以前缀为准。</span></label>
          <label class="field"><span>备注</span><input name="note" value="${esc(x.note)}"></label>
          <div class="row">
            <label class="chk"><input type="checkbox" name="enabled" ${x.enabled ? 'checked' : ''}> 启用</label>
            <label class="chk"><input type="checkbox" name="upstream_checked" ${x.upstream_checked ? 'checked' : ''}> 上游已做存活检测</label>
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
      try { d = await api('GET', '/admin/api/keys'); } catch (e) { return; }
      const origin = location.origin;
      main.innerHTML = `
        <div class="page-head">
          <div><h1>API 密钥</h1><p>订阅与拉取接口通过 <code>?key=</code> 或 <code>X-API-Key</code> 请求头认证。密钥只在创建时显示一次。</p></div>
          <button class="primary" id="new-key">新建密钥</button>
        </div>
        <div class="stack">
        <div class="card"><div class="table-wrap"><table>
          <thead><tr><th>备注</th><th>密钥</th><th>创建时间</th><th>最近使用</th><th class="right">调用次数</th><th>状态</th><th></th></tr></thead>
          <tbody>${d.items.map((k) => `
            <tr>
              <td>${esc(k.label)}</td>
              <td class="mono small">${esc(k.prefix)}</td>
              <td class="small">${fullTime(k.created_at)}</td>
              <td class="small">${ago(k.last_used_at)}</td>
              <td class="num right">${fmtNum(k.uses)}</td>
              <td>${k.revoked ? '<span class="status dead">已吊销</span>' : '<span class="status ok">有效</span>'}</td>
              <td class="right nowrap">
                <button class="ghost" data-rename="${k.id}">改备注</button>
                ${k.revoked ? `<button class="ghost danger" data-delete="${k.id}">删除</button>` : `<button class="ghost danger" data-revoke="${k.id}">吊销</button>`}
              </td>
            </tr>`).join('') || '<tr><td colspan="7" class="empty">还没有密钥。新建一个，用于 Resin 订阅或脚本拉取。</td></tr>'}
          </tbody></table></div></div>
        <div class="card"><div class="card-h"><h2>接口速查</h2></div><div class="card-b stack small">
          <div><div class="muted">Resin 远程订阅（socks5:// 行）</div><pre class="code">${esc(origin)}/sub/resin?key=&lt;密钥&gt;&amp;max_latency=1500&amp;min_success=0.6</pre></div>
          <div><div class="muted">JSON 列表</div><pre class="code">curl -H "X-API-Key: &lt;密钥&gt;" "${esc(origin)}/api/proxies?country=us,jp&amp;limit=50"</pre></div>
          <div><div class="muted">随机一条</div><pre class="code">curl "${esc(origin)}/api/proxy/random?key=&lt;密钥&gt;&amp;country=us"</pre></div>
          <div><div class="muted">Clash YAML</div><pre class="code">${esc(origin)}/sub/clash?key=&lt;密钥&gt;&amp;limit=100</pre></div>
          <div class="muted">通用参数：protocol、country（可用 !CN 排除）、max_latency、min_success、min_speed、source、checked_within（如 30m）、limit、sort、order。</div>
        </div></div>
        </div>`;
      document.getElementById('new-key').onclick = () => {
        openDialog(`
          <form id="kf">
            <div class="dlg-h"><h2>新建密钥</h2><button type="button" class="ghost icon" data-close>✕</button></div>
            <div class="dlg-b"><label class="field"><span>备注</span><input name="label" placeholder="例如 resin / 爬虫 A" autofocus></label></div>
            <div class="dlg-f"><button type="button" data-close>取消</button><button class="primary" type="submit">创建</button></div>
          </form>`, (root) => {
          root.querySelector('#kf').addEventListener('submit', async (e) => {
            e.preventDefault();
            try {
              const r = await api('POST', '/admin/api/keys', { label: e.target.label.value });
              const sub = `${origin}/sub/resin?key=${r.key}`;
              openDialog(`
                <div class="dlg-h"><h2>密钥已创建</h2><button class="ghost icon" data-close>✕</button></div>
                <div class="dlg-b">
                  <p class="muted" style="margin:0">请立即复制保存，关闭后无法再次查看完整密钥。</p>
                  <div class="keybox">${esc(r.key)}</div>
                  <div class="field"><span>Resin 订阅地址</span><div class="keybox" style="border-style:solid">${esc(sub)}</div></div>
                </div>
                <div class="dlg-f"><button id="cp-sub">复制订阅地址</button><button class="primary" id="cp-key">复制密钥</button></div>`, (rt) => {
                rt.querySelector('#cp-key').onclick = async () => { await copyText(r.key); toast('已复制密钥'); };
                rt.querySelector('#cp-sub').onclick = async () => { await copyText(sub); toast('已复制订阅地址'); };
              });
              load();
            } catch (err) { toast(err.message, true); }
          });
        });
      };
      main.querySelectorAll('[data-revoke]').forEach((el) => el.addEventListener('click', async () => {
        if (!confirm('吊销后使用此密钥的订阅会立即失效，确定？')) return;
        await api('POST', `/admin/api/keys/${el.dataset.revoke}/revoke`); toast('已吊销'); load();
      }));
      main.querySelectorAll('[data-delete]').forEach((el) => el.addEventListener('click', async () => {
        await api('DELETE', `/admin/api/keys/${el.dataset.delete}`); toast('已删除'); load();
      }));
      main.querySelectorAll('[data-rename]').forEach((el) => el.addEventListener('click', async () => {
        const v = prompt('新的备注');
        if (!v) return;
        await api('PUT', `/admin/api/keys/${el.dataset.rename}`, { label: v }); load();
      }));
    }
    await load();
  }

  // ---------- 设置 ----------
  const SETTINGS = [
    ['抓取', [
      ['fetch_interval_min', '抓取间隔（分钟）', 'number', '每隔多久抓取一次全部启用的订阅源，默认 30'],
      ['fetch_timeout_sec', '抓取超时（秒）', 'number', '单个订阅源的下载超时'],
    ]],
    ['检测', [
      ['check_concurrency', '并发数', 'number', '同时检测的代理数量，小内存机器可调低'],
      ['check_timeout_sec', '超时（秒）', 'number', '握手与 HTTPS 请求各自的超时'],
      ['check_url', '检测地址', 'text', '第二步通过代理请求的 HTTPS 地址，会从响应里解析出口 IP（支持 cloudflare trace / ipify）'],
      ['recheck_alive_min', '存活代理复检间隔（分钟）', 'number', '存活代理优先、更频繁地复检'],
      ['recheck_dead_min', '失效代理复检间隔（分钟）', 'number', '按连续失败次数退避（最多 3 倍）'],
      ['history_size', '成功率窗口（次）', 'number', '滚动成功率按最近 N 次检测计算'],
    ]],
    ['淘汰', [
      ['max_consec_fail', '连续失败上限', 'number', '连续失败达到 N 次后归档或删除'],
      ['drop_mode', '淘汰方式', 'select:archive=归档（保留记录）,delete=直接删除', '归档的代理不再检测，也不会出现在订阅里'],
      ['archive_retry_hours', '归档恢复（小时）', 'number', '归档超过该时长后，若订阅源再次列出则恢复检测'],
      ['archive_keep_days', '归档保留（天）', 'number', '归档且不再被任何源列出的代理，超过该天数后删除'],
    ]],
    ['测速', [
      ['speedtest_url', '测速地址', 'text', '通过代理下载的文件地址'],
      ['speedtest_max_mb', '最大下载量（MB）', 'number', ''],
      ['speedtest_seconds', '最长时长（秒）', 'number', ''],
      ['speedtest_concurrency', '测速并发', 'number', ''],
    ]],
    ['其它', [
      ['geo_enabled', '离线 IP 库（国家 / ASN）', 'bool', '使用 DB-IP Lite 免费库，启动时下载并每月更新；下载失败不影响其它功能'],
      ['default_min_success', '订阅默认最低成功率', 'number', '请求未带 min_success 时使用（0~1），0 表示不限制'],
    ]],
  ];

  async function pageSettings(main) {
    let d;
    try { d = await api('GET', '/admin/api/settings'); } catch (e) { return; }
    const s = d.settings, geo = d.runtime.geo || {};
    const input = ([k, label, type, hint]) => {
      let ctl;
      if (type === 'bool') ctl = `<label class="chk" style="height:32px"><input type="checkbox" name="${k}" ${s[k] ? 'checked' : ''}> 启用</label>`;
      else if (type.startsWith('select:')) ctl = `<select name="${k}">${type.slice(7).split(',').map((o) => { const [v, l] = o.split('='); return `<option value="${v}" ${s[k] === v ? 'selected' : ''}>${l}</option>`; }).join('')}</select>`;
      else ctl = `<input name="${k}" type="${type}" ${type === 'number' ? 'step="any"' : ''} value="${esc(s[k])}">`;
      return `<label class="field"><span>${label}</span>${ctl}${hint ? `<span class="hint">${hint}</span>` : ''}</label>`;
    };
    main.innerHTML = `
      <div class="page-head">
        <div><h1>设置</h1><p>环境变量提供初始默认值；在这里保存后以面板设置为准。修改立即生效。</p></div>
        <div class="row"><button class="ghost" id="reset">恢复默认</button><button class="primary" id="save">保存设置</button></div>
      </div>
      <form id="setf" class="stack">
        ${SETTINGS.map(([title, fields]) => `<div class="card"><div class="card-h"><h2>${title}</h2></div><div class="card-b form-grid">${fields.map(input).join('')}</div></div>`).join('')}
      </form>
      <div class="card" style="margin-top:16px"><div class="card-h"><h2>运行状态</h2><button id="recheck-all">全部重新检测</button></div>
        <div class="card-b small" style="display:grid;gap:6px">
          <div><span class="muted">版本：</span>${esc(d.version)}</div>
          <div><span class="muted">监听地址：</span><code>${esc(d.env.listen_addr)}</code> · <span class="muted">数据目录：</span><code>${esc(d.env.data_dir)}</code></div>
          <div><span class="muted">离线 IP 库：</span>国家 ${geo.country_loaded ? '已加载' : '未加载'} · ASN ${geo.asn_loaded ? '已加载' : '未加载'}${geo.country_date ? ' · 文件时间 ' + fullTime(geo.country_date) : ''}${geo.last_error ? ` · <span class="accent">${esc(geo.last_error)}</span>` : ''}</div>
          <div class="faint">IP 地理数据来自 <a href="https://db-ip.com" target="_blank" rel="noopener">DB-IP</a>（CC BY 4.0）。</div>
        </div></div>`;
    document.getElementById('save').onclick = async () => {
      const f = document.getElementById('setf');
      const body = {};
      SETTINGS.forEach(([, fields]) => fields.forEach(([k, , type]) => {
        const el = f.elements[k];
        if (type === 'bool') body[k] = el.checked;
        else if (type === 'number') body[k] = Number(el.value);
        else body[k] = el.value;
      }));
      try { await api('PUT', '/admin/api/settings', body); toast('设置已保存'); pageSettings(main); } catch (e) { toast(e.message, true); }
    };
    document.getElementById('reset').onclick = async () => {
      if (!confirm('恢复为环境变量 / 内置默认值？')) return;
      await api('POST', '/admin/api/settings/reset'); toast('已恢复默认'); pageSettings(main);
    };
    document.getElementById('recheck-all').onclick = async () => {
      const r = await api('POST', '/admin/api/proxies/recheck', { all: true });
      toast(`已将 ${fmtNum(r.count)} 条代理加入检测队列`);
    };
  }

  // ---------- 启动 ----------
  (async function init() {
    const r = await fetch('/admin/api/me', { credentials: 'same-origin' });
    if (r.status === 401) return renderLogin();
    boot();
  })();
})();
