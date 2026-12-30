import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
  type StandardSchemaV1,
} from '@modelcontextprotocol/ext-apps';

type TabKey = 'overview' | 'versions' | 'access' | 'comments';

interface SurfaceCaps {
  canMessage: boolean;
  canUpdateContext: boolean;
  canOpenLinks: boolean;
}

interface WorkspaceInfo {
  dir?: string;
  configPath?: string;
  projectSlug?: string;
  entry?: string;
  remote?: string;
  hasConfig?: boolean;
  localPreviewRunning?: boolean;
  localPreviewUrl?: string;
}

interface ProjectSummary {
  projectSlug: string;
  title?: string;
  activeVersion?: number;
  access?: string;
  defaultAccess?: string;
  previewUrl?: string;
  versionUrl?: string;
  adminUrl?: string;
  expiresAt?: string;
  updatedAt?: string;
  unresolvedComments?: number;
}

interface VersionItem {
  version: number;
  note?: string;
  changelog?: string;
  fileCount?: number;
  totalBytes?: number;
  createdAt?: string;
  versionUrl?: string;
}

interface ShareLinkItem {
  id: string;
  shareUrl?: string;
  access?: string;
  expiresAt?: string;
  revoked?: boolean;
}

interface CommentItem {
  id: string;
  author?: string;
  pagePath?: string;
  anchorX?: number;
  anchorY?: number;
  body?: string;
  resolved?: boolean;
  createdAt?: string;
}

interface AppSnapshot {
  authStatus?: 'authenticated' | 'unauthenticated' | 'error' | string;
  remoteHost?: string;
  errorMessage?: string;
  activeTab?: TabKey;
  uiPrefs?: {
    lastProjectSlug?: string;
    activeTab?: TabKey;
  };
  workspace?: WorkspaceInfo;
  localWorkspace?: WorkspaceInfo;
  projects?: ProjectSummary[];
  activeProject?: ProjectSummary;
  versions?: VersionItem[];
  shareLinks?: ShareLinkItem[];
  comments?: CommentItem[];
  notice?: string;
}

// Lightweight StandardSchemaV1 validator to avoid bundling an extra copy of zod.
const anyObjectSchema: StandardSchemaV1<{ isError?: boolean; [k: string]: unknown }> = {
  '~standard': {
    version: 1,
    vendor: 'devsite',
    validate(value: unknown) {
      if (value && typeof value === 'object') {
        return { value: value as { isError?: boolean; [k: string]: unknown } };
      }
      return { value: {} };
    },
  },
};

const app = new App({ name: 'DevSite', version: '1.0.0' }, {});

const state: {
  loading: boolean;
  busy: boolean;
  connected: boolean;
  caps: SurfaceCaps;
  tab: TabKey;
  selectedSlug: string;
  snapshot: AppSnapshot;
  banner: { kind: 'info' | 'error' | 'success'; text: string } | null;
  accessDraft: { access: string; ttl: string; password: string };
} = {
  loading: true,
  busy: false,
  connected: false,
  caps: { canMessage: false, canUpdateContext: false, canOpenLinks: true },
  tab: 'overview',
  selectedSlug: '',
  snapshot: {},
  banner: null,
  accessDraft: { access: 'password', ttl: '7d', password: '' },
};

let toastTimer: number | undefined;
const root = document.getElementById('app')!;

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs?: Record<string, string | number | boolean | undefined>,
  ...children: Array<Node | string | null | undefined | false>
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === false) continue;
      if (k === 'class') node.className = String(v);
      else if (k === 'disabled') (node as HTMLButtonElement).disabled = Boolean(v);
      else if (k === 'value') (node as HTMLInputElement).value = String(v);
      else if (k === 'selected') (node as HTMLOptionElement).selected = Boolean(v);
      else node.setAttribute(k, v === true ? '' : String(v));
    }
  }
  for (const ch of children) {
    if (ch === null || ch === undefined || ch === false) continue;
    node.appendChild(typeof ch === 'string' ? document.createTextNode(ch) : ch);
  }
  return node;
}

function logoSVG(): SVGElement {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.setAttribute('aria-hidden', 'true');
  const p = document.createElementNS(ns, 'path');
  p.setAttribute('d', 'M12 2L3 7v10l9 5 9-5V7l-9-5z');
  const p2 = document.createElementNS(ns, 'path');
  p2.setAttribute('d', 'M3 7l9 5 9-5M12 12v10');
  svg.appendChild(p);
  svg.appendChild(p2);
  return svg;
}

function showToast(msg: string) {
  document.querySelectorAll('.toast').forEach((n) => n.remove());
  const t = el('div', { class: 'toast', role: 'status' }, msg);
  document.body.appendChild(t);
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => t.remove(), 2200);
}

function isSafeURL(raw?: string): boolean {
  if (!raw) return false;
  try {
    const u = new URL(raw);
    return u.protocol === 'https:' || u.protocol === 'http:' || u.protocol === 'file:';
  } catch {
    return false;
  }
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
}

function formatTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const diff = Math.floor((Date.now() - d.getTime()) / 1000);
  if (diff < 60 && diff >= 0) return '刚刚';
  if (diff < 3600 && diff >= 0) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400 && diff >= 0) return `${Math.floor(diff / 3600)} 小时前`;
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function mergeSnapshot(raw: unknown) {
  if (!raw || typeof raw !== 'object') return;
  const data = raw as AppSnapshot;
  state.snapshot = { ...state.snapshot, ...data };
  if (data.workspace && !state.snapshot.localWorkspace) {
    state.snapshot.localWorkspace = data.workspace;
  }
  const preferredTab = data.activeTab || data.uiPrefs?.activeTab;
  if (preferredTab && ['overview', 'versions', 'access', 'comments'].includes(preferredTab)) {
    state.tab = preferredTab;
  }
  const preferredSlug =
    data.activeProject?.projectSlug ||
    data.uiPrefs?.lastProjectSlug ||
    data.workspace?.projectSlug ||
    data.localWorkspace?.projectSlug ||
    data.projects?.[0]?.projectSlug ||
    '';
  if (!state.selectedSlug && preferredSlug) {
    state.selectedSlug = preferredSlug;
  }
  const proj = currentProject();
  if (proj) {
    state.accessDraft.access = proj.access || proj.defaultAccess || state.accessDraft.access;
  }
  state.loading = false;
}

function currentWorkspace(): WorkspaceInfo {
  return state.snapshot.localWorkspace || state.snapshot.workspace || {};
}

function currentProject(): ProjectSummary | undefined {
  if (state.snapshot.activeProject && (!state.selectedSlug || state.snapshot.activeProject.projectSlug === state.selectedSlug)) {
    return state.snapshot.activeProject;
  }
  return state.snapshot.projects?.find((p) => p.projectSlug === state.selectedSlug) || state.snapshot.activeProject;
}

async function copyText(text: string, label = '已复制') {
  try {
    await navigator.clipboard.writeText(text);
    showToast(label);
  } catch {
    showToast('复制失败，请手动选中文本');
  }
}

async function callToggleAuxPane(tabType: 'browserView' | 'fileView', uri: string) {
  return (app.request as (
    req: { method: string; params: Record<string, unknown> },
    schema: StandardSchemaV1<{ isError?: boolean; [k: string]: unknown }>,
  ) => Promise<{ isError?: boolean; [k: string]: unknown }>)(
    {
      method: 'com.google.antigravity/toggle-aux-pane',
      params: { tabType, uri },
    },
    anyObjectSchema,
  );
}

async function openPrototypePreview(previewUrl: string) {
  if (!isSafeURL(previewUrl)) {
    showToast('无效的预览链接');
    return;
  }
  try {
    const res = await callToggleAuxPane('browserView', previewUrl);
    if (!res?.isError) return;
  } catch (err: unknown) {
    const code = (err as { code?: number })?.code;
    if (code !== -32601) {
      // Smoothly fall back to openLink for any unsupported/failed aux pane request.
    }
  }
  if (state.caps.canOpenLinks) {
    try {
      await app.openLink({ url: previewUrl });
      return;
    } catch {
      // Fall back to toast below.
    }
  }
  await copyText(previewUrl, '已复制预览链接');
}

async function openWorkspaceFile(filePath: string) {
  const normalized = filePath.replace(/\\/g, '/');
  const uri = normalized.startsWith('file://')
    ? normalized
    : /^[A-Za-z]:\//.test(normalized)
      ? `file:///${normalized}`
      : `file://${normalized}`;
  try {
    const res = await callToggleAuxPane('fileView', uri);
    if (!res?.isError) return;
  } catch {
    // Global view or host without aux pane: copy path safely.
  }
  await copyText(filePath, '已复制本地文件路径');
}

async function callState(section: string, extra?: Record<string, unknown>) {
  const res = await app.callServerTool({
    name: 'devsite_app_state',
    arguments: { section, ...(extra || {}) },
  });
  if (res.isError) {
    const msg =
      (res.structuredContent as { message?: string } | undefined)?.message ||
      '读取状态失败，请稍后重试';
    state.banner = { kind: 'error', text: msg };
    return null;
  }
  if (res.structuredContent) {
    mergeSnapshot(res.structuredContent);
  }
  return res.structuredContent;
}

async function callAction(action: string, payload?: Record<string, unknown>) {
  const res = await app.callServerTool({
    name: 'devsite_app_action',
    arguments: { action, payload: payload || {} },
  });
  if (res.isError) {
    const msg =
      (res.structuredContent as { message?: string } | undefined)?.message ||
      `操作失败：${action}`;
    state.banner = { kind: 'error', text: msg };
    return null;
  }
  if (res.structuredContent) {
    mergeSnapshot(res.structuredContent);
  }
  return res.structuredContent;
}

async function persistPrefs() {
  try {
    await app.callServerTool({
      name: 'devsite_app_action',
      arguments: {
        action: 'save_ui_prefs',
        payload: {
          lastProjectSlug: state.selectedSlug,
          activeTab: state.tab,
        },
      },
    });
  } catch {
    // Ignore transient persistence errors.
  }
}

async function refreshAll() {
  state.loading = true;
  state.banner = null;
  render();
  try {
    await callState('bootstrap');
    if (state.selectedSlug && state.snapshot.authStatus !== 'unauthenticated') {
      await callState('project_detail', { projectSlug: state.selectedSlug });
    }
  } catch {
    state.banner = { kind: 'error', text: '无法连接到 DevSite MCP 服务' };
  } finally {
    state.loading = false;
    render();
  }
}

async function switchTab(tab: TabKey) {
  state.tab = tab;
  state.banner = null;
  render();
  void persistPrefs();
  if (state.selectedSlug && state.snapshot.authStatus !== 'unauthenticated') {
    if (tab === 'comments') {
      await callState('comments', { projectSlug: state.selectedSlug });
      render();
    } else if (tab === 'versions' || tab === 'access') {
      await callState('project_detail', { projectSlug: state.selectedSlug });
      render();
    }
  }
}

async function selectProject(slug: string) {
  state.selectedSlug = slug;
  state.banner = null;
  render();
  void persistPrefs();
  if (slug && state.snapshot.authStatus !== 'unauthenticated') {
    await callState('project_detail', { projectSlug: slug });
    render();
  }
}

async function handlePublishWorkspace() {
  state.busy = true;
  state.banner = { kind: 'info', text: '正在发布当前工作区原型…' };
  render();
  try {
    const res = await callAction('publish_workspace', {
      projectSlug: state.selectedSlug || currentWorkspace().projectSlug || undefined,
      dir: currentWorkspace().dir || undefined,
    });
    if (res) {
      state.banner = { kind: 'success', text: '发布成功！已更新线上活跃版本。' };
      showToast('发布成功');
    }
  } finally {
    state.busy = false;
    render();
  }
}

async function sendMessageToAgent(text: string) {
  if (!state.caps.canMessage) return;
  try {
    await app.sendMessage({
      role: 'user',
      content: [{ type: 'text', text }],
    });
    showToast('已发送给 Agent');
  } catch {
    showToast('发送失败');
  }
}

async function attachContextToAgent(text: string) {
  if (!state.caps.canUpdateContext) return;
  try {
    await app.updateModelContext({
      content: [{ type: 'text', text }],
    });
    showToast('已附加到下条消息上下文');
  } catch {
    showToast('附加失败');
  }
}

function renderTopbar(): HTMLElement {
  const authed = state.snapshot.authStatus === 'authenticated';
  const unauthed = state.snapshot.authStatus === 'unauthenticated';
  const projects = state.snapshot.projects || [];

  const select = projects.length
    ? el(
        'select',
        { 'aria-label': '选择原型项目' },
        ...projects.map((p) =>
          el(
            'option',
            { value: p.projectSlug, selected: p.projectSlug === state.selectedSlug },
            p.projectSlug,
          ),
        ),
      )
    : null;
  if (select) {
    select.addEventListener('change', () => {
      void selectProject(select.value);
    });
  }

  const refreshBtn = el('button', { class: 'btn btn-sm', type: 'button', title: '刷新' }, '刷新');
  refreshBtn.addEventListener('click', () => {
    void refreshAll();
  });

  return el(
    'header',
    { class: 'topbar' },
    el('div', { class: 'brand' }, logoSVG(), 'DevSite'),
    select,
    el('div', { class: 'spacer' }),
    el(
      'span',
      { class: `status-pill ${authed ? 'ok' : unauthed ? 'warn' : ''}` },
      el('span', { class: 'dot' }),
      authed ? '已连远端' : unauthed ? '未登录' : '待连接',
    ),
    refreshBtn,
  );
}

function renderUnauthenticated(): HTMLElement {
  const refreshBtn = el('button', { class: 'btn btn-primary', type: 'button' }, '我已登录，刷新状态');
  refreshBtn.addEventListener('click', () => {
    void refreshAll();
  });

  const copyCmdBtn = el('button', { class: 'btn', type: 'button' }, '复制登录命令');
  copyCmdBtn.addEventListener('click', () => {
    void copyText('devsite login', '已复制命令');
  });

  return el(
    'section',
    { class: 'card' },
    el('div', { class: 'card-title' }, '尚未连接 DevSite 远端服务'),
    el(
      'p',
      { class: 'muted', style: 'margin:0' },
      '未检测到有效的 API Token 凭据。请在终端运行以下命令完成登录配置（凭据仅存于本地 ~/.devsite/credentials.json，权限 0600，绝不进入对话上下文）：',
    ),
    el('div', { class: 'code-block' }, 'devsite login --remote https://your-devsite.example.com'),
    el('div', { class: 'row' }, refreshBtn, copyCmdBtn),
  );
}

function renderWorkspaceCard(): HTMLElement {
  const ws = currentWorkspace();
  const publishBtn = el(
    'button',
    { class: 'btn btn-primary', type: 'button', disabled: state.busy },
    state.busy ? '发布中…' : '立即发布新版本',
  );
  publishBtn.addEventListener('click', () => {
    void handlePublishWorkspace();
  });

  const cfgBtn = ws.configPath || ws.dir
    ? el('button', { class: 'btn', type: 'button' }, '打开 .devsite.json')
    : null;
  if (cfgBtn) {
    cfgBtn.addEventListener('click', () => {
      const target = ws.configPath || `${ws.dir}/.devsite.json`;
      void openWorkspaceFile(target);
    });
  }

  const localBtn = el(
    'button',
    { class: 'btn', type: 'button', disabled: state.busy },
    ws.localPreviewRunning ? '停止本地预览' : '启动本地预览',
  );
  localBtn.addEventListener('click', async () => {
    state.busy = true;
    render();
    try {
      await callAction('toggle_local_preview', {
        action: ws.localPreviewRunning ? 'stop' : 'start',
        dir: ws.dir || undefined,
      });
    } finally {
      state.busy = false;
      render();
    }
  });

  return el(
    'section',
    { class: 'card' },
    el(
      'div',
      { class: 'card-title' },
      '当前工作区',
      ws.projectSlug ? el('span', { class: 'badge' }, ws.projectSlug) : null,
    ),
    el('div', { class: 'muted mono' }, ws.dir || '未检测到工作区目录'),
    ws.entry ? el('div', { class: 'muted' }, `入口文件: ${ws.entry}`) : null,
    ws.localPreviewRunning && ws.localPreviewUrl
      ? el(
          'div',
          { class: 'url-box' },
          el('span', { class: 'mono' }, ws.localPreviewUrl),
          (() => {
            const b = el('button', { class: 'btn btn-sm', type: 'button' }, '预览');
            b.addEventListener('click', () => void openPrototypePreview(ws.localPreviewUrl!));
            return b;
          })(),
        )
      : null,
    el('div', { class: 'row' }, publishBtn, cfgBtn, localBtn),
  );
}

function renderOverview(): HTMLElement {
  const proj = currentProject();
  const frag = document.createDocumentFragment();
  frag.appendChild(renderWorkspaceCard());

  if (!proj) {
    frag.appendChild(
      el('section', { class: 'card empty' }, '暂无已发布项目。点击上方“立即发布新版本”创建首个原型。'),
    );
    const wrap = el('div', { class: 'col' });
    wrap.appendChild(frag);
    return wrap;
  }

  const previewUrl = proj.previewUrl || '';
  const auxBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '侧栏预览');
  auxBtn.addEventListener('click', () => void openPrototypePreview(previewUrl));

  const extBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '浏览器打开');
  extBtn.addEventListener('click', async () => {
    if (!isSafeURL(previewUrl)) return;
    if (state.caps.canOpenLinks) {
      await app.openLink({ url: previewUrl });
    } else {
      await copyText(previewUrl, '已复制链接');
    }
  });

  const copyBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '复制链接');
  copyBtn.addEventListener('click', () => void copyText(previewUrl, '已复制预览链接'));

  const wrap = el('div', { class: 'col' });
  wrap.appendChild(frag);
  wrap.appendChild(
    el(
      'section',
      { class: 'card' },
      el(
        'div',
        { class: 'card-title' },
        proj.title || proj.projectSlug,
        el('span', { class: 'badge live' }, proj.activeVersion ? `v${proj.activeVersion} 线上` : '已创建'),
      ),
      el(
        'div',
        { class: 'muted' },
        `策略: ${proj.access || proj.defaultAccess || 'public'} · 更新: ${formatTime(proj.updatedAt)}${proj.expiresAt ? ` · 过期: ${formatTime(proj.expiresAt)}` : ''}`,
      ),
      previewUrl
        ? el('div', { class: 'url-box' }, el('span', { class: 'mono' }, previewUrl))
        : null,
      previewUrl ? el('div', { class: 'row' }, auxBtn, extBtn, copyBtn) : null,
    ),
  );
  return wrap;
}

function renderVersions(): HTMLElement {
  const proj = currentProject();
  const versions = state.snapshot.versions || [];
  if (!versions.length) {
    return el('section', { class: 'card empty' }, '暂无版本记录');
  }

  return el(
    'section',
    { class: 'card' },
    el('div', { class: 'card-title' }, `版本历史 (${versions.length})`),
    el(
      'div',
      { class: 'list' },
      ...versions.map((v) => {
        const isActive = proj?.activeVersion === v.version;
        const previewBtn = v.versionUrl
          ? el('button', { class: 'btn btn-sm', type: 'button' }, '预览')
          : null;
        if (previewBtn && v.versionUrl) {
          previewBtn.addEventListener('click', () => void openPrototypePreview(v.versionUrl!));
        }

        const rollbackBtn =
          !isActive && proj
            ? el('button', { class: 'btn btn-sm', type: 'button', disabled: state.busy }, '回滚')
            : null;
        if (rollbackBtn && proj) {
          rollbackBtn.addEventListener('click', async () => {
            state.busy = true;
            render();
            try {
              const ok = await callAction('rollback_version', {
                projectSlug: proj.projectSlug,
                targetVersion: v.version,
              });
              if (ok) showToast(`已回滚至 v${v.version}`);
            } finally {
              state.busy = false;
              render();
            }
          });
        }

        return el(
          'div',
          { class: 'list-item' },
          el(
            'div',
            { class: 'list-item-main' },
            el(
              'div',
              { class: 'row' },
              el('strong', undefined, `v${v.version}`),
              isActive ? el('span', { class: 'badge live' }, '当前') : null,
              el('span', { class: 'muted' }, formatTime(v.createdAt)),
            ),
            el('div', { class: 'muted' }, v.changelog || v.note || '无版本说明'),
            el('div', { class: 'muted' }, `${v.fileCount ?? 0} 个文件 · ${formatBytes(v.totalBytes)}`),
          ),
          el('div', { class: 'row' }, previewBtn, rollbackBtn),
        );
      }),
    ),
  );
}

function renderAccess(): HTMLElement {
  const proj = currentProject();
  if (!proj) return el('section', { class: 'card empty' }, '请先选择项目');

  const accessSelect = el(
    'select',
    { 'aria-label': '访问策略' },
    el('option', { value: 'public', selected: state.accessDraft.access === 'public' }, '公开 (public)'),
    el('option', { value: 'password', selected: state.accessDraft.access === 'password' }, '口令保护 (password)'),
    el('option', { value: 'token', selected: state.accessDraft.access === 'token' }, '短链/Token (token)'),
  );
  accessSelect.addEventListener('change', () => {
    state.accessDraft.access = accessSelect.value;
    render();
  });

  const ttlSelect = el(
    'select',
    { 'aria-label': '有效期' },
    el('option', { value: '24h', selected: state.accessDraft.ttl === '24h' }, '24 小时'),
    el('option', { value: '7d', selected: state.accessDraft.ttl === '7d' }, '7 天'),
    el('option', { value: '30d', selected: state.accessDraft.ttl === '30d' }, '30 天'),
    el('option', { value: 'never', selected: state.accessDraft.ttl === 'never' }, '永久'),
  );
  ttlSelect.addEventListener('change', () => {
    state.accessDraft.ttl = ttlSelect.value;
  });

  const pwdInput =
    state.accessDraft.access === 'password'
      ? el('input', {
          type: 'password',
          placeholder: '新口令（留空保持不变）',
          value: state.accessDraft.password,
        })
      : null;
  if (pwdInput) {
    pwdInput.addEventListener('input', () => {
      state.accessDraft.password = pwdInput.value;
    });
  }

  const saveBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button', disabled: state.busy }, '保存策略');
  saveBtn.addEventListener('click', async () => {
    state.busy = true;
    render();
    try {
      const res = await callAction('update_access', {
        projectSlug: proj.projectSlug,
        access: state.accessDraft.access,
        ttl: state.accessDraft.ttl,
        password: state.accessDraft.password || undefined,
      });
      if (res) {
        state.accessDraft.password = '';
        showToast('访问策略已更新');
      }
    } finally {
      state.busy = false;
      render();
    }
  });

  const newShareBtn = el('button', { class: 'btn btn-sm', type: 'button', disabled: state.busy }, '生成独立短链');
  newShareBtn.addEventListener('click', async () => {
    state.busy = true;
    render();
    try {
      const res = await callAction('create_share_link', {
        projectSlug: proj.projectSlug,
        ttl: state.accessDraft.ttl,
      });
      if (res) showToast('已创建分享短链');
    } finally {
      state.busy = false;
      render();
    }
  });

  const shares = state.snapshot.shareLinks || [];

  return el(
    'div',
    { class: 'col' },
    el(
      'section',
      { class: 'card' },
      el('div', { class: 'card-title' }, '访问策略'),
      el('div', { class: 'row' }, accessSelect, ttlSelect),
      pwdInput,
      el('div', { class: 'row' }, saveBtn, newShareBtn),
    ),
    el(
      'section',
      { class: 'card' },
      el('div', { class: 'card-title' }, `分享短链 (${shares.length})`),
      shares.length
        ? el(
            'div',
            { class: 'list' },
            ...shares.map((s) => {
              const cp = s.shareUrl
                ? el('button', { class: 'btn btn-sm', type: 'button' }, '复制')
                : null;
              if (cp && s.shareUrl) cp.addEventListener('click', () => void copyText(s.shareUrl!, '已复制短链'));
              const rv = !s.revoked
                ? el('button', { class: 'btn btn-sm', type: 'button', disabled: state.busy }, '吊销')
                : null;
              if (rv) {
                rv.addEventListener('click', async () => {
                  state.busy = true;
                  render();
                  try {
                    await callAction('revoke_share_link', {
                      projectSlug: proj.projectSlug,
                      shareLinkId: s.id,
                    });
                    showToast('已吊销短链');
                  } finally {
                    state.busy = false;
                    render();
                  }
                });
              }
              return el(
                'div',
                { class: 'list-item' },
                el(
                  'div',
                  { class: 'list-item-main' },
                  el('div', { class: 'mono' }, s.shareUrl || s.id),
                  el(
                    'div',
                    { class: 'muted' },
                    `${s.revoked ? '已吊销' : '有效'} · ${s.expiresAt ? `过期 ${formatTime(s.expiresAt)}` : '永久'}`,
                  ),
                ),
                el('div', { class: 'row' }, cp, rv),
              );
            }),
          )
        : el('div', { class: 'empty' }, '暂无独立分享短链'),
    ),
  );
}

function renderComments(): HTMLElement {
  const proj = currentProject();
  const comments = state.snapshot.comments || [];
  if (!comments.length) {
    return el('section', { class: 'card empty' }, '暂无访客批注');
  }

  return el(
    'section',
    { class: 'card' },
    el('div', { class: 'card-title' }, `批注反馈 (${comments.length})`),
    el(
      'div',
      { class: 'list' },
      ...comments.map((c) => {
        const toggleBtn = proj
          ? el('button', { class: 'btn btn-sm', type: 'button', disabled: state.busy }, c.resolved ? '重新打开' : '标记已解决')
          : null;
        if (toggleBtn && proj) {
          toggleBtn.addEventListener('click', async () => {
            state.busy = true;
            render();
            try {
              await callAction('resolve_comment', {
                projectSlug: proj.projectSlug,
                commentId: c.id,
                resolved: !c.resolved,
              });
            } finally {
              state.busy = false;
              render();
            }
          });
        }
        const sendBtn =
          state.caps.canMessage && !c.resolved
            ? el('button', { class: 'btn btn-sm', type: 'button' }, '发给 Agent')
            : null;
        if (sendBtn) {
          sendBtn.addEventListener('click', () => {
            const loc = c.pagePath || '当前页面';
            const coord =
              typeof c.anchorX === 'number' && typeof c.anchorY === 'number'
                ? ` (${c.anchorX.toFixed(2)}, ${c.anchorY.toFixed(2)})`
                : '';
            void sendMessageToAgent(
              `请根据 DevSite 原型批注修复以下问题：\n- 项目: ${proj?.projectSlug || ''}\n- 位置: ${loc}${coord}\n- 作者: ${c.author || '访客'}\n- 内容: ${c.body || ''}`,
            );
          });
        }

        return el(
          'div',
          { class: 'list-item' },
          el(
            'div',
            { class: 'list-item-main' },
            el(
              'div',
              { class: 'row' },
              el('strong', undefined, c.author || '访客'),
              el('span', { class: `badge ${c.resolved ? 'live' : 'warn'}` }, c.resolved ? '已解决' : '待处理'),
              c.pagePath ? el('span', { class: 'muted mono' }, c.pagePath) : null,
            ),
            el('div', undefined, c.body || ''),
            el('div', { class: 'muted' }, formatTime(c.createdAt)),
          ),
          el('div', { class: 'row' }, toggleBtn, sendBtn),
        );
      }),
    ),
  );
}

function renderCapActions(): HTMLElement | null {
  const proj = currentProject();
  if (!proj || (!state.caps.canMessage && !state.caps.canUpdateContext)) return null;

  const buttons: HTMLElement[] = [];
  if (state.caps.canMessage) {
    const openComments = (state.snapshot.comments || []).filter((c) => !c.resolved);
    const b = el('button', { class: 'btn btn-sm', type: 'button' }, `发送未解决批注 (${openComments.length}) 给 Agent`);
    b.addEventListener('click', () => {
      const summary = openComments.length
        ? openComments.map((c, i) => `${i + 1}. [${c.pagePath || '页面'}] ${c.body || ''}`).join('\n')
        : '当前暂无未解决批注，请帮我检查原型体验。';
      void sendMessageToAgent(`DevSite 项目 ${proj.projectSlug} (v${proj.activeVersion || '?'}) 评审反馈：\n${summary}`);
    });
    buttons.push(b);
  }
  if (state.caps.canUpdateContext) {
    const b = el('button', { class: 'btn btn-sm', type: 'button' }, '附加当前版本上下文');
    b.addEventListener('click', () => {
      void attachContextToAgent(
        `当前 DevSite 原型: ${proj.projectSlug}, activeVersion: v${proj.activeVersion || '?'}, previewUrl: ${proj.previewUrl || ''}`,
      );
    });
    buttons.push(b);
  }
  return el('footer', { class: 'footer-caps' }, ...buttons);
}

function render() {
  root.replaceChildren();
  const panel = el('div', { class: 'panel' });
  panel.appendChild(renderTopbar());

  if (state.banner) {
    panel.appendChild(
      el(
        'div',
        { class: `banner ${state.banner.kind === 'error' ? 'error' : state.banner.kind === 'success' ? 'success' : ''}` },
        state.banner.text,
      ),
    );
  }

  if (state.loading && !state.snapshot.authStatus) {
    panel.appendChild(el('section', { class: 'card empty' }, '正在加载 DevSite 面板…'));
    root.appendChild(panel);
    return;
  }

  if (state.snapshot.authStatus === 'unauthenticated') {
    panel.appendChild(renderUnauthenticated());
    if (currentWorkspace().dir) panel.appendChild(renderWorkspaceCard());
    root.appendChild(panel);
    return;
  }

  const versionCount = (state.snapshot.versions || []).length;
  const openCount = (state.snapshot.comments || []).filter((c) => !c.resolved).length;
  const tabs: Array<{ key: TabKey; label: string }> = [
    { key: 'overview', label: '概览' },
    { key: 'versions', label: versionCount ? `版本历史 (${versionCount})` : '版本历史' },
    { key: 'access', label: '访问与分享' },
    { key: 'comments', label: openCount ? `批注 (${openCount})` : '批注' },
  ];

  panel.appendChild(
    el(
      'nav',
      { class: 'tabs', role: 'tablist', 'aria-label': '面板导航' },
      ...tabs.map((t) => {
        const b = el(
          'button',
          {
            class: `tab-btn ${state.tab === t.key ? 'active' : ''}`,
            type: 'button',
            role: 'tab',
            'aria-selected': state.tab === t.key ? 'true' : 'false',
          },
          t.label,
        );
        b.addEventListener('click', () => void switchTab(t.key));
        return b;
      }),
    ),
  );

  if (state.tab === 'overview') panel.appendChild(renderOverview());
  else if (state.tab === 'versions') panel.appendChild(renderVersions());
  else if (state.tab === 'access') panel.appendChild(renderAccess());
  else panel.appendChild(renderComments());

  const capFooter = renderCapActions();
  if (capFooter) panel.appendChild(capFooter);

  root.appendChild(panel);
}

async function init() {
  // 1. Register handlers BEFORE connect() so initial tool input/result aren't missed.
  app.ontoolinput = () => {
    state.loading = true;
    render();
  };
  app.ontoolresult = (result) => {
    if (result?.structuredContent) {
      mergeSnapshot(result.structuredContent);
      render();
    }
  };
  app.onhostcontextchanged = (ctx) => {
    if (ctx.theme) applyDocumentTheme(ctx.theme);
    if (ctx.styles?.variables) applyHostStyleVariables(ctx.styles.variables);
  };

  render();

  try {
    await app.connect();
    state.connected = true;

    const ctx = app.getHostContext();
    if (ctx?.theme) applyDocumentTheme(ctx.theme);
    if (ctx?.styles?.variables) applyHostStyleVariables(ctx.styles.variables);

    const hostCaps = app.getHostCapabilities();
    state.caps = {
      canMessage: Boolean(hostCaps?.message),
      canUpdateContext: Boolean(hostCaps?.updateModelContext),
      canOpenLinks: Boolean(hostCaps?.openLinks ?? true),
    };

    // Hydrate full panel snapshot via App-only tool.
    await callState('bootstrap');
    if (state.selectedSlug && state.snapshot.authStatus !== 'unauthenticated') {
      await callState('project_detail', { projectSlug: state.selectedSlug });
    }
  } catch {
    state.loading = false;
    state.banner = { kind: 'error', text: '未能完成 MCP App 宿主握手，请重试打开面板。' };
  }
  render();
}

void init();
