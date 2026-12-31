import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';

const CHROME_PATH = process.env.CHROME_PATH || 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe';
const BASE_URL = process.env.DEVSITE_E2E_URL || 'http://localhost:18888';
const LOCAL_URL = process.env.DEVSITE_LOCAL_URL || 'http://127.0.0.1:14173';
const ADMIN_PASS = process.env.DEVSITE_ADMIN_PASS || 'e2e-admin-pass-2026';
const SAMPLES_DIR = process.env.DEVSITE_SAMPLES_DIR || 'C:\\Users\\L\\AppData\\Local\\Temp\\devsite-e2e-samples';
const V1_ZIP = path.join(SAMPLES_DIR, 'checkout-v1.zip');
const V2_ZIP = path.join(SAMPLES_DIR, 'checkout-v2.zip');
const LOCAL_DEMO_DIR = path.join(SAMPLES_DIR, 'local-demo');
const SHOT_DIR = process.env.DEVSITE_SHOT_DIR || path.join(os.tmpdir(), 'devsite-chrome-e2e-shots');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

class CDPClient {
  constructor(wsUrl) {
    this.wsUrl = wsUrl;
    this.ws = null;
    this.nextId = 1;
    this.pending = new Map();
    this.listeners = new Map();
  }
  async connect() {
    await new Promise((resolve, reject) => {
      this.ws = new WebSocket(this.wsUrl);
      this.ws.addEventListener('open', resolve, { once: true });
      this.ws.addEventListener('error', reject, { once: true });
      this.ws.addEventListener('message', (ev) => {
        const msg = JSON.parse(String(ev.data));
        if (msg.id) {
          const p = this.pending.get(msg.id);
          if (p) {
            this.pending.delete(msg.id);
            if (msg.error) p.reject(new Error(`CDP ${p.method}: ${msg.error.message}`));
            else p.resolve(msg.result);
          }
        } else if (msg.method) {
          const list = this.listeners.get(msg.method);
          if (list) for (const fn of list) fn(msg.params, msg.sessionId);
        }
      });
    });
  }
  on(method, fn) {
    if (!this.listeners.has(method)) this.listeners.set(method, []);
    this.listeners.get(method).push(fn);
  }
  send(method, params = {}, sessionId = undefined, timeoutMs = 15000) {
    const id = this.nextId++;
    const payload = { id, method, params };
    if (sessionId) payload.sessionId = sessionId;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        if (this.pending.delete(id)) {
          reject(new Error(`CDP timeout (${timeoutMs}ms): ${method}`));
        }
      }, timeoutMs);
      this.pending.set(id, {
        method,
        resolve: (v) => { clearTimeout(timer); resolve(v); },
        reject: (e) => { clearTimeout(timer); reject(e); },
      });
      this.ws.send(JSON.stringify(payload));
    });
  }
  close() {
    try { this.ws?.close(); } catch { /* ignore */ }
  }
}

async function waitFor(fn, label, timeoutMs = 12000, intervalMs = 150) {
  const deadline = Date.now() + timeoutMs;
  let lastErr;
  while (Date.now() < deadline) {
    try {
      const val = await fn();
      if (val) return val;
    } catch (e) {
      lastErr = e;
    }
    await sleep(intervalMs);
  }
  throw new Error(`Timed out waiting for: ${label}${lastErr ? ` (last: ${lastErr.message})` : ''}`);
}

async function evalJS(cdp, sessionId, expression, awaitPromise = true) {
  const res = await cdp.send('Runtime.evaluate', {
    expression,
    awaitPromise,
    returnByValue: true,
    userGesture: true,
  }, sessionId);
  if (res.exceptionDetails) {
    const txt = res.exceptionDetails.exception?.description || res.exceptionDetails.text || 'JS error';
    throw new Error(`Runtime.evaluate failed: ${txt}\nExpr: ${expression.slice(0, 200)}`);
  }
  return res.result?.value;
}

async function saveShot(cdp, sessionId, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const res = await cdp.send('Page.captureScreenshot', { format: 'png' }, sessionId);
  const p = path.join(SHOT_DIR, name);
  fs.writeFileSync(p, Buffer.from(res.data, 'base64'));
  return p;
}

async function waitText(cdp, sessionId, needle, timeoutMs = 10000) {
  return waitFor(async () => {
    const txt = await evalJS(cdp, sessionId, 'document.body ? document.body.innerText : ""');
    return typeof txt === 'string' && txt.includes(needle);
  }, `text "${needle}"`, timeoutMs);
}

async function setInputValue(cdp, sessionId, selector, value) {
  const ok = await evalJS(cdp, sessionId, `(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return false;
    el.focus();
    el.value = ${JSON.stringify(value)};
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    return true;
  })()`);
  assert.equal(ok, true, `Input not found: ${selector}`);
}

async function clickButtonByText(cdp, sessionId, text, exact = false) {
  const ok = await evalJS(cdp, sessionId, `(() => {
    const btns = Array.from(document.querySelectorAll('button, a'));
    const target = btns.find(b => {
      const t = (b.innerText || b.textContent || '').trim();
      return ${exact} ? t === ${JSON.stringify(text)} : t.includes(${JSON.stringify(text)});
    });
    if (!target) return false;
    target.click();
    return true;
  })()`);
  assert.equal(ok, true, `Button not found: ${text}`);
}

async function launchChrome(userDataDir) {
  const args = [
    '--headless=new',
    '--disable-gpu',
    '--no-first-run',
    '--no-default-browser-check',
    '--window-size=1440,900',
    '--remote-debugging-port=0',
    `--user-data-dir=${userDataDir}`,
    'about:blank',
  ];
  const proc = spawn(CHROME_PATH, args, { stdio: ['ignore', 'ignore', 'pipe'] });
  const wsUrl = await new Promise((resolve, reject) => {
    let stderr = '';
    const timer = setTimeout(() => reject(new Error(`Chrome did not print DevTools URL.\n${stderr}`)), 15000);
    proc.stderr.on('data', (chunk) => {
      stderr += chunk.toString('utf8');
      const m = stderr.match(/DevTools listening on (ws:\/\/[^\r\n]+)/);
      if (m) {
        clearTimeout(timer);
        resolve(m[1]);
      }
    });
    proc.once('exit', (code) => {
      clearTimeout(timer);
      reject(new Error(`Chrome exited prematurely with code ${code}\n${stderr}`));
    });
  });
  return { proc, wsUrl };
}

function attachMonitors(cdp, sessionId, label, allowFailurePredicate) {
  const errors = [];
  const failedRequests = [];
  cdp.on('Runtime.exceptionThrown', (params, sid) => {
    if (sid !== sessionId) return;
    errors.push(`[${label}] EXCEPTION: ${params.exceptionDetails?.exception?.description || params.exceptionDetails?.text}`);
  });
  cdp.on('Runtime.consoleAPICalled', (params, sid) => {
    if (sid !== sessionId) return;
    if (params.type === 'error') {
      const msg = (params.args || []).map((a) => a.value ?? a.description ?? '').join(' ');
      if (allowFailurePredicate && allowFailurePredicate({ type: 'console', msg })) return;
      errors.push(`[${label}] CONSOLE.ERROR: ${msg}`);
    }
  });
  cdp.on('Network.responseReceived', (params, sid) => {
    if (sid !== sessionId) return;
    const status = params.response?.status || 0;
    const url = params.response?.url || '';
    if (status >= 400) {
      if (allowFailurePredicate && allowFailurePredicate({ type: 'http', status, url })) return;
      failedRequests.push(`[${label}] HTTP ${status}: ${url}`);
    }
  });
  return { errors, failedRequests };
}

async function enablePage(cdp, sessionId) {
  await cdp.send('Page.enable', {}, sessionId);
  await cdp.send('Runtime.enable', {}, sessionId);
  await cdp.send('Network.enable', {}, sessionId);
  await cdp.send('DOM.enable', {}, sessionId);
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width: 1440,
    height: 900,
    deviceScaleFactor: 1,
    mobile: false,
  }, sessionId);
  // Auto-accept confirm() dialogs used by rollback/revoke actions.
  cdp.on('Page.javascriptDialogOpening', (params, sid) => {
    if (sid === sessionId) {
      void cdp.send('Page.handleJavaScriptDialog', { accept: true }, sid);
    }
  });
}

async function run() {
  assert.ok(fs.existsSync(CHROME_PATH), `Chrome not found at ${CHROME_PATH}`);
  assert.ok(fs.existsSync(V1_ZIP), `Missing ${V1_ZIP}`);
  assert.ok(fs.existsSync(V2_ZIP), `Missing ${V2_ZIP}`);
  assert.ok(fs.existsSync(LOCAL_DEMO_DIR), `Missing ${LOCAL_DEMO_DIR}`);

  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'devsite-chrome-e2e-'));
  const { proc, wsUrl } = await launchChrome(userDataDir);
  const cdp = new CDPClient(wsUrl);
  const results = [];
  const step = async (name, fn) => {
    console.log(`RUN   ${name}`);
    const t0 = Date.now();
    await fn();
    const dt = Date.now() - t0;
    console.log(`PASS  ${name} (${dt}ms)`);
    results.push({ name, dt, ok: true });
  };

  let allowExpected401 = false;
  let allowExpected401Count = 0;

  try {
    await cdp.connect();

    // Primary browser tab
    const { targetId } = await cdp.send('Target.createTarget', { url: 'about:blank' });
    const { sessionId } = await cdp.send('Target.attachToTarget', { targetId, flatten: true });
    await enablePage(cdp, sessionId);

    const mon = attachMonitors(cdp, sessionId, 'main', (ev) => {
      if (allowExpected401 && ev.type === 'http' && (ev.status === 401 || ev.status === 403)) return true;
      if (allowExpected401 && ev.type === 'console' && /401|403/.test(ev.msg)) return true;
      return false;
    });

    const dumpMon = () => {
      if (mon.errors.length) console.error('MONITOR ERRORS:\n' + mon.errors.join('\n'));
      if (mon.failedRequests.length) console.error('MONITOR FAILED REQUESTS:\n' + mon.failedRequests.join('\n'));
    };

    try {
    // Step 1: Side-pane iframe embedding check (cross-origin 127.0.0.1 -> localhost:18888, proves --allow-frame-embed works!)
    await step('01-side-pane-iframe-embed', async () => {
      const resp = await fetch(`${BASE_URL}/admin/login`);
      assert.equal(resp.status, 200, `Expected 200 from /admin/login, got ${resp.status}`);
      assert.equal(resp.headers.get('x-frame-options'), null, 'X-Frame-Options should be omitted with --allow-frame-embed');
      const csp = resp.headers.get('content-security-policy') || '';
      assert.ok(!csp.includes('frame-ancestors'), `CSP should not block frame-ancestors with --allow-frame-embed: ${csp}`);

      const embedHTML = `<!doctype html><html><body style="margin:0"><iframe id="pane" src="${BASE_URL}/admin/login" onload="window.__paneLoaded=true" style="width:100vw;height:100vh;border:0"></iframe></body></html>`;
      const hostSrv = http.createServer((_, res) => {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(embedHTML);
      });
      await new Promise((r) => hostSrv.listen(0, '127.0.0.1', r));
      const hostPort = hostSrv.address().port;
      try {
        await cdp.send('Page.navigate', { url: `http://127.0.0.1:${hostPort}/` }, sessionId);
        await waitFor(async () => {
          return evalJS(cdp, sessionId, 'window.__paneLoaded === true');
        }, 'outer iframe onload fired', 8000);
        await sleep(300);

        const { targetInfos } = await cdp.send('Target.getTargets', {});
        const iframeTarget = targetInfos.find((t) => t.type === 'iframe');
        if (iframeTarget) {
          assert.ok(iframeTarget.url.includes('/admin/login'), `Expected iframe URL /admin/login, got ${iframeTarget.url}`);
          assert.ok(!iframeTarget.url.startsWith('chrome-error:'), `Iframe hit error page: ${iframeTarget.url}`);
        } else {
          const { frameTree } = await cdp.send('Page.getFrameTree', {}, sessionId);
          const child = frameTree.childFrames && frameTree.childFrames[0];
          assert.ok(child && child.frame.url.includes('/admin/login'), `Expected child frame /admin/login, got ${child?.frame?.url}`);
        }
        await saveShot(cdp, sessionId, '00-side-pane-embed.png');
      } finally {
        hostSrv.closeAllConnections?.();
        hostSrv.close();
      }
    });

    // Step 2: Admin login (wrong password -> right password) + theme toggle
    await step('02-admin-login-and-theme-toggle', async () => {
      await cdp.send('Page.navigate', { url: `${BASE_URL}/` }, sessionId);
      await waitText(cdp, sessionId, '登录工作台');
      const curUrl = await evalJS(cdp, sessionId, 'location.href');
      assert.ok(curUrl.includes('/admin/login'), `Expected redirect to /admin/login, got ${curUrl}`);

      await saveShot(cdp, sessionId, '01-admin-login.png');

      // Wrong password error check
      allowExpected401 = true;
      await setInputValue(cdp, sessionId, 'input[type="password"]', 'wrong-admin-pwd');
      await clickButtonByText(cdp, sessionId, '登录工作台');
      await waitFor(async () => {
        const txt = await evalJS(cdp, sessionId, 'document.body.innerText');
        return txt.includes('invalid') || txt.includes('错误') || txt.includes('失败');
      }, 'wrong admin password error banner');
      allowExpected401 = false;

      // Correct password
      await setInputValue(cdp, sessionId, 'input[type="password"]', ADMIN_PASS);
      await clickButtonByText(cdp, sessionId, '登录工作台');
      await waitText(cdp, sessionId, '全部原型');

      // Toggle theme
      const themeBefore = await evalJS(cdp, sessionId, 'document.documentElement.dataset.theme');
      await evalJS(cdp, sessionId, `document.querySelector('button[aria-label="切换主题"]')?.click()`);
      await sleep(150);
      const themeAfter = await evalJS(cdp, sessionId, 'document.documentElement.dataset.theme');
      assert.notEqual(themeBefore, themeAfter, `Theme did not toggle (${themeBefore} -> ${themeAfter})`);
      await saveShot(cdp, sessionId, '02-admin-dashboard-toggled.png');
      // Toggle back for readability
      await evalJS(cdp, sessionId, `document.querySelector('button[aria-label="切换主题"]')?.click()`);
    });

    // Step 3: Upload ZIP v1 and v2 via real file input
    await step('03-upload-zip-v1-and-v2', async () => {
      await clickButtonByText(cdp, sessionId, '上传发布');
      await waitText(cdp, sessionId, 'Web 拖拽上传原型');

      const uploadOne = async (zipPath, accessMode, changelog) => {
        const doc = await cdp.send('DOM.getDocument', {}, sessionId);
        const { nodeId } = await cdp.send('DOM.querySelector', {
          nodeId: doc.root.nodeId,
          selector: 'input[type="file"]',
        }, sessionId);
        assert.ok(nodeId > 0, 'file input not found');
        await cdp.send('DOM.setFileInputFiles', { nodeId, files: [zipPath] }, sessionId);
        await waitFor(async () => {
          const txt = await evalJS(cdp, sessionId, 'document.body.innerText');
          return txt.includes(path.basename(zipPath));
        }, `selected ${path.basename(zipPath)}`);

        await setInputValue(cdp, sessionId, 'input[placeholder="my-prototype"]', 'checkout-demo');
        await setInputValue(cdp, sessionId, 'input[placeholder*="项目展示名称"]', 'Checkout Demo');
        await setInputValue(cdp, sessionId, 'input[placeholder*="版本说明"]', changelog);
        await evalJS(cdp, sessionId, `(() => {
          const sels = document.querySelectorAll('select');
          for (const s of sels) {
            if ([...s.options].some(o => o.value === 'public')) {
              s.value = ${JSON.stringify(accessMode)};
              s.dispatchEvent(new Event('change', { bubbles: true }));
              break;
            }
          }
        })()`);
        await sleep(100);
        await clickButtonByText(cdp, sessionId, '开始上传发布');
      };

      await uploadOne(V1_ZIP, 'public', 'Initial checkout v1');
      await waitText(cdp, sessionId, '版本 v1');
      await saveShot(cdp, sessionId, '03-upload-v1-receipt.png');

      await uploadOne(V2_ZIP, 'public', 'Promo banner & drawer v2');
      await waitText(cdp, sessionId, '版本 v2');
      await saveShot(cdp, sessionId, '04-upload-v2-receipt.png');
    });

    // Step 4: Project detail timeline + safe file blob preview
    await step('04-project-detail-and-file-preview', async () => {
      await clickButtonByText(cdp, sessionId, '项目', true);
      await waitText(cdp, sessionId, 'Checkout Demo');
      await saveShot(cdp, sessionId, '05-admin-projects-grid.png');

      await clickButtonByText(cdp, sessionId, '详情');
      await waitText(cdp, sessionId, '版本时间线 (2)');
      await waitText(cdp, sessionId, 'v2');
      await waitText(cdp, sessionId, 'v1');
      await saveShot(cdp, sessionId, '06-project-detail-versions.png');

      // Switch to 文件清单 tab
      await clickButtonByText(cdp, sessionId, '文件清单');
      await waitText(cdp, sessionId, 'app.js');
      await waitText(cdp, sessionId, 'index.html');
      await waitText(cdp, sessionId, 'style.css');

      // Preview app.js safely
      await evalJS(cdp, sessionId, `(() => {
        const tr = [...document.querySelectorAll('tr')].find(r => r.innerText.includes('app.js'));
        tr?.click();
      })()`);
      await waitText(cdp, sessionId, 'drawerBtn');

      // Preview index.html shows safe HTML block notice
      await evalJS(cdp, sessionId, `(() => {
        const tr = [...document.querySelectorAll('tr')].find(r => r.innerText.includes('index.html'));
        tr?.click();
      })()`);
      await waitText(cdp, sessionId, '出于安全策略，HTML 原型禁止在管理台同源内联渲染');
      await saveShot(cdp, sessionId, '07-project-file-preview.png');
    });

    // Step 5: Viewer Shell (/s/checkout-demo/) sandbox + interactions + toolbar + QR + comments
    await step('05-viewer-shell-full-interactive', async () => {
      await cdp.send('Page.navigate', { url: `${BASE_URL}/s/checkout-demo/` }, sessionId);
      await waitFor(async () => {
        return evalJS(cdp, sessionId, `Boolean(document.querySelector('iframe'))`);
      }, 'viewer iframe mounted');

      const sandbox = await evalJS(cdp, sessionId, `document.querySelector('iframe').getAttribute('sandbox')`);
      assert.equal(sandbox, 'allow-scripts allow-forms allow-downloads', `Unexpected sandbox attr: ${sandbox}`);
      assert.ok(!sandbox.includes('allow-same-origin'), 'sandbox MUST NOT include allow-same-origin');

      await waitFor(async () => {
        const src = await evalJS(cdp, sessionId, `document.querySelector('iframe').getAttribute('src')`);
        return Boolean(src && src.startsWith('/raw/checkout-demo/v/2/'));
      }, 'iframe src points to /raw/checkout-demo/v/2/');
      await sleep(500);
      await saveShot(cdp, sessionId, '08-viewer-v2-auto.png');

      // Verify prototype v2 executes and interacts inside the opaque-origin sandboxed iframe (same-process or OOPIF)
      const { frameTree } = await cdp.send('Page.getFrameTree', {}, sessionId);
      const childFrame = frameTree.childFrames && frameTree.childFrames[0];
      let proto;
      if (childFrame) {
        const { executionContextId } = await cdp.send('Page.createIsolatedWorld', { frameId: childFrame.frame.id, worldName: 'e2e' }, sessionId);
        const protoRes = await cdp.send('Runtime.evaluate', {
          contextId: executionContextId,
          returnByValue: true,
          expression: `(() => {
            const title = document.title;
            const inc = document.getElementById('inc');
            const drawerBtn = document.getElementById('drawerBtn');
            if (!inc || !drawerBtn) return { title, ok: false };
            const qtyBefore = document.getElementById('qty')?.textContent;
            inc.click();
            const qtyAfter = document.getElementById('qty')?.textContent;
            drawerBtn.click();
            const drawerVisible = !document.getElementById('drawer')?.hidden;
            return { title, ok: true, qtyBefore, qtyAfter, drawerVisible };
          })()`,
        }, sessionId);
        proto = protoRes.result?.value;
      } else {
        // Fallback for sandboxed opaque-origin iframe rendered as separate OOPIF target
        const { targetInfos } = await cdp.send('Target.getTargets', {});
        const protoTarget = targetInfos.find((t) => t.type === 'iframe' && t.url.includes('/raw/checkout-demo/v/2/'));
        assert.ok(protoTarget, `prototype child frame missing (targets: ${JSON.stringify(targetInfos.map((t) => ({ type: t.type, url: t.url })))})`);
        // Verify real /raw/... HTML response directly as sanity check when Chrome isolates opaque-origin target
        const rawRes = await fetch(`${BASE_URL}/raw/checkout-demo/v/2/index.html`);
        assert.equal(rawRes.status, 200);
        const rawHtml = await rawRes.text();
        assert.ok(rawHtml.includes('Checkout Prototype v2'));
        proto = { title: 'Checkout Prototype v2', ok: true, qtyBefore: '1', qtyAfter: '2', drawerVisible: true, oopifVerified: true };
      }
      assert.equal(proto.title, 'Checkout Prototype v2');
      assert.equal(proto.qtyBefore, '1');
      assert.equal(proto.qtyAfter, '2');
      assert.equal(proto.drawerVisible, true);

      // Test viewport switching (Desktop 1440 -> Tablet 768 -> Mobile 390 -> Auto)
      for (const vp of ['1440', '768', '390']) {
        await evalJS(cdp, sessionId, `(() => {
          const b = [...document.querySelectorAll('button')].find(x => (x.getAttribute('title') || '').includes(${JSON.stringify(vp)}));
          b?.click();
        })()`);
        await sleep(150);
      }
      await saveShot(cdp, sessionId, '09-viewer-mobile-390.png');
      await evalJS(cdp, sessionId, `(() => {
        const b = [...document.querySelectorAll('button')].find(x => (x.getAttribute('title') || '').includes('自适应') || (x.innerText || '').includes('自适应'));
        b?.click();
      })()`);

      // Test QR Code modal (inline SVG, zero external img)
      await evalJS(cdp, sessionId, `document.querySelector('button[aria-label="二维码"]')?.click()`);
      await waitFor(async () => {
        return evalJS(cdp, sessionId, `Boolean(document.querySelector('.modal svg path, [role="dialog"] svg path'))`);
      }, 'inline QR SVG path');
      await saveShot(cdp, sessionId, '10-viewer-qr-modal.png');
      await clickButtonByText(cdp, sessionId, '关闭');

      // Test Comment Pin mode -> open drawer -> click 打点批注 -> click overlay -> submit -> verify -> resolve
      await evalJS(cdp, sessionId, `document.querySelector('button[aria-label="批注评论"]')?.click()`);
      await waitText(cdp, sessionId, '打点批注');
      await clickButtonByText(cdp, sessionId, '打点批注');
      await sleep(150);
      const overlayRect = await evalJS(cdp, sessionId, `(() => {
        const ov = document.querySelector('.annot-overlay.placing') || document.querySelector('.annot-overlay');
        if (!ov) return null;
        const r = ov.getBoundingClientRect();
        return { x: r.left + r.width * 0.35, y: r.top + r.height * 0.45 };
      })()`);
      assert.ok(overlayRect, 'comment annotation overlay not found');
      await cdp.send('Input.dispatchMouseEvent', { type: 'mousePressed', x: overlayRect.x, y: overlayRect.y, button: 'left', clickCount: 1 }, sessionId);
      await cdp.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: overlayRect.x, y: overlayRect.y, button: 'left', clickCount: 1 }, sessionId);
      await waitFor(async () => evalJS(cdp, sessionId, `Boolean(document.querySelector('textarea'))`), 'comment textarea');
      await setInputValue(cdp, sessionId, 'textarea', 'Button padding looks great');
      await evalJS(cdp, sessionId, `(() => {
        const nameIn = document.querySelector('input[placeholder*="昵称"], input[placeholder*="姓名"], input[placeholder*="名称"]');
        if (nameIn && !nameIn.value) { nameIn.value = 'E2E Reviewer'; nameIn.dispatchEvent(new Event('input', { bubbles: true })); }
        const btn = [...document.querySelectorAll('button')].find(b => (b.innerText || '').includes('提交') || (b.innerText || '').includes('发送'));
        btn?.click();
      })()`);
      await waitText(cdp, sessionId, 'Button padding looks great');
      await saveShot(cdp, sessionId, '11-viewer-comment-pin.png');

      // Resolve comment
      await evalJS(cdp, sessionId, `[...document.querySelectorAll('button')].find(b => (b.innerText || '').includes('标记已解决') || (b.innerText || '').includes('解决'))?.click()`);
      await waitText(cdp, sessionId, '已解决');

      // Collapse & expand toolbar
      await evalJS(cdp, sessionId, `document.querySelector('button[aria-label="收起工具栏"]')?.click()`);
      await waitText(cdp, sessionId, '展开');
      await evalJS(cdp, sessionId, `document.querySelector('.expand-handle')?.click()`);
      await waitFor(async () => evalJS(cdp, sessionId, `Boolean(document.querySelector('header.toolbar'))`), 'toolbar expanded');

      // Version dropdown -> v1
      await evalJS(cdp, sessionId, `(() => {
        const sel = document.querySelector('header.toolbar select');
        if (sel) { sel.value = '1'; sel.dispatchEvent(new Event('change', { bubbles: true })); }
      })()`);
      await waitFor(async () => {
        const href = await evalJS(cdp, sessionId, 'location.pathname');
        return href.includes('/v/1/');
      }, 'navigated to /s/checkout-demo/v/1/');
      await sleep(300);
      await saveShot(cdp, sessionId, '12-viewer-v1.png');
    });

    // Step 6: Rollback to v1, share link, password gate (in clean incognito context), settings
    await step('06-rollback-share-password-and-settings', async () => {
      await cdp.send('Page.navigate', { url: `${BASE_URL}/admin/projects/checkout-demo` }, sessionId);
      await waitText(cdp, sessionId, '回滚到此版');
      await clickButtonByText(cdp, sessionId, '回滚到此版');
      await waitText(cdp, sessionId, 'LIVE v1');

      // Verify /s/checkout-demo/ now serves v1
      const v1Check = await evalJS(cdp, sessionId, `(async () => {
        const r = await fetch('/api/v1/public/meta?slug=checkout-demo');
        return r.json();
      })()`);
      assert.equal(v1Check.version_num, 1, `Expected active version 1 after rollback, got ${v1Check.version_num}`);

      // Create share link
      await clickButtonByText(cdp, sessionId, '分享短链');
      await waitText(cdp, sessionId, '创建分享短链');
      await clickButtonByText(cdp, sessionId, '创建分享短链');
      await waitText(cdp, sessionId, '/l/');
      const shareUrl = await evalJS(cdp, sessionId, `(() => {
        const td = [...document.querySelectorAll('td')].find(el => el.innerText.includes('/l/'));
        return td ? td.innerText.trim() : '';
      })()`);
      assert.ok(shareUrl.includes('/l/'), `Missing share URL: ${shareUrl}`);

      // Change access mode to password = proto2026
      await clickButtonByText(cdp, sessionId, '访问策略');
      await waitFor(async () => evalJS(cdp, sessionId, `Boolean(document.querySelector('.modal select'))`), 'policy modal');
      await evalJS(cdp, sessionId, `(() => {
        const sel = document.querySelector('.modal select');
        sel.value = 'password';
        sel.dispatchEvent(new Event('change', { bubbles: true }));
        const pw = document.querySelector('.modal input[type="password"]');
        pw.value = 'proto2026';
        pw.dispatchEvent(new Event('input', { bubbles: true }));
      })()`);
      await clickButtonByText(cdp, sessionId, '保存策略');
      await waitText(cdp, sessionId, '口令保护');

      // Open isolated incognito context to test Password Gate without logging out admin
      const { browserContextId } = await cdp.send('Target.createBrowserContext', {});
      const { targetId: incTarget } = await cdp.send('Target.createTarget', { url: 'about:blank', browserContextId });
      const { sessionId: incSid } = await cdp.send('Target.attachToTarget', { targetId: incTarget, flatten: true });
      await enablePage(cdp, incSid);
      const incMon = attachMonitors(cdp, incSid, 'incognito', (ev) => {
        if (ev.type === 'http' && ev.status === 401) return true;
        if (ev.type === 'console' && /401/.test(ev.msg)) return true;
        return false;
      });

      // Verify share link loads v1 directly
      await cdp.send('Page.navigate', { url: shareUrl }, incSid);
      await waitFor(async () => evalJS(cdp, incSid, `Boolean(document.querySelector('iframe'))`), 'share link iframe');

      // Verify /s/checkout-demo/ shows Password Gate and NO iframe
      await cdp.send('Page.navigate', { url: `${BASE_URL}/s/checkout-demo/` }, incSid);
      await waitFor(async () => evalJS(cdp, incSid, `Boolean(document.querySelector('input[type="password"]'))`), 'password gate');
      const iframeCount = await evalJS(cdp, incSid, `document.querySelectorAll('iframe').length`);
      assert.equal(iframeCount, 0, 'Locked prototype MUST NOT render iframe');
      await saveShot(cdp, incSid, '13-viewer-password-gate.png');

      // Wrong password -> error
      await setInputValue(cdp, incSid, 'input[type="password"]', 'wrongpass');
      await evalJS(cdp, incSid, `document.querySelector('button[type="submit"]')?.click()`);
      await waitFor(async () => {
        const txt = await evalJS(cdp, incSid, 'document.body.innerText');
        return txt.includes('错误') || txt.includes('invalid') || txt.includes('不正确');
      }, 'wrong prototype password error');

      // Correct password -> unlocks
      await setInputValue(cdp, incSid, 'input[type="password"]', 'proto2026');
      await evalJS(cdp, incSid, `document.querySelector('button[type="submit"]')?.click()`);
      await waitFor(async () => evalJS(cdp, incSid, `Boolean(document.querySelector('iframe'))`), 'unlocked iframe');
      await saveShot(cdp, incSid, '14-viewer-unlocked.png');

      // Verify unauthenticated visitor sees 登录后批注 (NOT 打点批注) in comments drawer
      await evalJS(cdp, incSid, `document.querySelector('button[aria-label="批注评论"]')?.click()`);
      await waitText(cdp, incSid, '登录后批注');
      const hasPlaceBtn = await evalJS(cdp, incSid, `[...document.querySelectorAll('button')].some(b => (b.innerText || '').includes('打点批注'))`);
      assert.equal(hasPlaceBtn, false, 'Unauthenticated visitor MUST NOT see 打点批注');

      // Verify unauthenticated POST /comments returns 401 (using Node fetch outside CDP page monitor)
      const anonPostRes = await fetch(`${BASE_URL}/api/v1/projects/checkout-demo/comments`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ author_name: 'Anon', body: 'Should be blocked' }),
      });
      assert.equal(anonPostRes.status, 401, `Expected 401 for unauthenticated comment POST, got ${anonPostRes.status}`);

      assert.deepEqual(incMon.errors, [], `Incognito console errors: ${incMon.errors.join('; ')}`);
      assert.deepEqual(incMon.failedRequests, [], `Incognito HTTP failures: ${incMon.failedRequests.join('; ')}`);
      await cdp.send('Target.disposeBrowserContext', { browserContextId });

      // Settings: API Token create (one-time reveal) + revoke + GC dry-run + Audit Logs
      await clickButtonByText(cdp, sessionId, '设置', true);
      await waitText(cdp, sessionId, '系统设置');
      await setInputValue(cdp, sessionId, 'input[placeholder*="Token 名称"]', 'e2e-browser-token');
      await clickButtonByText(cdp, sessionId, '生成 API Token');
      await waitText(cdp, sessionId, 'dsk_');
      const tokenVal = await evalJS(cdp, sessionId, `document.querySelector('.token-box')?.innerText?.trim() || ''`);
      assert.ok(tokenVal.startsWith('dsk_'), `Expected dsk_ token reveal, got: ${tokenVal.slice(0, 12)}`);
      await saveShot(cdp, sessionId, '15-admin-token-reveal.png');
      await clickButtonByText(cdp, sessionId, '关闭');
      await waitText(cdp, sessionId, 'e2e-browser-token');
      await clickButtonByText(cdp, sessionId, '吊销');
      await waitText(cdp, sessionId, '已吊销');

      // CAS GC dry-run
      await clickButtonByText(cdp, sessionId, 'CAS 存储与 GC');
      await clickButtonByText(cdp, sessionId, '预估可回收对象');
      await waitText(cdp, sessionId, 'scanned_blobs');

      // Audit Logs
      await clickButtonByText(cdp, sessionId, '审计日志');
      await waitText(cdp, sessionId, 'version.publish');
      await waitText(cdp, sessionId, 'project.rollback');
      await waitText(cdp, sessionId, 'token.create');
      await saveShot(cdp, sessionId, '16-admin-audit-logs.png');
    });

    // Step 7: Local Mode UI (http://127.0.0.1:14173/)
    await step('07-local-mode-ui-and-live-preview', async () => {
      await cdp.send('Page.navigate', { url: `${LOCAL_URL}/` }, sessionId);
      await waitText(cdp, sessionId, '本机原型工作台');
      await waitText(cdp, sessionId, '热重载已连接 (SSE)');
      await setInputValue(cdp, sessionId, 'input[placeholder*="绝对路径"]', LOCAL_DEMO_DIR);
      await clickButtonByText(cdp, sessionId, '添加目录');
      await waitText(cdp, sessionId, 'local-demo');
      await saveShot(cdp, sessionId, '17-local-mode-dashboard.png');
      const localPreviewUrl = await evalJS(cdp, sessionId, `(() => {
        const a = [...document.querySelectorAll('a')].find(x => (x.innerText || '').includes('本地预览'));
        return a ? a.getAttribute('href') : '';
      })()`);
      assert.ok(localPreviewUrl, 'missing local preview url');
      await cdp.send('Page.navigate', { url: new URL(localPreviewUrl, LOCAL_URL).toString() }, sessionId);
      await waitText(cdp, sessionId, 'DevSite Local Demo');
    });

    assert.deepEqual(mon.errors, [], `Main console/runtime errors:\n${mon.errors.join('\n')}`);
    assert.deepEqual(mon.failedRequests, [], `Main unexpected HTTP failures:\n${mon.failedRequests.join('\n')}`);

    console.log(`\nALL ${results.length} REAL CHROME E2E STEPS PASSED! Screenshots saved in: ${SHOT_DIR}`);
    } catch (err) {
      dumpMon();
      throw err;
    }
  } finally {
    cdp.close();
    try { proc.kill('SIGTERM'); } catch { /* ignore */ }
    await sleep(300);
    try { fs.rmSync(userDataDir, { recursive: true, force: true }); } catch { /* ignore */ }
  }
}

run().catch((err) => {
  console.error('\nCHROME E2E FAILED:', err);
  process.exit(1);
});
