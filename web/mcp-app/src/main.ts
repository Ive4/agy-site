import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
} from '@modelcontextprotocol/ext-apps';
import { renderQRSVGMarkup } from './qr';

type AppMode = 'product' | 'dev';
type PopoverKey = null | 'switcher' | 'pages' | 'share' | 'versions' | 'diff' | 'comments' | 'server';

interface ProtoItem {
  id: string;
  title: string;
  entry?: string;
  singleFile?: boolean;
  lastModified?: string;
  previewUrl?: string;
  status: 'draft' | 'dirty' | 'synced';
  published: boolean;
  dirty: boolean;
  projectSlug?: string;
  siteUrl?: string;
  activeVersion?: number;
  access?: string;
  expiresAt?: string;
  openCommentsCount?: number;
}

interface RemoteProjectItem {
  projectSlug: string;
  title: string;
  activeVersion?: number;
  access?: string;
  previewUrl?: string;
  versionUrl?: string;
  adminUrl?: string;
  updatedAt?: string;
  folder?: string;
  tags?: string[];
  demandStatus?: string;
  hasSpec?: boolean;
  expiresAt?: string;
}

interface SiteMapPage {
  rel_path: string;
  title?: string;
  h1?: string;
  group?: string;
  is_entry?: boolean;
  page_spec?: { spec_markdown?: string } | null;
}

interface SiteMapData {
  entry_path?: string;
  pages?: SiteMapPage[];
}

interface VersionItem {
  version: number;
  note?: string;
  changelog?: string;
  createdAt?: string;
  previewUrl?: string;
  versionUrl?: string;
}

interface CommentItem {
  id: string;
  author?: string;
  authorRole?: string;
  body?: string;
  pagePath?: string;
  kind?: string;
  category?: string;
  parentId?: string;
  anchorLabel?: string;
  anchorX?: number;
  anchorY?: number;
  persistent?: boolean;
  pinNumber?: number;
  resolved?: boolean;
  createdAt?: string;
}

interface DiffFileItem {
  rel_path: string;
  status: string;
  role?: string;
  unified_diff?: string;
  diff_note?: string;
}

interface VersionDiffData {
  from_version_num?: number;
  to_version_num?: number;
  summary?: { added?: number; modified?: number; removed?: number; unchanged?: number };
  files?: DiffFileItem[];
  comments?: {
    added_specs?: number;
    resolved_specs?: number;
    added_reviews?: number;
    resolved_reviews?: number;
  };
}

interface ActiveDetail {
  projectSlug: string;
  siteUrl?: string;
  activeVersion?: number;
  access?: string;
  expiresAt?: string;
  versions: VersionItem[];
  comments: CommentItem[];
  openCommentsCount: number;
}

interface AppState {
  mode: AppMode;
  modeChosenByUser: boolean;
  connected: boolean;
  remoteHost: string;
  previewOrigin: string;
  prototypes: ProtoItem[];
  activeProtoId: string;
  activeDetail: ActiveDetail | null;

  // Remote (Dev mode) state
  remoteProjects: RemoteProjectItem[];
  remoteFolders: string[];
  remoteQuery: string;
  remoteFolderFilter: string;
  remoteStatusFilter: string;
  remoteLoadingList: boolean;
  activeRemoteProject: RemoteProjectItem | null;
  remoteSiteMap: SiteMapData | null;
  selectedRemotePage: string;
  remoteDiff: VersionDiffData | null;
  remoteDiffBusy: boolean;
  remotePulling: boolean;
  remoteSpecSummary: string;

  openPopover: PopoverKey;
  viewport: 'desktop' | 'mobile';
  previewVersion: number | null;
  previewVersionUrl: string;
  reloadNonce: number;
  refreshing: boolean;
  publishing: boolean;
  publishPct: number;
  hotReloadMsg: string;

  commentFilter: 'open' | 'all';
  commentKindFilter: 'all' | 'spec' | 'review';
  highlightCommentId: string | null;
  replyTargetId: string | null;
  replyDraft: string;

  // Annotation composer draft (PM spec in Product mode / dev question or spec in Dev mode)
  newAnnotKind: 'spec' | 'review';
  newAnnotCategory: string;
  newAnnotLabel: string;
  newAnnotBody: string;
  submittingAnnot: boolean;

  // Share access draft
  accessEnabled: boolean;
  accessPwd: string;
  accessTTL: string;

  // Server connect form
  probeInput: string;
  probeState: 'idle' | 'probing' | 'online' | 'error';
  probeError: string;
  authMode: 'password' | 'token';
  authPwd: string;
  authToken: string;
  authError: string;
  connecting: boolean;
  pendingPublishAfterConnect: boolean;
  disconnectConfirm: boolean;
  deleteConfirm: boolean;

  loading: boolean;
  canMessage: boolean;
  canOpenLinks: boolean;
}

const DEMAND_STATUS_LABEL: Record<string, string> = {
  draft: '草稿',
  review: '评审中',
  approved: '已定稿',
  archived: '已归档',
};

const CATEGORY_LABEL: Record<string, string> = {
  general: '通用',
  business_rule: '业务规则',
  interaction: '交互逻辑',
  api: '接口约束',
  edge_case: '异常态',
  design: '视觉备注',
  question: '研发疑问',
};

const ROLE_LABEL: Record<string, string> = {
  pm: '产品',
  dev: '研发',
  reviewer: '评审',
  ai: 'AI',
};

const ICONS = {
  chevron: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9l6 6 6-6"/></svg>`,
  desktop: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="13" rx="2"/><path d="M8 21h8M12 17v4"/></svg>`,
  mobile: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="6" y="2" width="12" height="20" rx="2.5"/><path d="M11 18h2"/></svg>`,
  reload: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg>`,
  link: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>`,
  history: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l3 2"/></svg>`,
  comment: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>`,
  more: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="5" r="1.4" fill="currentColor"/><circle cx="12" cy="12" r="1.4" fill="currentColor"/><circle cx="12" cy="19" r="1.4" fill="currentColor"/></svg>`,
  check: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6L9 17l-5-5"/></svg>`,
  copy: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`,
  external: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><path d="M15 3h6v6"/><path d="M10 14L21 3"/></svg>`,
  lock: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/></svg>`,
  layers: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/></svg>`,
  diff: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5v14M5 12h14"/><rect x="3" y="3" width="18" height="18" rx="3"/></svg>`,
  download: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>`,
  spark: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l1.9 5.8a2 2 0 0 0 1.3 1.3L21 12l-5.8 1.9a2 2 0 0 0-1.3 1.3L12 21l-1.9-5.8a2 2 0 0 0-1.3-1.3L3 12l5.8-1.9a2 2 0 0 0 1.3-1.3L12 3z"/></svg>`,
};

const app = new App({ name: 'DevSite', version: '2.0.0' }, {});
const root = document.getElementById('app')!;
let toastTimer: number | undefined;
let hrTimer: number | undefined;

const state: AppState = {
  mode: 'product',
  modeChosenByUser: false,
  connected: false,
  remoteHost: '',
  previewOrigin: '',
  prototypes: [],
  activeProtoId: '',
  activeDetail: null,

  remoteProjects: [],
  remoteFolders: [],
  remoteQuery: '',
  remoteFolderFilter: '',
  remoteStatusFilter: '',
  remoteLoadingList: false,
  activeRemoteProject: null,
  remoteSiteMap: null,
  selectedRemotePage: '',
  remoteDiff: null,
  remoteDiffBusy: false,
  remotePulling: false,
  remoteSpecSummary: '',

  openPopover: null,
  viewport: 'desktop',
  previewVersion: null,
  previewVersionUrl: '',
  reloadNonce: 0,
  refreshing: false,
  publishing: false,
  publishPct: 0,
  hotReloadMsg: '',

  commentFilter: 'open',
  commentKindFilter: 'all',
  highlightCommentId: null,
  replyTargetId: null,
  replyDraft: '',

  newAnnotKind: 'review',
  newAnnotCategory: 'question',
  newAnnotLabel: '',
  newAnnotBody: '',
  submittingAnnot: false,

  accessEnabled: false,
  accessPwd: '',
  accessTTL: '7d',
  probeInput: '',
  probeState: 'idle',
  probeError: '',
  authMode: 'password',
  authPwd: '',
  authToken: '',
  authError: '',
  connecting: false,
  pendingPublishAfterConnect: false,
  disconnectConfirm: false,
  deleteConfirm: false,
  loading: true,
  canMessage: false,
  canOpenLinks: true,
};

function esc(val: unknown): string {
  return String(val ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function safeUrl(raw: string | undefined): string {
  if (!raw) return '';
  if (raw.startsWith('/') && !raw.startsWith('//')) return raw;
  try {
    const u = new URL(raw);
    return u.protocol === 'https:' || u.protocol === 'http:' ? u.toString() : '';
  } catch {
    return '';
  }
}

function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url.replace(/^https?:\/\//, '').replace(/\/.*$/, '') || 'devsite';
  }
}

function shortTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const diffMin = Math.floor((Date.now() - d.getTime()) / 60000);
  if (diffMin < 1) return '刚刚';
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr} 小时前`;
  if (diffHr < 48) return '昨天';
  return `${d.getMonth() + 1}-${String(d.getDate()).padStart(2, '0')}`;
}

function demandBadgeHTML(status?: string): string {
  const s = status || 'draft';
  const lbl = DEMAND_STATUS_LABEL[s] || s;
  const cls = s === 'approved' ? 'live' : s === 'review' ? 'dirty' : s === 'archived' ? 'archived' : 'draft';
  return `<span class="badge ${cls}">${esc(lbl)}</span>`;
}

function randomPassword(): string {
  const chars = 'abcdefghjkmnpqrstuvwxyz23456789';
  let out = '';
  const buf = new Uint8Array(8);
  if (crypto && crypto.getRandomValues) crypto.getRandomValues(buf);
  for (let i = 0; i < 8; i++) out += chars[buf[i] % chars.length];
  return out;
}

function currentProto(): ProtoItem | null {
  return state.prototypes.find((p) => p.id === state.activeProtoId) || state.prototypes[0] || null;
}

function activeRemote(): RemoteProjectItem | null {
  return state.activeRemoteProject || state.remoteProjects[0] || null;
}

function activeSlugForMode(): string {
  if (state.mode === 'dev') {
    return state.activeDetail?.projectSlug || activeRemote()?.projectSlug || '';
  }
  return state.activeDetail?.projectSlug || currentProto()?.projectSlug || '';
}

function syncAccessFromDetail() {
  const p = currentProto();
  const access = state.activeDetail?.access || p?.access || 'public';
  state.accessEnabled = access === 'password';
  if (state.accessEnabled && !state.accessPwd) {
    state.accessPwd = randomPassword();
  }
}

function showToast(text: string) {
  let el = document.getElementById('ds-toast');
  if (!el) {
    el = document.createElement('div');
    el.id = 'ds-toast';
    el.className = 'toast';
    el.setAttribute('role', 'status');
    document.body.appendChild(el);
  }
  el.textContent = text;
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => el?.remove(), 2600);
}

async function copyText(text: string, label: string) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
    } else {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
  } catch {
    // ignore clipboard restrictions
  }
  showToast(label);
}

function sendOrCopyPrompt(prompt: string, sentMsg: string, copiedMsg: string) {
  if (state.canMessage) {
    void app.sendMessage({ role: 'user', content: [{ type: 'text', text: prompt }] })
      .then(() => showToast(sentMsg))
      .catch(() => copyText(prompt, copiedMsg));
  } else {
    void copyText(prompt, copiedMsg);
  }
}

function mergeSnapshot(data: Record<string, unknown> | undefined) {
  if (!data) return;
  if (typeof data.connected === 'boolean') state.connected = data.connected;
  else if (typeof data.authenticated === 'boolean') state.connected = data.authenticated;
  if (typeof data.remoteHost === 'string') {
    state.remoteHost = data.remoteHost;
    if (!state.probeInput && data.remoteHost) state.probeInput = data.remoteHost;
  }
  if (typeof data.previewOrigin === 'string') state.previewOrigin = data.previewOrigin;
  if (Array.isArray(data.prototypes)) state.prototypes = data.prototypes as ProtoItem[];
  if (typeof data.activeProtoId === 'string') state.activeProtoId = data.activeProtoId;
  if (Array.isArray(data.remoteProjects)) state.remoteProjects = data.remoteProjects as RemoteProjectItem[];
  if (Array.isArray(data.remoteFolders)) state.remoteFolders = data.remoteFolders as string[];
  if (data.activeProject && typeof data.activeProject === 'object') {
    state.activeRemoteProject = data.activeProject as RemoteProjectItem;
  }
  if (data.siteMap && typeof data.siteMap === 'object') {
    state.remoteSiteMap = data.siteMap as SiteMapData;
  }
  if (data.specBrief && typeof data.specBrief === 'object') {
    const sb = data.specBrief as Record<string, unknown>;
    state.remoteSpecSummary = typeof sb.markdown === 'string' ? sb.markdown : '';
  }
  if (data.diff && typeof data.diff === 'object') {
    state.remoteDiff = data.diff as VersionDiffData;
  }
  if ('activeDetail' in data) {
    state.activeDetail = (data.activeDetail as ActiveDetail) || null;
  }
  if (!state.modeChosenByUser && (data.defaultMode === 'dev' || data.defaultMode === 'product')) {
    state.mode = data.defaultMode;
  }
  state.loading = false;
}

async function callState(section: string, args: Record<string, unknown> = {}) {
  const res = await app.callServerTool({
    name: 'devsite_app_state',
    arguments: { section, ...args },
  });
  const sc = res.structuredContent as Record<string, unknown> | undefined;
  if (res.isError) {
    throw new Error((sc?.message as string) || '加载状态失败');
  }
  mergeSnapshot(sc);
  return sc;
}

async function callAction(action: string, payload: Record<string, unknown> = {}) {
  const res = await app.callServerTool({
    name: 'devsite_app_action',
    arguments: { action, payload },
  });
  const sc = res.structuredContent as Record<string, unknown> | undefined;
  if (res.isError) {
    const msg = (sc?.message as string) || '操作失败，请重试';
    throw new Error(msg);
  }
  mergeSnapshot(sc);
  return sc;
}

async function hydrateBootstrap() {
  try {
    await callState('bootstrap');
    if (state.mode === 'dev' && state.connected && activeRemote()) {
      await selectRemoteProject(activeRemote()!.projectSlug, false);
    }
  } catch {
    state.loading = false;
  }
  render();
}

async function loadRemoteProjects() {
  if (!state.connected) return;
  state.remoteLoadingList = true;
  renderChrome();
  try {
    await callState('remote_projects', {
      query: state.remoteQuery.trim() || undefined,
      folder: state.remoteFolderFilter || undefined,
      status: state.remoteStatusFilter || undefined,
    });
  } catch (err) {
    showToast(err instanceof Error ? err.message : '加载远端项目失败');
  } finally {
    state.remoteLoadingList = false;
    renderChrome();
  }
}

async function selectRemoteProject(slug: string, closePopover = true) {
  if (!slug) return;
  if (closePopover) state.openPopover = null;
  state.selectedRemotePage = '';
  state.previewVersion = null;
  state.previewVersionUrl = '';
  state.remoteDiff = null;
  state.highlightCommentId = null;
  state.replyTargetId = null;
  render();
  try {
    await callAction('select_remote_project', { projectSlug: slug });
    if (state.remoteSiteMap?.entry_path) {
      state.selectedRemotePage = state.remoteSiteMap.entry_path;
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : '加载项目详情失败');
  }
  render();
}

async function loadRemoteDiff() {
  const slug = activeSlugForMode();
  if (!slug || !state.connected) return;
  state.remoteDiffBusy = true;
  renderChrome();
  try {
    const sc = await callState('remote_diff', { projectSlug: slug });
    if (sc && !sc.diff && typeof sc.from_version_num === 'number') {
      state.remoteDiff = sc as unknown as VersionDiffData;
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : '版本对比失败');
  } finally {
    state.remoteDiffBusy = false;
    renderChrome();
  }
}

async function handlePullProject() {
  const slug = activeSlugForMode();
  if (!slug || !state.connected || state.remotePulling) return;
  state.remotePulling = true;
  renderChrome();
  try {
    const sc = await callAction('pull_project', { projectSlug: slug });
    const outDir = String(sc?.out_dir || sc?.outDir || `.devsite-ref/${slug}`);
    showToast(`已拉取到 ${outDir}`);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '拉取失败');
  } finally {
    state.remotePulling = false;
    renderChrome();
  }
}

async function handlePublish() {
  const p = currentProto();
  if (!p) return;
  if (!state.connected) {
    state.pendingPublishAfterConnect = true;
    state.openPopover = 'server';
    state.probeInput = state.probeInput || state.remoteHost || 'http://127.0.0.1:8080';
    state.probeState = 'idle';
    state.probeError = '';
    state.authError = '';
    renderChrome();
    showToast('先输入服务端地址连接，连上后将自动完成发布');
    return;
  }
  if (state.publishing) return;
  state.openPopover = null;
  state.publishing = true;
  state.publishPct = 35;
  state.previewVersion = null;
  state.previewVersionUrl = '';
  renderChrome();

  const timer = window.setTimeout(() => {
    state.publishPct = 78;
    renderChrome();
  }, 240);

  try {
    const sc = await callAction('publish_prototype', { protoId: p.id });
    window.clearTimeout(timer);
    state.publishPct = 100;
    state.publishing = false;
    syncAccessFromDetail();
    state.openPopover = 'share';
    const pr = sc?.publishResult as Record<string, unknown> | undefined;
    const isFirst = Boolean(pr?.isFirstPublish);
    const slug = String(pr?.projectSlug || '');
    const ver = pr?.version || '';
    showToast(isFirst ? `已发布为随机站点 /s/${slug}` : `已更新线上站点至 v${ver}`);
    render();
  } catch (err) {
    window.clearTimeout(timer);
    state.publishing = false;
    state.publishPct = 0;
    renderChrome();
    showToast(err instanceof Error ? err.message : '发布失败');
  }
}

async function handleProbe() {
  const url = state.probeInput.trim();
  if (!url) {
    state.probeState = 'error';
    state.probeError = '请输入服务端地址';
    renderChrome();
    return;
  }
  state.probeState = 'probing';
  state.probeError = '';
  state.authError = '';
  renderChrome();
  try {
    const sc = await callAction('probe_server', { url });
    state.probeState = 'online';
    state.probeInput = String(sc?.baseUrl || url);
    renderChrome();
  } catch (err) {
    state.probeState = 'error';
    state.probeError = err instanceof Error ? err.message : '无法连接该服务';
    renderChrome();
  }
}

async function handleConnect() {
  state.authError = '';
  if (state.authMode === 'password' && !state.authPwd.trim()) {
    state.authError = '请输入管理员密码';
    renderChrome();
    return;
  }
  if (state.authMode === 'token' && !state.authToken.trim()) {
    state.authError = '请输入 API Token';
    renderChrome();
    return;
  }
  state.connecting = true;
  renderChrome();
  try {
    await callAction('connect_server', {
      url: state.probeInput.trim(),
      mode: state.authMode,
      password: state.authMode === 'password' ? state.authPwd : undefined,
      token: state.authMode === 'token' ? state.authToken.trim() : undefined,
    });
    state.connecting = false;
    state.authPwd = '';
    state.authToken = '';
    showToast(`已连接 ${hostOf(state.remoteHost)}`);
    if (state.pendingPublishAfterConnect) {
      state.pendingPublishAfterConnect = false;
      await handlePublish();
    } else {
      state.openPopover = null;
      if (state.mode === 'dev' && activeRemote()) {
        await selectRemoteProject(activeRemote()!.projectSlug, false);
      }
      render();
    }
  } catch (err) {
    state.connecting = false;
    state.authError = err instanceof Error ? err.message : '验证失败';
    renderChrome();
  }
}

async function handleCreateAnnotation() {
  const slug = activeSlugForMode();
  const body = state.newAnnotBody.trim();
  if (!slug) { showToast('未选定项目'); return; }
  if (!body) { showToast('请输入批注内容'); return; }
  state.submittingAnnot = true;
  renderChrome();
  try {
    const pagePath = (state.mode === 'dev' && state.selectedRemotePage)
      ? state.selectedRemotePage
      : (state.remoteSiteMap?.entry_path || 'index.html');
    await callAction('create_annotation', {
      projectSlug: slug,
      pagePath,
      kind: state.newAnnotKind,
      category: state.newAnnotCategory,
      anchorLabel: state.newAnnotLabel.trim() || undefined,
      body,
      authorName: state.mode === 'dev' ? '研发同学' : '产品经理',
      authorRole: state.mode === 'dev' ? 'dev' : 'pm',
      persistent: state.newAnnotKind === 'spec',
    });
    state.newAnnotBody = '';
    state.newAnnotLabel = '';
    await callState('remote_detail', { projectSlug: slug });
    showToast(state.newAnnotKind === 'spec' ? '已添加需求批注' : '已提交研发疑问');
  } catch (err) {
    showToast(err instanceof Error ? err.message : '提交批注失败');
  } finally {
    state.submittingAnnot = false;
    renderChrome();
    renderViewport();
  }
}

async function handleReplySubmit(parentId: string) {
  const slug = activeSlugForMode();
  const body = state.replyDraft.trim();
  if (!slug || !parentId || !body) return;
  try {
    await callAction('reply_comment', {
      projectSlug: slug,
      parentId,
      body,
      authorName: state.mode === 'dev' ? '研发同学' : '产品经理',
      authorRole: state.mode === 'dev' ? 'dev' : 'pm',
    });
    state.replyTargetId = null;
    state.replyDraft = '';
    await callState('remote_detail', { projectSlug: slug });
    showToast('回复已发送');
  } catch (err) {
    showToast(err instanceof Error ? err.message : '回复失败');
  }
  renderChrome();
}

function renderSwitcherPopover(): string {
  if (state.mode === 'dev') {
    const curSlug = activeRemote()?.projectSlug || state.activeDetail?.projectSlug || '';
    const statuses = [
      { k: '', l: '全部' },
      { k: 'draft', l: '草稿' },
      { k: 'review', l: '评审中' },
      { k: 'approved', l: '已定稿' },
    ];
    return `
      <div class="popover left wide" role="dialog" aria-label="切换远端需求项目">
        <div class="pop-head">
          <span>远端需求项目</span>
          <span class="pop-sub">${state.remoteLoadingList ? '加载中…' : `${state.remoteProjects.length} 个`}</span>
        </div>
        <div class="row">
          <input class="input" id="remote-search-input" type="search" placeholder="搜索项目名或 slug…" value="${esc(state.remoteQuery)}" />
          <button class="btn btn-sm" data-act="remote-search" type="button">搜索</button>
        </div>
        ${state.remoteFolders.length ? `
          <div class="row">
            <select class="select" id="remote-folder-select" style="padding:4px 7px;font-size:11.5px">
              <option value="" ${state.remoteFolderFilter === '' ? 'selected' : ''}>全部分组</option>
              ${state.remoteFolders.map((f) => `<option value="${esc(f)}" ${state.remoteFolderFilter === f ? 'selected' : ''}>${esc(f)}</option>`).join('')}
            </select>
          </div>
        ` : ''}
        <div class="filter-pills">
          ${statuses.map((s) => `<button class="f-pill ${state.remoteStatusFilter === s.k ? 'active' : ''}" data-act="remote-status-filter" data-val="${esc(s.k)}" type="button">${esc(s.l)}</button>`).join('')}
        </div>
        <div class="proto-list">
          ${!state.connected
            ? `<div class="msg">请先点击右上角连接 DevSite 服务端。</div>`
            : state.remoteProjects.length
              ? state.remoteProjects.map((item) => `
                  <button class="proto-opt ${curSlug === item.projectSlug ? 'current' : ''}" data-act="pick-remote" data-slug="${esc(item.projectSlug)}" type="button">
                    <div class="proto-opt-top">
                      <span>${esc(item.title || item.projectSlug)}</span>
                      ${demandBadgeHTML(item.demandStatus)}
                    </div>
                    <div class="proto-opt-meta">
                      <span class="row" style="gap:4px">
                        ${item.folder ? `<span class="chip-sm folder">${esc(item.folder)}</span>` : ''}
                        <span class="proto-opt-url">${esc(item.projectSlug)}</span>
                      </span>
                      <span>${item.activeVersion ? `v${item.activeVersion}` : '未发布'}</span>
                    </div>
                  </button>
                `).join('')
              : `<div class="msg">未找到匹配的远端项目。</div>`}
        </div>
      </div>
    `;
  }

  const cur = currentProto();
  return `
    <div class="popover left" role="dialog" aria-label="切换本地原型">
      <div class="pop-head">
        <span>自动发现的本地原型</span>
        <span class="pop-sub">按最近修改排序</span>
      </div>
      <div class="proto-list">
        ${state.prototypes.length ? state.prototypes.map((item) => {
          const badge = !item.published
            ? `<span class="badge draft">未发布</span>`
            : item.dirty
              ? `<span class="badge dirty">待更新</span>`
              : `<span class="badge live">v${item.activeVersion || 1} 已同步</span>`;
          const sub = item.published && item.siteUrl
            ? `<span class="proto-opt-url">${esc(item.siteUrl.replace(/^https?:\/\//, ''))}</span>`
            : `<span>本地草稿 · 点击预览</span>`;
          return `
            <button class="proto-opt ${cur?.id === item.id ? 'current' : ''}" data-act="pick-proto" data-id="${esc(item.id)}" type="button">
              <div class="proto-opt-top"><span>${esc(item.title)}</span>${badge}</div>
              <div class="proto-opt-meta">${sub}<span>${esc(shortTime(item.lastModified))}${item.access === 'password' ? ' · 口令' : ''}</span></div>
            </button>
          `;
        }).join('') : `<div class="msg">暂未发现 HTML 原型，点击下方重新扫描或切换到「远端」模式查看团队原型。</div>`}
      </div>
      <button class="btn btn-sm btn-block" data-act="rescan" type="button">重新扫描工作区</button>
    </div>
  `;
}

function renderPagesPopover(): string {
  const pages = state.remoteSiteMap?.pages || [];
  const comments = state.activeDetail?.comments || [];
  const curPage = state.selectedRemotePage || state.remoteSiteMap?.entry_path || 'index.html';
  return `
    <div class="popover left" role="dialog" aria-label="切换原型页面">
      <div class="pop-head">
        <span>页面目录 (${pages.length})</span>
        <span class="pop-sub">点击切换预览页</span>
      </div>
      <div class="proto-list">
        ${pages.map((pg) => {
          const pinCount = comments.filter((c) => !c.parentId && c.kind === 'spec' && c.pagePath === pg.rel_path).length;
          return `
            <button class="proto-opt ${curPage === pg.rel_path ? 'current' : ''}" data-act="pick-page" data-path="${esc(pg.rel_path)}" type="button">
              <div class="proto-opt-top">
                <span>${esc(pg.title || pg.h1 || pg.rel_path)}</span>
                <span class="row" style="gap:3px">
                  ${pg.is_entry ? `<span class="badge live">入口</span>` : ''}
                  ${pinCount > 0 ? `<span class="badge spec">${pinCount} 需求</span>` : ''}
                </span>
              </div>
              <div class="proto-opt-meta"><span class="proto-opt-url">${esc(pg.rel_path)}</span><span>${esc(pg.group || '')}</span></div>
            </button>
          `;
        }).join('')}
      </div>
    </div>
  `;
}

function renderSharePopover(p: ProtoItem): string {
  const siteUrl = state.activeDetail?.siteUrl || p.siteUrl || '';
  const displayUrl = siteUrl.replace(/^https?:\/\//, '').replace(/\/$/, '');
  const curAccess = state.activeDetail?.access || p.access || 'public';
  const matchedRemote = state.remoteProjects.find((r) => r.projectSlug === (state.activeDetail?.projectSlug || p.projectSlug));

  return `
    <div class="popover right wide" role="dialog" aria-label="分享与访问口令">
      <div class="pop-head">
        <span>分享站点</span>
        <span class="row" style="gap:4px">
          ${matchedRemote?.demandStatus ? demandBadgeHTML(matchedRemote.demandStatus) : ''}
          <span class="badge live">自动随机地址</span>
        </span>
      </div>
      <div class="qr-grid">
        ${siteUrl ? renderQRSVGMarkup(siteUrl, 84) : `<div class="qr-fallback">QR</div>`}
        <div style="min-width:0;display:flex;flex-direction:column;gap:6px;flex:1">
          <div class="url-display">${esc(displayUrl || '生成中…')}</div>
          <div class="pop-sub">手机扫码立即预览 · 避免重名冲突</div>
          <div class="row">
            <button class="btn btn-primary btn-sm" data-act="copy-url" type="button">${ICONS.copy}<span>复制链接</span></button>
            <button class="btn btn-sm" data-act="open-ext" type="button">${ICONS.external}<span>新窗口</span></button>
          </div>
        </div>
      </div>
      <div class="pop-div"></div>
      <div class="row" style="justify-content:space-between">
        <div style="display:flex;align-items:center;gap:6px;font-weight:600;font-size:12.5px">
          ${ICONS.lock}<span>访问口令保护</span>
        </div>
        <button class="switch-btn ${state.accessEnabled ? 'on' : ''}" data-act="toggle-pwd-switch" type="button" role="switch" aria-checked="${state.accessEnabled}" aria-label="切换访问口令保护"></button>
      </div>
      ${state.accessEnabled ? `
        <div class="field">
          <div class="field-lbl">
            <span>访问口令</span>
            <button class="btn-link" data-act="regen-pwd" type="button">换一个</button>
          </div>
          <div class="row">
            <input class="input mono" id="share-pwd-input" type="text" value="${esc(state.accessPwd)}" />
            <button class="btn btn-sm" data-act="copy-pwd" type="button">复制</button>
          </div>
        </div>
        <div class="row" style="justify-content:space-between">
          <span class="pop-sub">有效期</span>
          <select class="select" id="share-ttl-select" style="width:110px;padding:4px 7px;font-size:12px">
            <option value="24h" ${state.accessTTL === '24h' ? 'selected' : ''}>24小时</option>
            <option value="7d" ${state.accessTTL === '7d' ? 'selected' : ''}>7天</option>
            <option value="30d" ${state.accessTTL === '30d' ? 'selected' : ''}>30天</option>
            <option value="never" ${state.accessTTL === 'never' ? 'selected' : ''}>永久有效</option>
          </select>
        </div>
        <div class="row">
          <button class="btn btn-primary btn-sm" style="flex:1" data-act="save-access" type="button">保存口令设置</button>
          <button class="btn btn-sm" data-act="copy-url-pwd" type="button">复制链接 + 口令</button>
        </div>
      ` : `
        <div class="pop-sub">当前任何拿到随机链接的人均可直接访问。</div>
        ${curAccess === 'password' ? `<button class="btn btn-primary btn-sm btn-block" data-act="save-access" type="button">确认关闭口令保护</button>` : ''}
      `}
    </div>
  `;
}

function renderVersionsPopover(p: ProtoItem): string {
  const versions = state.activeDetail?.versions || [];
  const activeVer = state.activeDetail?.activeVersion || p.activeVersion || 0;
  return `
    <div class="popover right" role="dialog" aria-label="版本历史">
      <div class="pop-head">
        <span>版本历史</span>
        <span class="pop-sub">点击可在左侧预览历史版</span>
      </div>
      <div class="ver-list">
        ${versions.length ? versions.map((v) => {
          const isCur = v.version === activeVer;
          const isPv = state.previewVersion === v.version;
          return `
            <div class="ver-item ${isPv ? 'previewing' : isCur ? 'current' : ''}" data-act="preview-ver" data-ver="${v.version}" data-url="${esc(v.previewUrl || '')}">
              <div class="ver-top">
                <strong style="font-size:12.5px">v${v.version}</strong>
                ${isCur ? `<span class="badge live">当前线上</span>` : ''}
                ${isPv ? `<span class="badge dirty">预览中</span>` : ''}
                <span class="spacer"></span>
                ${!isCur ? `<button class="btn btn-sm" data-act="rollback-ver" data-ver="${v.version}" type="button">回滚</button>` : `<span class="pop-sub">${esc(shortTime(v.createdAt))}</span>`}
              </div>
              <div style="font-size:12px;color:var(--ink-secondary)">${esc(v.changelog || v.note || '无版本说明')}</div>
              ${!isCur ? `<div class="pop-sub">${esc(shortTime(v.createdAt))}</div>` : ''}
            </div>
          `;
        }).join('') : `<div class="msg">暂无版本记录。</div>`}
      </div>
    </div>
  `;
}

function renderDiffPopover(): string {
  const diff = state.remoteDiff;
  const changed = (diff?.files || []).filter((f) => f.status !== 'unchanged');
  const sum = diff?.summary || {};
  const cs = diff?.comments || {};
  return `
    <div class="popover right xl" role="dialog" aria-label="版本变更对比">
      <div class="pop-head">
        <span>${diff ? `版本变更 v${diff.from_version_num ?? 0} → v${diff.to_version_num ?? 0}` : '版本变更对比'}</span>
        <div class="row" style="gap:4px">
          <button class="btn btn-sm" data-act="refresh-diff" type="button" ${state.remoteDiffBusy ? 'disabled' : ''}>刷新</button>
          ${diff ? `<button class="btn btn-primary btn-sm" data-act="send-diff-ai" type="button">${state.canMessage ? '发给 AI 对比' : '复制对比提示'}</button>` : ''}
        </div>
      </div>
      ${state.remoteDiffBusy ? `<div class="msg">正在计算版本差异…</div>` : !diff ? `<div class="msg">暂无对比数据。</div>` : `
        <div class="row-wrap">
          <span class="badge live">新增 ${sum.added ?? 0}</span>
          <span class="badge dirty">修改 ${sum.modified ?? 0}</span>
          <span class="badge archived">删除 ${sum.removed ?? 0}</span>
          ${(cs.added_specs || cs.resolved_specs || cs.added_reviews || cs.resolved_reviews)
            ? `<span class="chip-sm">批注 +${(cs.added_specs ?? 0) + (cs.added_reviews ?? 0)} / 解${(cs.resolved_specs ?? 0) + (cs.resolved_reviews ?? 0)}</span>`
            : ''}
        </div>
        <div class="diff-list">
          ${changed.length ? changed.slice(0, 10).map((f) => `
            <div class="diff-file">
              <div class="diff-file-head">
                <span class="badge ${f.status === 'added' ? 'live' : f.status === 'removed' ? 'archived' : 'dirty'}">${f.status === 'added' ? '+' : f.status === 'removed' ? '-' : '~'}</span>
                <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(f.rel_path)}</span>
              </div>
              ${f.unified_diff ? `<div class="diff-code">${f.unified_diff.split('\n').slice(0, 40).map((ln) => {
                const cls = ln.startsWith('+') && !ln.startsWith('+++') ? 'add' : ln.startsWith('-') && !ln.startsWith('---') ? 'del' : ln.startsWith('@@') ? 'hunk' : '';
                return `<div class="diff-ln ${cls}">${esc(ln || ' ')}</div>`;
              }).join('')}</div>` : f.diff_note ? `<div class="pop-sub" style="padding:5px 8px">${esc(f.diff_note)}</div>` : ''}
            </div>
          `).join('') : `<div class="msg">与上一版本无文件变更。</div>`}
        </div>
      `}
    </div>
  `;
}

function renderCommentsPopover(): string {
  const isDev = state.mode === 'dev';
  const allComments = state.activeDetail?.comments || [];
  const repliesByParent = new Map<string, CommentItem[]>();
  const topLevel: CommentItem[] = [];
  for (const c of allComments) {
    if (c.parentId) {
      const arr = repliesByParent.get(c.parentId) || [];
      arr.push(c);
      repliesByParent.set(c.parentId, arr);
    } else {
      topLevel.push(c);
    }
  }
  const openCount = topLevel.filter((c) => !c.resolved).length;
  const list = topLevel.filter((c) => {
    if (state.commentFilter === 'open' && c.resolved) return false;
    if (state.commentKindFilter !== 'all' && (c.kind || 'review') !== state.commentKindFilter) return false;
    return true;
  });

  const composer = `
    <div class="composer-box">
      <div class="row" style="justify-content:space-between">
        <strong style="font-size:11.5px">${isDev ? '提交研发疑问 / 批注' : '添加需求批注 (spec)'}</strong>
        <select class="select" id="new-annot-kind" style="width:118px;padding:2px 6px;font-size:11px">
          <option value="spec" ${state.newAnnotKind === 'spec' ? 'selected' : ''}>需求说明 (spec)</option>
          <option value="review" ${state.newAnnotKind === 'review' ? 'selected' : ''}>讨论/疑问 (review)</option>
        </select>
      </div>
      <div class="row">
        <select class="select" id="new-annot-cat" style="width:105px;padding:4px 6px;font-size:11.5px">
          ${Object.entries(CATEGORY_LABEL).map(([k, l]) => `<option value="${k}" ${state.newAnnotCategory === k ? 'selected' : ''}>${esc(l)}</option>`).join('')}
        </select>
        <input class="input" id="new-annot-label" type="text" placeholder="目标元素（可选）" value="${esc(state.newAnnotLabel)}" style="padding:4px 7px;font-size:11.5px" />
      </div>
      <textarea class="textarea" id="new-annot-body" placeholder="${isDev ? '描述接口疑问、边界条件或确认项…' : '描述该区域的业务规则、交互逻辑或异常态…'}">${esc(state.newAnnotBody)}</textarea>
      <div class="row" style="justify-content:flex-end">
        <button class="btn btn-primary btn-sm" data-act="submit-annot" type="button" ${state.submittingAnnot ? 'disabled' : ''}>${state.submittingAnnot ? '提交中…' : '提交批注'}</button>
      </div>
    </div>
  `;

  return `
    <div class="popover right xl" role="dialog" aria-label="${isDev ? '需求批注与研发疑问' : '访客批注'}">
      <div class="pop-head">
        <span>${isDev ? '需求批注与研发疑问' : '访客批注'}</span>
        <div class="seg" role="group" aria-label="批注筛选">
          <button class="${state.commentFilter === 'open' ? 'active' : ''}" data-act="cmt-filter" data-val="open" type="button">待处理 (${openCount})</button>
          <button class="${state.commentFilter === 'all' ? 'active' : ''}" data-act="cmt-filter" data-val="all" type="button">全部 (${topLevel.length})</button>
        </div>
      </div>
      <div class="filter-pills">
        <button class="f-pill ${state.commentKindFilter === 'all' ? 'active' : ''}" data-act="cmt-kind" data-val="all" type="button">全部</button>
        <button class="f-pill ${state.commentKindFilter === 'spec' ? 'active' : ''}" data-act="cmt-kind" data-val="spec" type="button">需求说明 (spec)</button>
        <button class="f-pill ${state.commentKindFilter === 'review' ? 'active' : ''}" data-act="cmt-kind" data-val="review" type="button">讨论 (review)</button>
      </div>
      <div class="cmt-list">
        ${list.length ? list.map((c) => {
          const isSpec = c.kind === 'spec';
          const num = c.pinNumber || (topLevel.indexOf(c) + 1);
          const replies = repliesByParent.get(c.id) || [];
          return `
            <div class="cmt-item ${isSpec ? 'spec' : 'review'} ${state.highlightCommentId === c.id ? 'highlight' : ''}">
              <div class="cmt-head">
                <span class="cmt-num ${c.resolved ? 'resolved' : isSpec ? 'spec' : ''}">${num}</span>
                <strong style="color:var(--ink)">${esc(c.author || '访客')}</strong>
                ${c.authorRole ? `<span>(${esc(ROLE_LABEL[c.authorRole] || c.authorRole)})</span>` : ''}
                <span class="badge ${isSpec ? 'spec' : 'review'}">${isSpec ? '需求' : '讨论'}</span>
                <span class="spacer"></span>
                <span>${esc(shortTime(c.createdAt))}</span>
              </div>
              <div class="row-wrap" style="gap:4px">
                ${c.category ? `<span class="chip-sm">${esc(CATEGORY_LABEL[c.category] || c.category)}</span>` : ''}
                ${c.anchorLabel ? `<span class="chip-sm folder">${esc(c.anchorLabel)}</span>` : ''}
                ${c.pagePath ? `<span class="chip-sm">${esc(c.pagePath)}</span>` : ''}
              </div>
              <div style="font-size:12px;color:var(--ink);white-space:pre-wrap;word-break:break-word">${esc(c.body || '')}</div>
              ${replies.length ? `
                <div class="cmt-replies">
                  ${replies.map((r) => `
                    <div class="cmt-reply">
                      <span style="font-weight:600">${esc(r.author || '访客')}</span>
                      <span class="pop-sub"> · ${esc(shortTime(r.createdAt))}</span>
                      <div style="white-space:pre-wrap;word-break:break-word">${esc(r.body || '')}</div>
                    </div>
                  `).join('')}
                </div>
              ` : ''}
              ${state.replyTargetId === c.id ? `
                <div class="row">
                  <input class="input" id="reply-draft-input" type="text" placeholder="输入回复…" value="${esc(state.replyDraft)}" style="padding:4px 7px;font-size:11.5px" />
                  <button class="btn btn-primary btn-sm" data-act="submit-reply" data-cid="${esc(c.id)}" type="button">发送</button>
                  <button class="btn btn-sm" data-act="cancel-reply" type="button">取消</button>
                </div>
              ` : ''}
              <div class="row-wrap">
                <button class="btn btn-sm" data-act="open-reply" data-cid="${esc(c.id)}" type="button">回复${replies.length ? ` (${replies.length})` : ''}</button>
                <button class="btn btn-sm" data-act="toggle-cmt" data-cid="${esc(c.id)}" data-resolved="${c.resolved ? '1' : '0'}" type="button">${c.resolved ? '重新打开' : '标为已解决'}</button>
                <button class="btn btn-primary btn-sm" data-act="send-cmt-ai" data-cid="${esc(c.id)}" type="button">${state.canMessage ? (isDev ? '发给 AI 分析' : '发给 AI 修改') : '复制提示'}</button>
              </div>
            </div>
          `;
        }).join('') : `<div class="msg">当前筛选下暂无批注。</div>`}
      </div>
      ${composer}
    </div>
  `;
}

function renderServerPopover(p: ProtoItem | null): string {
  if (!state.connected) {
    const probing = state.probeState === 'probing';
    const online = state.probeState === 'online';
    return `
      <div class="popover right wide" role="dialog" aria-label="连接 DevSite 服务端">
        <div class="pop-head">
          <span>连接 DevSite 服务端</span>
          ${state.pendingPublishAfterConnect ? `<span class="badge dirty">连接后自动发布</span>` : ''}
        </div>
        <div class="field">
          <label class="field-lbl" for="srv-url-input">服务端地址</label>
          <div class="row">
            <input class="input mono" id="srv-url-input" type="text" placeholder="https://proto.example.com" value="${esc(state.probeInput)}" ${probing ? 'disabled' : ''} />
            <button class="btn ${online ? '' : 'btn-primary'}" data-act="probe-srv" type="button" ${probing ? 'disabled' : ''}>${probing ? '检测中' : '检测'}</button>
          </div>
        </div>
        ${state.probeState === 'error' ? `<div class="msg err">${esc(state.probeError)}</div>` : ''}
        ${online ? `
          <div class="msg ok">服务在线 · ${esc(hostOf(state.probeInput))}</div>
          <div class="field">
            <div class="field-lbl">
              <span>${state.authMode === 'password' ? '管理员密码' : 'API Token'}</span>
              <button class="btn-link" data-act="toggle-auth-mode" type="button">${state.authMode === 'password' ? '改用已有 Token' : '改用管理员密码'}</button>
            </div>
            ${state.authMode === 'password'
              ? `<input class="input" id="srv-pwd-input" type="password" placeholder="输入管理员密码" value="${esc(state.authPwd)}" />`
              : `<input class="input mono" id="srv-tok-input" type="password" placeholder="dsk_xxxxxxxx" value="${esc(state.authToken)}" />`}
            <span class="pop-sub">仅需验证一次，插件会自动签发并记住凭证（绝不进入对话上下文）。</span>
          </div>
          ${state.authError ? `<div class="msg err">${esc(state.authError)}</div>` : ''}
          <button class="btn btn-primary btn-block" data-act="submit-auth" type="button" ${state.connecting ? 'disabled' : ''}>${state.connecting ? '正在连接…' : (state.pendingPublishAfterConnect ? '连接并立即发布' : '连接')}</button>
        ` : ''}
      </div>
    `;
  }

  const r = state.mode === 'dev' ? activeRemote() : null;
  return `
    <div class="popover right" role="dialog" aria-label="服务端与站点设置">
      <div class="pop-head">
        <span>${esc(hostOf(state.remoteHost))}</span>
        <span class="badge live">已连接</span>
      </div>
      ${state.mode === 'dev' && r ? `
        <div class="field">
          <div class="field-lbl"><span>当前项目</span><span class="pop-sub">${esc(r.projectSlug)}</span></div>
          <div class="row">
            <button class="btn btn-sm" style="flex:1" data-act="open-remote-ext" type="button">${ICONS.external}<span>浏览器打开交付视图</span></button>
            <button class="btn btn-sm" data-act="send-spec-ai" type="button">${state.canMessage ? 'AI 分析' : '复制指令'}</button>
          </div>
        </div>
        <div class="pop-div"></div>
      ` : `<div class="pop-sub">已自动记住本地凭证，下次打开免登直连。</div>`}
      <div class="row-wrap">
        <button class="btn btn-sm" data-act="switch-srv" type="button">切换服务端</button>
        ${state.disconnectConfirm ? `
          <button class="btn btn-danger btn-sm" data-act="confirm-disconnect" type="button">确认断开</button>
          <button class="btn btn-sm" data-act="cancel-disconnect" type="button">取消</button>
        ` : `<button class="btn btn-danger-ghost btn-sm" data-act="ask-disconnect" type="button">断开连接</button>`}
      </div>
      ${state.mode === 'product' && p?.published ? `
        <div class="pop-div"></div>
        <div class="field">
          <div class="field-lbl"><span>当前站点管理</span><span class="pop-sub">${esc(p.title)}</span></div>
          ${state.deleteConfirm ? `
            <div class="msg err" style="display:flex;flex-direction:column;gap:7px">
              <span>下线后随机链接将立即失效，本地原型仍会保留。</span>
              <div class="row">
                <button class="btn btn-danger btn-sm" data-act="confirm-delete" type="button">确认下线删除</button>
                <button class="btn btn-sm" data-act="cancel-delete" type="button">取消</button>
              </div>
            </div>
          ` : `<button class="btn btn-danger-ghost btn-sm" style="justify-content:flex-start" data-act="ask-delete" type="button">下线并删除此站点</button>`}
        </div>
      ` : ''}
    </div>
  `;
}

function renderChrome() {
  const wrap = document.getElementById('chrome-wrap');
  if (!wrap) return;
  const p = currentProto();
  const r = activeRemote();
  const isDev = state.mode === 'dev';
  const dotClass = isDev
    ? (r?.demandStatus === 'approved' ? 'live' : r?.demandStatus === 'review' ? 'dirty' : '')
    : (!p ? '' : !p.published ? '' : p.dirty ? 'dirty' : 'live');
  const switcherLabel = isDev ? (r?.title || r?.projectSlug || '选择远端项目') : (p?.title || '未发现原型');
  const allCmts = state.activeDetail?.comments || [];
  const openCmts = allCmts.filter((c) => !c.parentId && !c.resolved).length;
  const pageCount = state.remoteSiteMap?.pages?.length || 0;

  let primaryHTML = '';
  if (!isDev) {
    if (!p) {
      primaryHTML = `<button class="tb-btn" data-act="rescan" type="button">重新扫描</button>`;
    } else if (state.publishing) {
      primaryHTML = `<button class="btn-pub" disabled type="button">${p.published ? '更新中…' : '发布中…'}</button>`;
    } else if (!p.published) {
      primaryHTML = `<button class="btn-pub" data-act="publish" type="button">发布为站点</button>`;
    } else if (p.dirty) {
      primaryHTML = `<button class="btn-pub" data-act="publish" type="button"><span class="dirty-pip"></span>更新站点</button>`;
    } else {
      primaryHTML = `<button class="btn-synced" data-act="toggle-pop" data-pop="share" type="button">${ICONS.check}<span>已同步 v${p.activeVersion || 1}</span></button>`;
    }
  }

  let popHTML = '';
  if (state.openPopover === 'switcher') popHTML = renderSwitcherPopover();
  else if (state.openPopover === 'pages' && isDev && pageCount > 1) popHTML = renderPagesPopover();
  else if (state.openPopover === 'share' && !isDev && p?.published) popHTML = renderSharePopover(p);
  else if (state.openPopover === 'versions' && !isDev && p?.published) popHTML = renderVersionsPopover(p);
  else if (state.openPopover === 'diff' && isDev && r) popHTML = renderDiffPopover();
  else if (state.openPopover === 'comments' && (isDev ? Boolean(r) : Boolean(p?.published))) popHTML = renderCommentsPopover();
  else if (state.openPopover === 'server') popHTML = renderServerPopover(p);

  const modePill = `
    <div class="mode-pill" role="tablist" aria-label="工作模式">
      <button class="mode-btn ${!isDev ? 'active' : ''}" data-act="set-mode" data-mode="product" type="button" role="tab" aria-selected="${!isDev}">本地</button>
      <button class="mode-btn ${isDev ? 'active' : ''}" data-act="set-mode" data-mode="dev" type="button" role="tab" aria-selected="${isDev}">远端</button>
    </div>
  `;

  wrap.innerHTML = `
    <div class="browser-bar">
      <div class="bar-left">
        ${modePill}
        <button class="switcher-btn" data-act="toggle-pop" data-pop="switcher" type="button" aria-expanded="${state.openPopover === 'switcher'}" title="${isDev ? '切换远端需求项目' : '切换自动发现的本地原型'}">
          <span class="s-dot ${dotClass}"></span>
          <span class="switcher-title">${esc(switcherLabel)}</span>
          ${ICONS.chevron}
        </button>
        ${isDev && pageCount > 1 ? `
          <button class="tb-btn" data-act="toggle-pop" data-pop="pages" type="button" aria-expanded="${state.openPopover === 'pages'}" title="切换页面">
            ${ICONS.layers}<span class="tb-dev-text">${pageCount}</span>
          </button>
        ` : ''}
        <button class="tb-btn ${state.viewport === 'mobile' ? 'active' : ''}" data-act="toggle-vp" type="button" title="切换桌面 / 手机视口" aria-label="切换桌面或手机视口">
          ${state.viewport === 'mobile' ? ICONS.mobile : ICONS.desktop}
        </button>
        <button class="tb-btn btn-reload ${state.refreshing ? 'spinning' : ''}" data-act="reload" type="button" title="刷新预览" aria-label="刷新预览">
          ${ICONS.reload}
        </button>
      </div>
      <div class="bar-right">
        ${isDev ? `
          ${r ? `
            ${state.canMessage ? `
              <button class="btn-pub" data-act="send-spec-ai" type="button" title="发给 Antigravity AI 分析当前需求与原型">
                ${ICONS.spark}<span class="tb-dev-text">分析需求</span>
              </button>
            ` : ''}
            <button class="tb-btn" data-act="toggle-pop" data-pop="diff" type="button" aria-expanded="${state.openPopover === 'diff'}" title="对比版本变更">
              ${ICONS.diff}<span class="tb-text">Diff</span>
            </button>
            <button class="tb-btn" data-act="pull-remote" type="button" ${state.remotePulling ? 'disabled' : ''} title="拉取原型与 SPECS.md 到本地">
              ${ICONS.download}<span class="tb-text">${state.remotePulling ? '拉取中' : '拉取'}</span>
            </button>
            <button class="tb-btn" data-act="toggle-pop" data-pop="comments" type="button" aria-expanded="${state.openPopover === 'comments'}" title="需求批注与研发疑问">
              ${ICONS.comment}${openCmts > 0 ? `<span class="tb-count">${openCmts}</span>` : `<span class="tb-text">批注</span>`}
            </button>
          ` : ''}
        ` : `
          ${primaryHTML}
          ${p?.published ? `
            <div class="bar-sep"></div>
            <button class="tb-btn" data-act="toggle-pop" data-pop="share" type="button" aria-expanded="${state.openPopover === 'share'}" title="分享链接与口令" aria-label="分享链接与口令">
              ${ICONS.link}<span class="tb-text">分享</span>
            </button>
            <button class="tb-btn" data-act="toggle-pop" data-pop="versions" type="button" aria-expanded="${state.openPopover === 'versions'}" title="版本历史" aria-label="版本历史">
              ${ICONS.history}<span class="tb-ver-label">v${p.activeVersion || 1}</span>
            </button>
            <button class="tb-btn" data-act="toggle-pop" data-pop="comments" type="button" aria-expanded="${state.openPopover === 'comments'}" title="访客批注" aria-label="访客批注">
              ${ICONS.comment}${openCmts > 0 ? `<span class="tb-count">${openCmts}</span>` : `<span class="tb-text">批注</span>`}
            </button>
          ` : ''}
        `}
        <button class="tb-btn" data-act="toggle-pop" data-pop="server" type="button" aria-expanded="${state.openPopover === 'server'}" title="${state.connected ? `已连接 ${hostOf(state.remoteHost)}` : '未连接 DevSite 服务端'}" aria-label="服务端与更多设置">
          <span class="s-dot ${state.connected ? 'live' : 'err'}"></span>
          ${ICONS.more}
        </button>
      </div>
      <div class="bar-progress ${state.publishing ? 'active' : ''}" style="width:${state.publishPct}%"></div>
    </div>
    ${popHTML}
  `;
}

function buildRemoteExternalUrl(r: RemoteProjectItem): string {
  return safeUrl(
    state.activeDetail?.siteUrl
      || r.previewUrl
      || (state.remoteHost ? `${state.remoteHost}/s/${encodeURIComponent(r.projectSlug)}/` : ''),
  );
}

function buildRemotePreviewUrl(r: RemoteProjectItem): string {
  const ver = state.activeDetail?.activeVersion || r.activeVersion || 0;
  const page = state.selectedRemotePage
    && state.selectedRemotePage !== (state.remoteSiteMap?.entry_path || 'index.html')
    ? state.selectedRemotePage.replace(/^\/+/, '')
    : '';
  if (state.previewOrigin && ver > 0) {
    const origin = state.previewOrigin.replace(/\/+$/, '');
    const slug = encodeURIComponent(r.projectSlug);
    return safeUrl(`${origin}/remote-version/${slug}/${ver}/${page}`);
  }
  return buildRemoteExternalUrl(r);
}

function renderViewport() {
  const frame = document.getElementById('viewport-frame');
  if (!frame) return;

  if (state.loading) {
    frame.innerHTML = `<div class="empty-stage"><p>正在初始化 DevSite…</p></div>`;
    return;
  }

  let baseSrc = '';
  let showHistory = false;
  let activeVer = 0;

  if (state.mode === 'dev') {
    const r = activeRemote();
    if (!state.connected) {
      frame.innerHTML = `
        <div class="empty-stage">
          <h2>未连接 DevSite 服务端</h2>
          <p>点击右上角连接服务端后，即可浏览远端需求原型、查看双轨批注与版本 Diff，并一键发给 Antigravity AI 分析。</p>
          <button class="btn btn-primary btn-sm" data-act="open-server" type="button">连接服务端</button>
        </div>
      `;
      return;
    }
    if (!r) {
      frame.innerHTML = `
        <div class="empty-stage">
          <h2>暂无远端需求项目</h2>
          <p>远端服务还没有已发布的原型项目，或尝试清空筛选条件。</p>
          <button class="btn btn-primary btn-sm" data-act="refresh-remote" type="button">刷新列表</button>
        </div>
      `;
      return;
    }
    baseSrc = buildRemotePreviewUrl(r);
    activeVer = state.activeDetail?.activeVersion || r.activeVersion || 0;
  } else {
    const p = currentProto();
    if (!p || !p.previewUrl) {
      frame.innerHTML = `
        <div class="empty-stage">
          <h2>暂未发现本地 HTML 原型</h2>
          <p>在当前工作区创建或生成 HTML 原型页面后，插件会自动发现并实时预览；若是研发代码仓库，可切换到「远端」模式查看需求。</p>
          <div class="row">
            <button class="btn btn-primary btn-sm" data-act="rescan" type="button">重新扫描工作区</button>
            <button class="btn btn-sm" data-act="set-mode" data-mode="dev" type="button">查看远端需求</button>
          </div>
        </div>
      `;
      return;
    }
    baseSrc = state.previewVersion !== null && state.previewVersionUrl
      ? state.previewVersionUrl
      : p.previewUrl;
    showHistory = p.published && state.previewVersion !== null;
    activeVer = state.activeDetail?.activeVersion || p.activeVersion || 0;
  }

  const safeBase = safeUrl(baseSrc);
  const src = safeBase ? `${safeBase}${safeBase.includes('?') ? '&' : '?'}_r=${state.reloadNonce}` : '';

  const comments = (state.activeDetail?.comments || []).filter((c) => !c.parentId);
  const pinsHTML = state.openPopover === 'comments' && comments.length
    ? `<div class="pin-layer">${comments.map((c, idx) => {
        if (typeof c.anchorX !== 'number' || typeof c.anchorY !== 'number') return '';
        const left = c.anchorX <= 1 ? c.anchorX * 100 : c.anchorX;
        const top = c.anchorY <= 1 ? c.anchorY * 100 : c.anchorY;
        const isSpec = c.kind === 'spec';
        return `<button class="pin ${c.resolved ? 'resolved' : ''} ${state.highlightCommentId === c.id ? 'active' : ''}"
          style="left:${left}%;top:${top}%;${isSpec && !c.resolved ? 'background:#4f46e5' : ''}" data-act="click-pin" data-cid="${esc(c.id)}"
          title="${esc(c.author || '访客')}: ${esc(c.body || '')}" type="button">${c.pinNumber || (idx + 1)}</button>`;
      }).join('')}</div>`
    : '';

  const existingIframe = frame.querySelector('iframe.preview-iframe') as HTMLIFrameElement | null;
  const existingHistory = frame.querySelector('.history-strip');
  const stage = frame.querySelector('.vp-stage');
  if (existingIframe && existingIframe.dataset.src === src && Boolean(existingHistory) === showHistory && stage) {
    stage.classList.toggle('mobile', state.viewport === 'mobile');
    const oldPins = frame.querySelector('.pin-layer');
    if (oldPins) oldPins.remove();
    const oldHr = frame.querySelector('.hr-toast');
    if (oldHr) oldHr.remove();
    const wrap = frame.querySelector('.iframe-wrap');
    if (wrap) {
      if (state.hotReloadMsg) {
        wrap.insertAdjacentHTML('beforeend', `<div class="hr-toast" role="status"><i></i><span>${esc(state.hotReloadMsg)}</span></div>`);
      }
      if (pinsHTML) wrap.insertAdjacentHTML('beforeend', pinsHTML);
    }
    return;
  }

  frame.innerHTML = `
    ${showHistory ? `
      <div class="history-strip" role="status">
        <span>正在预览历史版本 v${state.previewVersion}</span>
        <div class="row">
          <button class="btn btn-sm" data-act="exit-ver-pv" type="button">返回本地最新</button>
          ${state.previewVersion !== activeVer ? `<button class="btn btn-primary btn-sm" data-act="rollback-ver" data-ver="${state.previewVersion}" type="button">回滚为线上当前版</button>` : ''}
        </div>
      </div>
    ` : ''}
    <div class="vp-stage ${state.viewport === 'mobile' ? 'mobile' : ''}">
      <div class="iframe-wrap">
        <iframe class="preview-iframe" data-src="${esc(src)}" src="${esc(src)}" title="原型实时预览" sandbox="allow-scripts allow-forms allow-same-origin allow-popups"></iframe>
        ${state.hotReloadMsg ? `<div class="hr-toast" role="status"><i></i><span>${esc(state.hotReloadMsg)}</span></div>` : ''}
        ${pinsHTML}
      </div>
    </div>
  `;
}

function render() {
  if (!document.getElementById('chrome-wrap')) {
    root.innerHTML = `<div class="chrome-wrap" id="chrome-wrap"></div><div class="viewport-frame" id="viewport-frame"></div>`;
  }
  renderChrome();
  renderViewport();
}

function bindEvents() {
  root.addEventListener('click', (e) => {
    const target = e.target as HTMLElement;
    const btn = target.closest('[data-act]') as HTMLElement | null;
    if (!btn) {
      if (state.openPopover && !target.closest('.popover')) {
        state.openPopover = null;
        state.disconnectConfirm = false;
        state.deleteConfirm = false;
        renderChrome();
        renderViewport();
      }
      return;
    }

    const act = btn.dataset.act || '';
    const p = currentProto();
    const r = activeRemote();

    switch (act) {
      case 'set-mode': {
        const m = (btn.dataset.mode as AppMode) || 'product';
        state.mode = m;
        state.modeChosenByUser = true;
        state.openPopover = null;
        state.previewVersion = null;
        state.previewVersionUrl = '';
        state.highlightCommentId = null;
        state.replyTargetId = null;
        if (m === 'dev') {
          state.newAnnotKind = 'review';
          state.newAnnotCategory = 'question';
          if (state.connected && activeRemote()) {
            void selectRemoteProject(activeRemote()!.projectSlug, false);
          } else {
            render();
          }
        } else {
          state.newAnnotKind = 'spec';
          state.newAnnotCategory = 'business_rule';
          render();
        }
        break;
      }
      case 'open-server':
        state.openPopover = 'server';
        renderChrome();
        break;
      case 'toggle-pop': {
        const pop = (btn.dataset.pop as PopoverKey) || null;
        state.openPopover = state.openPopover === pop ? null : pop;
        state.disconnectConfirm = false;
        state.deleteConfirm = false;
        if (state.openPopover === 'share') syncAccessFromDetail();
        if (state.openPopover === 'diff' && state.mode === 'dev' && !state.remoteDiff) {
          void loadRemoteDiff();
        }
        renderChrome();
        renderViewport();
        break;
      }
      case 'pick-proto': {
        const pid = btn.dataset.id || '';
        state.openPopover = null;
        state.previewVersion = null;
        state.previewVersionUrl = '';
        state.highlightCommentId = null;
        state.deleteConfirm = false;
        state.activeProtoId = pid;
        render();
        void callAction('select_prototype', { protoId: pid }).then(() => render()).catch(() => {});
        break;
      }
      case 'pick-remote': {
        const slug = btn.dataset.slug || '';
        void selectRemoteProject(slug, true);
        break;
      }
      case 'pick-page': {
        state.selectedRemotePage = btn.dataset.path || '';
        state.openPopover = null;
        render();
        break;
      }
      case 'remote-search':
        void loadRemoteProjects();
        break;
      case 'refresh-remote':
        void loadRemoteProjects();
        break;
      case 'remote-status-filter':
        state.remoteStatusFilter = btn.dataset.val || '';
        void loadRemoteProjects();
        break;
      case 'refresh-diff':
        void loadRemoteDiff();
        break;
      case 'pull-remote':
        void handlePullProject();
        break;
      case 'send-spec-ai': {
        const slug = activeSlugForMode();
        if (!slug) break;
        const page = state.selectedRemotePage || state.remoteSiteMap?.entry_path || 'index.html';
        const prompt = `请调用 devsite_get_spec(projectSlug="${slug}") 读取「${r?.title || slug}」的完整需求 PRD 与 spec 批注，再调用 devsite_read_page(projectSlug="${slug}", pagePath="${page}") 查看当前页面结构，帮我梳理实现方案与边界条件。`;
        sendOrCopyPrompt(prompt, '已发给 AI 分析需求', '已复制分析指令，可直接粘贴给 AI');
        break;
      }
      case 'send-diff-ai': {
        const slug = activeSlugForMode();
        if (!slug) break;
        const prompt = `请调用 devsite_diff_versions(projectSlug="${slug}") 对比最新版本变更及新增/解决的需求批注，帮我列出需要同步修改的前后端代码。`;
        sendOrCopyPrompt(prompt, '已发给 AI 对比版本变更', '已复制对比指令，可直接粘贴给 AI');
        break;
      }
      case 'open-remote-ext': {
        const url = r ? buildRemoteExternalUrl(r) : '';
        if (url && state.canOpenLinks) {
          void app.openLink({ url });
        } else if (url) {
          void copyText(url, '已复制链接');
        }
        break;
      }
      case 'rescan':
        state.refreshing = true;
        renderChrome();
        void callAction('refresh_prototypes')
          .then(() => showToast('已完成工作区扫描'))
          .catch((err) => showToast(err instanceof Error ? err.message : '扫描失败'))
          .finally(() => {
            state.refreshing = false;
            render();
          });
        break;
      case 'toggle-vp':
        state.viewport = state.viewport === 'desktop' ? 'mobile' : 'desktop';
        renderChrome();
        renderViewport();
        break;
      case 'reload':
        state.refreshing = true;
        state.reloadNonce += 1;
        render();
        window.setTimeout(() => {
          state.refreshing = false;
          renderChrome();
        }, 380);
        break;
      case 'publish':
        void handlePublish();
        break;
      case 'copy-url': {
        const url = state.activeDetail?.siteUrl || p?.siteUrl || '';
        if (url) void copyText(url, '已复制随机访问链接');
        break;
      }
      case 'open-ext': {
        const url = state.activeDetail?.siteUrl || p?.siteUrl || '';
        if (url && state.canOpenLinks) {
          void app.openLink({ url });
        } else if (url) {
          void copyText(url, '已复制链接');
        }
        break;
      }
      case 'toggle-pwd-switch':
        state.accessEnabled = !state.accessEnabled;
        if (state.accessEnabled && !state.accessPwd) state.accessPwd = randomPassword();
        renderChrome();
        break;
      case 'regen-pwd':
        state.accessPwd = randomPassword();
        renderChrome();
        break;
      case 'copy-pwd':
        void copyText(state.accessPwd, '已复制访问口令');
        break;
      case 'copy-url-pwd': {
        const url = state.activeDetail?.siteUrl || p?.siteUrl || '';
        const pwd = state.accessPwd.trim() || randomPassword();
        void copyText(`原型预览：${url}\n访问口令：${pwd}`, '已复制链接和口令');
        break;
      }
      case 'save-access': {
        const slug = state.activeDetail?.projectSlug || p?.projectSlug || '';
        if (!slug) break;
        const payload = state.accessEnabled
          ? { projectSlug: slug, access: 'password', password: state.accessPwd.trim() || randomPassword(), ttl: state.accessTTL }
          : { projectSlug: slug, access: 'public', ttl: 'never' };
        void callAction('update_access', payload)
          .then(() => {
            showToast(state.accessEnabled ? '已保存口令保护' : '已关闭口令保护');
            renderChrome();
          })
          .catch((err) => showToast(err instanceof Error ? err.message : '保存失败'));
        break;
      }
      case 'preview-ver': {
        const ver = Number(btn.dataset.ver);
        const url = btn.dataset.url || '';
        if (ver > 0 && url) {
          state.previewVersion = ver;
          state.previewVersionUrl = url;
          render();
        }
        break;
      }
      case 'exit-ver-pv':
        state.previewVersion = null;
        state.previewVersionUrl = '';
        render();
        break;
      case 'rollback-ver': {
        e.stopPropagation();
        const ver = Number(btn.dataset.ver);
        const slug = state.activeDetail?.projectSlug || p?.projectSlug || '';
        if (!slug || ver < 1) break;
        void callAction('rollback_version', { projectSlug: slug, targetVersion: ver })
          .then(() => {
            state.previewVersion = null;
            state.previewVersionUrl = '';
            showToast(`已将线上站点回滚至 v${ver}`);
            render();
          })
          .catch((err) => showToast(err instanceof Error ? err.message : '回滚失败'));
        break;
      }
      case 'cmt-filter':
        state.commentFilter = (btn.dataset.val as 'open' | 'all') || 'open';
        renderChrome();
        break;
      case 'cmt-kind':
        state.commentKindFilter = (btn.dataset.val as 'all' | 'spec' | 'review') || 'all';
        renderChrome();
        break;
      case 'click-pin':
        state.highlightCommentId = btn.dataset.cid || null;
        state.commentFilter = 'all';
        renderChrome();
        renderViewport();
        break;
      case 'open-reply':
        state.replyTargetId = btn.dataset.cid || null;
        state.replyDraft = '';
        renderChrome();
        break;
      case 'cancel-reply':
        state.replyTargetId = null;
        state.replyDraft = '';
        renderChrome();
        break;
      case 'submit-reply': {
        const cid = btn.dataset.cid || '';
        void handleReplySubmit(cid);
        break;
      }
      case 'submit-annot':
        void handleCreateAnnotation();
        break;
      case 'toggle-cmt': {
        const slug = activeSlugForMode();
        const cid = btn.dataset.cid || '';
        const nextResolved = btn.dataset.resolved !== '1';
        if (!slug || !cid) break;
        void callAction('resolve_comment', { projectSlug: slug, commentId: cid, resolved: nextResolved })
          .then(() => {
            showToast(nextResolved ? '已标为已解决' : '已重新打开批注');
            renderChrome();
            renderViewport();
          })
          .catch((err) => showToast(err instanceof Error ? err.message : '更新失败'));
        break;
      }
      case 'send-cmt-ai': {
        const comments = state.activeDetail?.comments || [];
        const c = comments.find((x) => x.id === btn.dataset.cid);
        if (!c) break;
        const slug = activeSlugForMode();
        const title = state.mode === 'dev' ? (r?.title || slug) : (p?.title || slug);
        const prompt = state.mode === 'dev'
          ? `请结合 devsite_get_spec(projectSlug="${slug}") 分析「${title}」的这条批注：\n- 类型：${c.kind === 'spec' ? '需求说明' : '讨论/疑问'}${c.anchorLabel ? `（目标：${c.anchorLabel}）` : ''}\n- 页面：${c.pagePath || '/'}\n- 内容：${c.body || ''}`
          : `请根据原型批注修改「${title}」：\n- 反馈人：${c.author || '访客'}\n- 页面：${c.pagePath || '/'}\n- 内容：${c.body || ''}`;
        sendOrCopyPrompt(prompt, '已发送到当前对话', '已复制批注，可直接粘贴给 AI');
        break;
      }
      case 'probe-srv':
        void handleProbe();
        break;
      case 'toggle-auth-mode':
        state.authMode = state.authMode === 'password' ? 'token' : 'password';
        state.authError = '';
        renderChrome();
        break;
      case 'submit-auth':
        void handleConnect();
        break;
      case 'switch-srv':
        state.connected = false;
        state.probeInput = state.remoteHost;
        state.probeState = 'idle';
        state.probeError = '';
        state.authError = '';
        state.disconnectConfirm = false;
        renderChrome();
        break;
      case 'ask-disconnect':
        state.disconnectConfirm = true;
        renderChrome();
        break;
      case 'cancel-disconnect':
        state.disconnectConfirm = false;
        renderChrome();
        break;
      case 'confirm-disconnect':
        void callAction('disconnect_server')
          .then(() => {
            state.disconnectConfirm = false;
            state.openPopover = 'server';
            state.probeState = 'idle';
            showToast('已断开服务端连接');
            render();
          })
          .catch((err) => showToast(err instanceof Error ? err.message : '断开失败'));
        break;
      case 'ask-delete':
        state.deleteConfirm = true;
        renderChrome();
        break;
      case 'cancel-delete':
        state.deleteConfirm = false;
        renderChrome();
        break;
      case 'confirm-delete':
        if (!p) break;
        void callAction('unpublish_prototype', { protoId: p.id })
          .then(() => {
            state.deleteConfirm = false;
            state.previewVersion = null;
            state.previewVersionUrl = '';
            state.openPopover = null;
            showToast(`已下线「${p.title}」，本地原型仍保留`);
            render();
          })
          .catch((err) => showToast(err instanceof Error ? err.message : '下线失败'));
        break;
    }
  });

  root.addEventListener('input', (e) => {
    const t = e.target as HTMLInputElement | HTMLTextAreaElement;
    if (t.id === 'srv-url-input') {
      state.probeInput = t.value;
      state.probeState = 'idle';
      state.probeError = '';
    } else if (t.id === 'srv-pwd-input') state.authPwd = t.value;
    else if (t.id === 'srv-tok-input') state.authToken = t.value;
    else if (t.id === 'share-pwd-input') state.accessPwd = t.value;
    else if (t.id === 'remote-search-input') state.remoteQuery = t.value;
    else if (t.id === 'new-annot-label') state.newAnnotLabel = t.value;
    else if (t.id === 'new-annot-body') state.newAnnotBody = t.value;
    else if (t.id === 'reply-draft-input') state.replyDraft = t.value;
  });

  root.addEventListener('change', (e) => {
    const t = e.target as HTMLSelectElement;
    if (t.id === 'share-ttl-select') state.accessTTL = t.value;
    else if (t.id === 'remote-folder-select') {
      state.remoteFolderFilter = t.value;
      void loadRemoteProjects();
    } else if (t.id === 'new-annot-kind') {
      state.newAnnotKind = (t.value as 'spec' | 'review') || 'review';
    } else if (t.id === 'new-annot-cat') {
      state.newAnnotCategory = t.value;
    }
  });

  root.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      const id = (e.target as HTMLElement).id;
      if (id === 'srv-url-input') void handleProbe();
      else if (id === 'srv-pwd-input' || id === 'srv-tok-input') void handleConnect();
      else if (id === 'remote-search-input') void loadRemoteProjects();
      else if (id === 'reply-draft-input' && state.replyTargetId) void handleReplySubmit(state.replyTargetId);
    }
  });

  window.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && state.openPopover) {
      state.openPopover = null;
      state.disconnectConfirm = false;
      state.deleteConfirm = false;
      renderChrome();
      renderViewport();
    }
  });

  window.addEventListener('message', (e) => {
    const d = e.data as { type?: string; protoId?: string } | null;
    if (!d || d.type !== 'devsite:local-changed') return;
    state.hotReloadMsg = '本地热重载已同步';
    void callAction('refresh_prototypes')
      .then(() => {
        if (state.mode === 'product') {
          renderChrome();
          renderViewport();
        }
      })
      .catch(() => {});
    window.clearTimeout(hrTimer);
    hrTimer = window.setTimeout(() => {
      state.hotReloadMsg = '';
      if (state.mode === 'product') renderViewport();
    }, 2400);
  });
}

async function init() {
  app.ontoolinput = () => {
    state.loading = true;
    render();
  };
  app.ontoolresult = (result) => {
    if (result?.structuredContent) {
      mergeSnapshot(result.structuredContent as Record<string, unknown>);
      render();
    }
  };
  app.onhostcontextchanged = (ctx) => {
    if (ctx.theme) applyDocumentTheme(ctx.theme);
    if (ctx.styles?.variables) applyHostStyleVariables(ctx.styles.variables);
  };

  bindEvents();
  render();

  try {
    await app.connect();
    const ctx = app.getHostContext();
    if (ctx?.theme) applyDocumentTheme(ctx.theme);
    if (ctx?.styles?.variables) applyHostStyleVariables(ctx.styles.variables);

    const caps = app.getHostCapabilities();
    state.canMessage = Boolean(caps?.message);
    state.canOpenLinks = Boolean(caps?.openLinks ?? true);

    await hydrateBootstrap();
  } catch {
    state.loading = false;
    render();
  }
}

void init();
