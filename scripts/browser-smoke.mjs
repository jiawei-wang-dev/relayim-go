import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import net from 'node:net';
import { fileURLToPath } from 'node:url';

const { chromium } = await import(process.env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
const listener = net.createServer();
listener.listen(0, '127.0.0.1');
await once(listener, 'listening');
const port = listener.address().port;
await new Promise((resolve) => listener.close(resolve));
const origin = `http://127.0.0.1:${port}`;
const server = spawn(process.execPath, ['frontend/server.mjs'], {
  cwd: fileURLToPath(new URL('..', import.meta.url)),
  env: { ...process.env, RELAYIM_FRONTEND_PORT: String(port) },
  stdio: 'ignore',
});
let browser;
try {
  for (let attempt = 0; ; attempt++) {
    try {
      const response = await fetch(origin);
      if (response.ok) break;
    } catch {}
    if (attempt === 50) throw new Error('frontend did not become ready');
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  browser = await chromium.launch({ headless: true, executablePath: process.env.RELAYIM_CHROME_PATH || undefined });
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
  await page.goto(origin);
  await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    await messageStore.save('persist-owner', 'session', [{ messageId: '120', content: 'persisted' }], '120');
  });
  await page.reload();
  const restored = await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    const first = await messageStore.load('persist-owner', 'session');
    const other = await messageStore.load('other-owner', 'session');
    await messageStore.save('persist-owner', 'session', [{ messageId: '100', content: 'late lower ID' }], '100');
    await messageStore.save('persist-owner', 'session', [{ messageId: '100', content: 'late lower ID' }], '100');
    let acked = false;
    const put = IDBObjectStore.prototype.put;
    IDBObjectStore.prototype.put = function () { throw new DOMException('injected quota error', 'QuotaExceededError'); };
    try {
      const { persistAndAcknowledge } = await import('/message-state.js');
      await persistAndAcknowledge(messageStore, 'persist-owner', 'session', [{ messageId: '130' }], async () => { acked = true; });
      throw new Error('injected persistence failure was swallowed');
    } catch (error) {
      if (error.name !== 'QuotaExceededError') throw error;
    } finally {
      IDBObjectStore.prototype.put = put;
    }
    return { first, other, acked, after: await messageStore.load('persist-owner', 'session') };
  });
  assert.equal(restored.first.cursor, '120');
  assert.equal(restored.first.rows[0].content, 'persisted');
  assert.equal(restored.other.rows.length, 0);
  assert.equal(restored.acked, false);
  assert.equal(restored.after.cursor, '100');
  assert.equal(restored.after.rows.length, 2);
  console.log('PASS real IndexedDB reload, account isolation, retry deduplication and abort-before-ACK');

  await page.addInitScript(() => {
    window.testFrames = [];
    window.WebSocket = class {
      static OPEN = 1;
      constructor() {
        this.readyState = 1;
        window.testSocket = this;
        setTimeout(() => this.onopen?.(), 0);
      }
      send(payload) {
        const frame = JSON.parse(payload);
        window.testFrames.push(frame);
        if (frame.type === 'read_ack') queueMicrotask(() => this.onmessage?.({ data: JSON.stringify({ ...frame, type: 'read_ack_result', success: true }) }));
      }
      close() { this.readyState = 3; }
    };
  });
  const createdTime = '2026-11-16T00:00:00Z';
  const rows = [
    { messageId: '726913028331520130', senderId: '1001', sessionId: '2001', sessionType: 0, content: 'later outgoing', createdTime },
    { messageId: '726913028331520120', senderId: '1002', sessionId: '2001', sessionType: 0, content: 'visible incoming', createdTime },
    { messageId: '726913028331520100', senderId: '1001', sessionId: '2001', sessionType: 0, content: 'earlier outgoing', createdTime },
  ];
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    let data;
    if (path === '/api/user/loginPassword') data = { userId: '1001', token: 'browser-test-token', nickname: 'Test' };
    else if (path === '/api/contact/1001/friend') data = { items: [{ sessionId: '2001', userId: '1002', nickname: '测试会话' }], hasMore: false };
    else if (path === '/api/group/user/1001') data = { items: [], hasMore: false };
    else if (path === '/api/offline/data') data = [];
    else if (path === '/api/offline/historical/messages') data = rows;
    else if (path === '/api/offline/messages') data = { messages: [], lastAckMessageId: '0' };
    else throw new Error(`unexpected browser API request ${path}`);
    await route.fulfill({ json: { code: 0, data, message: 'ok' } });
  });
  await page.reload();
  await page.locator('#connect').click();
  await page.locator('[name="account"]').fill('browser@example.com');
  await page.locator('[name="password"]').fill('Browser-test-123');
  await page.locator('#sign-in').click();
  await page.getByRole('button', { name: /测试会话/ }).click();
  await page.bringToFront();
  await page.waitForFunction(() => document.querySelectorAll('#messages article').length === 3);
  for (let attempt = 0; !await page.evaluate(() => window.testFrames.some((frame) => frame.type === 'read_ack')); attempt++) {
    if (attempt === 50) {
      const state = await page.evaluate(() => ({
        focused: document.hasFocus(), hidden: document.hidden,
        connection: document.querySelector('#connection').textContent,
        bounds: document.querySelector('.transcript').getBoundingClientRect().toJSON(),
        rows: [...document.querySelectorAll('#messages article')].map((row) => ({ id: row.dataset.messageId, className: row.className, bounds: row.getBoundingClientRect().toJSON() })),
      }));
      throw new Error('loaded visible History did not produce ReadAck: ' + JSON.stringify(state));
    }
    await page.waitForTimeout(100);
  }
  await page.evaluate((frame) => window.testSocket.onmessage({ data: JSON.stringify(frame) }),
    { type: 'read_ack', sessionId: '2001', messageId: rows[1].messageId, readerUserId: '1002', readAt: createdTime, messageCreatedTime: createdTime });
  await page.waitForFunction(() => document.querySelector('[data-message-id="726913028331520100"] [aria-label="已读"]'));
  assert.equal(await page.locator('[data-message-id="726913028331520130"] [aria-label="已读"]').count(), 0);
  await page.evaluate((frame) => window.testSocket.onmessage({ data: JSON.stringify(frame) }),
    { payload: { messageId: '726913028331520140', senderId: '1003', sessionId: '2002', sessionType: 1, content: 'group delivery', createdTime } });
  await page.waitForTimeout(150);
  assert.equal(await page.evaluate(() => window.testFrames.some((frame) => frame.type === 'deliver_ack' && String(frame.sessionId) === '2002')), false);
  console.log('PASS browser first-open ReadAck, cumulative read cursor and group delivery boundary');
} finally {
  await browser?.close();
  server.kill('SIGTERM');
  await once(server, 'exit');
}
