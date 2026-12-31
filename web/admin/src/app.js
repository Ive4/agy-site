(function () {
  'use strict';

  const SLUG_RE = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/;
  const MAX_ZIP_BYTES = 100 * 1024 * 1024;

  const ICONS = {
    logo: '<path d="M12 2L3 7v10l9 5 9-5V7l-9-5z"/><path d="M3 7l9 5 9-5M12 12v10"/>',
    sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/>',
    moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
    upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/>',
    copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
    ext: '<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/>',
    plus: '<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>',
    trash: '<polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6m3 0V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/>',
    qr: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M18 18h3v3h-3z"/>',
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
    const doc = new DOMParser().parseFromString(`<svg xmlns="${ns}">${ICONS[name] || ''}</svg>`, 'image/svg+xml');
    for (const child of Array.from(doc.documentElement.childNodes)) {
      svg.appendChild(document.importNode(child, true));
    }
    return svg;
  }

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === 'class') node.className = String(v);
        else if (k === 'disabled') node.disabled = Boolean(v);
        else if (k === 'checked') node.checked = Boolean(v);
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
    } catch { return false; }
  }

  function formatBytes(n) {
    if (!n || n <= 0) return '0 B';
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
    return `${(n / (1024 * 1024)).toFixed(2)} MiB`;
  }

  function formatTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  }

  const DEMAND_STATUS_META = {
    draft: { label: '草稿', cls: 'badge' },
    review: { label: '评审中', cls: 'badge warn' },
    approved: { label: '已定稿', cls: 'badge ok' },
    archived: { label: '已归档', cls: 'badge archived' },
  };

  const COMMENT_CATEGORY_LABELS = {
    general: '通用',
    business_rule: '业务规则',
    interaction: '交互逻辑',
    api: '接口约束',
    edge_case: '异常态',
    design: '视觉备注',
    question: '研发疑问',
  };

  const AUTHOR_ROLE_LABELS = {
    pm: '产品',
    dev: '研发',
    reviewer: '评审',
    ai: 'AI',
  };

  const WEBHOOK_PROVIDER_LABELS = {
    feishu: '飞书',
    wecom: '企业微信',
    dingtalk: '钉钉',
    generic: '通用 Webhook',
  };

  const WEBHOOK_EVENT_OPTIONS = [
    { k: 'version.published', l: '新版本发布' },
    { k: 'project.status_changed', l: '需求状态变更' },
    { k: 'comment.created', l: '新增批注/回复' },
  ];

  const TOKEN_PRESETS = {
    pm: { label: '产品发布 Token (read,publish,comment)', scopes: ['read', 'publish', 'comment'] },
    dev: { label: '研发只读与批注 Token (read,comment)', scopes: ['read', 'comment'] },
    admin: { label: '全权管理 Token (read,publish,comment,admin)', scopes: ['read', 'publish', 'comment', 'admin'] },
  };

  function accessBadge(mode) {
    if (mode === 'password') return el('span', { class: 'badge warn' }, '口令保护');
    if (mode === 'token') return el('span', { class: 'badge accent' }, 'Token/短链');
    return el('span', { class: 'badge ok' }, '公开');
  }

  function demandStatusBadge(status) {
    const key = status || 'draft';
    const m = DEMAND_STATUS_META[key] || DEMAND_STATUS_META.draft;
    return el('span', { class: m.cls }, m.label);
  }

  function commentKindBadge(kind) {
    if (kind === 'spec') return el('span', { class: 'badge spec' }, '需求说明');
    return el('span', { class: 'badge review-kind' }, '评审讨论');
  }

  function categoryLabel(cat) {
    return COMMENT_CATEGORY_LABELS[cat] || cat || '通用';
  }

  function parseTagsInput(raw) {
    const seen = new Set();
    const out = [];
    for (const part of String(raw || '').split(/[,，]/)) {
      const t = part.trim();
      if (!t || seen.has(t)) continue;
      seen.add(t);
      out.push(t);
    }
    return out;
  }

  function renderUnifiedDiffEl(unifiedDiff) {
    const box = el('div', { class: 'diff-box' });
    for (const line of String(unifiedDiff || '').split('\n')) {
      let cls = 'diff-line';
      if (line.startsWith('+') && !line.startsWith('+++')) cls += ' add';
      else if (line.startsWith('-') && !line.startsWith('---')) cls += ' del';
      else if (line.startsWith('@@')) cls += ' hunk';
      box.appendChild(el('div', { class: cls }, line || ' '));
    }
    return box;
  }

  const root = document.getElementById('app');
  let toastTimer = null;
  let sseSource = null;

  function storageGet(key) {
    try { return window.localStorage ? window.localStorage.getItem(key) : null; } catch { return null; }
  }
  function storageSet(key, val) {
    try { if (window.localStorage) window.localStorage.setItem(key, val); } catch { /* ignore */ }
  }

  function isLoopbackHost(host) {
    const h = String(host || '').toLowerCase();
    return h === 'localhost' || h === '127.0.0.1' || h === '::1' || h === '[::1]';
  }

  function localOriginPreviewURL(rawURL, slug) {
    const fallback = `${location.origin}/s/${encodeURIComponent(slug)}/`;
    if (!rawURL || typeof rawURL !== 'string') return fallback;
    try {
      const u = new URL(rawURL, location.origin);
      if (isLoopbackHost(location.hostname) && isLoopbackHost(u.hostname) && u.port === location.port) {
        return `${location.origin}${u.pathname}${u.search}${u.hash}`;
      }
      return u.toString();
    } catch {
      return fallback;
    }
  }

  const state = {
    mode: 'detecting', // server | local
    authenticated: false,
    sessionInfo: {},
    route: 'projects', // projects | detail | upload | settings
    viewMode: storageGet('devsite:admin-view') || 'grid',
    searchQuery: '',
    accessFilter: 'all',
    folderFilter: 'all',
    demandStatusFilter: 'all',
    tagFilter: 'all',
    availableFolders: [],
    availableTags: [],
    projects: [],
    detailSlug: '',
    detailTab: 'versions', // versions | prd | files | shares | comments
    detailProject: null,
    prdDraft: null,
    prdSaving: false,
    versions: [],
    filesVersion: null,
    files: [],
    fileFilter: '',
    selectedFile: null,
    filePreviewText: '',
    filePreviewBusy: false,
    shares: [],
    comments: [],
    commentFilter: 'all',
    commentKindFilter: 'all',
    // upload
    uploadFile: null,
    uploadSlug: '',
    uploadName: '',
    uploadChangelog: '',
    uploadAccess: 'password',
    uploadPassword: '',
    uploadTTL: '7d',
    uploadProgress: 0,
    uploadStage: '',
    uploadError: '',
    uploadReceipt: null,
    uploadBusy: false,
    // settings
    settingsTab: 'tokens', // tokens | webhooks | mcp | system | gc | audit
    tokenPreset: 'pm',
    tokens: [],
    webhooks: [],
    gcReport: null,
    gcBusy: false,
    auditLogs: [],
    // login
    loginPwd: '',
    loginError: '',
    loginBusy: false,
    // local mode
    localProjects: [],
    localSSEStatus: 'connecting', // connected | connecting | paused
    localLogs: [],
    localActiveJob: null,
    localNewDir: '',
  };

  function showToast(msg) {
    document.querySelectorAll('.toast').forEach((n) => n.remove());
    const t = el('div', { class: 'toast', role: 'status' }, msg);
    document.body.appendChild(t);
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.remove(), 2200);
  }

  async function copyText(text, label = '已复制') {
    try {
      await navigator.clipboard.writeText(text);
      showToast(label);
    } catch {
      showToast('复制失败，请手动选中');
    }
  }

  function isDarkTheme() {
    const t = document.documentElement.dataset.theme || 'system';
    return t === 'dark' || (t === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
  }

  function toggleTheme() {
    const next = isDarkTheme() ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    try { localStorage.setItem('devsite:theme', next); } catch { /* ignore */ }
    render();
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ 'X-DevSite-CSRF': '1' }, opts.headers || {});
    if (opts.body && !(opts.body instanceof FormData) && typeof opts.body !== 'string') {
      headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(opts.body);
    }
    const res = await fetch(path, {
      credentials: 'same-origin',
      ...opts,
      headers,
    });
    if (res.status === 401 && state.mode === 'server' && !path.includes('/auth/login')) {
      state.authenticated = false;
      render();
      throw new Error('请先登录管理员账号');
    }
    if (res.status === 204) return null;
    const ct = res.headers.get('content-type') || '';
    const data = ct.includes('application/json') ? await res.json() : await res.text();
    if (!res.ok) {
      const msg = (data && data.error && data.error.message) || `请求失败 (${res.status})`;
      throw new Error(msg);
    }
    return data;
  }

  function openModal(title, contentNode, onClose, opts = {}) {
    document.querySelectorAll('.modal-backdrop').forEach((n) => n.remove());
    const close = () => { backdrop.remove(); if (onClose) onClose(); };
    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '关闭');
    closeBtn.addEventListener('click', close);
    const backdrop = el('div', { class: 'modal-backdrop', role: 'dialog', 'aria-modal': 'true' },
      el('div', { class: opts.wide ? 'modal wide' : 'modal' },
        el('div', { class: 'row', style: 'justify-content:space-between;' }, el('strong', { style: 'font-size:15px;' }, title), closeBtn),
        contentNode,
      ),
    );
    backdrop.addEventListener('click', (e) => { if (e.target === backdrop) close(); });
    document.body.appendChild(backdrop);
    return close;
  }

  function showQRModal(url, label) {
    let qrNode;
    try {
      qrNode = window.DevSiteQR.renderQRSVG(url, { size: 200, margin: 3 });
    } catch {
      qrNode = el('div', { class: 'muted' }, '链接过长，无法生成二维码');
    }
    const copyBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '复制链接');
    copyBtn.addEventListener('click', () => void copyText(url, '已复制链接'));
    openModal(label || '二维码分享',
      el('div', { class: 'col', style: 'align-items:center;' },
        el('div', { style: 'background:#fff;padding:12px;border-radius:10px;border:1px solid var(--ds-border);' }, qrNode),
        el('div', { class: 'mono muted', style: 'word-break:break-all;text-align:center;' }, url),
        copyBtn,
      ),
    );
  }

  // ===== SERVER MODE =====
  function parseAdminPath() {
    const p = location.pathname;
    const m = p.match(/^\/admin\/projects\/([^/]+)/);
    if (m) {
      state.route = 'detail';
      state.detailSlug = decodeURIComponent(m[1]);
      return;
    }
    if (p.startsWith('/admin/upload')) { state.route = 'upload'; return; }
    if (p.startsWith('/admin/settings')) { state.route = 'settings'; return; }
    state.route = 'projects';
  }

  function navigate(route, slug) {
    state.route = route;
    if (route === 'detail' && slug) {
      state.detailSlug = slug;
      state.detailTab = 'versions';
      history.pushState({}, '', `/admin/projects/${encodeURIComponent(slug)}`);
      void loadProjectDetail(slug);
    } else if (route === 'upload') {
      history.pushState({}, '', '/admin/upload');
      render();
    } else if (route === 'settings') {
      history.pushState({}, '', '/admin/settings');
      void loadSettingsData();
    } else {
      history.pushState({}, '', '/admin/');
      void loadProjects();
    }
  }

  async function loadProjects() {
    try {
      const data = await api('/api/v1/projects?limit=100');
      state.projects = Array.isArray(data.items) ? data.items : (Array.isArray(data) ? data : []);
      const folderSet = new Set(Array.isArray(data.folders) ? data.folders : []);
      const tagSet = new Set(Array.isArray(data.tags) ? data.tags : []);
      for (const p of state.projects) {
        if (p.folder) folderSet.add(p.folder);
        if (Array.isArray(p.tags)) for (const t of p.tags) if (t) tagSet.add(t);
      }
      state.availableFolders = Array.from(folderSet).sort();
      state.availableTags = Array.from(tagSet).sort();
    } catch (e) { showToast(e.message); }
    render();
  }

  async function loadProjectDetail(slug) {
    render();
    try {
      const [proj, vers, shrs, cmts] = await Promise.all([
        api(`/api/v1/projects/${encodeURIComponent(slug)}`),
        api(`/api/v1/projects/${encodeURIComponent(slug)}/versions`),
        api(`/api/v1/projects/${encodeURIComponent(slug)}/shares`).catch(() => ({ items: [] })),
        api(`/api/v1/projects/${encodeURIComponent(slug)}/comments?include_inherited=true`).catch(() => ({ items: [] })),
      ]);
      state.detailProject = proj;
      state.prdDraft = {
        folder: proj.folder || '',
        tags: Array.isArray(proj.tags) ? proj.tags.join(', ') : '',
        demand_status: proj.demand_status || 'draft',
        spec_markdown: proj.spec_markdown || '',
      };
      state.versions = Array.isArray(vers.items) ? vers.items : (Array.isArray(vers) ? vers : []);
      state.shares = Array.isArray(shrs.items) ? shrs.items : (Array.isArray(shrs) ? shrs : []);
      state.comments = Array.isArray(cmts.items) ? cmts.items : (Array.isArray(cmts) ? cmts : []);
      const activeNum = proj.active_version_num || (state.versions[0] && state.versions[0].version_num);
      if (activeNum && !state.filesVersion) {
        state.filesVersion = activeNum;
        void loadVersionFiles(slug, activeNum);
      }
    } catch (e) { showToast(e.message); }
    render();
  }

  async function loadVersionFiles(slug, verNum) {
    state.filesVersion = verNum;
    state.selectedFile = null;
    state.filePreviewText = '';
    try {
      const data = await api(`/api/v1/projects/${encodeURIComponent(slug)}/versions/${encodeURIComponent(verNum)}/files`);
      state.files = Array.isArray(data.files) ? data.files : [];
    } catch (e) { showToast(e.message); }
    render();
  }

  async function previewBlob(file) {
    state.selectedFile = file;
    state.filePreviewText = '';
    const ct = (file.content_type || '').toLowerCase();
    if (ct.startsWith('text/html') || file.rel_path.endsWith('.html')) {
      state.filePreviewText = '出于安全策略，HTML 原型禁止在管理台同源内联渲染。请点击“打开沙箱预览”查看。';
      render();
      return;
    }
    if (ct.startsWith('image/') && !ct.includes('svg')) {
      state.filePreviewBusy = false;
      render();
      return;
    }
    state.filePreviewBusy = true;
    render();
    try {
      const res = await fetch(`/api/v1/blobs/${encodeURIComponent(file.sha256)}`, { credentials: 'same-origin' });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const text = await res.text();
      state.filePreviewText = text.length > 60000 ? `${text.slice(0, 60000)}\n\n... (内容过长已截断)` : text;
    } catch (e) {
      state.filePreviewText = `无法预览该文件: ${e.message}`;
    } finally {
      state.filePreviewBusy = false;
      render();
    }
  }

  async function loadSettingsData() {
    render();
    try {
      if (state.settingsTab === 'tokens') {
        const d = await api('/api/v1/tokens');
        state.tokens = Array.isArray(d.items) ? d.items : (Array.isArray(d) ? d : []);
      } else if (state.settingsTab === 'webhooks') {
        const d = await api('/api/v1/webhooks');
        state.webhooks = Array.isArray(d.items) ? d.items : (Array.isArray(d) ? d : []);
      } else if (state.settingsTab === 'audit') {
        const d = await api('/api/v1/admin/audit-logs?limit=50');
        state.auditLogs = Array.isArray(d.items) ? d.items : (Array.isArray(d) ? d : []);
      }
    } catch (e) { showToast(e.message); }
    render();
  }

  async function showVersionDiffModal(slug, fromVer, toVer) {
    const body = el('div', { class: 'col' }, el('div', { class: 'muted' }, `正在对比 v${fromVer} → v${toVer}…`));
    openModal(`版本对比 v${fromVer} → v${toVer}`, body, undefined, { wide: true });
    try {
      const diff = await api(`/api/v1/projects/${encodeURIComponent(slug)}/diff?from=${encodeURIComponent(fromVer)}&to=${encodeURIComponent(toVer)}`);
      const sum = diff.summary || {};
      const csum = diff.comments || {};
      const files = Array.isArray(diff.files) ? diff.files : [];
      const changedFiles = files.filter((f) => f.status !== 'unchanged');

      body.replaceChildren(
        el('div', { class: 'row' },
          el('span', { class: 'badge ok' }, `新增 ${sum.added ?? 0}`),
          el('span', { class: 'badge warn' }, `修改 ${sum.modified ?? 0}`),
          el('span', { class: 'badge danger' }, `删除 ${sum.removed ?? 0}`),
          el('span', { class: 'badge' }, `未变 ${sum.unchanged ?? 0}`),
        ),
        (csum.added_specs || csum.resolved_specs || csum.added_reviews || csum.resolved_reviews)
          ? el('div', { class: 'banner' },
              `批注变更：新增需求 ${csum.added_specs ?? 0} / 解决需求 ${csum.resolved_specs ?? 0} · 新增评审 ${csum.added_reviews ?? 0} / 解决评审 ${csum.resolved_reviews ?? 0}`)
          : null,
        changedFiles.length
          ? el('div', { class: 'col' },
              ...changedFiles.map((f) => el('div', { class: 'col', style: 'gap:4px;' },
                el('div', { class: 'row' },
                  el('span', { class: `badge ${f.status === 'added' ? 'ok' : f.status === 'removed' ? 'danger' : 'warn'}` },
                    f.status === 'added' ? '新增' : f.status === 'removed' ? '删除' : '修改'),
                  el('span', { class: 'mono' }, f.rel_path),
                  f.role ? el('span', { class: 'chip' }, f.role) : null,
                  f.diff_note ? el('span', { class: 'muted' }, f.diff_note) : null,
                ),
                f.unified_diff ? renderUnifiedDiffEl(f.unified_diff) : null,
              )),
            )
          : el('div', { class: 'empty' }, '两个版本间无文件变更'),
      );
    } catch (e) {
      body.replaceChildren(el('div', { class: 'banner error' }, `对比失败: ${e.message}`));
    }
  }

  function renderLogin() {
    const pwdInput = el('input', {
      class: 'input',
      type: 'password',
      placeholder: '请输入管理员口令',
      value: state.loginPwd,
      autocomplete: 'current-password',
    });
    pwdInput.addEventListener('input', () => { state.loginPwd = pwdInput.value; });

    const form = el('form', { class: 'col' },
      el('div', { class: 'field' }, el('label', undefined, '管理员口令'), pwdInput),
      state.loginError ? el('div', { class: 'banner error', role: 'alert' }, state.loginError) : null,
      el('button', { class: 'btn btn-primary', type: 'submit', disabled: state.loginBusy },
        state.loginBusy ? '登录中…' : '登录工作台'),
    );
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      state.loginBusy = true;
      state.loginError = '';
      render();
      try {
        await api('/api/v1/auth/login', { method: 'POST', body: { password: state.loginPwd } });
        state.loginPwd = '';
        state.authenticated = true;
        try { state.sessionInfo = await api('/api/v1/auth/session'); } catch { /* ignore */ }
        parseAdminPath();
        if (state.route === 'detail') await loadProjectDetail(state.detailSlug);
        else if (state.route === 'settings') await loadSettingsData();
        else await loadProjects();
      } catch (err) {
        state.loginError = err.message || '口令错误';
      } finally {
        state.loginBusy = false;
        render();
      }
    });

    root.replaceChildren(
      el('div', { class: 'login-page' },
        el('div', { class: 'login-card' },
          el('div', { class: 'brand', style: 'justify-content:center;font-size:18px;' }, icon('logo'), 'DevSite'),
          el('div', { class: 'muted', style: 'text-align:center;' }, '轻量级产品原型托管与分享工作台'),
          form,
        ),
      ),
    );
  }

  function renderTopbar() {
    const themeBtn = el('button', { class: 'btn btn-sm', type: 'button', title: '切换主题', 'aria-label': '切换主题' },
      icon(isDarkTheme() ? 'sun' : 'moon'));
    themeBtn.addEventListener('click', toggleTheme);

    if (state.mode === 'local') {
      const sseBadge = el('span', {
        class: `badge ${state.localSSEStatus === 'connected' ? 'ok' : state.localSSEStatus === 'connecting' ? 'warn' : ''}`,
      },
        el('span', { class: 'dot' }),
        state.localSSEStatus === 'connected' ? '热重载已连接 (SSE)' : state.localSSEStatus === 'connecting' ? 'SSE 重连中' : 'SSE 已暂停',
      );
      return el('header', { class: 'topbar' },
        el('div', { class: 'brand' }, icon('logo'), 'devsite local'),
        sseBadge,
        el('div', { class: 'spacer' }),
        themeBtn,
      );
    }

    const logoutBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '退出');
    logoutBtn.addEventListener('click', async () => {
      try { await api('/api/v1/auth/logout', { method: 'POST' }); } catch { /* ignore */ }
      state.authenticated = false;
      render();
    });

    return el('header', { class: 'topbar' },
      (() => {
        const b = el('div', { class: 'brand' }, icon('logo'), 'DevSite');
        b.addEventListener('click', () => navigate('projects'));
        return b;
      })(),
      el('nav', { class: 'nav' },
        ...[
          { k: 'projects', l: '项目' },
          { k: 'upload', l: '上传发布' },
          { k: 'settings', l: '设置' },
        ].map((n) => {
          const b = el('button', { class: `nav-btn ${state.route === n.k || (state.route === 'detail' && n.k === 'projects') ? 'active' : ''}`, type: 'button' }, n.l);
          b.addEventListener('click', () => navigate(n.k));
          return b;
        }),
      ),
      el('div', { class: 'spacer' }),
      themeBtn,
      logoutBtn,
    );
  }

  function showCreateProjectModal() {
    const slugIn = el('input', { class: 'input mono', type: 'text', placeholder: 'my-prototype' });
    const nameIn = el('input', { class: 'input', type: 'text', placeholder: '项目名称' });
    const folderIn = el('input', { class: 'input', type: 'text', placeholder: '分组 / 空间（可选，如 交易链路）' });
    const tagsIn = el('input', { class: 'input', type: 'text', placeholder: '标签（逗号分隔，如 H5, Q1）' });
    const statusSel = el('select', { class: 'select' },
      el('option', { value: 'draft' }, '草稿 (draft)'),
      el('option', { value: 'review' }, '评审中 (review)'),
      el('option', { value: 'approved' }, '已定稿 (approved)'),
      el('option', { value: 'archived' }, '已归档 (archived)'),
    );
    const accessSel = el('select', { class: 'select' },
      el('option', { value: 'password' }, '口令保护 (password)'),
      el('option', { value: 'public' }, '公开 (public)'),
      el('option', { value: 'token' }, 'Token/短链 (token)'),
    );
    const pwdIn = el('input', { class: 'input', type: 'password', placeholder: '访问口令（可选）' });
    const ttlSel = el('select', { class: 'select' },
      el('option', { value: '7d' }, '7 天'),
      el('option', { value: '24h' }, '24 小时'),
      el('option', { value: '30d' }, '30 天'),
      el('option', { value: 'never' }, '永久'),
    );
    const errBox = el('div', { class: 'banner error', style: 'display:none;' });
    const submitBtn = el('button', { class: 'btn btn-primary', type: 'submit' }, '创建项目');

    let closeFn;
    const form = el('form', { class: 'col' },
      el('div', { class: 'field' }, el('label', undefined, 'Slug（小写字母、数字、连字符）'), slugIn),
      el('div', { class: 'field' }, el('label', undefined, '项目名称'), nameIn),
      el('div', { class: 'row' },
        el('div', { class: 'field', style: 'flex:1;' }, el('label', undefined, '分组 (folder)'), folderIn),
        el('div', { class: 'field', style: 'flex:1;' }, el('label', undefined, '需求状态'), statusSel),
      ),
      el('div', { class: 'field' }, el('label', undefined, '标签（逗号分隔）'), tagsIn),
      el('div', { class: 'row' },
        el('div', { class: 'field', style: 'flex:1;' }, el('label', undefined, '访问策略'), accessSel),
        el('div', { class: 'field', style: 'flex:1;' }, el('label', undefined, '有效期'), ttlSel),
      ),
      el('div', { class: 'field' }, el('label', undefined, '访问口令（口令模式）'), pwdIn),
      errBox,
      submitBtn,
    );
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const slug = slugIn.value.trim();
      if (!SLUG_RE.test(slug)) {
        errBox.textContent = 'Slug 格式不合法（3-64 位小写字母、数字、连字符，首尾为字母或数字）';
        errBox.style.display = 'block';
        return;
      }
      submitBtn.disabled = true;
      try {
        await api('/api/v1/projects', {
          method: 'POST',
          body: {
            slug,
            name: nameIn.value.trim() || slug,
            folder: folderIn.value.trim() || undefined,
            tags: parseTagsInput(tagsIn.value),
            demand_status: statusSel.value,
            access_mode: accessSel.value,
            password: pwdIn.value || undefined,
            ttl: ttlSel.value,
          },
        });
        showToast('项目已创建');
        if (closeFn) closeFn();
        await loadProjects();
      } catch (err) {
        errBox.textContent = err.message;
        errBox.style.display = 'block';
        submitBtn.disabled = false;
      }
    });
    closeFn = openModal('新建原型项目', form);
  }

  function renderProjectsView() {
    const q = state.searchQuery.trim().toLowerCase();
    const list = state.projects.filter((p) => {
      if (state.accessFilter !== 'all' && p.access_mode !== state.accessFilter) return false;
      if (state.demandStatusFilter !== 'all' && (p.demand_status || 'draft') !== state.demandStatusFilter) return false;
      if (state.folderFilter !== 'all' && (p.folder || '') !== state.folderFilter) return false;
      if (state.tagFilter !== 'all' && !(Array.isArray(p.tags) && p.tags.includes(state.tagFilter))) return false;
      if (!q) return true;
      const inTags = Array.isArray(p.tags) && p.tags.some((t) => String(t).toLowerCase().includes(q));
      return (p.slug || '').toLowerCase().includes(q)
        || (p.name || '').toLowerCase().includes(q)
        || (p.folder || '').toLowerCase().includes(q)
        || inTags;
    });

    const searchIn = el('input', { class: 'input', type: 'search', placeholder: '搜索项目名、slug、分组或标签…', value: state.searchQuery, style: 'min-width:210px;' });
    searchIn.addEventListener('input', () => { state.searchQuery = searchIn.value; render(); });

    const filterSel = el('select', { class: 'select' },
      el('option', { value: 'all', selected: state.accessFilter === 'all' }, '全部策略'),
      el('option', { value: 'public', selected: state.accessFilter === 'public' }, '公开'),
      el('option', { value: 'password', selected: state.accessFilter === 'password' }, '口令保护'),
      el('option', { value: 'token', selected: state.accessFilter === 'token' }, 'Token/短链'),
    );
    filterSel.addEventListener('change', () => { state.accessFilter = filterSel.value; render(); });

    const gridBtn = el('button', { class: `btn btn-sm ${state.viewMode === 'grid' ? 'btn-primary' : ''}`, type: 'button' }, '卡片');
    gridBtn.addEventListener('click', () => { state.viewMode = 'grid'; storageSet('devsite:admin-view', 'grid'); render(); });
    const listBtn = el('button', { class: `btn btn-sm ${state.viewMode === 'list' ? 'btn-primary' : ''}`, type: 'button' }, '列表');
    listBtn.addEventListener('click', () => { state.viewMode = 'list'; storageSet('devsite:admin-view', 'list'); render(); });

    const newBtn = el('button', { class: 'btn btn-sm', type: 'button' }, icon('plus'), '新建');
    newBtn.addEventListener('click', showCreateProjectModal);

    const upBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, icon('upload'), '上传 ZIP');
    upBtn.addEventListener('click', () => navigate('upload'));

    const head = el('div', { class: 'page-head' },
      el('h1', { class: 'page-title' }, `全部原型 (${list.length})`),
      el('div', { class: 'toolbar-row' }, searchIn, filterSel, gridBtn, listBtn, newBtn, upBtn),
    );

    const statusTabs = [
      { k: 'all', l: '全部' },
      { k: 'draft', l: '草稿' },
      { k: 'review', l: '评审中' },
      { k: 'approved', l: '已定稿' },
      { k: 'archived', l: '已归档' },
    ];
    const filterPanel = el('div', { class: 'filter-panel' },
      el('div', { class: 'filter-group' },
        el('span', { class: 'filter-label' }, '需求状态'),
        ...statusTabs.map((st) => {
          const b = el('button', { class: `pill-btn ${state.demandStatusFilter === st.k ? 'active' : ''}`, type: 'button' }, st.l);
          b.addEventListener('click', () => { state.demandStatusFilter = st.k; render(); });
          return b;
        }),
      ),
      state.availableFolders.length
        ? el('div', { class: 'filter-group' },
            el('span', { class: 'filter-label' }, '空间分组'),
            (() => {
              const b = el('button', { class: `pill-btn ${state.folderFilter === 'all' ? 'active' : ''}`, type: 'button' }, '全部');
              b.addEventListener('click', () => { state.folderFilter = 'all'; render(); });
              return b;
            })(),
            ...state.availableFolders.map((f) => {
              const b = el('button', { class: `pill-btn ${state.folderFilter === f ? 'active' : ''}`, type: 'button' }, f);
              b.addEventListener('click', () => { state.folderFilter = f; render(); });
              return b;
            }),
          )
        : null,
      state.availableTags.length
        ? el('div', { class: 'filter-group' },
            el('span', { class: 'filter-label' }, '标签'),
            (() => {
              const b = el('button', { class: `pill-btn ${state.tagFilter === 'all' ? 'active' : ''}`, type: 'button' }, '全部');
              b.addEventListener('click', () => { state.tagFilter = 'all'; render(); });
              return b;
            })(),
            ...state.availableTags.map((t) => {
              const b = el('button', { class: `pill-btn ${state.tagFilter === t ? 'active' : ''}`, type: 'button' }, `#${t}`);
              b.addEventListener('click', () => { state.tagFilter = t; render(); });
              return b;
            }),
          )
        : null,
    );

    if (!list.length) {
      return el('main', { class: 'container' }, head, filterPanel,
        el('div', { class: 'card empty' }, '暂无匹配的原型项目。点击右上角“上传 ZIP”或“新建”开始使用。'),
      );
    }

    const previewUrl = (p) => localOriginPreviewURL(p.latest_url, p.slug);
    const specExportUrl = (p) => `/api/v1/projects/${encodeURIComponent(p.slug)}/spec-brief?format=markdown`;

    const body = state.viewMode === 'grid'
      ? el('div', { class: 'grid' },
          ...list.map((p) => {
            const titleEl = el('div', { class: 'project-title' }, p.name || p.slug);
            titleEl.addEventListener('click', () => navigate('detail', p.slug));
            const openBtn = el('a', { class: 'btn btn-sm', href: isSafeURL(previewUrl(p)) ? previewUrl(p) : '#', target: '_blank', rel: 'noopener noreferrer' }, '预览');
            const copyBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '复制');
            copyBtn.addEventListener('click', () => void copyText(previewUrl(p), '已复制分享链接'));
            const detailBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '详情');
            detailBtn.addEventListener('click', () => navigate('detail', p.slug));
            const specBtn = el('a', { class: 'btn btn-sm', href: specExportUrl(p), title: '导出 SPECS.md' }, 'SPECS');
            const delBtn = el('button', { class: 'btn btn-sm btn-danger', type: 'button', title: '删除项目' }, icon('trash'));
            delBtn.addEventListener('click', async () => {
              if (!confirm(`确认删除项目 "${p.slug}" 及全部版本？`)) return;
              try {
                await api(`/api/v1/projects/${encodeURIComponent(p.slug)}`, { method: 'DELETE' });
                showToast('项目已删除');
                await loadProjects();
              } catch (e) { showToast(e.message); }
            });
            const metaChips = (p.folder || (Array.isArray(p.tags) && p.tags.length))
              ? el('div', { class: 'row', style: 'gap:4px;' },
                  p.folder ? el('span', { class: 'chip folder' }, p.folder) : null,
                  ...(Array.isArray(p.tags) ? p.tags.slice(0, 4).map((t) => el('span', { class: 'chip' }, `#${t}`)) : []),
                )
              : null;
            return el('article', { class: 'project-card' },
              el('div', { class: 'project-cover' },
                el('span', undefined, (p.name || p.slug).slice(0, 2).toUpperCase()),
                el('div', { class: 'row', style: 'gap:4px;' },
                  demandStatusBadge(p.demand_status),
                  p.active_version_num ? el('span', { class: 'badge ok' }, `v${p.active_version_num}`) : el('span', { class: 'badge' }, '未发布'),
                ),
              ),
              el('div', undefined, titleEl, el('div', { class: 'mono muted' }, p.slug)),
              metaChips,
              el('div', { class: 'row' }, accessBadge(p.access_mode), el('span', { class: 'muted' }, formatTime(p.updated_at))),
              el('div', { class: 'row', style: 'margin-top:auto;' }, openBtn, copyBtn, detailBtn, p.active_version_num ? specBtn : null, delBtn),
            );
          }),
        )
      : el('div', { class: 'card table-wrap' },
          el('table', undefined,
            el('thead', undefined, el('tr', undefined,
              el('th', undefined, '项目'),
              el('th', undefined, '需求状态'),
              el('th', undefined, '版本'),
              el('th', undefined, '访问策略'),
              el('th', undefined, '更新时间'),
              el('th', undefined, '操作'),
            )),
            el('tbody', undefined,
              ...list.map((p) => {
                const det = el('button', { class: 'btn btn-sm', type: 'button' }, '详情');
                det.addEventListener('click', () => navigate('detail', p.slug));
                const cp = el('button', { class: 'btn btn-sm', type: 'button' }, '复制');
                cp.addEventListener('click', () => void copyText(previewUrl(p), '已复制分享链接'));
                return el('tr', undefined,
                  el('td', undefined,
                    el('strong', undefined, p.name || p.slug),
                    el('div', { class: 'row', style: 'gap:4px;margin-top:2px;' },
                      el('span', { class: 'mono muted' }, p.slug),
                      p.folder ? el('span', { class: 'chip folder' }, p.folder) : null,
                      ...(Array.isArray(p.tags) ? p.tags.slice(0, 3).map((t) => el('span', { class: 'chip' }, `#${t}`)) : []),
                    ),
                  ),
                  el('td', undefined, demandStatusBadge(p.demand_status)),
                  el('td', undefined, p.active_version_num ? `v${p.active_version_num}` : '—'),
                  el('td', undefined, accessBadge(p.access_mode)),
                  el('td', { class: 'muted' }, formatTime(p.updated_at)),
                  el('td', undefined, el('div', { class: 'row' },
                    el('a', { class: 'btn btn-sm', href: previewUrl(p), target: '_blank', rel: 'noopener noreferrer' }, '预览'),
                    p.active_version_num ? el('a', { class: 'btn btn-sm', href: specExportUrl(p) }, 'SPECS') : null,
                    cp, det,
                  )),
                );
              }),
            ),
          ),
        );

    return el('main', { class: 'container' }, head, filterPanel, body);
  }

  function showPolicyModal(proj) {
    const accessSel = el('select', { class: 'select' },
      el('option', { value: 'public', selected: proj.access_mode === 'public' }, '公开 (public)'),
      el('option', { value: 'password', selected: proj.access_mode === 'password' }, '口令保护 (password)'),
      el('option', { value: 'token', selected: proj.access_mode === 'token' }, 'Token/短链 (token)'),
    );
    const pwdIn = el('input', { class: 'input', type: 'password', placeholder: '新口令（留空保持不变）' });
    const ttlSel = el('select', { class: 'select' },
      el('option', { value: '' }, '保持当前有效期'),
      el('option', { value: '24h' }, '24 小时'),
      el('option', { value: '7d' }, '7 天'),
      el('option', { value: '30d' }, '30 天'),
      el('option', { value: 'never' }, '永久'),
    );
    const btn = el('button', { class: 'btn btn-primary', type: 'submit' }, '保存策略');
    let closeFn;
    const form = el('form', { class: 'col' },
      el('div', { class: 'field' }, el('label', undefined, '访问模式'), accessSel),
      el('div', { class: 'field' }, el('label', undefined, '口令（仅口令模式）'), pwdIn),
      el('div', { class: 'field' }, el('label', undefined, '有效期'), ttlSel),
      btn,
    );
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      btn.disabled = true;
      try {
        const body = { access_mode: accessSel.value };
        if (pwdIn.value) body.password = pwdIn.value;
        if (ttlSel.value) body.ttl = ttlSel.value;
        await api(`/api/v1/projects/${encodeURIComponent(proj.slug)}`, { method: 'PATCH', body });
        showToast('访问策略已更新');
        if (closeFn) closeFn();
        await loadProjectDetail(proj.slug);
      } catch (err) {
        showToast(err.message);
        btn.disabled = false;
      }
    });
    closeFn = openModal('修改访问策略', form);
  }

  function renderProjectDetail() {
    const p = state.detailProject;
    if (!p) {
      return el('main', { class: 'container' }, el('div', { class: 'card empty' }, '正在加载项目详情…'));
    }
    const pUrl = localOriginPreviewURL(p.latest_url, p.slug);
    const specUrl = `/api/v1/projects/${encodeURIComponent(p.slug)}/spec-brief?format=markdown`;
    const backBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '← 返回列表');
    backBtn.addEventListener('click', () => navigate('projects'));
    const policyBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '访问策略');
    policyBtn.addEventListener('click', () => showPolicyModal(p));
    const cpBtn = el('button', { class: 'btn btn-sm', type: 'button' }, icon('copy'), '复制链接');
    cpBtn.addEventListener('click', () => void copyText(pUrl, '已复制预览链接'));
    const qrBtn = el('button', { class: 'btn btn-sm', type: 'button' }, icon('qr'), '二维码');
    qrBtn.addEventListener('click', () => showQRModal(pUrl, p.name || p.slug));

    const header = el('div', { class: 'card' },
      el('div', { class: 'page-head' },
        el('div', { class: 'row' },
          backBtn,
          el('div', undefined,
            el('h1', { class: 'page-title' }, p.name || p.slug),
            el('div', { class: 'row', style: 'gap:6px;' },
              el('span', { class: 'mono muted' }, p.slug),
              p.folder ? el('span', { class: 'chip folder' }, p.folder) : null,
              ...(Array.isArray(p.tags) ? p.tags.map((t) => el('span', { class: 'chip' }, `#${t}`)) : []),
            ),
          ),
          demandStatusBadge(p.demand_status),
          accessBadge(p.access_mode),
          p.active_version_num ? el('span', { class: 'badge ok' }, `LIVE v${p.active_version_num}`) : null,
        ),
        el('div', { class: 'row' },
          el('a', { class: 'btn btn-primary btn-sm', href: pUrl, target: '_blank', rel: 'noopener noreferrer' }, icon('ext'), '打开研发交付视图'),
          p.active_version_num ? el('a', { class: 'btn btn-sm', href: specUrl }, '导出 SPECS.md') : null,
          cpBtn, qrBtn, policyBtn,
        ),
      ),
    );

    const tabs = el('div', { class: 'tabs' },
      ...[
        { k: 'versions', l: `版本时间线 (${state.versions.length})` },
        { k: 'prd', l: '需求与 PRD' },
        { k: 'files', l: '文件清单' },
        { k: 'shares', l: `分享短链 (${state.shares.length})` },
        { k: 'comments', l: `需求批注汇总 (${state.comments.length})` },
      ].map((t) => {
        const b = el('button', { class: `tab-btn ${state.detailTab === t.k ? 'active' : ''}`, type: 'button' }, t.l);
        b.addEventListener('click', () => {
          state.detailTab = t.k;
          if (t.k === 'files' && !state.files.length && state.versions[0]) {
            void loadVersionFiles(p.slug, p.active_version_num || state.versions[0].version_num);
          }
          render();
        });
        return b;
      }),
    );

    let tabBody;
    if (state.detailTab === 'versions') {
      tabBody = el('div', { class: 'card table-wrap' },
        state.versions.length
          ? el('table', undefined,
              el('thead', undefined, el('tr', undefined,
                el('th', undefined, '版本'),
                el('th', undefined, '说明'),
                el('th', undefined, '统计'),
                el('th', undefined, '发布时间'),
                el('th', undefined, '操作'),
              )),
              el('tbody', undefined,
                ...state.versions.map((v) => {
                  const isLive = Boolean(v.is_active || v.version_num === p.active_version_num || v.id === p.active_version_id);
                  const rbBtn = !isLive
                    ? el('button', { class: 'btn btn-sm', type: 'button' }, '回滚到此版')
                    : null;
                  if (rbBtn) {
                    rbBtn.addEventListener('click', async () => {
                      if (!confirm(`确认将线上版本回滚至 v${v.version_num}？`)) return;
                      try {
                        await api(`/api/v1/projects/${encodeURIComponent(p.slug)}/versions/${v.version_num}/rollback`, { method: 'POST' });
                        showToast(`已回滚至 v${v.version_num}`);
                        await loadProjectDetail(p.slug);
                      } catch (e) { showToast(e.message); }
                    });
                  }
                  const fBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '文件');
                  fBtn.addEventListener('click', () => {
                    state.detailTab = 'files';
                    void loadVersionFiles(p.slug, v.version_num);
                  });
                  const diffBtn = Number(v.version_num) > 1
                    ? el('button', { class: 'btn btn-sm', type: 'button' }, '版本对比')
                    : null;
                  if (diffBtn) {
                    diffBtn.addEventListener('click', () => void showVersionDiffModal(p.slug, Number(v.version_num) - 1, Number(v.version_num)));
                  }
                  return el('tr', undefined,
                    el('td', undefined, el('strong', undefined, `v${v.version_num}`), ' ', isLive ? el('span', { class: 'badge ok' }, 'LIVE') : null),
                    el('td', undefined, v.changelog || v.label || '—'),
                    el('td', { class: 'muted' }, `${v.file_count ?? 0} 文件 · ${formatBytes(v.total_bytes)}`),
                    el('td', { class: 'muted' }, formatTime(v.created_at)),
                    el('td', undefined, el('div', { class: 'row' },
                      el('a', { class: 'btn btn-sm', href: `/s/${encodeURIComponent(p.slug)}/v/${v.version_num}/`, target: '_blank', rel: 'noopener noreferrer' }, '预览'),
                      fBtn, diffBtn, rbBtn,
                    )),
                  );
                }),
              ),
            )
          : el('div', { class: 'empty' }, '暂无版本记录'),
      );
    } else if (state.detailTab === 'prd') {
      const draft = state.prdDraft || {
        folder: p.folder || '',
        tags: Array.isArray(p.tags) ? p.tags.join(', ') : '',
        demand_status: p.demand_status || 'draft',
        spec_markdown: p.spec_markdown || '',
      };
      state.prdDraft = draft;
      const folderIn = el('input', { class: 'input', type: 'text', value: draft.folder, placeholder: '例如：交易链路 / 增长后台' });
      folderIn.addEventListener('input', () => { draft.folder = folderIn.value; });
      const tagsIn = el('input', { class: 'input', type: 'text', value: draft.tags, placeholder: '逗号分隔，如 H5, 结算, Q1' });
      tagsIn.addEventListener('input', () => { draft.tags = tagsIn.value; });
      const statusSel = el('select', { class: 'select' },
        ...Object.entries(DEMAND_STATUS_META).map(([k, m]) => el('option', { value: k, selected: draft.demand_status === k }, `${m.label} (${k})`)),
      );
      statusSel.addEventListener('change', () => { draft.demand_status = statusSel.value; });
      const mdIn = el('textarea', { class: 'textarea prd-editor', placeholder: '在此编写项目级 PRD 说明、核心业务规则、接口约束、验收标准（支持 Markdown）…' }, draft.spec_markdown);
      mdIn.addEventListener('input', () => { draft.spec_markdown = mdIn.value; });

      const saveBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'submit', disabled: state.prdSaving }, state.prdSaving ? '保存中…' : '保存需求信息');
      const form = el('form', { class: 'card col' },
        el('div', { class: 'row' },
          el('div', { class: 'field', style: 'flex:1;min-width:180px;' }, el('label', undefined, '分组 / 空间 (folder)'), folderIn),
          el('div', { class: 'field', style: 'flex:1;min-width:180px;' }, el('label', undefined, '需求状态 (demand_status)'), statusSel),
          el('div', { class: 'field', style: 'flex:1.4;min-width:220px;' }, el('label', undefined, '标签 (tags，逗号分隔)'), tagsIn),
        ),
        el('div', { class: 'field' },
          el('label', undefined, '在线 PRD 文档 (spec_markdown)'),
          mdIn,
        ),
        el('div', { class: 'row', style: 'justify-content:space-between;' },
          el('div', { class: 'row' },
            saveBtn,
            p.active_version_num ? el('a', { class: 'btn btn-sm', href: specUrl }, '导出 SPECS.md') : null,
            el('a', { class: 'btn btn-sm', href: pUrl, target: '_blank', rel: 'noopener noreferrer' }, '打开研发交付视图'),
          ),
          el('span', { class: 'muted' }, '保存后将同步到 Viewer、SPECS.md 及 Antigravity AI 工具'),
        ),
      );
      form.addEventListener('submit', async (e) => {
        e.preventDefault();
        state.prdSaving = true;
        render();
        try {
          await api(`/api/v1/projects/${encodeURIComponent(p.slug)}`, {
            method: 'PATCH',
            body: {
              folder: draft.folder.trim(),
              tags: parseTagsInput(draft.tags),
              demand_status: draft.demand_status,
              spec_markdown: draft.spec_markdown,
            },
          });
          showToast('需求信息与 PRD 已保存');
          await loadProjectDetail(p.slug);
        } catch (err) {
          showToast(err.message);
        } finally {
          state.prdSaving = false;
          render();
        }
      });
      tabBody = form;
    } else if (state.detailTab === 'files') {
      const fSearch = el('input', { class: 'input', type: 'search', placeholder: '过滤文件路径…', value: state.fileFilter });
      fSearch.addEventListener('input', () => { state.fileFilter = fSearch.value; render(); });
      const filteredFiles = state.files.filter((f) => !state.fileFilter || f.rel_path.toLowerCase().includes(state.fileFilter.toLowerCase()));
      const verSel = el('select', { class: 'select' },
        ...state.versions.map((v) => el('option', { value: String(v.version_num), selected: Number(v.version_num) === Number(state.filesVersion) }, `v${v.version_num}`)),
      );
      verSel.addEventListener('change', () => void loadVersionFiles(p.slug, Number(verSel.value)));

      const sel = state.selectedFile;
      let previewPane;
      if (!sel) {
        previewPane = el('div', { class: 'card empty' }, '点击左侧文件查看安全只读预览');
      } else if ((sel.content_type || '').startsWith('image/') && !(sel.content_type || '').includes('svg')) {
        previewPane = el('div', { class: 'card' },
          el('strong', { class: 'mono' }, sel.rel_path),
          el('img', { src: `/api/v1/blobs/${encodeURIComponent(sel.sha256)}`, alt: sel.rel_path, style: 'max-width:100%;max-height:420px;object-fit:contain;border-radius:6px;' }),
        );
      } else {
        previewPane = el('div', { class: 'card' },
          el('div', { class: 'row', style: 'justify-content:space-between;' },
            el('strong', { class: 'mono' }, sel.rel_path),
            el('a', { class: 'btn btn-sm', href: `/s/${encodeURIComponent(p.slug)}/v/${state.filesVersion}/`, target: '_blank', rel: 'noopener noreferrer' }, '打开沙箱预览'),
          ),
          el('pre', { class: 'code-view' }, state.filePreviewBusy ? '加载中…' : state.filePreviewText),
        );
      }

      tabBody = el('div', { class: 'col' },
        el('div', { class: 'row' }, verSel, fSearch),
        el('div', { class: 'files-split' },
          el('div', { class: 'card table-wrap', style: 'max-height:500px;overflow-y:auto;' },
            el('table', undefined,
              el('thead', undefined, el('tr', undefined, el('th', undefined, '路径'), el('th', undefined, '大小'))),
              el('tbody', undefined,
                ...filteredFiles.map((f) => {
                  const tr = el('tr', { style: `cursor:pointer;${sel && sel.rel_path === f.rel_path ? 'background:var(--ds-accent-soft);' : ''}` },
                    el('td', { class: 'mono' }, f.rel_path),
                    el('td', { class: 'muted' }, formatBytes(f.size_bytes)),
                  );
                  tr.addEventListener('click', () => void previewBlob(f));
                  return tr;
                }),
              ),
            ),
          ),
          previewPane,
        ),
      );
    } else if (state.detailTab === 'shares') {
      const ttlSel = el('select', { class: 'select' },
        el('option', { value: '24h' }, '24 小时'),
        el('option', { value: '7d', selected: true }, '7 天'),
        el('option', { value: '30d' }, '30 天'),
        el('option', { value: 'never' }, '永久'),
      );
      const accessSel = el('select', { class: 'select' },
        el('option', { value: 'public' }, '公开短链'),
        el('option', { value: 'password' }, '口令保护'),
      );
      const pwdIn = el('input', { class: 'input', type: 'password', placeholder: '口令（仅口令模式）' });
      const createBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, icon('plus'), '创建分享短链');
      createBtn.addEventListener('click', async () => {
        try {
          await api(`/api/v1/projects/${encodeURIComponent(p.slug)}/shares`, {
            method: 'POST',
            body: {
              access_mode: accessSel.value,
              password: accessSel.value === 'password' ? (pwdIn.value || undefined) : undefined,
              ttl: ttlSel.value,
            },
          });
          pwdIn.value = '';
          showToast('分享短链已创建');
          await loadProjectDetail(p.slug);
        } catch (e) { showToast(e.message); }
      });

      tabBody = el('div', { class: 'col' },
        el('div', { class: 'card row' }, accessSel, ttlSel, pwdIn, createBtn),
        el('div', { class: 'card table-wrap' },
          state.shares.length
            ? el('table', undefined,
                el('thead', undefined, el('tr', undefined,
                  el('th', undefined, '短链'),
                  el('th', undefined, '策略'),
                  el('th', undefined, '过期时间'),
                  el('th', undefined, '状态'),
                  el('th', undefined, '操作'),
                )),
                el('tbody', undefined,
                  ...state.shares.map((s) => {
                    const url = s.share_url || `${location.origin}/l/${encodeURIComponent(s.token || '')}`;
                    const cp = el('button', { class: 'btn btn-sm', type: 'button' }, '复制');
                    cp.addEventListener('click', () => void copyText(url, '已复制短链'));
                    const qr = el('button', { class: 'btn btn-sm', type: 'button' }, '二维码');
                    qr.addEventListener('click', () => showQRModal(url, '独立分享短链'));
                    const rv = !s.revoked_at
                      ? el('button', { class: 'btn btn-sm btn-danger', type: 'button' }, '吊销')
                      : null;
                    if (rv) {
                      rv.addEventListener('click', async () => {
                        if (!confirm('确认吊销该分享短链？')) return;
                        try {
                          await api(`/api/v1/projects/${encodeURIComponent(p.slug)}/shares/${encodeURIComponent(s.id)}`, { method: 'DELETE' });
                          showToast('已吊销');
                          await loadProjectDetail(p.slug);
                        } catch (e) { showToast(e.message); }
                      });
                    }
                    return el('tr', undefined,
                      el('td', { class: 'mono' }, url),
                      el('td', undefined, accessBadge(s.access_mode)),
                      el('td', { class: 'muted' }, s.expires_at ? formatTime(s.expires_at) : '永久'),
                      el('td', undefined, s.revoked_at ? el('span', { class: 'badge danger' }, '已吊销') : el('span', { class: 'badge ok' }, '有效')),
                      el('td', undefined, el('div', { class: 'row' }, cp, qr, rv)),
                    );
                  }),
                ),
              )
            : el('div', { class: 'empty' }, '暂无独立分享短链'),
        ),
      );
    } else {
      const repliesByParent = new Map();
      const topLevel = [];
      for (const c of state.comments) {
        if (c.parent_id) {
          if (!repliesByParent.has(c.parent_id)) repliesByParent.set(c.parent_id, []);
          repliesByParent.get(c.parent_id).push(c);
        } else {
          topLevel.push(c);
        }
      }
      const list = topLevel.filter((c) => {
        if (state.commentKindFilter !== 'all' && (c.kind || 'review') !== state.commentKindFilter) return false;
        if (state.commentFilter === 'open' && c.resolved) return false;
        if (state.commentFilter === 'resolved' && !c.resolved) return false;
        return true;
      });
      const specCount = topLevel.filter((c) => c.kind === 'spec').length;
      const reviewCount = topLevel.filter((c) => (c.kind || 'review') !== 'spec').length;

      tabBody = el('div', { class: 'col' },
        el('div', { class: 'row', style: 'justify-content:space-between;' },
          el('div', { class: 'row' },
            ...[
              { k: 'all', l: `全部 (${topLevel.length})` },
              { k: 'spec', l: `需求说明 (${specCount})` },
              { k: 'review', l: `评审讨论 (${reviewCount})` },
            ].map((k) => {
              const b = el('button', { class: `pill-btn ${state.commentKindFilter === k.k ? 'active' : ''}`, type: 'button' }, k.l);
              b.addEventListener('click', () => { state.commentKindFilter = k.k; render(); });
              return b;
            }),
          ),
          el('div', { class: 'row' },
            ...['all', 'open', 'resolved'].map((k) => {
              const b = el('button', { class: `btn btn-sm ${state.commentFilter === k ? 'btn-primary' : ''}`, type: 'button' },
                k === 'all' ? '全部状态' : k === 'open' ? '待处理' : '已解决');
              b.addEventListener('click', () => { state.commentFilter = k; render(); });
              return b;
            }),
          ),
        ),
        el('div', { class: 'card' },
          list.length
            ? el('div', { class: 'col' },
                ...list.map((c) => {
                  const isSpec = c.kind === 'spec';
                  const replies = repliesByParent.get(c.id) || [];
                  const toggle = el('button', { class: 'btn btn-sm', type: 'button' }, c.resolved ? '重新打开' : '标记已解决');
                  toggle.addEventListener('click', async () => {
                    try {
                      await api(`/api/v1/projects/${encodeURIComponent(p.slug)}/comments/${encodeURIComponent(c.id)}`, {
                        method: 'PATCH',
                        body: { resolved: !c.resolved },
                      });
                      c.resolved = !c.resolved;
                      render();
                    } catch (e) { showToast(e.message); }
                  });
                  return el('div', { class: `annot-card ${isSpec ? 'spec' : 'review'}` },
                    el('div', { class: 'row', style: 'justify-content:space-between;align-items:flex-start;' },
                      el('div', { class: 'col', style: 'gap:5px;flex:1;min-width:0;' },
                        el('div', { class: 'row' },
                          c.pin_number ? el('span', { class: `pin-num ${isSpec ? '' : 'review'}` }, `#${c.pin_number}`) : null,
                          commentKindBadge(c.kind),
                          el('span', { class: 'chip' }, categoryLabel(c.category)),
                          c.anchor_label ? el('span', { class: 'chip folder' }, c.anchor_label) : null,
                          el('span', { class: `badge ${c.resolved ? 'ok' : 'warn'}` }, c.resolved ? '已解决' : '待处理'),
                          c.persistent ? el('span', { class: 'badge accent' }, '跨版本继承') : null,
                        ),
                        el('div', { class: 'row muted', style: 'gap:8px;' },
                          el('strong', { style: 'color:var(--ds-text);' }, c.author_name || '访客'),
                          c.author_role ? el('span', undefined, `(${AUTHOR_ROLE_LABELS[c.author_role] || c.author_role})`) : null,
                          el('span', { class: 'mono' }, c.page_path || 'index.html'),
                          c.version_num ? el('span', undefined, `v${c.version_num}`) : null,
                          el('span', undefined, formatTime(c.created_at)),
                          el('span', undefined, `${replies.length} 条回复`),
                        ),
                        el('div', { style: 'white-space:pre-wrap;word-break:break-word;' }, c.body || ''),
                      ),
                      toggle,
                    ),
                    replies.length
                      ? el('div', { class: 'annot-replies' },
                          ...replies.map((r) => el('div', { class: 'annot-reply' },
                            el('div', { class: 'row muted', style: 'gap:6px;margin-bottom:2px;' },
                              el('strong', { style: 'color:var(--ds-text);' }, r.author_name || '访客'),
                              r.author_role ? el('span', undefined, `(${AUTHOR_ROLE_LABELS[r.author_role] || r.author_role})`) : null,
                              el('span', undefined, formatTime(r.created_at)),
                            ),
                            el('div', { style: 'white-space:pre-wrap;word-break:break-word;' }, r.body || ''),
                          )),
                        )
                      : null,
                  );
                }),
              )
            : el('div', { class: 'empty' }, '暂无匹配的批注记录'),
        ),
      );
    }

    return el('main', { class: 'container' }, header, tabs, tabBody);
  }

  async function pickZipFile(file) {
    state.uploadError = '';
    state.uploadReceipt = null;
    if (!file) return;
    if (file.size > MAX_ZIP_BYTES) {
      state.uploadError = `压缩包体积 ${formatBytes(file.size)} 超过 100 MiB 上限`;
      render();
      return;
    }
    // Check ZIP magic bytes PK\x03\x04
    const head = new Uint8Array(await file.slice(0, 4).arrayBuffer());
    if (!(head[0] === 0x50 && head[1] === 0x4b && (head[2] === 0x03 || head[2] === 0x05))) {
      state.uploadError = '所选文件不是合法的 ZIP 压缩包';
      render();
      return;
    }
    state.uploadFile = file;
    if (!state.uploadSlug) {
      const base = file.name.replace(/\.zip$/i, '').toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '');
      if (base.length >= 3) state.uploadSlug = base.slice(0, 64);
    }
    render();
  }

  function submitArchiveUpload(e) {
    e.preventDefault();
    state.uploadError = '';
    if (!state.uploadFile) { state.uploadError = '请先选择或拖拽 .zip 文件'; render(); return; }
    const slug = state.uploadSlug.trim();
    if (!SLUG_RE.test(slug)) {
      state.uploadError = '项目 slug 格式不合法（需匹配 ^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$）';
      render();
      return;
    }
    state.uploadBusy = true;
    state.uploadProgress = 0;
    state.uploadStage = '正在上传压缩包…';
    render();

    const fd = new FormData();
    fd.append('file', state.uploadFile);
    fd.append('meta', JSON.stringify({
      project_slug: slug,
      project_name: state.uploadName.trim() || slug,
      changelog: state.uploadChangelog.trim(),
      access_mode: state.uploadAccess,
      password: state.uploadAccess === 'password' ? (state.uploadPassword || undefined) : undefined,
      ttl: state.uploadTTL,
    }));

    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/v1/publish/archive');
    xhr.withCredentials = true;
    xhr.setRequestHeader('X-DevSite-CSRF', '1');
    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable) {
        state.uploadProgress = Math.round((ev.loaded / ev.total) * 100);
        if (state.uploadProgress >= 100) state.uploadStage = '服务端解包与 CAS 入库中…';
        const bar = document.getElementById('ds-upload-bar');
        const lbl = document.getElementById('ds-upload-lbl');
        if (bar) bar.style.width = `${state.uploadProgress}%`;
        if (lbl) lbl.textContent = `${state.uploadStage} (${state.uploadProgress}%)`;
      }
    };
    xhr.onload = () => {
      state.uploadBusy = false;
      try {
        const data = JSON.parse(xhr.responseText || '{}');
        if (xhr.status >= 200 && xhr.status < 300) {
          state.uploadReceipt = data;
          state.uploadFile = null;
          state.uploadProgress = 100;
          state.uploadStage = '发布完成';
          showToast('原型发布成功');
        } else {
          state.uploadError = data?.error?.message || `上传失败 (${xhr.status})`;
        }
      } catch {
        state.uploadError = `上传失败 (${xhr.status})`;
      }
      render();
    };
    xhr.onerror = () => {
      state.uploadBusy = false;
      state.uploadError = '网络错误，上传中断';
      render();
    };
    xhr.send(fd);
  }

  function renderUploadView() {
    const fileInput = el('input', { type: 'file', accept: '.zip,application/zip', style: 'display:none;' });
    fileInput.addEventListener('change', () => void pickZipFile(fileInput.files?.[0]));

    const drop = el('div', { class: 'dropzone' },
      icon('upload'),
      el('strong', undefined, state.uploadFile ? `已选择: ${state.uploadFile.name} (${formatBytes(state.uploadFile.size)})` : '拖拽 .zip 原型压缩包到这里，或点击选择'),
      el('span', { class: 'muted' }, '上限 100 MiB · 客户端自动校验 ZIP 魔数 · 服务端自动过滤 .env / .git / node_modules'),
    );
    drop.addEventListener('click', () => fileInput.click());
    drop.addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('drag'); });
    drop.addEventListener('dragleave', () => drop.classList.remove('drag'));
    drop.addEventListener('drop', (e) => {
      e.preventDefault();
      drop.classList.remove('drag');
      void pickZipFile(e.dataTransfer?.files?.[0]);
    });

    const slugIn = el('input', { class: 'input mono', type: 'text', value: state.uploadSlug, placeholder: 'my-prototype' });
    slugIn.addEventListener('input', () => { state.uploadSlug = slugIn.value; });
    const nameIn = el('input', { class: 'input', type: 'text', value: state.uploadName, placeholder: '项目展示名称（可选）' });
    nameIn.addEventListener('input', () => { state.uploadName = nameIn.value; });
    const logIn = el('input', { class: 'input', type: 'text', value: state.uploadChangelog, placeholder: '版本说明（可选）' });
    logIn.addEventListener('input', () => { state.uploadChangelog = logIn.value; });
    const accSel = el('select', { class: 'select' },
      el('option', { value: 'password', selected: state.uploadAccess === 'password' }, '口令保护 (password)'),
      el('option', { value: 'public', selected: state.uploadAccess === 'public' }, '公开 (public)'),
      el('option', { value: 'token', selected: state.uploadAccess === 'token' }, 'Token/短链 (token)'),
    );
    accSel.addEventListener('change', () => { state.uploadAccess = accSel.value; render(); });
    const pwdIn = state.uploadAccess === 'password'
      ? el('input', { class: 'input', type: 'password', value: state.uploadPassword, placeholder: '访问口令' })
      : null;
    if (pwdIn) pwdIn.addEventListener('input', () => { state.uploadPassword = pwdIn.value; });
    const ttlSel = el('select', { class: 'select' },
      el('option', { value: '24h', selected: state.uploadTTL === '24h' }, '24 小时'),
      el('option', { value: '7d', selected: state.uploadTTL === '7d' }, '7 天'),
      el('option', { value: '30d', selected: state.uploadTTL === '30d' }, '30 天'),
      el('option', { value: 'never', selected: state.uploadTTL === 'never' }, '永久'),
    );
    ttlSel.addEventListener('change', () => { state.uploadTTL = ttlSel.value; });

    const form = el('form', { class: 'card col' },
      drop, fileInput,
      el('div', { class: 'row' },
        el('div', { class: 'field', style: 'flex:1;min-width:200px;' }, el('label', undefined, '目标项目 Slug'), slugIn),
        el('div', { class: 'field', style: 'flex:1;min-width:200px;' }, el('label', undefined, '项目名称'), nameIn),
      ),
      el('div', { class: 'field' }, el('label', undefined, '版本说明 (changelog)'), logIn),
      el('div', { class: 'row' },
        el('div', { class: 'field', style: 'flex:1;min-width:150px;' }, el('label', undefined, '访问模式'), accSel),
        el('div', { class: 'field', style: 'flex:1;min-width:150px;' }, el('label', undefined, '有效期'), ttlSel),
      ),
      pwdIn ? el('div', { class: 'field' }, el('label', undefined, '访问口令'), pwdIn) : null,
      state.uploadBusy
        ? el('div', { class: 'col' },
            el('div', { id: 'ds-upload-lbl', class: 'muted' }, `${state.uploadStage} (${state.uploadProgress}%)`),
            el('div', { class: 'progress-track' }, el('div', { id: 'ds-upload-bar', class: 'progress-fill', style: `width:${state.uploadProgress}%` })),
          )
        : null,
      state.uploadError ? el('div', { class: 'banner error' }, state.uploadError) : null,
      el('div', { class: 'row' },
        el('button', { class: 'btn btn-primary', type: 'submit', disabled: state.uploadBusy }, state.uploadBusy ? '上传中…' : '开始上传发布'),
      ),
    );
    form.addEventListener('submit', submitArchiveUpload);

    const receipt = state.uploadReceipt
      ? (() => {
          const url = localOriginPreviewURL(state.uploadReceipt.urls?.latest || state.uploadReceipt.latest_url, state.uploadReceipt.project_slug);
          const cp = el('button', { class: 'btn btn-sm', type: 'button' }, '复制链接');
          cp.addEventListener('click', () => void copyText(url, '已复制链接'));
          const qr = el('button', { class: 'btn btn-sm', type: 'button' }, '二维码');
          qr.addEventListener('click', () => showQRModal(url, state.uploadReceipt.project_slug));
          return el('div', { class: 'card' },
            el('div', { class: 'banner ok' }, `发布成功！版本 v${state.uploadReceipt.version_num}（${state.uploadReceipt.file_count} 文件，${formatBytes(state.uploadReceipt.total_bytes)}）`),
            el('div', { class: 'mono' }, url),
            el('div', { class: 'row' },
              el('a', { class: 'btn btn-primary btn-sm', href: url, target: '_blank', rel: 'noopener noreferrer' }, '立即预览'),
              cp, qr,
            ),
          );
        })()
      : null;

    return el('main', { class: 'container' },
      el('div', { class: 'page-head' }, el('h1', { class: 'page-title' }, 'Web 拖拽上传原型')),
      receipt,
      form,
    );
  }

  function renderSettingsView() {
    const tabs = el('div', { class: 'tabs' },
      ...[
        { k: 'tokens', l: 'API Token' },
        { k: 'webhooks', l: 'Webhook 群通知' },
        { k: 'mcp', l: 'Antigravity / 远程 MCP' },
        { k: 'system', l: '域名与沙箱状态' },
        { k: 'gc', l: 'CAS 存储与 GC' },
        { k: 'audit', l: '审计日志' },
      ].map((t) => {
        const b = el('button', { class: `tab-btn ${state.settingsTab === t.k ? 'active' : ''}`, type: 'button' }, t.l);
        b.addEventListener('click', () => { state.settingsTab = t.k; void loadSettingsData(); });
        return b;
      }),
    );

    let body;
    if (state.settingsTab === 'tokens') {
      const nameIn = el('input', { class: 'input', type: 'text', placeholder: 'Token 名称（如 MacBook CLI）', style: 'flex:1;min-width:180px;' });
      const presetSel = el('select', { class: 'select', 'aria-label': '角色 Token 预设' },
        ...Object.entries(TOKEN_PRESETS).map(([k, p]) => el('option', { value: k, selected: state.tokenPreset === k }, p.label)),
      );
      presetSel.addEventListener('change', () => { state.tokenPreset = presetSel.value; });
      const expSel = el('select', { class: 'select' },
        el('option', { value: '30d' }, '30 天'),
        el('option', { value: '90d', selected: true }, '90 天'),
        el('option', { value: '365d' }, '1 年'),
        el('option', { value: 'never' }, '永久'),
      );
      const genBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '生成 API Token');
      genBtn.addEventListener('click', async () => {
        const name = nameIn.value.trim();
        if (!name) { showToast('请输入 Token 名称'); return; }
        const preset = TOKEN_PRESETS[presetSel.value] || TOKEN_PRESETS.pm;
        try {
          const created = await api('/api/v1/tokens', {
            method: 'POST',
            body: { name, scopes: preset.scopes, expires_in: expSel.value },
          });
          nameIn.value = '';
          const plain = created.plain_token || created.token || '';
          const cp = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '复制 Token');
          cp.addEventListener('click', () => void copyText(plain, '已复制明文 Token'));
          openModal('请立即保存 API Token（仅展示一次）',
            el('div', { class: 'col' },
              el('div', { class: 'muted' }, `权限范围: ${preset.scopes.join(', ')}。关闭弹窗后服务端仅保留哈希值，无法再次查看明文。`),
              el('div', { class: 'token-box' }, plain),
              cp,
            ),
          );
          await loadSettingsData();
        } catch (e) { showToast(e.message); }
      });

      body = el('div', { class: 'col' },
        el('div', { class: 'card col' },
          el('div', { class: 'row' }, nameIn, presetSel, expSel, genBtn),
          el('div', { class: 'muted' }, '提示：签发「研发只读与批注 Token」给前端/后端同学接入 Antigravity MCP，既可读 PRD/源码与提问，又无法误覆盖或删除原型。'),
        ),
        el('div', { class: 'card table-wrap' },
          state.tokens.length
            ? el('table', undefined,
                el('thead', undefined, el('tr', undefined,
                  el('th', undefined, '名称'),
                  el('th', undefined, '前缀'),
                  el('th', undefined, '权限'),
                  el('th', undefined, '最近使用'),
                  el('th', undefined, '状态'),
                  el('th', undefined, '操作'),
                )),
                el('tbody', undefined,
                  ...state.tokens.map((t) => {
                    const rv = !t.revoked_at
                      ? el('button', { class: 'btn btn-sm btn-danger', type: 'button' }, '吊销')
                      : null;
                    if (rv) {
                      rv.addEventListener('click', async () => {
                        if (!confirm(`确认吊销 Token "${t.name}"？`)) return;
                        try {
                          await api(`/api/v1/tokens/${encodeURIComponent(t.id)}`, { method: 'DELETE' });
                          showToast('已吊销');
                          await loadSettingsData();
                        } catch (e) { showToast(e.message); }
                      });
                    }
                    const scopes = Array.isArray(t.scopes) ? t.scopes : [];
                    return el('tr', undefined,
                      el('td', undefined, t.name),
                      el('td', { class: 'mono' }, `${t.token_prefix || 'dsk_'}…`),
                      el('td', undefined, el('div', { class: 'row', style: 'gap:3px;' }, ...scopes.map((s) => el('span', { class: 'chip' }, s)))),
                      el('td', { class: 'muted' }, formatTime(t.last_used_at)),
                      el('td', undefined, t.revoked_at ? el('span', { class: 'badge danger' }, '已吊销') : el('span', { class: 'badge ok' }, '有效')),
                      el('td', undefined, rv || '—'),
                    );
                  }),
                ),
              )
            : el('div', { class: 'empty' }, '暂无 API Token'),
        ),
      );
    } else if (state.settingsTab === 'webhooks') {
      const nameIn = el('input', { class: 'input', type: 'text', placeholder: '例如：产品研发协作群' });
      const provSel = el('select', { class: 'select' },
        ...Object.entries(WEBHOOK_PROVIDER_LABELS).map(([k, l]) => el('option', { value: k }, l)),
      );
      const urlIn = el('input', { class: 'input mono', type: 'url', placeholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/...' });
      const secretIn = el('input', { class: 'input mono', type: 'password', placeholder: '可选签名密钥（仅服务端保存）' });
      const eventChecks = WEBHOOK_EVENT_OPTIONS.map((opt) => {
        const cb = el('input', { type: 'checkbox', checked: true, value: opt.k });
        return { key: opt.k, cb, node: el('label', { class: 'check-row' }, cb, opt.l) };
      });
      const addBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'submit' }, '添加 Webhook');
      const form = el('form', { class: 'card col' },
        el('strong', undefined, '新增 Webhook 群通知'),
        el('div', { class: 'row' },
          el('div', { class: 'field', style: 'flex:1;min-width:160px;' }, el('label', undefined, '名称'), nameIn),
          el('div', { class: 'field', style: 'width:160px;' }, el('label', undefined, '通知平台'), provSel),
          el('div', { class: 'field', style: 'flex:1.2;min-width:200px;' }, el('label', undefined, '签名密钥 Secret（可选）'), secretIn),
        ),
        el('div', { class: 'field' }, el('label', undefined, 'Webhook URL'), urlIn),
        el('div', { class: 'row', style: 'justify-content:space-between;' },
          el('div', { class: 'row', style: 'gap:12px;' }, el('span', { class: 'filter-label' }, '触发事件'), ...eventChecks.map((x) => x.node)),
          addBtn,
        ),
      );
      form.addEventListener('submit', async (e) => {
        e.preventDefault();
        const name = nameIn.value.trim();
        const url = urlIn.value.trim();
        const events = eventChecks.filter((x) => x.cb.checked).map((x) => x.key);
        if (!name || !url) { showToast('请填写名称和 Webhook URL'); return; }
        if (!events.length) { showToast('请至少选择一个触发事件'); return; }
        addBtn.disabled = true;
        try {
          await api('/api/v1/webhooks', {
            method: 'POST',
            body: { name, provider: provSel.value, url, events, secret: secretIn.value || undefined, enabled: true },
          });
          showToast('Webhook 已添加');
          await loadSettingsData();
        } catch (err) {
          showToast(err.message);
          addBtn.disabled = false;
        }
      });

      body = el('div', { class: 'col' },
        form,
        el('div', { class: 'card table-wrap' },
          state.webhooks.length
            ? el('table', undefined,
                el('thead', undefined, el('tr', undefined,
                  el('th', undefined, '名称'),
                  el('th', undefined, '平台'),
                  el('th', undefined, '事件'),
                  el('th', undefined, '签名'),
                  el('th', undefined, '状态'),
                  el('th', undefined, '操作'),
                )),
                el('tbody', undefined,
                  ...state.webhooks.map((wh) => {
                    const toggleBtn = el('button', { class: 'btn btn-sm', type: 'button' }, wh.enabled ? '停用' : '启用');
                    toggleBtn.addEventListener('click', async () => {
                      try {
                        await api(`/api/v1/webhooks/${encodeURIComponent(wh.id)}`, {
                          method: 'PATCH',
                          body: { enabled: !wh.enabled },
                        });
                        showToast(wh.enabled ? '已停用' : '已启用');
                        await loadSettingsData();
                      } catch (e) { showToast(e.message); }
                    });
                    const testBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '发送测试');
                    testBtn.addEventListener('click', async () => {
                      testBtn.disabled = true;
                      try {
                        await api(`/api/v1/webhooks/${encodeURIComponent(wh.id)}/test`, { method: 'POST' });
                        showToast('测试消息已发送');
                      } catch (e) { showToast(`测试失败: ${e.message}`); }
                      finally { testBtn.disabled = false; }
                    });
                    const delBtn = el('button', { class: 'btn btn-sm btn-danger', type: 'button' }, '删除');
                    delBtn.addEventListener('click', async () => {
                      if (!confirm(`确认删除 Webhook "${wh.name}"？`)) return;
                      try {
                        await api(`/api/v1/webhooks/${encodeURIComponent(wh.id)}`, { method: 'DELETE' });
                        showToast('已删除');
                        await loadSettingsData();
                      } catch (e) { showToast(e.message); }
                    });
                    const evs = Array.isArray(wh.events) ? wh.events : [];
                    return el('tr', undefined,
                      el('td', undefined, el('strong', undefined, wh.name), el('div', { class: 'mono muted' }, wh.url || '')),
                      el('td', undefined, el('span', { class: 'badge accent' }, WEBHOOK_PROVIDER_LABELS[wh.provider] || wh.provider)),
                      el('td', undefined, el('div', { class: 'row', style: 'gap:3px;' }, ...evs.map((ev) => el('span', { class: 'chip' }, ev)))),
                      el('td', undefined, wh.has_secret ? el('span', { class: 'badge ok' }, '已配置') : el('span', { class: 'muted' }, '未配置')),
                      el('td', undefined, wh.enabled ? el('span', { class: 'badge ok' }, '启用') : el('span', { class: 'badge archived' }, '已停用')),
                      el('td', undefined, el('div', { class: 'row' }, testBtn, toggleBtn, delBtn)),
                    );
                  }),
                ),
              )
            : el('div', { class: 'empty' }, '暂无 Webhook 通知配置'),
        ),
      );
    } else if (state.settingsTab === 'mcp') {
      const mcpUrl = `${location.origin}/mcp`;
      const snippet = JSON.stringify({
        mcpServers: {
          'devsite-remote': {
            url: mcpUrl,
            headers: {
              Authorization: 'Bearer <YOUR_DEVSITE_TOKEN>',
            },
          },
        },
      }, null, 2);
      const cpUrlBtn = el('button', { class: 'btn btn-sm', type: 'button' }, icon('copy'), '复制地址');
      cpUrlBtn.addEventListener('click', () => void copyText(mcpUrl, '已复制 MCP 端点地址'));
      const cpJsonBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, icon('copy'), '复制 JSON 配置');
      cpJsonBtn.addEventListener('click', () => void copyText(snippet, '已复制 MCP JSON 配置'));

      body = el('div', { class: 'card col' },
        el('strong', { style: 'font-size:15px;' }, 'Antigravity / 远程 MCP 团队接入指南'),
        el('div', { class: 'muted' }, '通过 Streamable HTTP (/mcp) 接入，研发同学无需克隆原型仓库即可让 AI 直接读取需求 PRD、页面结构、版本 Diff 与双轨批注。'),
        el('div', { class: 'row' },
          el('strong', undefined, 'MCP 端点：'),
          el('span', { class: 'mono', style: 'background:var(--ds-subtle);padding:4px 8px;border-radius:6px;border:1px solid var(--ds-border);' }, mcpUrl),
          cpUrlBtn,
        ),
        el('div', { class: 'banner' }, '安全提示：下方配置仅使用占位符 <YOUR_DEVSITE_TOKEN>，请到「API Token」页签签发对应角色 Token 后自行填入本地客户端配置，切勿提交到 Git 仓库。'),
        el('div', { class: 'row', style: 'justify-content:space-between;' },
          el('strong', undefined, '客户端 MCP JSON 配置示例'),
          cpJsonBtn,
        ),
        el('pre', { class: 'code-view' }, snippet),
        el('div', { class: 'muted' }, '本地 CLI 快捷拉取参考：devsite pull <slug-or-url> --out .devsite-ref/<slug>'),
      );
    } else if (state.settingsTab === 'system') {
      const s = state.sessionInfo || {};
      const isSub = s.sandbox_mode === 'subdomain';
      body = el('div', { class: 'card col' },
        el('div', { class: 'row' }, el('strong', undefined, '当前站点: '), el('span', { class: 'mono' }, location.origin)),
        el('div', { class: 'row' }, el('strong', undefined, '沙箱隔离模式: '),
          el('span', { class: `badge ${isSub ? 'ok' : 'warn'}` }, isSub ? '子域名隔离模式 (推荐)' : '单域名轻量回退 (/raw/ 无 same-origin)')),
        s.preview_domain ? el('div', { class: 'row' }, el('strong', undefined, '预览域名: '), el('span', { class: 'mono' }, s.preview_domain)) : null,
      );
    } else if (state.settingsTab === 'gc') {
      const runGC = async (dryRun) => {
        if (!dryRun && !confirm('确认执行 CAS 垃圾回收？仅清理引用归零且超过宽限期的对象。')) return;
        state.gcBusy = true;
        render();
        try {
          state.gcReport = await api('/api/v1/admin/gc', {
            method: 'POST',
            body: { dry_run: dryRun, grace_period_seconds: 86400 },
          });
          showToast(dryRun ? '预估完成' : '垃圾回收完成');
        } catch (e) { showToast(e.message); }
        finally { state.gcBusy = false; render(); }
      };
      const dryBtn = el('button', { class: 'btn btn-sm', type: 'button', disabled: state.gcBusy }, '预估可回收对象 (Dry-Run)');
      dryBtn.addEventListener('click', () => void runGC(true));
      const execBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button', disabled: state.gcBusy }, '执行垃圾回收 (GC)');
      execBtn.addEventListener('click', () => void runGC(false));

      body = el('div', { class: 'card col' },
        el('div', { class: 'muted' }, '清理引用计数归零且超过 24 小时宽限期的孤儿 Blob 对象，释放磁盘空间。'),
        el('div', { class: 'row' }, dryBtn, execBtn),
        state.gcReport
          ? el('pre', { class: 'code-view' }, JSON.stringify(state.gcReport, null, 2))
          : null,
      );
    } else {
      body = el('div', { class: 'card table-wrap' },
        state.auditLogs.length
          ? el('table', undefined,
              el('thead', undefined, el('tr', undefined,
                el('th', undefined, '时间'),
                el('th', undefined, '动作'),
                el('th', undefined, '操作者'),
                el('th', undefined, '对象'),
                el('th', undefined, '摘要'),
              )),
              el('tbody', undefined,
                ...state.auditLogs.map((a) => el('tr', undefined,
                  el('td', { class: 'muted' }, formatTime(a.created_at)),
                  el('td', { class: 'mono' }, a.action),
                  el('td', { class: 'muted' }, a.actor),
                  el('td', { class: 'mono' }, `${a.target_type}:${a.target_id || ''}`),
                  el('td', { class: 'mono muted' }, a.detail_json || ''),
                )),
              ),
            )
          : el('div', { class: 'empty' }, '暂无审计日志'),
      );
    }

    return el('main', { class: 'container' },
      el('div', { class: 'page-head' }, el('h1', { class: 'page-title' }, '系统设置')),
      tabs, body,
    );
  }

  // ===== LOCAL MODE =====
  function pushLocalLog(line) {
    const ts = new Date().toTimeString().slice(0, 8);
    state.localLogs.push(`[${ts}] ${line}`);
    if (state.localLogs.length > 200) state.localLogs.shift();
    const term = document.getElementById('ds-local-term');
    if (term) {
      term.textContent = state.localLogs.join('\n');
      term.scrollTop = term.scrollHeight;
    }
  }

  async function loadLocalProjects() {
    try {
      const data = await api('/api/v1/local/projects');
      state.localProjects = Array.isArray(data.items) ? data.items : (Array.isArray(data) ? data : []);
    } catch (e) { showToast(e.message); }
    render();
  }

  function connectLocalSSE() {
    if (sseSource) { sseSource.close(); sseSource = null; }
    state.localSSEStatus = 'connecting';
    try {
      sseSource = new EventSource('/api/v1/local/events');
      sseSource.addEventListener('connected', () => {
        state.localSSEStatus = 'connected';
        render();
      });
      sseSource.onopen = () => {
        state.localSSEStatus = 'connected';
        render();
      };
      sseSource.onerror = () => {
        state.localSSEStatus = 'connecting';
        render();
      };
      sseSource.addEventListener('reload', (ev) => {
        try {
          const d = JSON.parse(ev.data || '{}');
          pushLocalLog(`检测到变更并触发热重载: ${(d.changed_files || []).join(', ')}`);
        } catch { /* ignore */ }
      });
      sseSource.addEventListener('publish_progress', (ev) => {
        try {
          const d = JSON.parse(ev.data || '{}');
          pushLocalLog(`[${d.stage || 'publish'}] ${d.completed ?? 0}/${d.total ?? 0} ${d.current_file || ''}`);
        } catch { /* ignore */ }
      });
      sseSource.addEventListener('publish_done', (ev) => {
        try {
          const d = JSON.parse(ev.data || '{}');
          pushLocalLog(`✓ 发布成功 v${d.version_num || '?'} -> ${d.latest_url || ''}`);
          showToast('远端发布完成');
          void loadLocalProjects();
        } catch { /* ignore */ }
      });
      sseSource.addEventListener('publish_error', (ev) => {
        try {
          const d = JSON.parse(ev.data || '{}');
          pushLocalLog(`✗ 发布失败: ${d.message || d.error || 'unknown error'}`);
        } catch { /* ignore */ }
      });
    } catch {
      state.localSSEStatus = 'paused';
    }
  }

  async function triggerLocalPublish(proj) {
    pushLocalLog(`开始推送 ${proj.name || proj.dir_path} 到远端…`);
    try {
      const res = await api('/api/v1/local/publish', {
        method: 'POST',
        body: {
          local_id: proj.id,
          project_slug: proj.project_slug || undefined,
        },
      });
      state.localActiveJob = res;
      pushLocalLog(`已创建发布任务 ${res.job_id || ''}`);
      render();
    } catch (e) {
      pushLocalLog(`✗ 启动发布失败: ${e.message}`);
      showToast(e.message);
    }
  }

  function renderLocalView() {
    const dirIn = el('input', { class: 'input mono', type: 'text', placeholder: '输入本地原型目录绝对路径', value: state.localNewDir, style: 'flex:1;min-width:240px;' });
    dirIn.addEventListener('input', () => { state.localNewDir = dirIn.value; });
    const addBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'submit' }, icon('plus'), '添加目录');
    const addForm = el('form', { class: 'card row' }, dirIn, addBtn);
    addForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!state.localNewDir.trim()) return;
      try {
        await api('/api/v1/local/projects', { method: 'POST', body: { dir_path: state.localNewDir.trim(), watch: true } });
        state.localNewDir = '';
        showToast('已添加本地目录');
        await loadLocalProjects();
      } catch (err) { showToast(err.message); }
    });

    const list = state.localProjects.length
      ? el('div', { class: 'col' },
          ...state.localProjects.map((p) => {
            const pushBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '一键推送远端');
            pushBtn.addEventListener('click', () => void triggerLocalPublish(p));
            return el('div', { class: 'card' },
              el('div', { class: 'page-head' },
                el('div', undefined,
                  el('div', { class: 'row' },
                    el('strong', { style: 'font-size:15px;' }, p.name || p.project_slug || p.dir_path),
                    p.source_type ? el('span', { class: 'badge' }, p.source_type) : null,
                    p.watching ? el('span', { class: 'badge ok' }, '监听中') : null,
                  ),
                  el('div', { class: 'mono muted' }, p.dir_path),
                  el('div', { class: 'muted' }, `入口: ${p.entry_path || 'index.html'}${p.project_slug ? ` · Slug: ${p.project_slug}` : ''}`),
                  p.last_remote_url ? el('div', { class: 'mono muted' }, `上次远端: ${p.last_remote_url}`) : null,
                ),
                el('div', { class: 'row' },
                  p.preview_url
                    ? el('a', { class: 'btn btn-sm', href: p.preview_url, target: '_blank', rel: 'noopener noreferrer' }, icon('ext'), '本地预览')
                    : null,
                  pushBtn,
                ),
              ),
            );
          }),
        )
      : el('div', { class: 'card empty' }, '暂无纳管的本地原型目录，可在上方输入路径添加。');

    const logs = el('div', { class: 'card' },
      el('strong', undefined, '实时日志流'),
      el('pre', { id: 'ds-local-term', class: 'terminal' },
        state.localLogs.length ? state.localLogs.join('\n') : '等待热重载或发布事件…'),
    );

    return el('main', { class: 'container' },
      el('div', { class: 'page-head' }, el('h1', { class: 'page-title' }, '本机原型工作台')),
      addForm,
      list,
      logs,
    );
  }

  function render() {
    if (state.mode === 'detecting') {
      root.replaceChildren(el('div', { class: 'login-page' }, el('div', { class: 'muted' }, '正在初始化…')));
      return;
    }
    if (state.mode === 'local') {
      root.replaceChildren(renderTopbar(), renderLocalView());
      return;
    }
    if (!state.authenticated) {
      renderLogin();
      return;
    }
    let main;
    if (state.route === 'detail') main = renderProjectDetail();
    else if (state.route === 'upload') main = renderUploadView();
    else if (state.route === 'settings') main = renderSettingsView();
    else main = renderProjectsView();
    root.replaceChildren(renderTopbar(), main);
  }

  window.addEventListener('popstate', () => {
    if (state.mode !== 'server' || !state.authenticated) return;
    parseAdminPath();
    if (state.route === 'detail') void loadProjectDetail(state.detailSlug);
    else if (state.route === 'settings') void loadSettingsData();
    else render();
  });

  async function boot() {
    const modeMeta = document.querySelector('meta[name="devsite-mode"]');
    const declaredMode = modeMeta ? modeMeta.content.trim().toLowerCase() : '';

    if (declaredMode === 'local') {
      state.mode = 'local';
      connectLocalSSE();
      await loadLocalProjects();
      return;
    }

    if (declaredMode === 'server') {
      state.mode = 'server';
    } else {
      // Auto-detect local daemon if no meta tag is provided.
      try {
        const res = await fetch('/api/v1/local/projects', { credentials: 'same-origin' });
        if (res.ok) {
          state.mode = 'local';
          connectLocalSSE();
          await loadLocalProjects();
          return;
        }
      } catch { /* fallback to server */ }
      state.mode = 'server';
    }

    try {
      const s = await api('/api/v1/auth/session');
      state.sessionInfo = s || {};
      state.authenticated = Boolean(s && s.authenticated);
    } catch {
      state.authenticated = false;
    }

    if (state.authenticated) {
      parseAdminPath();
      if (state.route === 'detail') await loadProjectDetail(state.detailSlug);
      else if (state.route === 'settings') await loadSettingsData();
      else await loadProjects();
    } else {
      render();
    }
  }

  void boot();
})();
