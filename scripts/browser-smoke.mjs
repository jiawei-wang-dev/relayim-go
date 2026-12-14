import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import net from 'node:net';
import { fileURLToPath } from 'node:url';
import { parseWire } from '../frontend/wire.js';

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
  page.on('pageerror',error=>console.error('browser page error:',error.message));
  await page.goto(origin);
  await page.evaluate(async () => {
    await new Promise((resolve, reject) => {
      const request = indexedDB.open('relayim-messages', 1);
      request.onupgradeneeded = () => {
        const db = request.result;
        const messages = db.createObjectStore('messages', { keyPath: ['owner', 'sessionID', 'messageId'] });
        messages.createIndex('conversation', ['owner', 'sessionID']);
        db.createObjectStore('sync', { keyPath: ['owner', 'sessionID'] });
        messages.put({ owner: 'v1-owner', sessionID: 'v1-session', messageId: '99', createdTime: '2026-11-16T00:00:00Z', content: 'legacy local message' });
      };
      request.onsuccess = () => { request.result.close(); resolve(); };
      request.onerror = () => reject(request.error);
    });
    const { messageStore } = await import('/storage.js');
    const migrated = await messageStore.load('v1-owner', 'v1-session');
    if (migrated.rows[0]?.content !== 'legacy local message') throw new Error('IndexedDB v1 upgrade lost history');
  });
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
  console.log('PASS IndexedDB v1 upgrade, reload, account isolation, retry deduplication and abort-before-ACK');

  const durable = await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    const rows = Array.from({ length: 450 }, (_, index) => ({ messageId: String(index + 1), createdTime: '2026-11-16T00:00:00Z', content: 'row ' + index }));
    await messageStore.save('paged-owner', 'paged-session', rows);
    const first = await messageStore.load('paged-owner', 'paged-session');
    const second = await messageStore.load('paged-owner', 'paged-session', { before: first.rows[0] });
    const third = await messageStore.load('paged-owner', 'paged-session', { before: second.rows[0] });
    const pending = { clientMessageId: 'stable-retry', sessionId: 'pending-session', sessionType: 0, receiverId: '1002', content: 'durable outgoing', createdTime: '2026-11-16T00:00:00Z' };
    await messageStore.putOutgoing('pending-owner', pending);
    return { pages: [first, second, third], other: await messageStore.outgoing('other-owner') };
  });
  assert.deepEqual(durable.pages.map((page) => page.rows.length), [200, 200, 50]);
  assert.deepEqual(durable.pages.map((page) => page.hasMore), [true, true, false]);
  assert.equal(new Set(durable.pages.flatMap((page) => page.rows.map((row) => row.messageId))).size, 450);
  assert.equal(durable.other.length, 0);
  await page.reload();
  const outgoing = await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    const before = await messageStore.outgoing('pending-owner');
    await messageStore.confirmOutgoing('pending-owner', 'stable-retry', { messageId: '726913028331520155', createdTime: '2026-11-16T00:00:00Z' });
    return { before, after: await messageStore.outgoing('pending-owner'), saved: await messageStore.load('pending-owner', 'pending-session') };
  });
  assert.equal(outgoing.before[0].clientMessageId, 'stable-retry');
  assert.equal(outgoing.after.length, 0);
  assert.equal(outgoing.saved.rows[0].messageId, '726913028331520155');
  console.log('PASS bounded IndexedDB pagination and durable outgoing identity with atomic SendAck completion');

  const drafts = await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    await messageStore.putDraft('draft-owner', 's1', 'old draft');
    await messageStore.putDraft('draft-owner', 's2', 'other conversation');
    await messageStore.putDraft('other-owner', 's1', 'other account');
    await messageStore.putDraft('draft-owner', 's1', 'new typing');
    await messageStore.putOutgoing('draft-owner', { clientMessageId:'draft-send', sessionId:'s1', content:'old draft' }, { clearDraft:'old draft' });
    const preserved = await messageStore.draft('draft-owner', 's1');
    await messageStore.putOutgoing('draft-owner', { clientMessageId:'draft-send', sessionId:'s1', content:'new typing' }, { clearDraft:'new typing' });
    return [preserved, await messageStore.draft('draft-owner','s1'), await messageStore.draft('draft-owner','s2'), await messageStore.draft('other-owner','s1')];
  });
  assert.deepEqual(drafts, ['new typing', '', 'other conversation', 'other account']);
  console.log('PASS durable drafts isolate account/session and conditional atomic clearing preserves newer typing');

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
        // Match lossless wire parsing: JSON.parse would round 64-bit ACK IDs
        // in the test recorder before the assertion sees them.
        const frame = JSON.parse(payload.replace(/"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g, token=>/^-?\d{16,}$/.test(token)?'"'+token+'"':token));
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
  let confirmedReadID;
  let lateOffline, lateAcknowledged=false;
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    let data;
    if (path === '/api/user/loginPassword') data = { userId: '1001', token: 'browser-test-token', nickname: 'Test' };
    else if (path === '/api/offline/notification/1001/unread/count' || path === '/api/contact/1001/applyCount') data = 0;
    else if (path === '/api/contact/1001/friend') data = { items: [{ sessionId: '2001', userId: '1002', nickname: '测试会话' }], hasMore: false };
    else if (path === '/api/group/user/1001') data = { items: [{ sessionId: '2003', name: '未打开群聊' }], hasMore: false };
    else if (path === '/api/offline/sessions') {
      const lastRead = await page.evaluate(() => window.testFrames?.filter((frame) => frame.type === 'read_ack' && String(frame.sessionId) === '2001').at(-1)?.messageId);
      if (lastRead) confirmedReadID = lastRead;
      data = [
        { SessionID: '2001', LastMessageID: rows[0].messageId, CreatedTime: createdTime, Content: 'last preview', Unread: 0,
          lastReadMessageId: confirmedReadID || rows[2].messageId, lastReadMessageCreatedTime: createdTime, unreadMessageCount: confirmedReadID ? 0 : 1 },
        { SessionID: '2003', LastMessageID: '9000', CreatedTime: createdTime, Content: 'unopened unread', Unread: 0,
          lastReadMessageId: '0', lastReadMessageCreatedTime: null, unreadMessageCount: 7 },
      ];
      data={items:data,hasMore:false,nextSessionId:'0'};
    }
    else if (path === '/api/offline/read-window') data={messages:[...rows].reverse(),lastReadMessageId:confirmedReadID || rows[2].messageId,lastReadMessageCreatedTime:createdTime};
    else if (path === '/api/offline/historical/messages') data = rows;
    else if (path === '/api/offline/messages') data = { messages: lateOffline && !lateAcknowledged ? [lateOffline] : [], lastAckMessageId: '0' };
    else if (path === '/api/offline/messages/ack') {
      const request=parseWire(route.request().postData());
      const local=await page.evaluate(async()=>{const {messageStore}=await import('/storage.js');return messageStore.load('1001','2001');});
      assert.equal(request.lastAckMessageId,lateOffline.messageId);
      assert.equal(local.cursor,lateOffline.messageId);
      assert.ok(local.rows.some(row=>row.messageId===lateOffline.messageId));
      lateAcknowledged=true;data={lastAckMessageId:lateOffline.messageId};
    }
    else throw new Error(`unexpected browser API request ${path}`);
    await route.fulfill({ json: { code: 0, data, message: 'ok' } });
  });
  // Synced to the incoming message, but not read: these remain independent.
  await page.evaluate(async (rows) => {
    const { messageStore } = await import('/storage.js');
    await messageStore.save('1001', '2001', rows, rows[1].messageId);
  }, rows);
  await page.reload();
  await page.locator('#login').waitFor();
  await page.locator('[name="account"]').fill('browser@example.com');
  await page.locator('[name="password"]').fill('Browser-test-123');
  await page.locator('#sign-in').click();
  await page.waitForFunction(() => [...document.querySelectorAll('.thread')].some((row) => row.textContent.includes('测试会话') && row.querySelector('.badge')?.textContent === '1'));
  assert.equal(await page.getByRole('button', { name: /未打开群聊/ }).locator('.badge').textContent(), '7');
  await page.getByRole('button', { name: /测试会话/ }).click();
  await page.bringToFront();
  await page.waitForFunction(() => document.querySelectorAll('#messages article').length === 3).catch(async error=>{console.error(await page.evaluate(()=>({notice:document.querySelector('#notice').textContent,rows:document.querySelectorAll('#messages article').length,connection:document.querySelector('#connection').textContent})));throw error;});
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
  await page.waitForFunction(() => [...document.querySelectorAll('.thread')].some((row) => row.textContent.includes('测试会话') && !row.querySelector('.badge')));

  // Exercise the actual composer: storage commit gates network transmission.
  await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    const original = messageStore.putOutgoing;
    messageStore.putOutgoing = async (...args) => {
      await new Promise((resolve) => { window.releaseOutgoingCommit = resolve; });
      return original(...args);
    };
  });
  await page.locator('#draft').fill('durable composer message');
  await page.locator('#composer').evaluate((form) => form.requestSubmit());
  await page.waitForFunction(() => typeof window.releaseOutgoingCommit === 'function');
  assert.equal(await page.evaluate(() => window.testFrames.some((frame) => frame.content === 'durable composer message')), false);
  await page.evaluate(() => window.releaseOutgoingCommit());
  await page.waitForFunction(() => window.testFrames.some((frame) => frame.content === 'durable composer message'));
  const originalClientID = await page.evaluate(() => window.testFrames.find((frame) => frame.content === 'durable composer message').clientMessageId);
  await page.reload();
  await page.locator('#login').waitFor();
  await page.locator('[name="account"]').fill('browser@example.com');
  await page.locator('[name="password"]').fill('Browser-test-123');
  await page.locator('#sign-in').click();
  await page.waitForFunction((clientID) => window.testFrames.some((frame) => frame.clientMessageId === clientID), originalClientID);
  await page.waitForFunction(() => [...document.querySelectorAll('.thread')].some((row) => row.textContent.includes('测试会话') && !row.querySelector('.badge')));
  assert.equal(await page.getByRole('button', { name: /未打开群聊/ }).locator('.badge').textContent(), '7');
  assert.equal(await page.locator('#messages article').count(), 0);
  console.log('PASS refresh restores own Read Cursor and unopened group unread independently of Offline ACK');
  await page.evaluate((clientMessageId) => window.testSocket.onmessage({ data: JSON.stringify({ type: 'ack', success: true, clientMessageId, messageId: '726913028331520160', createdTime: '2026-11-16T00:00:00Z' }) }), originalClientID);
  await page.waitForFunction(async () => {
    const { messageStore } = await import('/storage.js');
    return (await messageStore.outgoing('1001')).length === 0;
  });
  await page.evaluate(async () => {
    const { messageStore } = await import('/storage.js');
    await messageStore.save('1001', '2001', Array.from({ length: 850 }, (_, index) => ({ messageId: String(index + 2000), senderId: '1002', sessionId: '2001', sessionType: 0, createdTime: '2026-11-16T00:00:00Z', content: 'local page ' + index })));
  });
  await page.reload();
  await page.locator('#login').waitFor();
  await page.locator('[name="account"]').fill('browser@example.com');
  await page.locator('[name="password"]').fill('Browser-test-123');
  await page.locator('#sign-in').click();
  await page.getByRole('button', { name: /测试会话/ }).click();
  await page.waitForFunction(() => document.querySelectorAll('#messages article').length === 200);
  const newest = await page.locator('#messages article').last().getAttribute('data-message-id');
  for(let i=0;i<3;i++){
    const previous=await page.locator('#messages article').last().getAttribute('data-message-id');
    await page.locator('#older').click();
    await page.waitForFunction(previous=>document.querySelector('#messages article:last-child')?.dataset.messageId!==previous,previous);
    assert.ok(await page.locator('#messages article').count()<=200);
  }
  await page.locator('#latest').click();
  await page.waitForFunction((newest) => document.querySelector('#messages article:last-child')?.dataset.messageId === newest, newest);
  console.log('PASS composer commit-before-send, refresh retry identity, local paging and bounded DOM window');

  await page.bringToFront();
  await page.locator('.transcript').evaluate(el=>{el.scrollTop=0;});
  const readingWindow=await page.locator('#messages article').evaluateAll(rows=>rows.map(row=>row.dataset.messageId));
  // No WebSocket delivery: Store commits only after the first reconnect Pull
  // has already returned empty. The existing sync API must reconcile it.
  lateOffline={...rows[1],messageId:'726913028331520199',createdTime:'2026-11-16T00:01:00Z',content:'late Store persistence after reconnect'};
  await page.locator('#new-messages').waitFor();
  assert.equal(lateAcknowledged,true);
  assert.deepEqual(await page.locator('#messages article').evaluateAll(rows=>rows.map(row=>row.dataset.messageId)),readingWindow);
  assert.equal(await page.evaluate(messageID=>window.testFrames.some(frame=>frame.type==='read_ack' && String(frame.messageId)===messageID),lateOffline.messageId),false);
  await page.locator('#new-messages').click();
  await page.waitForFunction(messageID=>window.testFrames.some(frame=>frame.type==='read_ack' && String(frame.messageId)===messageID),lateOffline.messageId);
  console.log('PASS foreground reconciliation recovers late Store after empty Pull without moving a full reading window or marking it read');

  await page.locator('#message-search').click();
  assert.equal(await page.locator('#search-kinds').isVisible(),false);
  assert.equal(await page.locator('#peer-toggle').isVisible(),false);
  assert.equal(await page.locator('#attach').isVisible(),false);
  await page.getByRole('searchbox',{name:'消息关键词'}).fill('visible incoming');
  await page.locator('#message-search-form button').click();
  assert.equal(await page.locator('#search-results mark').first().innerText(),'visible incoming');
  await page.locator('#search-results .search-result').click();
  const found = page.locator('.search-hit');
  assert.equal(await found.getAttribute('data-message-id'),rows[1].messageId);
  await found.locator('.message-text').click();
  await page.locator('#message-options').waitFor();
  assert.equal(await page.locator('#reaction-palette').isVisible(),false);
  assert.equal(await page.locator('#action-reply').isVisible(),true);
  await page.keyboard.press('Escape');
  await page.locator('#message-options').waitFor({state:'hidden'});
  console.log('PASS account UI keeps local media, simulated peer and emoji reactions out of live conversations');
  await found.getByRole('button',{name:'引用回复'}).click();
  await page.locator('#latest').click();
  await page.locator('#reply-text').getByText('引用：visible incoming').waitFor();
  await page.locator('#draft').fill('quoted browser reply');
  await page.locator('#send').click();
  await page.waitForFunction(target=>window.testFrames.some(frame=>frame.content==='quoted browser reply' && String(frame.replyMessageId)===target),rows[1].messageId);
  const reply = await page.evaluate(async()=>{const {messageStore}=await import('/storage.js');return (await messageStore.outgoing('1001')).find(row=>row.content==='quoted browser reply');});
  assert.equal(reply.replyMessageId,rows[1].messageId);
  await page.evaluate(()=>window.testSocket.onmessage({data:'{"type":"notification_new","notificationId":726913028331520155}'}));
  await page.locator('#notification-live').waitFor();
  await page.locator('.thread-item').filter({hasText:'测试会话'}).getByRole('button',{name:'会话选项'}).click();
  await page.locator('[data-preference=muted]').check();
  await page.waitForFunction(async()=>{const {messageStore}=await import('/storage.js');return (await messageStore.preferences('1001')).some(row=>row.sessionID==='2001' && row.muted);});
  console.log('PASS historical search and context, exact durable quote, online notification hint and list options');
} finally {
  await browser?.close();
  server.kill('SIGTERM');
  await once(server, 'exit');
}
