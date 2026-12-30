(function () {
  'use strict';

  const ICONS = {
    back: '<path d="M15 18l-6-6 6-6"/>',
    desktop: '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>',
    tablet: '<rect x="4" y="2" width="16" height="20" rx="2"/><path d="M12 18h.01"/>',
    mobile: '<rect x="6" y="2" width="12" height="20" rx="2"/><path d="M12 18h.01"/>',
    auto: '<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>',
    fullscreen: '<path d="M8 3H5a2 2 0 0 0-2 2v3m18 0V5a2 2 0 0 0-2-2h-3m0 18h3a2 2 0 0 0 2-2v-3M3 16v3a2 2 0 0 0 2 2h3"/>',
    link: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>',
    qr: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M18 18h3v3h-3z"/>',
    comment: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
    up: '<path d="M18 15l-6-6-6 6"/>',
    down: '<path d="M6 9l6 6 6-6"/>',
    sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/>',
    moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
    lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
    clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
    alert: '<circle cx="12" cy="12" r="10"/><path d="M12 8v4M12 16h.01"/>',
    eye: '<path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/>',
    close: '<path d="M18 6L6 18M6 6l12 12"/>',
    pin: '<path d="M21 10c0 7-9 13-9 13s-9-6-9-13a9 9 0 0 1 18 0z"/><circle cx="12" cy="10" r="3"/>',
  };

  function icon(name) {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', '2');
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');
    svg.setAttribute('aria-hidden', 'true');
    // Static trusted icon path strings defined above.
    const tpl = document.createElementNS(ns, 'g');
    const pathData = ICONS[name] || '';
    const parser = new DOMParser();
    const doc = parser.parseFromString(`<svg xmlns="${ns}">${pathData}</svg>`, 'image/svg+xml');
    for (const child of Array.from(doc.documentElement.childNodes)) {
      tpl.appendChild(document.importNode(child, true));
    }
    svg.appendChild(tpl);
    return svg;
  }

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === 'class') node.className = String(v);
        else if (k === 'disabled') node.disabled = Boolean(v);
        else if (k === 'value') node.value = String(v);
        else if (k === 'selected') node.selected = Boolean(v);
        else node.setAttribute(k, v === true ? '' : String(v));
      }
    }
    for (const ch of children) {
      if (ch === undefined || ch === null || ch === false) continue;
      node.appendChild(typeof ch === 'string' ? document.createTextNode(ch) : ch);
    }
    return node;
  }

  function isSafeURL(raw) {
    if (!raw || typeof raw !== 'string') return false;
    if (raw.startsWith('/') && !raw.startsWith('//')) return true;
    try {
      const u = new URL(raw, location.origin);
      return u.protocol === 'https:' || u.protocol === 'http:';
    } catch {
      return false;
    }
  }

  function readInjectedConfig() {
    if (window.__DEVSITE_VIEWER__ && typeof window.__DEVSITE_VIEWER__ === 'object') {
      return window.__DEVSITE_VIEWER__;
    }
    const meta = document.querySelector('meta[name="devsite-viewer"]');
    if (meta && meta.content) {
      try { return JSON.parse(meta.content); } catch { /* ignore */ }
    }
    const script = document.getElementById('devsite-bootstrap');
    if (script && script.textContent) {
      try { return JSON.parse(script.textContent); } catch { /* ignore */ }
    }
    return null;
  }

  function parseRouteFallback() {
    const path = location.pathname;
    const shareMatch = path.match(/^\/l\/([^/]+)/);
    if (shareMatch) return { isShareLink: true, shareToken: decodeURIComponent(shareMatch[1]) };
    const verMatch = path.match(/^\/s\/([^/]+)\/v\/(\d+)/);
    if (verMatch) return { slug: decodeURIComponent(verMatch[1]), version: Number(verMatch[2]) };
    const slugMatch = path.match(/^\/s\/([^/]+)/);
    if (slugMatch) return { slug: decodeURIComponent(slugMatch[1]) };
    return {};
  }

  const VIEWPORTS = {
    auto: { label: '自适应', w: 0, h: 0 },
    desktop: { label: '1440 × 900', w: 1440, h: 900 },
    tablet: { label: '768 × 1024', w: 768, h: 1024 },
    mobile: { label: '390 × 844', w: 390, h: 844 },
  };

  function storageGet(key) {
    try { return window.localStorage ? window.localStorage.getItem(key) : null; } catch { return null; }
  }
  function storageSet(key, val) {
    try { if (window.localStorage) window.localStorage.setItem(key, val); } catch { /* ignore */ }
  }

  const state = {
    cfg: null,
    loading: true,
    iframeLoaded: false,
    slowLoad: false,
    viewport: window.innerWidth < 640 ? 'auto' : (new URLSearchParams(location.search).get('vp') || 'auto'),
    collapsed: storageGet('devsite:toolbar-collapsed') === '1',
    qrOpen: false,
    drawerOpen: false,
    annotPlacing: false,
    commentFilter: 'all', // all | open | resolved
    comments: [],
    highlightedId: null,
    draftPin: null, // { x, y }
    currentRoute: '',
    gatePwd: '',
    gateShowPwd: false,
    gateBusy: false,
    gateError: '',
    authorName: storageGet('devsite:author') || '',
  };

  if (!VIEWPORTS[state.viewport]) state.viewport = 'auto';

  const root = document.getElementById('app');
  let toastTimer = null;
  let slowTimer = null;
  let iframeRef = null;
  let frameRef = null;

  function showToast(msg) {
    document.querySelectorAll('.toast').forEach((n) => n.remove());
    const t = el('div', { class: 'toast', role: 'status' }, msg);
    document.body.appendChild(t);
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.remove(), 2200);
  }

  function formatRelTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const diff = Math.floor((Date.now() - d.getTime()) / 1000);
    if (diff < 60 && diff >= 0) return '刚刚';
    if (diff < 3600 && diff >= 0) return `${Math.floor(diff / 60)} 分钟前`;
    if (diff < 86400 && diff >= 0) return `${Math.floor(diff / 3600)} 小时前`;
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  }

  function getTheme() {
    return document.documentElement.dataset.theme || 'system';
  }

  function cycleTheme() {
    const isDark = getTheme() === 'dark' || (getTheme() === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
    const next = isDark ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    try { localStorage.setItem('devsite:theme', next); } catch { /* ignore */ }
    renderToolbarOnly();
  }

  function activeSandboxAttr() {
    const cfg = state.cfg || {};
    if (typeof cfg.sandboxAttr === 'string' && cfg.sandboxAttr.trim()) {
      // Security defense: never allow allow-same-origin on single-domain /raw/ mode.
      const isSingle = cfg.isolationMode !== 'subdomain' && (cfg.iframeSrc || '').startsWith('/');
      if (isSingle) {
        return cfg.sandboxAttr
          .split(/\s+/)
          .filter((t) => t && t !== 'allow-same-origin' && t !== 'allow-top-navigation')
          .join(' ');
      }
      return cfg.sandboxAttr;
    }
    return 'allow-scripts allow-forms allow-downloads';
  }

  function shareURL() {
    return location.href;
  }

  async function copyShareLink() {
    try {
      await navigator.clipboard.writeText(shareURL());
      showToast('已复制分享链接');
    } catch {
      showToast('复制失败，请手动复制地址栏链接');
    }
  }

  function updateFrameGeometry() {
    if (!frameRef) return;
    const preset = VIEWPORTS[state.viewport];
    if (!preset || preset.w === 0) {
      frameRef.classList.add('full');
      frameRef.style.width = '100%';
      frameRef.style.height = '100%';
      frameRef.style.transform = '';
      return;
    }
    frameRef.classList.remove('full');
    const padX = state.drawerOpen && window.innerWidth >= 768 ? 364 : 24;
    const padY = state.collapsed ? 24 : 84;
    const availW = Math.max(240, window.innerWidth - padX);
    const availH = Math.max(240, window.innerHeight - padY);
    const scale = Math.min(1, availW / preset.w, availH / preset.h);
    frameRef.style.width = `${preset.w}px`;
    frameRef.style.height = `${preset.h}px`;
    frameRef.style.transform = scale < 1 ? `scale(${scale.toFixed(4)})` : '';
  }

  async function loadComments() {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug || cfg.locked || cfg.expired || cfg.notFound || cfg.commentsEnabled === false) return;
    const qs = new URLSearchParams();
    if (cfg.version) qs.set('version_num', String(cfg.version));
    try {
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (!res.ok) return;
      const data = await res.json();
      state.comments = Array.isArray(data.items) ? data.items : (Array.isArray(data) ? data : []);
      renderOverlays();
      renderToolbarOnly();
    } catch {
      // Ignore offline/network errors silently in viewer.
    }
  }

  async function submitComment(payload) {
    const cfg = state.cfg;
    const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      let msg = '提交批注失败';
      try {
        const err = await res.json();
        msg = err?.error?.message || msg;
      } catch { /* ignore */ }
      throw new Error(msg);
    }
    const created = await res.json();
    state.comments.unshift(created);
    showToast('批注已添加');
    return created;
  }

  async function toggleCommentResolved(comment) {
    const cfg = state.cfg;
    try {
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments/${encodeURIComponent(comment.id)}`, {
        method: 'PATCH',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ resolved: !comment.resolved }),
      });
      if (!res.ok) {
        showToast('更新状态失败（可能需要管理员权限）');
        return;
      }
      comment.resolved = !comment.resolved;
      renderOverlays();
      renderToolbarOnly();
    } catch {
      showToast('网络错误，无法更新状态');
    }
  }

  async function submitGatePassword(ev) {
    ev.preventDefault();
    if (!state.gatePwd.trim()) {
      state.gateError = '请输入访问口令';
      render();
      return;
    }
    state.gateBusy = true;
    state.gateError = '';
    render();
    try {
      const cfg = state.cfg || {};
      const body = { password: state.gatePwd };
      if (cfg.shareToken) body.share_token = cfg.shareToken;
      else if (cfg.slug) body.slug = cfg.slug;
      const res = await fetch('/api/v1/public/verify', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        let msg = res.status === 429 ? '尝试次数过多，请稍后重试' : '口令不正确，请重试';
        try {
          const err = await res.json();
          if (err?.error?.message) msg = err.error.message;
        } catch { /* ignore */ }
        state.gateError = msg;
        state.gateBusy = false;
        render();
        return;
      }
      location.reload();
    } catch {
      state.gateError = '网络请求失败，请检查连接后重试';
      state.gateBusy = false;
      render();
    }
  }

  function renderGate(kind) {
    const cfg = state.cfg || {};
    let iconName = 'lock';
    let iconCls = '';
    let title = '受保护的产品原型';
    let desc = cfg.projectName ? `“${cfg.projectName}” 需要输入访问口令才能查看。` : '请输入访问口令以查看此原型。';

    if (kind === 'expired') {
      iconName = 'clock';
      iconCls = 'warn';
      title = '分享链接已过期';
      desc = '该原型链接已超过有效期，请联系发布者获取新的访问链接。';
    } else if (kind === 'notfound') {
      iconName = 'alert';
      iconCls = 'danger';
      title = '未找到该原型';
      desc = '链接可能已撤回、已删除或地址有误，请核对后重试。';
    }

    const card = el('main', { class: 'gate-card' },
      el('div', { class: `gate-icon ${iconCls}` }, icon(iconName)),
      el('h1', { class: 'gate-title' }, title),
      el('p', { class: 'gate-desc' }, desc),
    );

    if (kind === 'locked') {
      const pwdInput = el('input', {
        class: 'input',
        type: state.gateShowPwd ? 'text' : 'password',
        placeholder: '请输入访问口令',
        value: state.gatePwd,
        autocomplete: 'current-password',
        style: 'padding-right:36px;',
      });
      pwdInput.addEventListener('input', () => { state.gatePwd = pwdInput.value; });

      const toggleBtn = el('button', {
        class: 'pwd-toggle',
        type: 'button',
        'aria-label': state.gateShowPwd ? '隐藏口令' : '显示口令',
      }, icon('eye'));
      toggleBtn.addEventListener('click', () => {
        state.gateShowPwd = !state.gateShowPwd;
        pwdInput.type = state.gateShowPwd ? 'text' : 'password';
      });

      const form = el('form', { style: 'display:flex;flex-direction:column;gap:10px;' },
        el('div', { class: 'pwd-wrap' }, pwdInput, toggleBtn),
        state.gateError ? el('div', { class: 'gate-error', role: 'alert' }, state.gateError) : null,
        el('button', { class: 'btn btn-primary full-w', type: 'submit', disabled: state.gateBusy },
          state.gateBusy ? '验证中…' : '验证并查看'),
      );
      form.addEventListener('submit', submitGatePassword);
      card.appendChild(form);
    }

    root.replaceChildren(el('div', { class: 'gate-page' }, card));
  }

  function renderQRModal() {
    document.querySelectorAll('.modal-backdrop').forEach((n) => n.remove());
    if (!state.qrOpen) return;

    const url = shareURL();
    let qrNode;
    try {
      qrNode = window.DevSiteQR.renderQRSVG(url, { size: 204, margin: 3 });
    } catch {
      qrNode = el('div', { style: 'padding:24px;color:#64748b;font-size:12px;' }, '链接过长，无法生成二维码');
    }

    const dlBtn = el('button', { class: 'btn', type: 'button' }, '下载 SVG');
    dlBtn.addEventListener('click', () => {
      if (!(qrNode instanceof SVGElement)) return;
      const blob = new Blob([new XMLSerializer().serializeToString(qrNode)], { type: 'image/svg+xml' });
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = `${(state.cfg && state.cfg.slug) || 'devsite'}-qr.svg`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    });

    const copyBtn = el('button', { class: 'btn btn-primary', type: 'button' }, '复制链接');
    copyBtn.addEventListener('click', () => void copyShareLink());

    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭' }, '关闭');
    closeBtn.addEventListener('click', () => { state.qrOpen = false; renderQRModal(); });

    const backdrop = el('div', { class: 'modal-backdrop', role: 'dialog', 'aria-modal': 'true', 'aria-label': '二维码分享' },
      el('div', { class: 'modal' },
        el('div', { class: 'row', style: 'width:100%;justify-content:space-between;' },
          el('strong', undefined, '扫码真机预览'),
          closeBtn,
        ),
        el('div', { class: 'qr-box' }, qrNode),
        el('div', { class: 'qr-url', title: url }, url),
        el('div', { class: 'row' }, dlBtn, copyBtn),
      ),
    );
    backdrop.addEventListener('click', (e) => {
      if (e.target === backdrop) { state.qrOpen = false; renderQRModal(); }
    });
    document.body.appendChild(backdrop);
  }

  function renderToolbarOnly() {
    const existing = document.getElementById('ds-toolbar-container');
    if (!existing) return;
    existing.replaceChildren(buildToolbar());
  }

  function buildToolbar() {
    const cfg = state.cfg || {};
    if (state.collapsed) {
      const btn = el('button', { class: 'expand-handle', type: 'button', title: '展开工具栏 (H)' },
        icon('down'), '展开',
      );
      btn.addEventListener('click', () => {
        state.collapsed = false;
        storageSet('devsite:toolbar-collapsed', '0');
        updateLayoutClasses();
        renderToolbarOnly();
      });
      return btn;
    }

    const backBtn = cfg.isAdmin && cfg.slug
      ? el('a', { class: 'tb-btn', href: `/admin/projects/${encodeURIComponent(cfg.slug)}`, title: '返回工作台', 'aria-label': '返回工作台' }, icon('back'))
      : null;

    let versionCtrl = null;
    const versions = Array.isArray(cfg.versions) ? cfg.versions : [];
    if (!cfg.isShareLink && versions.length > 0 && cfg.slug) {
      const sel = el('select', { class: 'tb-select', 'aria-label': '切换版本' },
        ...versions.map((v) => {
          const num = typeof v === 'object' ? (v.version_num ?? v.version) : v;
          const active = Boolean(typeof v === 'object' && v.is_active);
          return el('option', { value: String(num), selected: Number(num) === Number(cfg.version) },
            `v${num}${active ? ' (当前)' : ''}`);
        }),
      );
      sel.addEventListener('change', () => {
        location.href = `/s/${encodeURIComponent(cfg.slug)}/v/${encodeURIComponent(sel.value)}/`;
      });
      versionCtrl = sel;
    } else if (cfg.version) {
      versionCtrl = el('span', { class: 'tb-badge' }, `v${cfg.version}`);
    }

    const vpGroup = el('div', { class: 'tb-group hide-mobile' },
      ...[
        { key: 'auto', icon: 'auto', title: '自适应 (4)' },
        { key: 'desktop', icon: 'desktop', title: '桌面 1440 (1)' },
        { key: 'tablet', icon: 'tablet', title: '平板 768 (2)' },
        { key: 'mobile', icon: 'mobile', title: '手机 390 (3)' },
      ].map((vp) => {
        const b = el('button', {
          class: `tb-btn ${state.viewport === vp.key ? 'active' : ''}`,
          type: 'button',
          title: vp.title,
          'aria-label': vp.title,
        }, icon(vp.icon));
        b.addEventListener('click', () => {
          state.viewport = vp.key;
          updateLayoutClasses();
          updateFrameGeometry();
          renderToolbarOnly();
          renderDimLabel();
        });
        return b;
      }),
    );

    const fsBtn = el('button', { class: 'tb-btn hide-mobile', type: 'button', title: '全屏 (F)', 'aria-label': '全屏' }, icon('fullscreen'));
    fsBtn.addEventListener('click', () => {
      if (document.fullscreenElement) void document.exitFullscreen();
      else void document.documentElement.requestFullscreen?.();
    });

    const copyBtn = el('button', { class: 'tb-btn', type: 'button', title: '复制分享链接', 'aria-label': '复制分享链接' }, icon('link'));
    copyBtn.addEventListener('click', () => void copyShareLink());

    const qrBtn = el('button', { class: 'tb-btn', type: 'button', title: '二维码 (Q)', 'aria-label': '二维码' }, icon('qr'));
    qrBtn.addEventListener('click', () => {
      state.qrOpen = !state.qrOpen;
      renderQRModal();
    });

    const openCount = state.comments.filter((c) => !c.resolved).length;
    const annotBtn = cfg.commentsEnabled !== false
      ? el('button', {
          class: `tb-btn ${state.drawerOpen || state.annotPlacing ? 'active' : ''}`,
          type: 'button',
          title: '批注评论 (C)',
          'aria-label': '批注评论',
        },
        icon('comment'),
        openCount > 0 ? el('span', { class: 'tb-count' }, String(openCount)) : null,
      )
      : null;
    if (annotBtn) {
      annotBtn.addEventListener('click', () => {
        state.drawerOpen = !state.drawerOpen;
        if (!state.drawerOpen) { state.annotPlacing = false; state.draftPin = null; }
        updateFrameGeometry();
        renderOverlays();
        renderToolbarOnly();
      });
    }

    const isDark = getTheme() === 'dark' || (getTheme() === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
    const themeBtn = el('button', { class: 'tb-btn', type: 'button', title: '切换主题', 'aria-label': '切换主题' }, icon(isDark ? 'sun' : 'moon'));
    themeBtn.addEventListener('click', cycleTheme);

    const collapseBtn = el('button', { class: 'tb-btn', type: 'button', title: '收起工具栏 (H)', 'aria-label': '收起工具栏' }, icon('up'));
    collapseBtn.addEventListener('click', () => {
      state.collapsed = true;
      storageSet('devsite:toolbar-collapsed', '1');
      updateLayoutClasses();
      renderToolbarOnly();
    });

    return el('div', { class: 'toolbar-wrap' },
      el('header', { class: 'toolbar', role: 'toolbar', 'aria-label': '预览工具栏' },
        backBtn,
        el('div', { class: 'tb-brand' }, el('span', { class: 'tb-name', title: cfg.projectName || cfg.slug || 'DevSite' }, cfg.projectName || cfg.slug || 'DevSite')),
        versionCtrl,
        el('div', { class: 'tb-sep hide-mobile' }),
        vpGroup,
        fsBtn,
        el('div', { class: 'tb-sep' }),
        el('div', { class: 'tb-group' }, copyBtn, qrBtn, annotBtn, themeBtn, collapseBtn),
      ),
    );
  }

  function updateLayoutClasses() {
    const stage = document.getElementById('ds-stage');
    if (!stage) return;
    stage.classList.toggle('toolbar-collapsed', state.collapsed);
    stage.classList.toggle('vp-auto', state.viewport === 'auto');
  }

  function renderDimLabel() {
    const existing = document.getElementById('ds-dim-label');
    if (existing) existing.remove();
    const preset = VIEWPORTS[state.viewport];
    if (!preset || preset.w === 0 || state.collapsed) return;
    const lbl = el('div', { id: 'ds-dim-label', class: 'viewport-dim' },
      `${preset.label}${state.currentRoute ? ` · ${state.currentRoute}` : ''}`,
    );
    document.body.appendChild(lbl);
  }

  function renderOverlays() {
    const overlay = document.getElementById('ds-annot-overlay');
    const drawerSlot = document.getElementById('ds-drawer-slot');
    const tipSlot = document.getElementById('ds-annot-tip');
    if (!overlay || !drawerSlot || !tipSlot) return;

    // Tip banner when placing pin
    tipSlot.replaceChildren();
    if (state.annotPlacing) {
      const isoNote = (state.cfg && state.cfg.isolationMode !== 'subdomain')
        ? '（单域名隔离模式，坐标锚定当前可视区域）'
        : '';
      tipSlot.appendChild(el('div', { class: 'annot-tip' }, `点击画面添加批注，按 Esc 退出 ${isoNote}`));
    }

    // Pins on overlay
    overlay.classList.toggle('placing', state.annotPlacing);
    overlay.replaceChildren();

    const filtered = state.comments.filter((c) => {
      if (state.commentFilter === 'open') return !c.resolved;
      if (state.commentFilter === 'resolved') return Boolean(c.resolved);
      return true;
    });

    if (state.drawerOpen || state.annotPlacing) {
      filtered.forEach((c, idx) => {
        if (typeof c.anchor_x !== 'number' || typeof c.anchor_y !== 'number') return;
        const pin = el('button', {
          class: `pin ${c.resolved ? 'resolved' : ''} ${state.highlightedId === c.id ? 'highlighted' : ''}`,
          type: 'button',
          style: `left:${(c.anchor_x * 100).toFixed(2)}%;top:${(c.anchor_y * 100).toFixed(2)}%;`,
          title: `${c.author_name || '访客'}: ${c.body || ''}`,
          'aria-label': `批注 ${idx + 1}`,
        }, el('span', undefined, String(idx + 1)));
        pin.addEventListener('click', (e) => {
          e.stopPropagation();
          state.highlightedId = c.id;
          state.drawerOpen = true;
          renderOverlays();
          const card = document.querySelector(`[data-comment-id="${CSS.escape(c.id)}"]`);
          card?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
        });
        overlay.appendChild(pin);
      });
    }

    // Draft composer popover
    if (state.draftPin) {
      const { x, y } = state.draftPin;
      const leftPct = x > 0.65 ? Math.max(4, x * 100 - 38) : Math.min(70, x * 100 + 2);
      const topPct = y > 0.6 ? Math.max(8, y * 100 - 34) : Math.min(72, y * 100 + 2);

      const authorInput = el('input', { class: 'input', type: 'text', placeholder: '你的昵称', value: state.authorName, maxlength: '40' });
      const pageInput = el('input', { class: 'input', type: 'text', placeholder: '页面备注（可选，如：首页弹窗）', value: state.currentRoute, maxlength: '120' });
      const bodyInput = el('textarea', { class: 'textarea', placeholder: '输入批注意见…', maxlength: '1000' });
      const errSlot = el('div', { style: 'color:var(--ds-danger);font-size:11.5px;display:none;' });
      const submitBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'submit' }, '提交');
      const cancelBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '取消');

      cancelBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        state.draftPin = null;
        renderOverlays();
      });

      const composer = el('form', {
        class: 'pin-composer',
        style: `left:${leftPct.toFixed(1)}%;top:${topPct.toFixed(1)}%;`,
      },
        el('div', { style: 'font-size:12px;font-weight:600;' }, `新建批注 (${x.toFixed(2)}, ${y.toFixed(2)})`),
        authorInput,
        pageInput,
        bodyInput,
        errSlot,
        el('div', { class: 'row', style: 'justify-content:flex-end;' }, cancelBtn, submitBtn),
      );
      composer.addEventListener('click', (e) => e.stopPropagation());
      composer.addEventListener('submit', async (e) => {
        e.preventDefault();
        const author = authorInput.value.trim() || '访客';
        const body = bodyInput.value.trim();
        if (!body) {
          errSlot.textContent = '请填写批注内容';
          errSlot.style.display = 'block';
          return;
        }
        try { localStorage.setItem('devsite:author', author); } catch { /* ignore */ }
        state.authorName = author;
        submitBtn.disabled = true;
        try {
          await submitComment({
            author_name: author,
            body,
            page_path: pageInput.value.trim() || 'index.html',
            version_id: state.cfg.versionId || undefined,
            version_num: state.cfg.version || undefined,
            anchor_x: Number(x.toFixed(4)),
            anchor_y: Number(y.toFixed(4)),
          });
          state.draftPin = null;
          state.annotPlacing = false;
          renderOverlays();
          renderToolbarOnly();
        } catch (err) {
          errSlot.textContent = err.message || '提交失败';
          errSlot.style.display = 'block';
          submitBtn.disabled = false;
        }
      });
      overlay.appendChild(composer);
      setTimeout(() => bodyInput.focus(), 0);
    }

    // Drawer
    drawerSlot.replaceChildren();
    if (!state.drawerOpen) return;

    const placeBtn = el('button', {
      class: `btn btn-sm ${state.annotPlacing ? 'btn-primary' : ''}`,
      type: 'button',
    }, icon('pin'), state.annotPlacing ? '退出打点' : '打点批注');
    placeBtn.addEventListener('click', () => {
      state.annotPlacing = !state.annotPlacing;
      if (!state.annotPlacing) state.draftPin = null;
      renderOverlays();
      renderToolbarOnly();
    });

    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭批注抽屉' }, icon('close'));
    closeBtn.addEventListener('click', () => {
      state.drawerOpen = false;
      state.annotPlacing = false;
      state.draftPin = null;
      updateFrameGeometry();
      renderOverlays();
      renderToolbarOnly();
    });

    const drawer = el('aside', { class: 'drawer', role: 'dialog', 'aria-modal': 'false', 'aria-label': '批注抽屉' },
      el('div', { class: 'drawer-head' },
        el('div', { class: 'drawer-title' }, `批注 (${state.comments.length})`),
        el('div', { class: 'row' }, placeBtn, closeBtn),
      ),
      el('div', { class: 'drawer-filters' },
        ...[
          { key: 'all', label: '全部' },
          { key: 'open', label: '待处理' },
          { key: 'resolved', label: '已解决' },
        ].map((f) => {
          const b = el('button', {
            class: `btn btn-sm ${state.commentFilter === f.key ? 'btn-primary' : ''}`,
            type: 'button',
          }, f.label);
          b.addEventListener('click', () => {
            state.commentFilter = f.key;
            renderOverlays();
          });
          return b;
        }),
      ),
      el('div', { class: 'drawer-body' },
        ...(filtered.length
          ? filtered.map((c, idx) => {
              const toggleBtn = el('button', { class: 'btn btn-sm', type: 'button' }, c.resolved ? '重开' : '解决');
              toggleBtn.addEventListener('click', (e) => {
                e.stopPropagation();
                void toggleCommentResolved(c);
              });
              const card = el('article', {
                class: `comment-card ${state.highlightedId === c.id ? 'highlighted' : ''}`,
                'data-comment-id': c.id,
              },
                el('div', { class: 'comment-head' },
                  el('span', { class: 'badge' }, `#${idx + 1}`),
                  el('strong', undefined, c.author_name || '访客'),
                  el('span', { class: `badge ${c.resolved ? 'ok' : 'warn'}` }, c.resolved ? '已解决' : '待处理'),
                ),
                el('div', { class: 'comment-body' }, c.body || ''),
                el('div', { class: 'comment-meta' },
                  el('span', undefined, `${c.page_path || 'index.html'} · ${formatRelTime(c.created_at)}`),
                  toggleBtn,
                ),
              );
              card.addEventListener('click', () => {
                state.highlightedId = c.id;
                renderOverlays();
              });
              return card;
            })
          : [el('div', { style: 'text-align:center;color:var(--ds-text-muted);padding:24px 8px;font-size:12.5px;' },
              '暂无批注。点击右上角“打点批注”即可在画布上标记反馈。')]),
      ),
    );
    drawerSlot.appendChild(drawer);
  }

  function renderViewer() {
    const cfg = state.cfg || {};
    const iframeSrc = isSafeURL(cfg.iframeSrc) ? cfg.iframeSrc : '';

    const skeleton = el('div', { id: 'ds-skeleton', class: 'skeleton' },
      el('div', { style: 'font-weight:600;font-size:13px;' }, '正在加载原型…'),
      el('div', { id: 'ds-slow-tip', style: 'font-size:12px;display:none;' }, '加载较慢，请检查网络或刷新重试'),
    );

    iframeRef = el('iframe', {
      class: 'proto-iframe',
      title: cfg.projectName || cfg.slug || 'Prototype',
      sandbox: activeSandboxAttr(),
      referrerpolicy: 'no-referrer',
      src: iframeSrc || 'about:blank',
    });

    iframeRef.addEventListener('load', () => {
      state.iframeLoaded = true;
      clearTimeout(slowTimer);
      skeleton.style.display = 'none';
    });

    clearTimeout(slowTimer);
    slowTimer = setTimeout(() => {
      if (!state.iframeLoaded) {
        const tip = document.getElementById('ds-slow-tip');
        if (tip) tip.style.display = 'block';
      }
    }, 8000);

    const overlay = el('div', { id: 'ds-annot-overlay', class: 'annot-overlay' });
    overlay.addEventListener('click', (e) => {
      if (!state.annotPlacing || !iframeRef) return;
      const rect = iframeRef.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      const x = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
      const y = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
      state.draftPin = { x, y };
      renderOverlays();
    });

    frameRef = el('div', { class: 'viewport-frame' }, iframeRef, skeleton, overlay);

    const stage = el('main', {
      id: 'ds-stage',
      class: `stage ${state.collapsed ? 'toolbar-collapsed' : ''} ${state.viewport === 'auto' ? 'vp-auto' : ''}`,
    }, el('div', { class: 'viewport-outer' }, frameRef));

    const tbContainer = el('div', { id: 'ds-toolbar-container' });
    const tipSlot = el('div', { id: 'ds-annot-tip' });
    const drawerSlot = el('div', { id: 'ds-drawer-slot' });

    root.replaceChildren(tbContainer, tipSlot, stage, drawerSlot);
    renderToolbarOnly();
    updateFrameGeometry();
    renderOverlays();
    renderDimLabel();
    renderQRModal();
    void loadComments();
  }

  function render() {
    const cfg = state.cfg;
    if (!cfg) {
      root.replaceChildren(el('div', { class: 'gate-page' }, el('div', { class: 'gate-card' }, el('p', { class: 'gate-desc' }, '正在加载预览…'))));
      return;
    }
    if (cfg.notFound) return renderGate('notfound');
    if (cfg.expired) return renderGate('expired');
    if (cfg.locked) return renderGate('locked');
    renderViewer();
  }

  window.addEventListener('resize', () => {
    updateFrameGeometry();
  });

  window.addEventListener('message', (event) => {
    if (!iframeRef || event.source !== iframeRef.contentWindow) return;
    const data = event.data;
    if (!data || typeof data !== 'object' || data.type !== 'devsite:route') return;
    if (typeof data.path === 'string' && data.path.length <= 200 && !/^\s*javascript:/i.test(data.path)) {
      state.currentRoute = data.path;
      renderDimLabel();
    }
  });

  window.addEventListener('keydown', (e) => {
    const tag = (e.target && e.target.tagName) || '';
    const typing = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (e.target && e.target.isContentEditable);
    if (e.key === 'Escape') {
      if (state.qrOpen) { state.qrOpen = false; renderQRModal(); return; }
      if (state.draftPin) { state.draftPin = null; renderOverlays(); return; }
      if (state.annotPlacing) { state.annotPlacing = false; renderOverlays(); renderToolbarOnly(); return; }
      if (state.drawerOpen) { state.drawerOpen = false; updateFrameGeometry(); renderOverlays(); renderToolbarOnly(); return; }
      return;
    }
    if (typing || !state.cfg || state.cfg.locked || state.cfg.expired || state.cfg.notFound) return;
    const k = e.key.toLowerCase();
    if (k === 'h') {
      state.collapsed = !state.collapsed;
      storageSet('devsite:toolbar-collapsed', state.collapsed ? '1' : '0');
      updateLayoutClasses();
      renderToolbarOnly();
      renderDimLabel();
    } else if (k === '1' || k === '2' || k === '3' || k === '4') {
      state.viewport = { 1: 'desktop', 2: 'tablet', 3: 'mobile', 4: 'auto' }[k];
      updateLayoutClasses();
      updateFrameGeometry();
      renderToolbarOnly();
      renderDimLabel();
    } else if (k === 'f') {
      if (document.fullscreenElement) void document.exitFullscreen();
      else void document.documentElement.requestFullscreen?.();
    } else if (k === 'c' && state.cfg.commentsEnabled !== false) {
      state.drawerOpen = !state.drawerOpen;
      updateFrameGeometry();
      renderOverlays();
      renderToolbarOnly();
    } else if (k === 'q') {
      state.qrOpen = !state.qrOpen;
      renderQRModal();
    }
  });

  async function boot() {
    const injected = readInjectedConfig();
    if (injected) {
      state.cfg = injected;
      if (injected.projectName) document.title = `${injected.projectName} · DevSite`;
      render();
      return;
    }
    // Fallback: query /api/v1/public/meta based on current URL
    const route = parseRouteFallback();
    if (!route.slug && !route.shareToken) {
      state.cfg = { notFound: true };
      render();
      return;
    }
    try {
      const qs = new URLSearchParams();
      if (route.shareToken) qs.set('share_token', route.shareToken);
      else {
        qs.set('slug', route.slug);
        if (route.version) qs.set('version', String(route.version));
      }
      const res = await fetch(`/api/v1/public/meta?${qs.toString()}`, { credentials: 'same-origin' });
      if (res.status === 410) { state.cfg = { expired: true }; render(); return; }
      if (res.status === 404) { state.cfg = { notFound: true }; render(); return; }
      const data = await res.json();
      state.cfg = {
        slug: data.slug || route.slug,
        projectName: data.project_name || data.projectName || route.slug,
        version: data.version_num || data.version || route.version,
        versionId: data.version_id || data.versionId,
        versions: data.versions || [],
        iframeSrc: data.iframe_src || data.iframeSrc || data.sandbox_url,
        sandboxAttr: data.sandbox_attr || data.sandboxAttr,
        accessMode: data.access_mode || data.accessMode,
        isShareLink: Boolean(route.isShareLink || data.is_share_link),
        shareToken: route.shareToken || data.share_token,
        locked: Boolean(data.locked),
        expired: Boolean(data.expired),
        commentsEnabled: data.comments_enabled !== false,
        isolationMode: data.isolation_mode || data.isolationMode || 'single',
        isAdmin: Boolean(data.is_admin || data.isAdmin),
      };
      if (state.cfg.projectName) document.title = `${state.cfg.projectName} · DevSite`;
      render();
    } catch {
      state.cfg = { notFound: true };
      render();
    }
  }

  void boot();
})();
