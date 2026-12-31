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
    sidebar: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18"/>',
    book: '<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/>',
    code: '<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>',
    palette: '<circle cx="13.5" cy="6.5" r=".5"/><circle cx="17.5" cy="10.5" r=".5"/><circle cx="8.5" cy="7.5" r=".5"/><circle cx="6.5" cy="12.5" r=".5"/><path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.926 0 1.648-.746 1.648-1.688 0-.437-.18-.835-.437-1.125-.29-.289-.438-.652-.438-1.125a1.64 1.64 0 0 1 1.668-1.668h1.996c3.051 0 5.555-2.503 5.555-5.554C21.965 6.012 17.461 2 12 2z"/>',
    image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/>',
    diff: '<path d="M12 5v14M5 12h14"/><path d="M5 19h14"/>',
    download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/>',
    copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
    reply: '<polyline points="9 17 4 12 9 7"/><path d="M20 18v-2a4 4 0 0 0-4-4H4"/>',
    sparkle: '<path d="M12 3l1.9 5.8L20 11l-6.1 2.2L12 19l-1.9-5.8L4 11l6.1-2.2z"/>',
    file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/>',
    folder: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>',
    edit: '<path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/>',
    check: '<polyline points="20 6 9 17 4 12"/>',
    tag: '<path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/>',
  };

  const DEMAND_STATUS = {
    draft: { label: '草稿', cls: 'draft' },
    review: { label: '评审中', cls: 'review' },
    approved: { label: '已定稿', cls: 'approved' },
    archived: { label: '已归档', cls: 'archived' },
  };

  const CATEGORIES = {
    general: '通用',
    business_rule: '业务规则',
    interaction: '交互逻辑',
    api: '接口约束',
    edge_case: '异常态',
    design: '视觉备注',
    question: '待确认问题',
  };

  const ROLES = {
    pm: '产品',
    dev: '研发',
    reviewer: '评审',
    ai: 'AI',
  };

  const VIEWPORTS = {
    auto: { label: '自适应', w: 0, h: 0 },
    desktop: { label: '1440 × 900', w: 1440, h: 900 },
    tablet: { label: '768 × 1024', w: 768, h: 1024 },
    mobile: { label: '390 × 844', w: 390, h: 844 },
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
        else if (k === 'checked') node.checked = Boolean(v);
        else if (k === 'value') node.value = String(v);
        else if (k === 'selected') node.selected = Boolean(v);
        else node.setAttribute(k, v === true ? '' : String(v));
      }
    }
    for (const ch of children) {
      if (ch === undefined || ch === null || ch === false) continue;
      if (Array.isArray(ch)) {
        for (const sub of ch) {
          if (sub === undefined || sub === null || sub === false) continue;
          node.appendChild(typeof sub === 'string' ? document.createTextNode(sub) : sub);
        }
      } else {
        node.appendChild(typeof ch === 'string' ? document.createTextNode(ch) : ch);
      }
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

  function formatBytes(n) {
    const v = Number(n) || 0;
    if (v < 1024) return `${v} B`;
    if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
    return `${(v / 1024 / 1024).toFixed(2)} MB`;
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

  function storageGet(key) {
    try { return window.localStorage ? window.localStorage.getItem(key) : null; } catch { return null; }
  }
  function storageSet(key, val) {
    try { if (window.localStorage) window.localStorage.setItem(key, val); } catch { /* ignore */ }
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

  function extractEntryPath(iframeSrc) {
    if (!iframeSrc) return 'index.html';
    try {
      const u = new URL(iframeSrc, location.origin);
      const m = u.pathname.match(/^\/raw\/[^/]+\/v\/\d+\/(.*)$/);
      if (m && m[1]) return decodeURIComponent(m[1]);
      const cleaned = u.pathname.replace(/^\/+/, '');
      return cleaned ? decodeURIComponent(cleaned) : 'index.html';
    } catch {
      return 'index.html';
    }
  }

  function buildRawPageURL(relPath) {
    const cfg = state.cfg || {};
    const base = isSafeURL(cfg.iframeSrc) ? cfg.iframeSrc : '';
    if (!base) return '';
    try {
      const u = new URL(base, location.origin);
      const safeRel = String(relPath || 'index.html').replace(/^\/+/, '');
      const encodedRel = safeRel.split('/').map((s) => encodeURIComponent(s)).join('/');
      const rawMatch = u.pathname.match(/^(\/raw\/[^/]+\/v\/\d+\/)/);
      if (rawMatch) {
        u.pathname = rawMatch[1] + encodedRel;
      } else {
        u.pathname = '/' + encodedRel;
      }
      if (u.origin === location.origin) return u.pathname + u.search + u.hash;
      return u.toString();
    } catch {
      return base;
    }
  }

  // Safe lightweight Markdown -> DOM renderer (ZERO innerHTML)
  function appendInlineMarkdown(parent, text) {
    const pattern = /(`[^`]+`|\*\*[^*]+\*\*|\*[^*\n]+\*|\[[^\]]+\]\([^)]+\))/g;
    let last = 0;
    let m;
    while ((m = pattern.exec(text)) !== null) {
      if (m.index > last) {
        parent.appendChild(document.createTextNode(text.slice(last, m.index)));
      }
      const tok = m[0];
      if (tok.startsWith('`') && tok.endsWith('`')) {
        parent.appendChild(el('code', undefined, tok.slice(1, -1)));
      } else if (tok.startsWith('**') && tok.endsWith('**')) {
        parent.appendChild(el('strong', undefined, tok.slice(2, -2)));
      } else if (tok.startsWith('*') && tok.endsWith('*')) {
        parent.appendChild(el('em', undefined, tok.slice(1, -1)));
      } else if (tok.startsWith('[')) {
        const lm = tok.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
        if (lm && isSafeURL(lm[2])) {
          parent.appendChild(el('a', { href: lm[2], target: '_blank', rel: 'noopener noreferrer nofollow' }, lm[1]));
        } else {
          parent.appendChild(document.createTextNode(tok));
        }
      }
      last = pattern.lastIndex;
    }
    if (last < text.length) {
      parent.appendChild(document.createTextNode(text.slice(last)));
    }
  }

  function renderMarkdown(raw) {
    const container = el('div', { class: 'md-view' });
    const src = String(raw || '').replace(/\r\n/g, '\n');
    if (!src.trim()) return container;
    const lines = src.split('\n');
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (line.trim().startsWith('```')) {
        const buf = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          buf.push(lines[i]);
          i++;
        }
        i++; // skip closing fence
        container.appendChild(el('pre', undefined, el('code', undefined, buf.join('\n'))));
        continue;
      }
      if (/^\s*---+\s*$/.test(line) || /^\s*\*\*\*+\s*$/.test(line)) {
        container.appendChild(el('hr'));
        i++;
        continue;
      }
      const hm = line.match(/^(#{1,3})\s+(.*)$/);
      if (hm) {
        const h = el(`h${hm[1].length}`);
        appendInlineMarkdown(h, hm[2].trim());
        container.appendChild(h);
        i++;
        continue;
      }
      if (/^\s*>\s?/.test(line)) {
        const bq = el('blockquote');
        const buf = [];
        while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
          buf.push(lines[i].replace(/^\s*>\s?/, ''));
          i++;
        }
        const p = el('p');
        appendInlineMarkdown(p, buf.join('\n'));
        bq.appendChild(p);
        container.appendChild(bq);
        continue;
      }
      if (/^\s*[-*]\s+/.test(line)) {
        const ul = el('ul');
        while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
          const li = el('li');
          appendInlineMarkdown(li, lines[i].replace(/^\s*[-*]\s+/, ''));
          ul.appendChild(li);
          i++;
        }
        container.appendChild(ul);
        continue;
      }
      if (/^\s*\d+\.\s+/.test(line)) {
        const ol = el('ol');
        while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
          const li = el('li');
          appendInlineMarkdown(li, lines[i].replace(/^\s*\d+\.\s+/, ''));
          ol.appendChild(li);
          i++;
        }
        container.appendChild(ol);
        continue;
      }
      if (!line.trim()) {
        i++;
        continue;
      }
      const pBuf = [];
      while (i < lines.length && lines[i].trim() && !/^(#{1,3}\s|```|\s*[-*]\s+|\s*\d+\.\s+|\s*>\s?|\s*---+\s*$)/.test(lines[i])) {
        pBuf.push(lines[i]);
        i++;
      }
      const p = el('p');
      pBuf.forEach((seg, idx) => {
        if (idx > 0) p.appendChild(el('br'));
        appendInlineMarkdown(p, seg);
      });
      container.appendChild(p);
    }
    return container;
  }

  // Safe DOM-only syntax highlighter for code lines (ZERO innerHTML)
  function appendHighlightedLine(cell, line, ext) {
    if (!line) {
      cell.appendChild(document.createTextNode(' '));
      return;
    }
    const isHTML = ext === 'html' || ext === 'htm' || ext === 'svg' || ext === 'xml';
    const isCSS = ext === 'css';
    const isJS = ext === 'js' || ext === 'mjs' || ext === 'ts' || ext === 'json';

    let regex;
    if (isHTML) {
      regex = /(<!--[\s\S]*?-->|<\/?[a-zA-Z0-9-]+|\/?>|\s[a-zA-Z-:]+(?==)|"[^"]*"|'[^']*')/g;
    } else if (isCSS) {
      regex = /(\/\*[\s\S]*?\*\/|--[a-zA-Z0-9_-]+|[a-zA-Z-]+(?=\s*:)|"[^"]*"|'[^']*'|#[0-9a-fA-F]{3,8}|\b\d+(?:\.\d+)?(?:px|rem|em|%|vh|vw|ms|s)?\b)/g;
    } else if (isJS) {
      regex = /(\/\/.*$|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`|\b(?:const|let|var|function|return|if|else|for|while|async|await|try|catch|throw|new|class|import|export|from|true|false|null|undefined|switch|case|break|default)\b|\b\d+(?:\.\d+)?\b)/g;
    } else {
      cell.appendChild(document.createTextNode(line));
      return;
    }

    let last = 0;
    let m;
    while ((m = regex.exec(line)) !== null) {
      if (m.index > last) cell.appendChild(document.createTextNode(line.slice(last, m.index)));
      const t = m[0];
      let cls = '';
      if (t.startsWith('<!--') || t.startsWith('//') || t.startsWith('/*')) cls = 'tok-com';
      else if (t.startsWith('"') || t.startsWith("'") || t.startsWith('`')) cls = 'tok-str';
      else if (isHTML && (t.startsWith('<') || t === '>' || t === '/>')) cls = 'tok-tag';
      else if (isHTML && t.trim()) cls = 'tok-attr';
      else if (isCSS && (t.startsWith('--') || t.startsWith('#'))) cls = 'tok-num';
      else if (isCSS && /^[a-zA-Z-]+$/.test(t)) cls = 'tok-attr';
      else if (isCSS && /^\d/.test(t)) cls = 'tok-num';
      else if (isJS && /^\d/.test(t)) cls = 'tok-num';
      else if (isJS) cls = 'tok-kw';

      if (cls) cell.appendChild(el('span', { class: cls }, t));
      else cell.appendChild(document.createTextNode(t));
      last = regex.lastIndex;
    }
    if (last < line.length) cell.appendChild(document.createTextNode(line.slice(last)));
  }

  function renderCodeTable(content, relPath) {
    const ext = String(relPath || '').split('.').pop().toLowerCase();
    const lines = String(content || '').replace(/\r\n/g, '\n').split('\n');
    const maxLines = 1500;
    const sliced = lines.slice(0, maxLines);
    const table = el('table', { class: 'code-table' });
    const tbody = el('tbody');
    for (let i = 0; i < sliced.length; i++) {
      const tdCode = el('td');
      appendHighlightedLine(tdCode, sliced[i], ext);
      tbody.appendChild(el('tr', undefined,
        el('td', { class: 'code-ln' }, String(i + 1)),
        tdCode,
      ));
    }
    table.appendChild(tbody);
    const scroll = el('div', { class: 'code-scroll' }, table);
    if (lines.length > maxLines) {
      scroll.appendChild(el('div', { class: 'empty-note', style: 'padding:8px;' }, `文件较长，已展示前 ${maxLines} / ${lines.length} 行`));
    }
    return scroll;
  }

  function normalizeColor(c) {
    if (typeof c === 'string') return c.trim();
    if (c && typeof c === 'object' && typeof c.value === 'string') return c.value.trim();
    return '';
  }

  function looksLikeColor(v) {
    if (!v || typeof v !== 'string') return false;
    const s = v.trim();
    return /^(#[0-9a-fA-F]{3,8}|rgba?\(|hsla?\()/i.test(s);
  }

  function getPageSpecText(page) {
    if (!page) return '';
    if (typeof page.spec_markdown === 'string') return page.spec_markdown;
    if (page.page_spec && typeof page.page_spec.spec_markdown === 'string') return page.page_spec.spec_markdown;
    return '';
  }

  function getPageSpecTitle(page) {
    if (!page) return '';
    if (page.page_spec && typeof page.page_spec.title === 'string' && page.page_spec.title) return page.page_spec.title;
    return page.title || page.h1 || page.rel_path || '';
  }

  function hasPageSpec(page) {
    return Boolean(page && (page.has_spec || getPageSpecText(page).trim()));
  }

  function canEditSpecs() {
    const cfg = state.cfg || {};
    return Boolean(cfg.canEditSpecs || cfg.isAdmin);
  }

  function canWrite() {
    return canEditSpecs();
  }

  function handleUnauthorizedWrite() {
    if (state.cfg) {
      state.cfg.isAdmin = false;
      state.cfg.canEditSpecs = false;
    }
    state.annotPlacing = false;
    state.draftPin = null;
    state.replyingToId = null;
    state.editingPageSpec = false;
    state.loginOpen = true;
    renderToolbarOnly();
    renderLeftPanel();
    renderOverlays();
    renderRightPanel();
    renderLoginModal();
    showToast('请先登录后再提交');
  }

  function extractLinkedAssetsFromHTML(htmlText, basePagePath) {
    const found = new Set();
    if (!htmlText) return [];
    const baseDir = String(basePagePath || '').includes('/')
      ? String(basePagePath).replace(/\/[^/]+$/, '/')
      : '';
    const resolveRel = (raw) => {
      if (!raw || /^(https?:|data:|mailto:|#|\/\/)/i.test(raw)) return '';
      const clean = raw.split('?')[0].split('#')[0].trim();
      if (!clean) return '';
      try {
        const u = new URL(clean, `http://local/${baseDir}`);
        return decodeURIComponent(u.pathname.replace(/^\/+/, ''));
      } catch {
        return '';
      }
    };
    const re = /\b(?:href|src)\s*=\s*["']([^"']+\.(?:css|js|mjs|json))["']/gi;
    let m;
    while ((m = re.exec(htmlText)) !== null) {
      const r = resolveRel(m[1]);
      if (r) found.add(r);
    }
    return Array.from(found);
  }

  const state = {
    cfg: null,
    metaLoaded: false,
    iframeLoaded: false,
    viewport: window.innerWidth < 640 ? 'auto' : (new URLSearchParams(location.search).get('vp') || 'auto'),
    collapsed: storageGet('devsite:toolbar-collapsed') === '1',
    mode: 'review', // review | specs | dev
    leftOpen: false,
    leftUserToggled: false,
    leftTab: 'pages', // pages | docs
    drawerOpen: false,
    devTab: 'source', // source | tokens | assets | diff
    annotPlacing: false,
    kindFilter: 'all', // all | spec | review
    statusFilter: 'all', // all | open | resolved
    currentPageOnly: false,
    comments: [],
    highlightedId: null,
    replyingToId: null,
    draftPin: null, // { x, y, w, h, kind }
    currentPage: 'index.html',
    currentRoute: '',
    qrOpen: false,
    loginOpen: false,
    docModal: null, // { title, path, content, loading, error }
    editingPageSpec: false,
    specDraftTitle: '',
    specDraftBody: '',
    specSaving: false,
    // Dev handoff cache
    selectedFile: '',
    knownExtraFiles: [],
    inspectCache: {}, // path -> PageInspection
    fileCache: {}, // path -> {content, content_type, size_bytes, truncated}
    inspectLoading: false,
    fileLoading: false,
    diffFrom: 0,
    diffTo: 0,
    diffData: null,
    diffLoading: false,
    diffError: '',
    diffExpanded: {},
    // Gate
    gatePwd: '',
    gateShowPwd: false,
    gateBusy: false,
    gateError: '',
    // Author
    authorName: storageGet('devsite:author') || '',
    authorRole: storageGet('devsite:author-role') || 'reviewer',
  };

  if (!VIEWPORTS[state.viewport]) state.viewport = 'auto';

  const root = document.getElementById('app');
  let toastTimer = null;
  let slowTimer = null;
  let iframeRef = null;
  let frameRef = null;
  let dragStart = null; // { x, y, clientX, clientY, moved }
  let dragBoxEl = null;

  function showToast(msg) {
    document.querySelectorAll('.toast').forEach((n) => n.remove());
    const t = el('div', { class: 'toast', role: 'status' }, msg);
    document.body.appendChild(t);
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.remove(), 2200);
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

  async function copyText(text, successMsg) {
    try {
      await navigator.clipboard.writeText(text);
      showToast(successMsg || '已复制');
    } catch {
      showToast('复制失败，请手动复制');
    }
  }

  function copyAIPrompt() {
    const cfg = state.cfg || {};
    const page = state.currentPage || 'index.html';
    const verText = cfg.version ? ` v${cfg.version}` : '';
    const prompt = [
      `请使用 DevSite MCP 工具读取该原型的完整需求与当前页面结构，并给出实现方案：`,
      `- 项目链接: ${shareURL()}`,
      `- 项目标识: ${cfg.slug || ''}${verText}`,
      `- 当前页面: ${page}`,
      `请调用 devsite_get_spec 获取项目 PRD、设计规范和需求标注，调用 devsite_read_page(slug="${cfg.slug || ''}", page_path="${page}"${cfg.version ? `, version=${cfg.version}` : ''}) 读取页面结构与源码。`,
    ].join('\n');
    void copyText(prompt, '已复制 Antigravity AI 开发指令');
  }

  function rightPanelMode() {
    if (state.mode === 'dev') return 'dev';
    if (state.drawerOpen) return 'comments';
    return 'none';
  }

  function updateLayoutClasses() {
    const stage = document.getElementById('ds-stage');
    if (!stage) return;
    const isDesktop = window.innerWidth >= 1024;
    stage.classList.toggle('toolbar-collapsed', state.collapsed);
    stage.classList.toggle('vp-auto', state.viewport === 'auto');
    stage.classList.toggle('has-left', isDesktop && state.leftOpen);
    const rpm = rightPanelMode();
    stage.classList.toggle('has-right', isDesktop && rpm === 'comments');
    stage.classList.toggle('has-dev', isDesktop && rpm === 'dev');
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
    const isDesktop = window.innerWidth >= 1024;
    const leftPad = isDesktop && state.leftOpen ? 284 : 16;
    const rpm = rightPanelMode();
    const rightPad = isDesktop ? (rpm === 'dev' ? 492 : (rpm === 'comments' ? 372 : 16)) : 16;
    const padY = state.collapsed ? 24 : 84;
    const availW = Math.max(240, window.innerWidth - leftPad - rightPad);
    const availH = Math.max(240, window.innerHeight - padY);
    const scale = Math.min(1, availW / preset.w, availH / preset.h);
    frameRef.style.width = `${preset.w}px`;
    frameRef.style.height = `${preset.h}px`;
    frameRef.style.transform = scale < 1 ? `scale(${scale.toFixed(4)})` : '';
  }

  function getPages() {
    const cfg = state.cfg || {};
    return Array.isArray(cfg.pages) ? cfg.pages : [];
  }

  function getDocs() {
    const cfg = state.cfg || {};
    return Array.isArray(cfg.docs) ? cfg.docs : [];
  }

  function getAssets() {
    const cfg = state.cfg || {};
    return Array.isArray(cfg.assets) ? cfg.assets : [];
  }

  function getTokens() {
    const cfg = state.cfg || {};
    const dt = cfg.designTokens || cfg.design_tokens || {};
    return {
      variables: Array.isArray(dt.variables) ? dt.variables : [],
      colors: Array.isArray(dt.colors) ? dt.colors.map(normalizeColor).filter(Boolean) : [],
      fonts: Array.isArray(dt.fonts) ? dt.fonts.filter(Boolean) : [],
    };
  }

  function shouldHighlightSidebar() {
    const cfg = state.cfg || {};
    return getPages().length > 1 || getDocs().length > 0 || Boolean((cfg.specMarkdown || '').trim());
  }

  function applyEnrichedMeta(data) {
    if (!data || !state.cfg) return;
    const cfg = state.cfg;
    if (data.demand_status) cfg.demandStatus = data.demand_status;
    if (data.folder !== undefined) cfg.folder = data.folder;
    if (Array.isArray(data.tags)) cfg.tags = data.tags;
    if (data.spec_markdown !== undefined) cfg.specMarkdown = data.spec_markdown;
    if (data.can_edit_specs !== undefined) cfg.canEditSpecs = Boolean(data.can_edit_specs);
    if (Array.isArray(data.pages)) cfg.pages = data.pages;
    if (Array.isArray(data.docs)) cfg.docs = data.docs;
    if (Array.isArray(data.assets)) cfg.assets = data.assets;
    if (data.design_tokens) cfg.designTokens = data.design_tokens;

    // Ensure currentPage matches a valid discovered page if possible
    const pages = getPages();
    if (pages.length > 0 && !pages.some((p) => p.rel_path === state.currentPage)) {
      const entry = pages.find((p) => p.is_entry) || pages[0];
      if (entry && entry.rel_path) state.currentPage = entry.rel_path;
    }

    if (!state.leftUserToggled && shouldHighlightSidebar()) {
      state.leftOpen = true;
    }
    state.metaLoaded = true;
  }

  async function enrichMeta() {
    const cfg = state.cfg;
    if (!cfg || cfg.locked || cfg.expired || cfg.notFound) return;
    if (cfg.pages && cfg.demandStatus) {
      applyEnrichedMeta({
        demand_status: cfg.demandStatus,
        folder: cfg.folder,
        tags: cfg.tags,
        spec_markdown: cfg.specMarkdown,
        can_edit_specs: cfg.canEditSpecs,
        pages: cfg.pages,
        docs: cfg.docs,
        assets: cfg.assets,
        design_tokens: cfg.designTokens,
      });
      return;
    }
    try {
      const qs = new URLSearchParams();
      if (cfg.shareToken) qs.set('share_token', cfg.shareToken);
      else if (cfg.slug) {
        qs.set('slug', cfg.slug);
        if (cfg.version) qs.set('version', String(cfg.version));
      } else {
        return;
      }
      const res = await fetch(`/api/v1/public/meta?${qs.toString()}`, { credentials: 'same-origin' });
      if (!res.ok) return;
      const data = await res.json();
      applyEnrichedMeta(data);
      updateLayoutClasses();
      updateFrameGeometry();
      renderToolbarOnly();
      renderLeftPanel();
      if (state.mode === 'dev') renderRightPanel();
    } catch {
      // ignore offline
    }
  }

  async function loadComments() {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug || cfg.locked || cfg.expired || cfg.notFound || cfg.commentsEnabled === false) return;
    const qs = new URLSearchParams();
    if (cfg.version) qs.set('version', String(cfg.version));
    qs.set('include_inherited', 'true');
    try {
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (!res.ok) return;
      const data = await res.json();
      state.comments = Array.isArray(data.items) ? data.items : (Array.isArray(data) ? data : []);
      renderToolbarOnly();
      renderLeftPanel();
      renderOverlays();
      renderRightPanel();
    } catch {
      // ignore
    }
  }

  async function submitComment(payload) {
    const cfg = state.cfg;
    const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-DevSite-CSRF': '1' },
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      if (res.status === 401) {
        handleUnauthorizedWrite();
        throw new Error('请先登录后再提交');
      }
      let msg = '提交失败';
      try {
        const err = await res.json();
        msg = err?.error?.message || msg;
      } catch { /* ignore */ }
      throw new Error(msg);
    }
    const created = await res.json();
    state.comments.unshift(created);
    showToast(payload.parent_id ? '回复已发送' : (payload.kind === 'spec' ? '需求标注已添加' : '评审批注已添加'));
    return created;
  }

  async function toggleCommentResolved(comment) {
    const cfg = state.cfg;
    try {
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/comments/${encodeURIComponent(comment.id)}`, {
        method: 'PATCH',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', 'X-DevSite-CSRF': '1' },
        body: JSON.stringify({ resolved: !comment.resolved }),
      });
      if (!res.ok) {
        if (res.status === 401) {
          handleUnauthorizedWrite();
          return;
        }
        showToast('更新状态失败（可能需要管理员权限）');
        return;
      }
      comment.resolved = !comment.resolved;
      renderToolbarOnly();
      renderOverlays();
      renderRightPanel();
    } catch {
      showToast('网络错误，无法更新状态');
    }
  }

  async function savePageSpec() {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug || !state.currentPage) return;
    state.specSaving = true;
    renderLeftPanel();
    try {
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/pages/spec`, {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', 'X-DevSite-CSRF': '1' },
        body: JSON.stringify({
          page_path: state.currentPage,
          title: state.specDraftTitle.trim(),
          spec_markdown: state.specDraftBody,
        }),
      });
      if (!res.ok) {
        if (res.status === 401) {
          state.specSaving = false;
          handleUnauthorizedWrite();
          return;
        }
        let msg = '保存页面说明失败';
        try {
          const err = await res.json();
          msg = err?.error?.message || msg;
        } catch { /* ignore */ }
        showToast(msg);
        state.specSaving = false;
        renderLeftPanel();
        return;
      }
      const saved = await res.json();
      const pages = getPages();
      let found = pages.find((p) => p.rel_path === state.currentPage);
      if (found) {
        found.page_spec = saved;
        found.spec_markdown = saved.spec_markdown;
        found.has_spec = Boolean(saved.spec_markdown && saved.spec_markdown.trim());
      } else {
        cfg.pages = [...pages, { rel_path: state.currentPage, title: saved.title, page_spec: saved, spec_markdown: saved.spec_markdown, has_spec: true }];
      }
      state.editingPageSpec = false;
      state.specSaving = false;
      showToast('页面需求说明已保存');
      renderLeftPanel();
    } catch {
      showToast('网络错误，保存失败');
      state.specSaving = false;
      renderLeftPanel();
    }
  }

  async function openDocModal(doc) {
    state.docModal = { title: doc.title || doc.rel_path, path: doc.rel_path, content: '', loading: true, error: '' };
    renderDocModal();
    const cached = state.fileCache[doc.rel_path];
    if (cached) {
      state.docModal.content = cached.content || '';
      state.docModal.loading = false;
      renderDocModal();
      return;
    }
    try {
      const cfg = state.cfg || {};
      const qs = new URLSearchParams({ path: doc.rel_path });
      if (cfg.version) qs.set('version', String(cfg.version));
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/file?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (!res.ok) throw new Error('文档加载失败');
      const data = await res.json();
      state.fileCache[doc.rel_path] = data;
      if (state.docModal && state.docModal.path === doc.rel_path) {
        state.docModal.content = data.content || '';
        state.docModal.loading = false;
        renderDocModal();
      }
    } catch (err) {
      if (state.docModal && state.docModal.path === doc.rel_path) {
        state.docModal.error = err.message || '加载失败';
        state.docModal.loading = false;
        renderDocModal();
      }
    }
  }

  async function loadPageInspect(relPath) {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug || !relPath) return;
    if (state.inspectCache[relPath]) return;
    state.inspectLoading = true;
    if (state.mode === 'dev' && state.devTab === 'source') renderRightPanel();
    try {
      const qs = new URLSearchParams({ path: relPath, include_source: 'true' });
      if (cfg.version) qs.set('version', String(cfg.version));
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/page-inspect?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (res.ok) {
        const data = await res.json();
        state.inspectCache[relPath] = data;
        if (data.source_snippet) {
          const extras = extractLinkedAssetsFromHTML(data.source_snippet, relPath);
          const merged = new Set([...state.knownExtraFiles, ...extras]);
          state.knownExtraFiles = Array.from(merged);
        }
      }
    } catch {
      // ignore
    } finally {
      state.inspectLoading = false;
      if (state.mode === 'dev' && state.devTab === 'source') renderRightPanel();
    }
  }

  async function loadFileContent(relPath) {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug || !relPath) return;
    if (state.fileCache[relPath]) return;
    state.fileLoading = true;
    if (state.mode === 'dev' && state.devTab === 'source') renderRightPanel();
    try {
      const qs = new URLSearchParams({ path: relPath });
      if (cfg.version) qs.set('version', String(cfg.version));
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/file?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (res.ok) {
        const data = await res.json();
        state.fileCache[relPath] = data;
      } else {
        state.fileCache[relPath] = { rel_path: relPath, content: '', error: `无法读取文件 (${res.status})` };
      }
    } catch {
      state.fileCache[relPath] = { rel_path: relPath, content: '', error: '网络错误，读取失败' };
    } finally {
      state.fileLoading = false;
      if (state.mode === 'dev' && state.devTab === 'source') renderRightPanel();
    }
  }

  async function loadDiff() {
    const cfg = state.cfg;
    if (!cfg || !cfg.slug) return;
    if (!state.diffTo) state.diffTo = Number(cfg.version) || 1;
    if (!state.diffFrom && state.diffTo > 1) state.diffFrom = state.diffTo - 1;
    state.diffLoading = true;
    state.diffError = '';
    if (state.mode === 'dev' && state.devTab === 'diff') renderRightPanel();
    try {
      const qs = new URLSearchParams();
      if (state.diffFrom > 0) qs.set('from', String(state.diffFrom));
      if (state.diffTo > 0) qs.set('to', String(state.diffTo));
      const res = await fetch(`/api/v1/projects/${encodeURIComponent(cfg.slug)}/diff?${qs.toString()}`, {
        credentials: 'same-origin',
      });
      if (!res.ok) throw new Error(`加载对比失败 (${res.status})`);
      const data = await res.json();
      state.diffData = data;
      // Harvest extra source files from diff
      if (Array.isArray(data.files)) {
        const extras = new Set(state.knownExtraFiles);
        for (const f of data.files) {
          if (f.status !== 'removed' && (f.role === 'style' || f.role === 'script' || f.role === 'doc')) {
            extras.add(f.rel_path);
          }
        }
        state.knownExtraFiles = Array.from(extras);
      }
    } catch (err) {
      state.diffError = err.message || '加载失败';
    } finally {
      state.diffLoading = false;
      if (state.mode === 'dev' && state.devTab === 'diff') renderRightPanel();
    }
  }

  function navigateToPage(relPath) {
    if (!iframeRef || !relPath) return;
    state.currentPage = relPath;
    state.currentRoute = relPath;
    state.editingPageSpec = false;
    state.highlightedId = null;
    state.draftPin = null;
    const nextUrl = buildRawPageURL(relPath);
    if (nextUrl) {
      const skel = document.getElementById('ds-skeleton');
      if (skel) skel.style.display = 'flex';
      state.iframeLoaded = false;
      iframeRef.src = nextUrl;
    }
    if (state.mode === 'dev' && state.devTab === 'source') {
      state.selectedFile = relPath;
      void loadPageInspect(relPath);
      void loadFileContent(relPath);
    }
    renderLeftPanel();
    renderOverlays();
    renderRightPanel();
    renderDimLabel();
  }

  function setMode(nextMode) {
    state.mode = nextMode;
    if (nextMode === 'specs') {
      state.drawerOpen = true;
      state.kindFilter = 'spec';
    } else if (nextMode === 'dev') {
      state.annotPlacing = false;
      state.draftPin = null;
      if (!state.selectedFile) state.selectedFile = state.currentPage || 'index.html';
      if (state.devTab === 'source') {
        if (/\.html?$/i.test(state.selectedFile)) void loadPageInspect(state.selectedFile);
        void loadFileContent(state.selectedFile);
      } else if (state.devTab === 'diff' && !state.diffData) {
        void loadDiff();
      }
    } else {
      state.kindFilter = 'all';
    }
    updateLayoutClasses();
    updateFrameGeometry();
    renderToolbarOnly();
    renderOverlays();
    renderRightPanel();
  }

  // Group comments into top-level threads and replies map
  function partitionComments() {
    const topLevel = [];
    const repliesMap = new Map();
    for (const c of state.comments) {
      if (c.parent_id) {
        if (!repliesMap.has(c.parent_id)) repliesMap.set(c.parent_id, []);
        repliesMap.get(c.parent_id).push(c);
      } else {
        topLevel.push(c);
      }
    }
    // Sort replies oldest-first inside each thread
    for (const list of repliesMap.values()) {
      list.sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime());
    }
    return { topLevel, repliesMap };
  }

  function filterTopLevel(topLevel) {
    return topLevel.filter((c) => {
      const kind = c.kind || 'review';
      if (state.kindFilter === 'spec' && kind !== 'spec') return false;
      if (state.kindFilter === 'review' && kind !== 'review') return false;
      if (state.statusFilter === 'open' && c.resolved) return false;
      if (state.statusFilter === 'resolved' && !c.resolved) return false;
      if (state.currentPageOnly && c.page_path && c.page_path !== state.currentPage) return false;
      return true;
    });
  }

  // Password / Expired / NotFound Gates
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

  // Modals (QR & Doc Viewer)
  function renderQRModal() {
    document.querySelectorAll('.modal-backdrop[data-modal="qr"]').forEach((n) => n.remove());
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
    copyBtn.addEventListener('click', () => void copyText(url, '已复制分享链接'));
    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭' }, '关闭');
    closeBtn.addEventListener('click', () => { state.qrOpen = false; renderQRModal(); });
    const backdrop = el('div', { class: 'modal-backdrop', 'data-modal': 'qr', role: 'dialog', 'aria-modal': 'true', 'aria-label': '二维码分享' },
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

  function renderLoginModal() {
    document.querySelectorAll('.modal-backdrop[data-modal="login"]').forEach((n) => n.remove());
    if (!state.loginOpen) return;

    const pwInput = el('input', {
      class: 'input',
      type: 'password',
      placeholder: '请输入管理员密码',
      autocomplete: 'current-password',
    });
    const errBox = el('div', { style: 'color:var(--ds-danger);font-size:12px;display:none;width:100%;text-align:left;' });
    const submitBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'submit' }, '登录');
    const cancelBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '取消');
    cancelBtn.addEventListener('click', () => { state.loginOpen = false; renderLoginModal(); });

    const form = el('form', { style: 'width:100%;display:flex;flex-direction:column;gap:10px;' },
      el('div', { style: 'font-size:12.5px;color:var(--ds-text-muted);text-align:left;' }, '提交标注、回复讨论或编辑需求说明前，请先登录管理员账号。'),
      pwInput,
      errBox,
      el('div', { class: 'row', style: 'justify-content:flex-end;' }, cancelBtn, submitBtn),
    );
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const password = pwInput.value;
      if (!password) {
        errBox.textContent = '请输入密码';
        errBox.style.display = 'block';
        return;
      }
      submitBtn.disabled = true;
      errBox.style.display = 'none';
      try {
        const res = await fetch('/api/v1/auth/login', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ password }),
        });
        if (!res.ok) {
          let msg = '登录失败，请检查密码';
          try {
            const err = await res.json();
            msg = err?.error?.message || msg;
          } catch { /* ignore */ }
          errBox.textContent = msg;
          errBox.style.display = 'block';
          submitBtn.disabled = false;
          return;
        }
        if (state.cfg) {
          state.cfg.isAdmin = true;
          state.cfg.canEditSpecs = true;
        }
        state.loginOpen = false;
        renderLoginModal();
        showToast('登录成功，已解锁标注与编辑权限');
        await Promise.all([enrichMeta(), loadComments()]);
        renderToolbarOnly();
        renderLeftPanel();
        renderOverlays();
        renderRightPanel();
      } catch {
        errBox.textContent = '网络错误，请重试';
        errBox.style.display = 'block';
        submitBtn.disabled = false;
      }
    });

    const backdrop = el('div', { class: 'modal-backdrop', 'data-modal': 'login', role: 'dialog', 'aria-modal': 'true', 'aria-label': '登录' },
      el('div', { class: 'modal', style: 'max-width:360px;' },
        el('div', { class: 'row', style: 'width:100%;justify-content:space-between;' },
          el('strong', undefined, '登录以继续协作'),
          el('button', {
            class: 'btn btn-sm',
            type: 'button',
            'aria-label': '关闭登录弹窗',
            onclick: () => { state.loginOpen = false; renderLoginModal(); },
          }, '关闭'),
        ),
        form,
      ),
    );
    backdrop.addEventListener('click', (e) => {
      if (e.target === backdrop) { state.loginOpen = false; renderLoginModal(); }
    });
    document.body.appendChild(backdrop);
    setTimeout(() => pwInput.focus(), 0);
  }

  function renderDocModal() {
    document.querySelectorAll('.modal-backdrop[data-modal="doc"]').forEach((n) => n.remove());
    if (!state.docModal) return;
    const dm = state.docModal;
    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭文档' }, '关闭');
    closeBtn.addEventListener('click', () => { state.docModal = null; renderDocModal(); });
    const body = el('div', { class: 'modal-doc-body' });
    if (dm.loading) body.appendChild(el('div', { class: 'empty-note' }, '正在加载文档…'));
    else if (dm.error) body.appendChild(el('div', { class: 'gate-error' }, dm.error));
    else body.appendChild(renderMarkdown(dm.content));
    const backdrop = el('div', { class: 'modal-backdrop', 'data-modal': 'doc', role: 'dialog', 'aria-modal': 'true', 'aria-label': dm.title },
      el('div', { class: 'modal modal-doc' },
        el('div', { class: 'modal-doc-head' },
          el('div', { style: 'min-width:0;' },
            el('div', { style: 'font-weight:650;font-size:14px;' }, dm.title),
            el('div', { style: 'font-family:var(--ds-font-mono);font-size:11px;color:var(--ds-text-muted);' }, dm.path),
          ),
          closeBtn,
        ),
        body,
      ),
    );
    backdrop.addEventListener('click', (e) => {
      if (e.target === backdrop) { state.docModal = null; renderDocModal(); }
    });
    document.body.appendChild(backdrop);
  }

  // Toolbar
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
        updateFrameGeometry();
        renderToolbarOnly();
        renderLeftPanel();
      });
      return btn;
    }

    const backBtn = cfg.isAdmin && cfg.slug
      ? el('a', { class: 'tb-btn', href: `/admin/projects/${encodeURIComponent(cfg.slug)}`, title: '返回工作台', 'aria-label': '返回工作台' }, icon('back'))
      : null;

    const pagesCount = getPages().length;
    const docsCount = getDocs().length + (cfg.specMarkdown ? 1 : 0);
    const sidebarBtn = el('button', {
      class: `tb-btn ${state.leftOpen ? 'active' : ''}`,
      type: 'button',
      title: '目录与文档 (P)',
      'aria-label': '目录与文档',
    },
      icon('sidebar'),
      (pagesCount > 1 || docsCount > 0)
        ? el('span', { class: 'tb-count muted' }, String(Math.max(pagesCount, docsCount)))
        : null,
    );
    sidebarBtn.addEventListener('click', () => {
      state.leftOpen = !state.leftOpen;
      state.leftUserToggled = true;
      updateLayoutClasses();
      updateFrameGeometry();
      renderToolbarOnly();
      renderLeftPanel();
    });

    const dsInfo = DEMAND_STATUS[cfg.demandStatus] || null;
    const statusBadge = dsInfo
      ? el('span', { class: `status-pill ${dsInfo.cls}`, title: `需求状态: ${dsInfo.label}` }, dsInfo.label)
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

    const modeSeg = el('div', { class: 'mode-seg', role: 'tablist', 'aria-label': '工作模式' },
      ...[
        { key: 'review', label: '浏览评审', cls: 'mode-review' },
        { key: 'specs', label: '需求标注', cls: 'mode-specs' },
        { key: 'dev', label: '研发交付', cls: 'mode-dev' },
      ].map((m) => {
        const b = el('button', {
          class: `mode-btn ${m.cls} ${state.mode === m.key ? 'active' : ''}`,
          type: 'button',
          role: 'tab',
          'aria-selected': state.mode === m.key ? 'true' : 'false',
        }, m.label);
        b.addEventListener('click', () => setMode(m.key));
        return b;
      }),
    );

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

    const copyBtn = el('button', { class: 'tb-btn hide-mobile', type: 'button', title: '复制分享链接', 'aria-label': '复制分享链接' }, icon('link'));
    copyBtn.addEventListener('click', () => void copyText(shareURL(), '已复制分享链接'));

    const qrBtn = el('button', { class: 'tb-btn', type: 'button', title: '二维码 (Q)', 'aria-label': '二维码' }, icon('qr'));
    qrBtn.addEventListener('click', () => {
      state.qrOpen = !state.qrOpen;
      renderQRModal();
    });

    const { topLevel } = partitionComments();
    const openCount = topLevel.filter((c) => !c.resolved).length;
    const annotBtn = cfg.commentsEnabled !== false
      ? el('button', {
          class: `tb-btn ${(state.drawerOpen && state.mode !== 'dev') || state.annotPlacing ? 'active' : ''}`,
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
        if (state.mode === 'dev') {
          state.mode = 'review';
          state.drawerOpen = true;
        } else {
          state.drawerOpen = !state.drawerOpen;
          if (!state.drawerOpen) { state.annotPlacing = false; state.draftPin = null; }
        }
        updateLayoutClasses();
        updateFrameGeometry();
        renderOverlays();
        renderRightPanel();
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
      updateFrameGeometry();
      renderToolbarOnly();
      renderLeftPanel();
    });

    const loginBtn = !canWrite()
      ? el('button', { class: 'tb-btn', type: 'button', title: '登录后可发布标注与编辑', 'aria-label': '登录' }, '登录')
      : null;
    if (loginBtn) {
      loginBtn.addEventListener('click', () => {
        state.loginOpen = true;
        renderLoginModal();
      });
    }

    return el('div', { class: 'toolbar-wrap' },
      el('header', { class: 'toolbar', role: 'toolbar', 'aria-label': '预览工具栏' },
        backBtn,
        sidebarBtn,
        el('div', { class: 'tb-brand' },
          el('span', { class: 'tb-name', title: cfg.projectName || cfg.slug || 'DevSite' }, cfg.projectName || cfg.slug || 'DevSite'),
          statusBadge,
        ),
        versionCtrl,
        el('div', { class: 'tb-sep hide-mobile' }),
        modeSeg,
        el('div', { class: 'tb-sep hide-mobile' }),
        vpGroup,
        fsBtn,
        el('div', { class: 'tb-sep hide-mobile' }),
        el('div', { class: 'tb-group' }, copyBtn, qrBtn, annotBtn, loginBtn, themeBtn, collapseBtn),
      ),
    );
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

  // Left Collapsible Sidebar (Pages Tree & PRD Docs)
  function renderLeftPanel() {
    const slot = document.getElementById('ds-left-slot');
    if (!slot) return;
    slot.replaceChildren();
    if (!state.leftOpen) return;

    const cfg = state.cfg || {};
    const pages = getPages();
    const docs = getDocs();
    const { topLevel } = partitionComments();

    const specCountByPage = new Map();
    for (const c of topLevel) {
      if ((c.kind || 'review') === 'spec') {
        const key = c.page_path || 'index.html';
        specCountByPage.set(key, (specCountByPage.get(key) || 0) + 1);
      }
    }

    const tabs = el('div', { class: 'panel-tabs' },
      el('button', {
        class: `panel-tab ${state.leftTab === 'pages' ? 'active' : ''}`,
        type: 'button',
      }, `页面 (${pages.length || 1})`),
      el('button', {
        class: `panel-tab ${state.leftTab === 'docs' ? 'active' : ''}`,
        type: 'button',
      }, `需求文档 (${docs.length + (cfg.specMarkdown ? 1 : 0)})`),
    );
    tabs.children[0].addEventListener('click', () => { state.leftTab = 'pages'; renderLeftPanel(); });
    tabs.children[1].addEventListener('click', () => { state.leftTab = 'docs'; renderLeftPanel(); });

    const body = el('div', { class: 'left-body' });

    if (state.leftTab === 'pages') {
      const displayPages = pages.length > 0 ? pages : [{ rel_path: state.currentPage || 'index.html', title: cfg.projectName || '入口页面', group: '根目录', is_entry: true }];
      const groups = new Map();
      for (const p of displayPages) {
        const g = p.group || '根目录';
        if (!groups.has(g)) groups.set(g, []);
        groups.get(g).push(p);
      }
      for (const [groupName, items] of groups.entries()) {
        const groupEl = el('div', { class: 'tree-group' },
          groups.size > 1 || groupName !== '根目录'
            ? el('div', { class: 'tree-group-label' }, icon('folder'), groupName)
            : null,
        );
        for (const p of items) {
          const active = p.rel_path === state.currentPage;
          const specPins = specCountByPage.get(p.rel_path) || 0;
          const itemBtn = el('button', {
            class: `tree-item ${active ? 'active' : ''}`,
            type: 'button',
            title: p.rel_path,
          },
            el('div', { class: 'tree-item-main' },
              el('span', { class: 'tree-item-title' }, p.title || p.h1 || p.rel_path.split('/').pop()),
              el('span', { class: 'tree-item-sub' }, p.rel_path),
            ),
            el('div', { class: 'tree-item-badges' },
              p.is_entry ? el('span', { class: 'badge accent' }, '入口') : null,
              hasPageSpec(p) ? el('span', { class: 'badge spec', title: '有页面需求说明' }, 'PRD') : null,
              specPins > 0 ? el('span', { class: 'badge spec', title: `${specPins} 条需求标注` }, String(specPins)) : null,
            ),
          );
          itemBtn.addEventListener('click', () => navigateToPage(p.rel_path));
          groupEl.appendChild(itemBtn);
        }
        body.appendChild(groupEl);
      }
    } else {
      // Project PRD card
      const prdCard = el('div', { class: 'doc-card' },
        el('div', { class: 'doc-card-head' },
          el('span', { class: 'row', style: 'gap:5px;' }, icon('book'), '项目 PRD'),
          cfg.demandStatus && DEMAND_STATUS[cfg.demandStatus]
            ? el('span', { class: `status-pill ${DEMAND_STATUS[cfg.demandStatus].cls}` }, DEMAND_STATUS[cfg.demandStatus].label)
            : null,
        ),
        cfg.specMarkdown && cfg.specMarkdown.trim()
          ? renderMarkdown(cfg.specMarkdown)
          : el('div', { style: 'font-size:12px;color:var(--ds-text-muted);' }, '暂无项目级 PRD 说明。'),
      );
      body.appendChild(prdCard);

      // Current page online spec card
      const curPageObj = pages.find((p) => p.rel_path === state.currentPage) || null;
      const curSpecText = getPageSpecText(curPageObj);
      const editable = canEditSpecs() && Boolean(cfg.slug);
      const specCard = el('div', { class: 'doc-card' },
        el('div', { class: 'doc-card-head' },
          el('span', { style: 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap;' }, `当前页说明 · ${state.currentPage.split('/').pop()}`),
          editable && !state.editingPageSpec
            ? (() => {
                const eb = el('button', { class: 'btn btn-xs', type: 'button' }, icon('edit'), '编辑');
                eb.addEventListener('click', () => {
                  state.specDraftTitle = getPageSpecTitle(curPageObj);
                  state.specDraftBody = curSpecText;
                  state.editingPageSpec = true;
                  renderLeftPanel();
                });
                return eb;
              })()
            : null,
        ),
      );
      if (state.editingPageSpec) {
        const titleIn = el('input', { class: 'input', type: 'text', placeholder: '页面标题', value: state.specDraftTitle });
        titleIn.addEventListener('input', () => { state.specDraftTitle = titleIn.value; });
        const bodyIn = el('textarea', { class: 'textarea', placeholder: '输入该页面的 Markdown 需求说明…', style: 'min-height:110px;' }, state.specDraftBody);
        bodyIn.addEventListener('input', () => { state.specDraftBody = bodyIn.value; });
        const cancelB = el('button', { class: 'btn btn-sm', type: 'button' }, '取消');
        cancelB.addEventListener('click', () => { state.editingPageSpec = false; renderLeftPanel(); });
        const saveB = el('button', { class: 'btn btn-spec btn-sm', type: 'button', disabled: state.specSaving }, state.specSaving ? '保存中…' : '保存');
        saveB.addEventListener('click', () => void savePageSpec());
        specCard.appendChild(titleIn);
        specCard.appendChild(bodyIn);
        specCard.appendChild(el('div', { class: 'row', style: 'justify-content:flex-end;' }, cancelB, saveB));
      } else if (curSpecText.trim()) {
        specCard.appendChild(renderMarkdown(curSpecText));
      } else {
        specCard.appendChild(el('div', { style: 'font-size:12px;color:var(--ds-text-muted);' },
          editable ? '当前页暂无在线说明，点击“编辑”即可编写。' : '当前页暂无在线说明。'));
      }
      body.appendChild(specCard);

      // Shipped Markdown docs
      if (docs.length > 0) {
        const listCard = el('div', { class: 'doc-card' },
          el('div', { class: 'doc-card-head' }, '随包文档 (.md)'),
          ...docs.map((d) => {
            const btn = el('button', { class: 'doc-link-item', type: 'button', title: d.rel_path },
              icon('file'),
              el('span', { style: 'flex:1 1 auto;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;' }, d.title || d.rel_path),
              el('span', { style: 'font-size:10.5px;color:var(--ds-text-muted);font-family:var(--ds-font-mono);' }, formatBytes(d.size_bytes)),
            );
            btn.addEventListener('click', () => void openDocModal(d));
            return btn;
          }),
        );
        body.appendChild(listCard);
      }
    }

    const panel = el('aside', {
      class: `left-panel ${state.collapsed ? 'toolbar-collapsed' : ''}`,
      'aria-label': '页面目录与需求文档',
    }, tabs, body);
    slot.appendChild(panel);
  }

  // Canvas Overlay (click-to-pin + drag-to-box)
  function renderOverlays() {
    const overlay = document.getElementById('ds-annot-overlay');
    const tipSlot = document.getElementById('ds-annot-tip');
    if (!overlay || !tipSlot) return;

    if (!canWrite()) {
      state.annotPlacing = false;
      state.draftPin = null;
    }
    const defaultKind = state.mode === 'specs' && canEditSpecs() ? 'spec' : 'review';
    tipSlot.replaceChildren();
    if (state.annotPlacing) {
      const isoNote = (state.cfg && state.cfg.isolationMode !== 'subdomain') ? ' · 单域名隔离坐标' : '';
      tipSlot.appendChild(el('div', { class: `annot-tip ${defaultKind === 'review' ? 'review' : ''}` },
        `点击打点，或按住拖拽框选区域（Esc 退出）${isoNote}`,
      ));
    }

    overlay.classList.toggle('placing', state.annotPlacing);
    overlay.classList.toggle('placing-review', state.annotPlacing && defaultKind === 'review');
    overlay.replaceChildren();

    const { topLevel } = partitionComments();
    const visible = filterTopLevel(topLevel).filter((c) => {
      if (getPages().length > 1 && c.page_path && c.page_path !== state.currentPage) return false;
      return true;
    });

    const showPins = state.drawerOpen || state.annotPlacing || state.mode === 'specs';
    if (showPins && state.mode !== 'dev') {
      visible.forEach((c, idx) => {
        if (typeof c.anchor_x !== 'number' || typeof c.anchor_y !== 'number') return;
        const kind = c.kind === 'spec' ? 'spec' : 'review';
        const num = c.pin_number || (idx + 1);
        const catLabel = CATEGORIES[c.category] || '';
        const title = `[${kind === 'spec' ? '需求' : '评审'}${catLabel ? '·' + catLabel : ''}] ${c.anchor_label ? c.anchor_label + ' — ' : ''}${c.author_name || '访客'}: ${c.body || ''}`;
        const hasBox = typeof c.anchor_w === 'number' && typeof c.anchor_h === 'number' && c.anchor_w > 0.005 && c.anchor_h > 0.005;

        const focusCard = (e) => {
          e.stopPropagation();
          state.highlightedId = c.id;
          state.drawerOpen = true;
          if (state.mode === 'dev') state.mode = 'review';
          updateLayoutClasses();
          updateFrameGeometry();
          renderOverlays();
          renderRightPanel();
          const card = document.querySelector(`[data-comment-id="${CSS.escape(c.id)}"]`);
          card?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
        };

        if (hasBox) {
          const box = el('div', {
            class: `annot-box ${kind} ${c.resolved ? 'resolved' : ''} ${state.highlightedId === c.id ? 'highlighted' : ''}`,
            style: `left:${(c.anchor_x * 100).toFixed(2)}%;top:${(c.anchor_y * 100).toFixed(2)}%;width:${(c.anchor_w * 100).toFixed(2)}%;height:${(c.anchor_h * 100).toFixed(2)}%;`,
            title,
            role: 'button',
            tabindex: '0',
            'aria-label': `区域批注 ${num}`,
          },
            el('span', { class: 'annot-box-badge' }, `#${num}${c.anchor_label ? ` ${c.anchor_label}` : ''}`),
          );
          box.addEventListener('click', focusCard);
          box.addEventListener('mouseenter', () => {
            if (state.highlightedId !== c.id) {
              state.highlightedId = c.id;
              highlightCardDOM(c.id);
            }
          });
          overlay.appendChild(box);
        } else {
          const pin = el('button', {
            class: `pin ${kind} ${c.resolved ? 'resolved' : ''} ${state.highlightedId === c.id ? 'highlighted' : ''}`,
            type: 'button',
            style: `left:${(c.anchor_x * 100).toFixed(2)}%;top:${(c.anchor_y * 100).toFixed(2)}%;`,
            title,
            'aria-label': `批注 ${num}`,
          }, el('span', undefined, String(num)));
          pin.addEventListener('click', focusCard);
          pin.addEventListener('mouseenter', () => {
            if (state.highlightedId !== c.id) {
              state.highlightedId = c.id;
              highlightCardDOM(c.id);
            }
          });
          overlay.appendChild(pin);
        }
      });
    }

    // Draft composer popover
    if (state.draftPin) {
      const dp = state.draftPin;
      const allowSpec = canEditSpecs();
      let draftKind = dp.kind || (allowSpec && state.mode === 'specs' ? 'spec' : 'review');
      if (draftKind === 'spec' && !allowSpec) draftKind = 'review';

      const anchorRight = dp.x + (dp.w || 0);
      const anchorBottom = dp.y + (dp.h || 0);
      const leftPct = dp.x > 0.58 ? Math.max(2, dp.x * 100 - 34) : Math.min(62, anchorRight * 100 + 2);
      const topPct = dp.y > 0.55 ? Math.max(4, dp.y * 100 - 46) : Math.min(52, anchorBottom * 100 + 2);

      const authorInput = el('input', { class: 'input', type: 'text', placeholder: '你的昵称', value: state.authorName, maxlength: '40' });
      const roleSelect = el('select', { class: 'select', 'aria-label': '角色' },
        ...Object.entries(ROLES).filter(([k]) => k !== 'ai').map(([k, lbl]) =>
          el('option', { value: k, selected: state.authorRole === k }, lbl)),
      );
      const catSelect = el('select', { class: 'select', 'aria-label': '分类' },
        ...Object.entries(CATEGORIES).map(([k, lbl]) =>
          el('option', { value: k, selected: k === (draftKind === 'spec' ? 'business_rule' : 'general') }, lbl)),
      );
      const labelInput = el('input', { class: 'input', type: 'text', placeholder: '目标元素/模块名（如：提交订单按钮）', maxlength: '80' });
      const bodyInput = el('textarea', { class: 'textarea', placeholder: '输入说明或批注（支持轻量 Markdown）…', maxlength: '2000' });
      const persistCheck = el('input', { type: 'checkbox', checked: draftKind === 'spec' });
      const errSlot = el('div', { style: 'color:var(--ds-danger);font-size:11.5px;display:none;' });
      const submitBtn = el('button', { class: `btn ${draftKind === 'spec' ? 'btn-spec' : 'btn-primary'} btn-sm`, type: 'submit' }, '提交');
      const cancelBtn = el('button', { class: 'btn btn-sm', type: 'button' }, '取消');

      const specPill = el('button', {
        class: `kind-pill spec ${draftKind === 'spec' ? 'active' : ''}`,
        type: 'button',
        disabled: !allowSpec,
        title: allowSpec ? '需求说明将跨版本继承' : '仅管理员/授权成员可创建需求说明',
      }, '需求说明');
      const reviewPill = el('button', {
        class: `kind-pill review ${draftKind === 'review' ? 'active' : ''}`,
        type: 'button',
      }, '评审讨论');

      const syncKindUI = () => {
        specPill.classList.toggle('active', draftKind === 'spec');
        reviewPill.classList.toggle('active', draftKind === 'review');
        persistCheck.checked = draftKind === 'spec';
        submitBtn.className = `btn ${draftKind === 'spec' ? 'btn-spec' : 'btn-primary'} btn-sm`;
      };
      specPill.addEventListener('click', () => { if (!allowSpec) return; draftKind = 'spec'; syncKindUI(); });
      reviewPill.addEventListener('click', () => { draftKind = 'review'; syncKindUI(); });

      cancelBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        state.draftPin = null;
        renderOverlays();
      });

      const isBox = dp.w > 0.005 && dp.h > 0.005;
      const composer = el('form', {
        class: 'pin-composer',
        style: `left:${leftPct.toFixed(1)}%;top:${topPct.toFixed(1)}%;`,
      },
        el('div', { class: 'composer-head' },
          el('span', undefined, isBox ? '新建区域标注' : `新建打点批注 (${dp.x.toFixed(2)}, ${dp.y.toFixed(2)})`),
          el('span', { class: 'badge' }, state.currentPage.split('/').pop()),
        ),
        el('div', { class: 'kind-pills' }, specPill, reviewPill),
        el('div', { class: 'composer-row' }, catSelect, roleSelect),
        labelInput,
        authorInput,
        bodyInput,
        el('label', { class: 'check-line' }, persistCheck, '跨版本继承'),
        errSlot,
        el('div', { class: 'row', style: 'justify-content:flex-end;' }, cancelBtn, submitBtn),
      );
      composer.addEventListener('mousedown', (e) => e.stopPropagation());
      composer.addEventListener('click', (e) => e.stopPropagation());
      composer.addEventListener('submit', async (e) => {
        e.preventDefault();
        const author = authorInput.value.trim() || '访客';
        const role = roleSelect.value || 'reviewer';
        const body = bodyInput.value.trim();
        if (!body) {
          errSlot.textContent = '请填写内容';
          errSlot.style.display = 'block';
          return;
        }
        storageSet('devsite:author', author);
        storageSet('devsite:author-role', role);
        state.authorName = author;
        state.authorRole = role;
        submitBtn.disabled = true;
        try {
          const payload = {
            author_name: author,
            author_role: role,
            body,
            kind: draftKind,
            category: catSelect.value || 'general',
            anchor_label: labelInput.value.trim() || undefined,
            persistent: Boolean(persistCheck.checked),
            page_path: state.currentPage || 'index.html',
            version_id: state.cfg.versionId || undefined,
            version_num: state.cfg.version || undefined,
            anchor_x: Number(dp.x.toFixed(4)),
            anchor_y: Number(dp.y.toFixed(4)),
          };
          if (isBox) {
            payload.anchor_w = Number(dp.w.toFixed(4));
            payload.anchor_h = Number(dp.h.toFixed(4));
          }
          await submitComment(payload);
          state.draftPin = null;
          state.annotPlacing = false;
          renderOverlays();
          renderLeftPanel();
          renderRightPanel();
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
  }

  function highlightCardDOM(id) {
    document.querySelectorAll('.comment-card').forEach((n) => {
      n.classList.toggle('highlighted', n.getAttribute('data-comment-id') === id);
    });
  }

  // Right Panel: Either Comments/Specs Drawer OR Developer Handoff Panel
  function renderRightPanel() {
    const drawerSlot = document.getElementById('ds-drawer-slot');
    if (!drawerSlot) return;
    drawerSlot.replaceChildren();
    const rpm = rightPanelMode();
    if (rpm === 'dev') {
      drawerSlot.appendChild(buildDevPanel());
    } else if (rpm === 'comments') {
      drawerSlot.appendChild(buildCommentsDrawer());
    }
  }

  function buildCommentsDrawer() {
    const cfg = state.cfg || {};
    const { topLevel, repliesMap } = partitionComments();
    const filtered = filterTopLevel(topLevel);

    const writable = canWrite();
    if (!writable && state.annotPlacing) state.annotPlacing = false;
    if (!writable && state.draftPin) state.draftPin = null;

    const placeBtn = writable
      ? el('button', {
          class: `btn btn-sm ${state.annotPlacing ? 'btn-spec' : ''}`,
          type: 'button',
        }, icon('pin'), state.annotPlacing ? '退出打点' : '打点批注')
      : el('button', {
          class: 'btn btn-sm btn-primary',
          type: 'button',
        }, '登录后批注');
    placeBtn.addEventListener('click', () => {
      if (!canWrite()) {
        state.loginOpen = true;
        renderLoginModal();
        return;
      }
      state.annotPlacing = !state.annotPlacing;
      if (!state.annotPlacing) state.draftPin = null;
      renderOverlays();
      renderRightPanel();
      renderToolbarOnly();
    });

    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭批注抽屉' }, icon('close'));
    closeBtn.addEventListener('click', () => {
      state.drawerOpen = false;
      state.annotPlacing = false;
      state.draftPin = null;
      if (state.mode === 'specs') state.mode = 'review';
      updateLayoutClasses();
      updateFrameGeometry();
      renderOverlays();
      renderRightPanel();
      renderToolbarOnly();
    });

    const kindTabs = el('div', { class: 'drawer-filters' },
      ...[
        { key: 'all', label: `全部 (${topLevel.length})`, cls: '' },
        { key: 'spec', label: `需求说明 (${topLevel.filter((c) => c.kind === 'spec').length})`, cls: 'spec' },
        { key: 'review', label: `评审讨论 (${topLevel.filter((c) => c.kind !== 'spec').length})`, cls: 'review' },
      ].map((f) => {
        const b = el('button', {
          class: `filter-chip ${f.cls} ${state.kindFilter === f.key ? 'active' : ''}`,
          type: 'button',
        }, f.label);
        b.addEventListener('click', () => {
          state.kindFilter = f.key;
          renderOverlays();
          renderRightPanel();
        });
        return b;
      }),
    );

    const statusBar = el('div', { class: 'drawer-filters', style: 'padding-top:6px;padding-bottom:6px;justify-content:space-between;' },
      el('div', { class: 'row', style: 'gap:4px;' },
        ...[
          { key: 'all', label: '全部状态' },
          { key: 'open', label: '未解决' },
          { key: 'resolved', label: '已解决' },
        ].map((f) => {
          const b = el('button', {
            class: `filter-chip ${state.statusFilter === f.key ? 'active' : ''}`,
            type: 'button',
          }, f.label);
          b.addEventListener('click', () => {
            state.statusFilter = f.key;
            renderOverlays();
            renderRightPanel();
          });
          return b;
        }),
      ),
      getPages().length > 1
        ? (() => {
            const chk = el('input', { type: 'checkbox', checked: state.currentPageOnly });
            chk.addEventListener('change', () => {
              state.currentPageOnly = chk.checked;
              renderOverlays();
              renderRightPanel();
            });
            return el('label', { class: 'check-line', style: 'font-size:11px;' }, chk, '仅当前页');
          })()
        : null,
    );

    const body = el('div', { class: 'drawer-body' });
    if (filtered.length === 0) {
      body.appendChild(el('div', { class: 'empty-note' },
        writable
          ? '暂无匹配批注。点击右上角“打点批注”即可在画布上打点或拖拽框选。'
          : '暂无匹配批注。请先登录后添加标注或回复。'));
    } else {
      filtered.forEach((c, idx) => {
        const kind = c.kind === 'spec' ? 'spec' : 'review';
        const num = c.pin_number || (idx + 1);
        const catLabel = CATEGORIES[c.category] || '';
        const roleLabel = ROLES[c.author_role] || '';
        const isInherited = Boolean(c.persistent && c.version_num && cfg.version && Number(c.version_num) !== Number(cfg.version));
        const replies = repliesMap.get(c.id) || [];

        const toggleBtn = writable
          ? el('button', { class: 'btn btn-xs', type: 'button' }, c.resolved ? '已解决 ↺' : '标记已解决')
          : null;
        if (toggleBtn) {
          toggleBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            void toggleCommentResolved(c);
          });
        }

        const replyBtn = writable
          ? el('button', { class: 'btn btn-xs', type: 'button' }, icon('reply'), `回复${replies.length ? ` (${replies.length})` : ''}`)
          : null;
        if (replyBtn) {
          replyBtn.addEventListener('click', (e) => {
            e.stopPropagation();
            state.replyingToId = state.replyingToId === c.id ? null : c.id;
            renderRightPanel();
          });
        }

        const card = el('article', {
          class: `comment-card ${kind} ${c.resolved ? 'resolved' : ''} ${state.highlightedId === c.id ? 'highlighted' : ''}`,
          'data-comment-id': c.id,
        },
          el('div', { class: 'comment-head' },
            el('span', { class: `badge ${kind}` }, `#${num}`),
            el('span', { class: `badge ${kind}` }, kind === 'spec' ? '需求说明' : '评审讨论'),
            catLabel && catLabel !== '通用' ? el('span', { class: 'badge' }, catLabel) : null,
            isInherited ? el('span', { class: 'badge accent', title: `继承自 v${c.version_num}` }, `v${c.version_num} 继承`) : null,
            el('span', { class: `badge ${c.resolved ? 'ok' : 'warn'}` }, c.resolved ? '已解决' : '待处理'),
          ),
          c.anchor_label ? el('div', { class: 'comment-anchor' }, icon('tag'), c.anchor_label) : null,
          el('div', { class: 'row', style: 'font-size:11.5px;color:var(--ds-text-muted);' },
            el('strong', { style: 'color:var(--ds-text);' }, c.author_name || '访客'),
            roleLabel ? el('span', { class: 'badge' }, roleLabel) : null,
          ),
          renderMarkdown(c.body || ''),
          el('div', { class: 'comment-meta' },
            el('span', undefined, `${c.page_path || 'index.html'} · ${formatRelTime(c.created_at)}`),
            el('div', { class: 'row', style: 'gap:4px;' }, replyBtn, toggleBtn),
          ),
        );

        if (replies.length > 0) {
          const rList = el('div', { class: 'reply-list' });
          for (const rep of replies) {
            rList.appendChild(el('div', { class: 'reply-item' },
              el('div', { class: 'reply-head' },
                el('strong', undefined, rep.author_name || '访客'),
                ROLES[rep.author_role] ? el('span', { class: 'badge' }, ROLES[rep.author_role]) : null,
                el('span', undefined, formatRelTime(rep.created_at)),
              ),
              renderMarkdown(rep.body || ''),
            ));
          }
          card.appendChild(rList);
        }

        if (writable && state.replyingToId === c.id) {
          const repInput = el('textarea', { class: 'textarea', placeholder: '输入回复内容…', style: 'min-height:48px;' });
          const repSend = el('button', { class: 'btn btn-primary btn-xs', type: 'submit' }, '发送回复');
          const repCancel = el('button', { class: 'btn btn-xs', type: 'button' }, '取消');
          repCancel.addEventListener('click', (e) => { e.stopPropagation(); state.replyingToId = null; renderRightPanel(); });
          const repForm = el('form', { class: 'reply-form' },
            repInput,
            el('div', { class: 'row', style: 'justify-content:flex-end;' }, repCancel, repSend),
          );
          repForm.addEventListener('click', (e) => e.stopPropagation());
          repForm.addEventListener('submit', async (e) => {
            e.preventDefault();
            const txt = repInput.value.trim();
            if (!txt) return;
            repSend.disabled = true;
            try {
              await submitComment({
                parent_id: c.id,
                author_name: state.authorName || '访客',
                author_role: state.authorRole || 'reviewer',
                kind: c.kind || 'review',
                body: txt,
                page_path: c.page_path || state.currentPage || 'index.html',
                version_id: cfg.versionId || undefined,
                version_num: cfg.version || undefined,
              });
              state.replyingToId = null;
              renderRightPanel();
            } catch (err) {
              showToast(err.message || '回复失败');
              repSend.disabled = false;
            }
          });
          card.appendChild(repForm);
          setTimeout(() => repInput.focus(), 0);
        }

        card.addEventListener('click', () => {
          state.highlightedId = c.id;
          if (c.page_path && c.page_path !== state.currentPage && getPages().some((p) => p.rel_path === c.page_path)) {
            navigateToPage(c.page_path);
          } else {
            renderOverlays();
            highlightCardDOM(c.id);
          }
        });
        body.appendChild(card);
      });
    }

    const exportURL = cfg.slug
      ? `/api/v1/projects/${encodeURIComponent(cfg.slug)}/spec-brief?format=markdown${cfg.version ? `&version=${encodeURIComponent(String(cfg.version))}` : ''}`
      : '#';
    const foot = el('div', { class: 'drawer-foot' },
      el('span', { style: 'font-size:11.5px;color:var(--ds-text-muted);' }, `${filtered.length} 条记录`),
      cfg.slug
        ? el('a', { class: 'btn btn-sm', href: exportURL, download: `${cfg.slug}-specs.md` }, icon('download'), '导出 SPECS.md')
        : null,
    );

    return el('aside', { class: 'drawer', role: 'dialog', 'aria-modal': 'false', 'aria-label': '批注抽屉' },
      el('div', { class: 'drawer-head' },
        el('div', { class: 'drawer-title' }, `批注 (${topLevel.length})`),
        el('div', { class: 'row' }, placeBtn, closeBtn),
      ),
      kindTabs,
      statusBar,
      body,
      foot,
    );
  }

  // Developer Handoff Panel
  function buildDevPanel() {
    const cfg = state.cfg || {};
    const aiBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, icon('sparkle'), '复制 AI 指令');
    aiBtn.addEventListener('click', copyAIPrompt);

    const closeBtn = el('button', { class: 'btn btn-sm', type: 'button', 'aria-label': '关闭研发交付面板' }, icon('close'));
    closeBtn.addEventListener('click', () => setMode('review'));

    const tabs = el('div', { class: 'dev-tabs' },
      ...[
        { key: 'source', label: '结构与源码' },
        { key: 'tokens', label: '设计规范' },
        { key: 'assets', label: '资产切图' },
        { key: 'diff', label: '版本对比' },
      ].map((t) => {
        const b = el('button', {
          class: `panel-tab ${state.devTab === t.key ? 'active' : ''}`,
          type: 'button',
        }, t.label);
        b.addEventListener('click', () => {
          state.devTab = t.key;
          if (t.key === 'source') {
            if (!state.selectedFile) state.selectedFile = state.currentPage || 'index.html';
            if (/\.html?$/i.test(state.selectedFile)) void loadPageInspect(state.selectedFile);
            void loadFileContent(state.selectedFile);
          } else if (t.key === 'diff' && !state.diffData && !state.diffLoading) {
            void loadDiff();
          }
          renderRightPanel();
        });
        return b;
      }),
    );

    const body = el('div', { class: 'drawer-body' });
    if (state.devTab === 'source') body.appendChild(buildDevSourceTab());
    else if (state.devTab === 'tokens') body.appendChild(buildDevTokensTab());
    else if (state.devTab === 'assets') body.appendChild(buildDevAssetsTab());
    else body.appendChild(buildDevDiffTab());

    return el('aside', { class: 'drawer dev-drawer', role: 'dialog', 'aria-modal': 'false', 'aria-label': '研发交付面板' },
      el('div', { class: 'drawer-head' },
        el('div', { class: 'drawer-title' }, icon('code'), '研发交付'),
        el('div', { class: 'row' }, aiBtn, closeBtn),
      ),
      tabs,
      body,
    );
  }

  function buildDevSourceTab() {
    const wrap = el('div', { class: 'dev-section' });
    const pages = getPages();
    const docs = getDocs();
    const allFiles = [];
    const seen = new Set();
    const addFile = (p, group) => {
      if (!p || seen.has(p)) return;
      seen.add(p);
      allFiles.push({ path: p, group });
    };
    addFile(state.currentPage || 'index.html', 'HTML 页面');
    for (const p of pages) addFile(p.rel_path, 'HTML 页面');
    for (const f of state.knownExtraFiles) addFile(f, '样式 / 脚本');
    for (const d of docs) addFile(d.rel_path, '文档');

    if (!state.selectedFile) state.selectedFile = allFiles[0]?.path || 'index.html';

    const sel = el('select', { class: 'select', 'aria-label': '选择源码文件' },
      ...allFiles.map((f) => el('option', { value: f.path, selected: f.path === state.selectedFile }, `[${f.group}] ${f.path}`)),
    );
    sel.addEventListener('change', () => {
      state.selectedFile = sel.value;
      if (/\.html?$/i.test(sel.value)) void loadPageInspect(sel.value);
      void loadFileContent(sel.value);
      renderRightPanel();
    });
    wrap.appendChild(sel);

    const isHTML = /\.html?$/i.test(state.selectedFile);
    const insp = isHTML ? state.inspectCache[state.selectedFile] : null;
    if (isHTML) {
      const outline = el('div', { class: 'outline-card' },
        el('div', { class: 'dev-section-title' }, '页面结构大纲'),
      );
      if (state.inspectLoading && !insp) {
        outline.appendChild(el('div', { style: 'font-size:12px;color:var(--ds-text-muted);' }, '正在解析页面结构…'));
      } else if (insp) {
        if (Array.isArray(insp.headings) && insp.headings.length > 0) {
          outline.appendChild(el('div', { class: 'outline-list' },
            ...insp.headings.map((h) =>
              el('div', { style: `padding-left:${Math.max(0, (h.level - 1) * 10)}px;` },
                el('span', { class: 'badge', style: 'margin-right:4px;' }, `H${h.level}`),
                h.text,
              )),
          ));
        }
        if (Array.isArray(insp.buttons) && insp.buttons.length > 0) {
          outline.appendChild(el('div', { style: 'font-size:11px;color:var(--ds-text-muted);font-weight:600;' }, '交互按钮'));
          outline.appendChild(el('div', { class: 'outline-chip-row' },
            ...insp.buttons.map((b) => el('span', { class: 'badge accent' }, b)),
          ));
        }
        if (Array.isArray(insp.forms) && insp.forms.length > 0) {
          outline.appendChild(el('div', { style: 'font-size:11px;color:var(--ds-text-muted);font-weight:600;' }, '表单字段'));
          outline.appendChild(el('table', { class: 'data-table' },
            el('thead', undefined, el('tr', undefined, el('th', undefined, '字段'), el('th', undefined, '类型'), el('th', undefined, '提示'))),
            el('tbody', undefined,
              ...insp.forms.map((f) => el('tr', undefined,
                el('td', undefined, f.label || f.name || f.tag),
                el('td', { style: 'font-family:var(--ds-font-mono);font-size:11px;' }, f.type || f.tag),
                el('td', { style: 'color:var(--ds-text-muted);' }, f.placeholder || (f.required ? '必填' : '')),
              )),
            ),
          ));
        }
        if ((!insp.headings || !insp.headings.length) && (!insp.buttons || !insp.buttons.length) && (!insp.forms || !insp.forms.length)) {
          outline.appendChild(el('div', { style: 'font-size:12px;color:var(--ds-text-muted);' }, '未提取到结构化大纲元素。'));
        }
      } else {
        outline.appendChild(el('div', { style: 'font-size:12px;color:var(--ds-text-muted);' }, '暂无解析数据。'));
      }
      wrap.appendChild(outline);
    }

    const fileData = state.fileCache[state.selectedFile];
    const codeWrap = el('div', { class: 'code-wrap' });
    const copyCodeBtn = el('button', { class: 'btn btn-xs', type: 'button', disabled: !fileData || !fileData.content }, icon('copy'), '复制源码');
    copyCodeBtn.addEventListener('click', () => {
      if (fileData && fileData.content) void copyText(fileData.content, '已复制源码');
    });
    codeWrap.appendChild(el('div', { class: 'code-head' },
      el('span', { style: 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap;' }, state.selectedFile),
      copyCodeBtn,
    ));
    if (state.fileLoading && !fileData) {
      codeWrap.appendChild(el('div', { class: 'empty-note' }, '正在加载源码…'));
    } else if (fileData && fileData.error) {
      codeWrap.appendChild(el('div', { class: 'empty-note' }, fileData.error));
    } else if (fileData) {
      codeWrap.appendChild(renderCodeTable(fileData.content || '', state.selectedFile));
      if (fileData.truncated) {
        codeWrap.appendChild(el('div', { class: 'badge warn', style: 'margin:6px 10px;' }, '文件超过 512KB，内容已截断'));
      }
    }
    wrap.appendChild(codeWrap);
    return wrap;
  }

  function buildDevTokensTab() {
    const tokens = getTokens();
    const wrap = el('div', { class: 'dev-section' });

    // Merge unique colors from colors list + color CSS vars
    const colorSet = new Set(tokens.colors);
    for (const v of tokens.variables) {
      if (looksLikeColor(v.value)) colorSet.add(v.value.trim());
    }
    const colors = Array.from(colorSet);

    wrap.appendChild(el('div', { class: 'dev-section-title' }, `色板 (${colors.length}) · 点击复制`));
    if (colors.length > 0) {
      const grid = el('div', { class: 'swatch-grid' });
      for (const c of colors) {
        const sw = el('button', { class: 'swatch', type: 'button', title: `点击复制 ${c}` },
          el('div', { class: 'swatch-color', style: `background:${c};` }),
          el('div', { class: 'swatch-meta' }, c),
        );
        sw.addEventListener('click', () => void copyText(c, `已复制色值 ${c}`));
        grid.appendChild(sw);
      }
      wrap.appendChild(grid);
    } else {
      wrap.appendChild(el('div', { class: 'empty-note' }, '未提取到显式色值。'));
    }

    wrap.appendChild(el('div', { class: 'dev-section-title', style: 'margin-top:6px;' }, `CSS 变量 (${tokens.variables.length})`));
    if (tokens.variables.length > 0) {
      const tbl = el('table', { class: 'data-table' },
        el('thead', undefined, el('tr', undefined, el('th', undefined, '变量名'), el('th', undefined, '值'))),
        el('tbody', undefined,
          ...tokens.variables.map((v) => {
            const nameBtn = el('button', { class: 'mono-click', type: 'button' }, v.name);
            nameBtn.addEventListener('click', () => void copyText(`var(${v.name})`, `已复制 var(${v.name})`));
            const valBtn = el('button', { class: 'mono-click', type: 'button' },
              looksLikeColor(v.value) ? el('span', { class: 'inline-dot', style: `background:${v.value};` }) : null,
              v.value,
            );
            valBtn.addEventListener('click', () => void copyText(v.value, `已复制 ${v.value}`));
            return el('tr', undefined, el('td', undefined, nameBtn), el('td', undefined, valBtn));
          }),
        ),
      );
      wrap.appendChild(tbl);
    } else {
      wrap.appendChild(el('div', { class: 'empty-note' }, '未提取到 CSS 自定义变量。'));
    }

    wrap.appendChild(el('div', { class: 'dev-section-title', style: 'margin-top:6px;' }, `字体 (${tokens.fonts.length})`));
    if (tokens.fonts.length > 0) {
      const fontList = el('div', { class: 'outline-card' },
        ...tokens.fonts.map((f) => {
          const fb = el('button', { class: 'mono-click', type: 'button' }, f);
          fb.addEventListener('click', () => void copyText(f, '已复制字体栈'));
          return fb;
        }),
      );
      wrap.appendChild(fontList);
    } else {
      wrap.appendChild(el('div', { class: 'empty-note' }, '未提取到显式字体定义。'));
    }
    return wrap;
  }

  function buildDevAssetsTab() {
    const cfg = state.cfg || {};
    const assets = getAssets();
    const wrap = el('div', { class: 'dev-section' });
    const totalSize = assets.reduce((acc, a) => acc + (Number(a.size_bytes) || 0), 0);
    const zipURL = cfg.slug
      ? `/api/v1/projects/${encodeURIComponent(cfg.slug)}/assets.zip${cfg.version ? `?version=${encodeURIComponent(String(cfg.version))}` : ''}`
      : '#';

    wrap.appendChild(el('div', { class: 'row', style: 'justify-content:space-between;' },
      el('span', { style: 'font-size:12px;color:var(--ds-text-secondary);' }, `共 ${assets.length} 个资产 · ${formatBytes(totalSize)}`),
      cfg.slug && assets.length > 0
        ? el('a', { class: 'btn btn-primary btn-sm', href: zipURL, download: `${cfg.slug}-assets.zip` }, icon('download'), '打包下载全部资产 (.zip)')
        : null,
    ));

    if (assets.length === 0) {
      wrap.appendChild(el('div', { class: 'empty-note' }, '当前版本不包含独立图片、SVG 或字体资产。'));
      return wrap;
    }

    const grid = el('div', { class: 'asset-grid' });
    for (const a of assets) {
      const ct = String(a.content_type || '').toLowerCase();
      const isImg = ct.startsWith('image/') || /\.(png|jpe?g|webp|gif|svg|ico)$/i.test(a.rel_path || '');
      const thumb = el('div', { class: 'asset-thumb' });
      if (isImg) {
        const img = el('img', { src: buildRawPageURL(a.rel_path), alt: a.rel_path, loading: 'lazy' });
        img.addEventListener('error', () => { thumb.replaceChildren(icon('image')); });
        thumb.appendChild(img);
      } else {
        thumb.appendChild(icon('file'));
      }
      const copyBtn = el('button', { class: 'btn btn-xs', type: 'button' }, '复制路径');
      copyBtn.addEventListener('click', () => void copyText(a.rel_path, '已复制资产路径'));

      grid.appendChild(el('div', { class: 'asset-card' },
        thumb,
        el('div', { class: 'asset-info' },
          el('div', { class: 'asset-name', title: a.rel_path }, a.rel_path.split('/').pop()),
          el('div', { class: 'asset-meta' }, `${ct.split('/')[1] || 'file'} · ${formatBytes(a.size_bytes)}`),
          copyBtn,
        ),
      ));
    }
    wrap.appendChild(grid);
    return wrap;
  }

  function buildDevDiffTab() {
    const cfg = state.cfg || {};
    const versions = Array.isArray(cfg.versions) ? cfg.versions : [];
    const wrap = el('div', { class: 'dev-section' });
    if (versions.length < 2) {
      wrap.appendChild(el('div', { class: 'empty-note' }, '至少需要 2 个版本才能进行版本对比。'));
      return wrap;
    }

    const verNums = versions.map((v) => Number(typeof v === 'object' ? (v.version_num ?? v.version) : v)).filter((n) => n > 0);
    if (!state.diffTo) state.diffTo = Number(cfg.version) || verNums[0];
    if (!state.diffFrom) state.diffFrom = verNums.find((n) => n < state.diffTo) || verNums[verNums.length - 1];

    const fromSel = el('select', { class: 'select', 'aria-label': '对比起始版本' },
      ...verNums.map((n) => el('option', { value: String(n), selected: n === state.diffFrom }, `v${n}`)),
    );
    const toSel = el('select', { class: 'select', 'aria-label': '对比目标版本' },
      ...verNums.map((n) => el('option', { value: String(n), selected: n === state.diffTo }, `v${n}`)),
    );
    const goBtn = el('button', { class: 'btn btn-primary btn-sm', type: 'button' }, '对比');
    goBtn.addEventListener('click', () => {
      state.diffFrom = Number(fromSel.value);
      state.diffTo = Number(toSel.value);
      void loadDiff();
    });

    wrap.appendChild(el('div', { class: 'row', style: 'flex-wrap:nowrap;' },
      fromSel,
      el('span', { style: 'color:var(--ds-text-muted);' }, '→'),
      toSel,
      goBtn,
    ));

    if (state.diffLoading) {
      wrap.appendChild(el('div', { class: 'empty-note' }, '正在计算版本差异…'));
      return wrap;
    }
    if (state.diffError) {
      wrap.appendChild(el('div', { class: 'gate-error' }, state.diffError));
      return wrap;
    }
    const d = state.diffData;
    if (!d) {
      wrap.appendChild(el('div', { class: 'empty-note' }, '点击“对比”查看文件与标注变更。'));
      return wrap;
    }

    const s = d.summary || {};
    wrap.appendChild(el('div', { class: 'row' },
      el('span', { class: 'badge ok' }, `+${s.added || 0} 新增`),
      el('span', { class: 'badge warn' }, `~${s.modified || 0} 修改`),
      el('span', { class: 'badge danger' }, `-${s.removed || 0} 删除`),
      el('span', { class: 'badge' }, `=${s.unchanged || 0} 未变`),
    ));

    const cd = d.comments || d.comment_diff || null;
    if (cd) {
      wrap.appendChild(el('div', { class: 'outline-card', style: 'padding:8px 10px;' },
        el('div', { style: 'font-size:11.5px;color:var(--ds-text-secondary);' },
          `需求标注: +${cd.added_specs || 0} / 解决 ${cd.resolved_specs || 0} · 评审讨论: +${cd.added_reviews || 0} / 解决 ${cd.resolved_reviews || 0}`),
      ));
    }

    const files = Array.isArray(d.files) ? d.files.filter((f) => f.status !== 'unchanged') : [];
    if (files.length === 0) {
      wrap.appendChild(el('div', { class: 'empty-note' }, '两个版本之间没有文件内容变更。'));
      return wrap;
    }

    for (const f of files) {
      const expanded = Boolean(state.diffExpanded[f.rel_path]);
      const stCls = f.status === 'added' ? 'ok' : (f.status === 'removed' ? 'danger' : 'warn');
      const stLbl = f.status === 'added' ? '新增' : (f.status === 'removed' ? '删除' : '修改');
      const card = el('div', { class: 'diff-card' });
      const head = el('button', { class: 'diff-card-head', type: 'button' },
        el('span', { style: 'font-family:var(--ds-font-mono);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;' }, f.rel_path),
        el('div', { class: 'row', style: 'flex-wrap:nowrap;' },
          f.role ? el('span', { class: 'badge' }, f.role) : null,
          el('span', { class: `badge ${stCls}` }, stLbl),
        ),
      );
      head.addEventListener('click', () => {
        state.diffExpanded[f.rel_path] = !expanded;
        renderRightPanel();
      });
      card.appendChild(head);

      const rawDiff = f.unified_diff || (Array.isArray(f.diff_lines) ? f.diff_lines.join('\n') : (f.diff_lines || ''));
      if (expanded) {
        if (rawDiff) {
          const pre = el('div', { class: 'diff-pre' });
          for (const line of String(rawDiff).split('\n')) {
            let cls = 'diff-line';
            if (line.startsWith('+') && !line.startsWith('+++')) cls += ' add';
            else if (line.startsWith('-') && !line.startsWith('---')) cls += ' del';
            else if (line.startsWith('@@')) cls += ' hunk';
            pre.appendChild(el('div', { class: cls }, line || ' '));
          }
          card.appendChild(pre);
        } else if (f.diff_note) {
          card.appendChild(el('div', { class: 'empty-note', style: 'padding:8px;' }, f.diff_note));
        }
      }
      wrap.appendChild(card);
    }
    return wrap;
  }

  function renderViewer() {
    const cfg = state.cfg || {};
    const iframeSrc = isSafeURL(cfg.iframeSrc) ? cfg.iframeSrc : '';
    state.currentPage = extractEntryPath(iframeSrc);
    if (!state.currentRoute) state.currentRoute = state.currentPage;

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

    const calcNorm = (ev) => {
      const rect = (iframeRef || overlay).getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return { x: 0, y: 0 };
      return {
        x: Math.max(0, Math.min(1, (ev.clientX - rect.left) / rect.width)),
        y: Math.max(0, Math.min(1, (ev.clientY - rect.top) / rect.height)),
      };
    };

    overlay.addEventListener('mousedown', (e) => {
      if (!state.annotPlacing || e.button !== 0) return;
      if (!canWrite()) {
        state.annotPlacing = false;
        state.loginOpen = true;
        renderOverlays();
        renderRightPanel();
        renderLoginModal();
        return;
      }
      if (e.target.closest('.pin-composer, .pin, .annot-box')) return;
      e.preventDefault();
      const pt = calcNorm(e);
      dragStart = { x: pt.x, y: pt.y, clientX: e.clientX, clientY: e.clientY, moved: false };
      if (dragBoxEl) { dragBoxEl.remove(); dragBoxEl = null; }
    });

    overlay.addEventListener('mousemove', (e) => {
      if (!dragStart || !state.annotPlacing) return;
      const dist = Math.hypot(e.clientX - dragStart.clientX, e.clientY - dragStart.clientY);
      if (dist >= 6) dragStart.moved = true;
      if (!dragStart.moved) return;
      const cur = calcNorm(e);
      const lx = Math.min(dragStart.x, cur.x);
      const ly = Math.min(dragStart.y, cur.y);
      const lw = Math.abs(cur.x - dragStart.x);
      const lh = Math.abs(cur.y - dragStart.y);
      if (!dragBoxEl) {
        dragBoxEl = el('div', { class: 'drag-preview' });
        overlay.appendChild(dragBoxEl);
      }
      dragBoxEl.style.left = `${(lx * 100).toFixed(2)}%`;
      dragBoxEl.style.top = `${(ly * 100).toFixed(2)}%`;
      dragBoxEl.style.width = `${(lw * 100).toFixed(2)}%`;
      dragBoxEl.style.height = `${(lh * 100).toFixed(2)}%`;
    });

    const finishDrag = (e) => {
      if (!dragStart) return;
      const start = dragStart;
      dragStart = null;
      if (dragBoxEl) { dragBoxEl.remove(); dragBoxEl = null; }
      if (!canWrite()) {
        state.annotPlacing = false;
        state.draftPin = null;
        state.loginOpen = true;
        renderOverlays();
        renderRightPanel();
        renderLoginModal();
        return;
      }
      const cur = calcNorm(e);
      const defaultKind = state.mode === 'specs' && canEditSpecs() ? 'spec' : 'review';
      if (start.moved) {
        const lx = Math.min(start.x, cur.x);
        const ly = Math.min(start.y, cur.y);
        const lw = Math.abs(cur.x - start.x);
        const lh = Math.abs(cur.y - start.y);
        state.draftPin = { x: lx, y: ly, w: lw, h: lh, kind: defaultKind };
      } else {
        state.draftPin = { x: start.x, y: start.y, w: 0, h: 0, kind: defaultKind };
      }
      renderOverlays();
    };
    window.addEventListener('mouseup', finishDrag);

    frameRef = el('div', { class: 'viewport-frame' }, iframeRef, skeleton, overlay);

    const stage = el('main', {
      id: 'ds-stage',
      class: `stage ${state.collapsed ? 'toolbar-collapsed' : ''} ${state.viewport === 'auto' ? 'vp-auto' : ''}`,
    }, el('div', { class: 'viewport-outer' }, frameRef));

    const tbContainer = el('div', { id: 'ds-toolbar-container' });
    const leftSlot = el('div', { id: 'ds-left-slot' });
    const tipSlot = el('div', { id: 'ds-annot-tip' });
    const drawerSlot = el('div', { id: 'ds-drawer-slot' });

    root.replaceChildren(tbContainer, leftSlot, tipSlot, stage, drawerSlot);
    updateLayoutClasses();
    renderToolbarOnly();
    renderLeftPanel();
    updateFrameGeometry();
    renderOverlays();
    renderRightPanel();
    renderDimLabel();
    renderQRModal();
    renderLoginModal();
    void enrichMeta();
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
    updateLayoutClasses();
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
      if (dragStart) { dragStart = null; if (dragBoxEl) { dragBoxEl.remove(); dragBoxEl = null; } return; }
      if (state.loginOpen) { state.loginOpen = false; renderLoginModal(); return; }
      if (state.docModal) { state.docModal = null; renderDocModal(); return; }
      if (state.qrOpen) { state.qrOpen = false; renderQRModal(); return; }
      if (state.draftPin) { state.draftPin = null; renderOverlays(); return; }
      if (state.annotPlacing) { state.annotPlacing = false; renderOverlays(); renderRightPanel(); renderToolbarOnly(); return; }
      if (state.mode === 'dev') { setMode('review'); return; }
      if (state.drawerOpen) { state.drawerOpen = false; updateLayoutClasses(); updateFrameGeometry(); renderOverlays(); renderRightPanel(); renderToolbarOnly(); return; }
      return;
    }
    if (typing || !state.cfg || state.cfg.locked || state.cfg.expired || state.cfg.notFound) return;
    const k = e.key.toLowerCase();
    if (k === 'h') {
      state.collapsed = !state.collapsed;
      storageSet('devsite:toolbar-collapsed', state.collapsed ? '1' : '0');
      updateLayoutClasses();
      updateFrameGeometry();
      renderToolbarOnly();
      renderLeftPanel();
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
      if (state.mode === 'dev') state.mode = 'review';
      state.drawerOpen = !state.drawerOpen;
      updateLayoutClasses();
      updateFrameGeometry();
      renderOverlays();
      renderRightPanel();
      renderToolbarOnly();
    } else if (k === 'p') {
      state.leftOpen = !state.leftOpen;
      state.leftUserToggled = true;
      updateLayoutClasses();
      updateFrameGeometry();
      renderToolbarOnly();
      renderLeftPanel();
    } else if (k === 'd') {
      setMode(state.mode === 'dev' ? 'review' : 'dev');
    } else if (k === 's') {
      setMode(state.mode === 'specs' ? 'review' : 'specs');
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
        demandStatus: data.demand_status,
        folder: data.folder,
        tags: data.tags,
        specMarkdown: data.spec_markdown,
        canEditSpecs: Boolean(data.can_edit_specs),
        pages: data.pages,
        docs: data.docs,
        assets: data.assets,
        designTokens: data.design_tokens,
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
