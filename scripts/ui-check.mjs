#!/usr/bin/env node
// Headless-Chrome UI verification over the Chrome DevTools Protocol.
// No npm dependencies: uses Node's built-in WebSocket and fetch.
//
// Usage: node scripts/ui-check.mjs <app-url> [screenshot.png]
// Requires a running simple-chess instance (use --no-open-browser).
// If an engine is installed in that instance, the engine reply is checked too.

import { spawn } from 'node:child_process';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const appURL = process.argv[2];
if (!appURL) {
  console.error('usage: node scripts/ui-check.mjs <app-url> [screenshot.png]');
  process.exit(2);
}
const screenshotPath = process.argv[3] || 'ui-check.png';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function check(cond, label) {
  if (!cond) throw new Error(`FAIL: ${label}`);
  console.log(`PASS: ${label}`);
}

class CDP {
  constructor(ws) {
    this.ws = ws;
    this.nextID = 1;
    this.pending = new Map();
    ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(ev.data);
      if (!msg.id) return;
      const p = this.pending.get(msg.id);
      if (!p) return;
      this.pending.delete(msg.id);
      if (msg.error) p.reject(new Error(msg.error.message));
      else p.resolve(msg.result);
    });
  }

  send(method, params = {}, sessionId) {
    const id = this.nextID++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      const msg = { id, method, params };
      if (sessionId) msg.sessionId = sessionId;
      this.ws.send(JSON.stringify(msg));
    });
  }
}

function connect(url) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(url);
    ws.addEventListener('open', () => resolve(new CDP(ws)));
    ws.addEventListener('error', () => reject(new Error(`cannot connect to ${url}`)));
  });
}

async function launchChrome() {
  const chrome = process.env.CHROME || 'google-chrome';
  const userDataDir = mkdtempSync(join(tmpdir(), 'ui-check-chrome-'));
  const proc = spawn(
    chrome,
    [
      '--headless=new',
      '--disable-gpu',
      '--no-first-run',
      '--no-default-browser-check',
      '--remote-debugging-port=0',
      `--user-data-dir=${userDataDir}`,
      'about:blank',
    ],
    { stdio: ['ignore', 'ignore', 'pipe'] },
  );
  const wsURL = await new Promise((resolve, reject) => {
    let buf = '';
    const timer = setTimeout(() => reject(new Error('timed out waiting for Chrome DevTools')), 15000);
    proc.stderr.on('data', (d) => {
      buf += d.toString();
      const m = buf.match(/DevTools listening on (ws:\/\/\S+)/);
      if (m) {
        clearTimeout(timer);
        resolve(m[1]);
      }
    });
    proc.on('exit', (code) => {
      clearTimeout(timer);
      reject(new Error(`Chrome exited with code ${code}`));
    });
  });
  return { proc, wsURL };
}

const { proc: chrome, wsURL } = await launchChrome();
let browser;
try {
  browser = await connect(wsURL);
  const { targetId } = await browser.send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await browser.send('Target.attachToTarget', { targetId, flatten: true });
  const send = (method, params) => browser.send(method, params, sessionId);

  async function evalJS(expression) {
    const res = await send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
    if (res.exceptionDetails) {
      const detail = res.exceptionDetails.exception?.description || res.exceptionDetails.text;
      throw new Error(`page exception: ${detail}`);
    }
    return res.result.value;
  }

  async function waitFor(fn, what, timeoutMs = 15000) {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      if (await fn()) return;
      await sleep(100);
    }
    throw new Error(`timed out waiting for ${what}`);
  }

  await send('Page.enable');
  await send('Runtime.enable');
  await send('Page.navigate', { url: appURL });
  await waitFor(() => evalJS('document.readyState === "complete"'), 'page load');
  await waitFor(() => evalJS('document.querySelectorAll(".square").length === 64'), 'board rendering');

  // Start from a clean game regardless of the instance's current state.
  await evalJS('document.getElementById("new-game").click(); true');
  await waitFor(
    async () => (await evalJS('fetch("/api/status").then((r) => r.json()).then((s) => s.game.moveCount)')) === 0,
    'new game',
  );

  const cells = await evalJS(
    'Array.from(document.querySelectorAll(".square")).map((el) => { const r = el.getBoundingClientRect(); return [r.width, r.height]; })',
  );
  const [cellW, cellH] = cells[0];
  check(
    cells.every(([w, h]) => Math.abs(w - cellW) < 0.5 && Math.abs(h - cellH) < 0.5),
    'all 64 cells keep an identical size (empty rows included)',
  );
  check(Math.abs(cellW - cellH) < 0.5, 'cells are square');

  check(true, `page loaded: ${await evalJS('document.title')}`);
  check(await evalJS('document.querySelectorAll(".piece").length') === 32, 'initial position has 32 pieces');

  const engineOptions = await evalJS('document.getElementById("engine-select").options.length');
  check(engineOptions >= 2, 'engine selector populated');
  await evalJS(`(() => { const s = document.getElementById('engine-select'); s.value = 'reckless'; s.dispatchEvent(new Event('change')); return true; })()`);
  await waitFor(
    async () => (await evalJS('fetch("/api/status").then((r) => r.json()).then((s) => s.engine.selectedId)')) === 'reckless',
    'engine selection saved',
  );
  check(true, 'engine selection saved for next game');

  const firstSquare = () => evalJS('document.querySelector(".board .square").dataset.square');
  check((await firstSquare()) === 'a8', 'white orientation starts at a8');

  await evalJS('document.getElementById("flip-board").click(); true');
  check((await firstSquare()) === 'h1', 'flip shows black orientation starting at h1');
  await evalJS('document.getElementById("flip-board").click(); true');

  // Click-to-move e2-e4 with legal-move highlighting.
  await evalJS('document.querySelector(\'[data-square="e2"]\').click(); true');
  const highlights = await evalJS('document.querySelectorAll(".square.target, .square.capture").length');
  check(highlights > 0, 'legal move highlighting appears');
  await evalJS('document.querySelector(\'[data-square="e4"]\').click(); true');
  await waitFor(() => evalJS('document.querySelector(\'[data-square="e4"] .piece\') !== null'), 'e2-e4 applied');
  check(true, 'click-to-move e2-e4 applied');

  const engineInstalled = await evalJS('fetch("/api/status").then((r) => r.json()).then((s) => s.engine.installed)');
  if (engineInstalled) {
    await waitFor(
      async () => (await evalJS('fetch("/api/status").then((r) => r.json()).then((s) => s.game.moveCount)')) >= 2,
      'engine reply',
      30000,
    );
    console.log('PASS: engine replied automatically');

    // Drag-and-drop d2-d4 now that it is the human's turn again.
    await waitFor(
      () => evalJS('(() => { const p = document.querySelector(\'[data-square="d2"] .piece\'); return !!p && p.draggable; })()'),
      'human turn in the UI',
    );
    const dragged = await evalJS(`(() => {
      const from = document.querySelector('[data-square="d2"] .piece');
      const target = document.querySelector('[data-square="d4"]');
      if (!from) return false;
      const dt = new DataTransfer();
      from.dispatchEvent(new DragEvent('dragstart', { bubbles: true, dataTransfer: dt }));
      target.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer: dt }));
      target.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: dt }));
      return true;
    })()`);
    if (dragged) {
      await waitFor(() => evalJS('document.querySelector(\'[data-square="d4"] .piece\') !== null || document.querySelector(\'[data-square="d2"] .piece\') === null'), 'drag move applied');
      check(true, 'drag-and-drop move applied');
    }
  } else {
    console.log('SKIP: no engine installed in this instance; engine reply not checked');
  }

  check(await evalJS('document.getElementById("error-box").classList.contains("hidden")'), 'no error message shown');
  check(!(await evalJS('document.getElementById("download-engine").disabled')), 'Download/Update button is enabled');

  const shot = await send('Page.captureScreenshot', { format: 'png' });
  writeFileSync(screenshotPath, Buffer.from(shot.data, 'base64'));
  console.log(`screenshot: ${screenshotPath}`);
  console.log('UI CHECK PASSED');
} finally {
  if (browser) browser.ws.close();
  chrome.kill();
}
