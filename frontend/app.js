import { parseWire, wireBody } from './wire.js';
import { comparePosition, advancePosition, applyReadCursor, latestVisibleIncoming, persistAndAcknowledge, restoreOwnRead, updateUnread } from './message-state.js';
import { messageStore } from './storage.js';
import { ReceiptQueue } from './receipt-queue.js';

const $ = (id) => document.getElementById(id);
const transcript = document.querySelector('.transcript');
const workspace = document.querySelector('.workspace');
const mobile = matchMedia('(max-width: 690px)');
const viewport = window.visualViewport;

function resizeMobileViewport() {
  $('draft').title = mobile.matches ? '' : 'Enter 发送，Shift + Enter 换行';
  if (!mobile.matches || !viewport || viewport.scale !== 1) {
    workspace.style.removeProperty('--mobile-height');
    return;
  }
  const nearBottom = transcript.scrollHeight - transcript.scrollTop - transcript.clientHeight < 48;
  workspace.style.setProperty('--mobile-height', Math.round(viewport.height) + 'px');
  if (nearBottom) transcript.scrollTop = transcript.scrollHeight;
}

viewport?.addEventListener('resize', resizeMobileViewport);
mobile.addEventListener('change', resizeMobileViewport);
resizeMobileViewport();
const colors = [['#dcebdc','#365744'], ['#eee4f2','#654873'], ['#f6e6d8','#784d36'], ['#e0e9f4','#3b5879']];
const clock = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false });
const day = new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric' });
const demoFaces = new Map([
  ['产品协作组', '🪴'], ['研发讨论组', '🛠️'], ['陈知夏', '👩🏻‍🦰'],
  ['周远', '👨🏻‍🦱'], ['许安然', '👩🏻‍🦳'], ['我', '👨🏻‍💻'],
]);
const stickers = new Map([
  ['🙌', '击掌'], ['🐱', '猫猫'], ['🥳', '庆祝'], ['👀', '围观'], ['🫶', '比心'], ['😂', '笑哭'],
]);
let demoOffline = false;
const demoQueue = [];
const demoRows = [
  ['产品协作组', 1, '今天的界面稿我更新了，大家有空帮忙看一下。', 0],
  ['陈知夏', 0, '收到，我下午整理好发给你。', 2],
  ['研发讨论组', 1, '新版消息同步已经部署到测试环境。', 3],
  ['周远', 0, '周五的评审改到三点了。', 0],
  ['许安然', 0, '好，那我们明天见。', 0],
];
let threads = new Map(), active, account, socket, tab = 'all', reconnect, reconnectDelay = 1000;
let receipts, replaying;
const RENDER_LIMIT = 200;
const now = () => new Date().toISOString();
const id = (value) => String(value ?? '');
function node(tag, className, value) {
  const el = document.createElement(tag);
  if (className) el.className = className;
  if (value !== undefined) el.textContent = value;
  return el;
}
function avatar(el, name, index) {
  const [background, ink] = colors[index % colors.length];
  el.style.setProperty('--avatar', background);
  el.style.setProperty('--ink', ink);
  el.textContent = (!account && demoFaces.get(name)) || Array.from(name || '？')[0];
}
function addThread(key, fields) {
  if (!key) return;
  if (!threads.has(key)) threads.set(key, { key, messages: [], unread: 0, color: threads.size, ...fields });
  return threads.get(key);
}
function demo() {
  demoOffline = false;
  demoQueue.length = 0;
  $('demo-state').textContent = '在线 · 可以模拟收到消息、离线拉补和对方已读。';
  threads = new Map();
  demoRows.forEach(([name, kind, preview, unread], index) => {
    const time = new Date(Date.now() - index * 41 * 60000 - 60000).toISOString();
    const t = addThread(String(index + 1), { name, kind, preview, unread, time, members: 5 });
    const lines = index === 0 ? [
      ['周远', '上午的评审结束啦，聊天页按单栏消息流继续推进。'],
      ['我', '好，我先把会话筛选和消息状态接起来。'],
      ['陈知夏', '可以，空状态也一起看一下。我用手机过一遍。'],
      ['我', '我把移动端的返回入口加上了，等下发预览。'],
      ['许安然', preview],
      ['周远', '🙌'],
    ] : [[name, preview]];
    t.messages = lines.map(([author, content], i) => ({
      author, content, mine: author === '我', status: author === '我' ? '已读' : '', createdTime: new Date(Date.parse(time) - (lines.length - 1 - i) * 180000).toISOString(),
    }));
  });
  active = threads.get('1');
  render(true);
}
function format(formatter, value) {
  const date = new Date(value);
  return value && Number.isFinite(+date) ? formatter.format(date) : '';
}
function renderList() {
  const query = $('filter').value.trim().toLowerCase();
  const list = [...threads.values()].filter((t) => (tab !== 'unread' || t.unread)
    && (tab !== 'group' || t.kind === 1) && t.name.toLowerCase().includes(query));
  list.sort((a, b) => (Date.parse(b.time) || 0) - (Date.parse(a.time) || 0));
  $('threads').replaceChildren(...list.map((t) => {
    const row = node('button', 'thread' + (t === active ? ' active' : ''));
    if (t === active) row.setAttribute('aria-current', 'true');
    const icon = node('span', 'avatar');
    avatar(icon, t.name, t.color);
    const details = node('span');
    details.append(node('strong', '', t.name), node('small', '', t.preview || (t.kind ? '群聊' : '私聊')));
    const meta = node('span', 'thread-meta');
    meta.append(node('time', '', format(clock, t.time)));
    if (t.unread) meta.append(node('span', 'badge', t.unread));
    row.append(icon, details, meta);
    row.onclick = () => select(t);
    return row;
  }));
  if (!list.length) $('threads').append(node('p', 'empty', '没有匹配的会话'));
}
const receiptIcons = new Map([
  ['已发送', ['sent', '✓']],
  ['已送达', ['delivered', '✓✓']],
  ['已读', ['read', '✓']],
]);

function renderReceipt(status) {
  const icon = receiptIcons.get(status);
  if (!icon) return node('span', '', status);

  const [style, symbol] = icon;
  const receipt = node('span', 'receipt receipt--' + style);
  receipt.title = status;
  receipt.setAttribute('role', 'img');
  receipt.setAttribute('aria-label', status);
  receipt.append(node('span', '', symbol));
  return receipt;
}

function render(bottom = false) {
  renderList();
  $('chat-title').textContent = active?.name || '选择会话';
  $('chat-subtitle').textContent = active ? (active.kind ? (active.members ? `群聊 · ${active.members} 位成员` : '群聊') : '私聊') : '';
  $('chat-avatar').hidden = !active;
  if (active) avatar($('chat-avatar'), active.name, active.color);
  $('demo-tools').hidden = Boolean(account);
  $('demo-offline').textContent = demoOffline ? '恢复连接并拉补' : '模拟离线';
  $('demo-read').disabled = demoOffline || !active?.messages.some((m) => m.mine && m.status === '已送达');
  $('draft').disabled = !active;
  $('send').disabled = !active || (account ? socket?.readyState !== WebSocket.OPEN || active.kind !== 1 && !active.peer : demoOffline);
  $('sticker-toggle').disabled = $('send').disabled;
  if ($('send').disabled) setStickerPanel(false);
  $('older').hidden = !account || !(active?.more || active?.localMore || (active?.windowEnd ?? active?.messages.length) > RENDER_LIMIT);
  $('latest').hidden = !account || active?.windowEnd === undefined;
  const messages = $('messages');
  messages.replaceChildren();
  if (!active?.messages.length) messages.append(node('p', 'empty', active ? (active.loading ? '正在加载消息…' : '暂无消息') : '从左侧打开一个会话'));
  let previousDay;
  const windowEnd = active?.windowEnd ?? active?.messages.length ?? 0;
  const visibleMessages = active?.messages.slice(Math.max(0, windowEnd - RENDER_LIMIT), windowEnd) || [];
  for (const m of visibleMessages) {
    const label = format(day, m.createdTime);
    if (label !== previousDay) messages.append(node('div', 'date', label));
    previousDay = label;
    const row = node('article', 'entry' + (m.mine ? ' mine' : ''));
    if (m.messageId) row.dataset.messageId = m.messageId;
    const body = node('div', 'entry-body');
    const meta = node('div', 'entry-meta');
    const author = m.mine ? '我' : (m.author || (active.kind ? '成员 ' + m.senderId : active.name));
    meta.append(node('span', '', author), node('time', '', format(clock, m.createdTime)));
    if (m.recovered) meta.append(node('span', 'recovered', '离线补回'));
    const receipt = m.mine && m.status ? renderReceipt(m.status) : null;
    const delivered = m.status === '已送达';
    if (receipt && !delivered) meta.append(receipt);
    if (m.failed) {
      const retry = node('button', 'retry', '重试');
      retry.onclick = () => transmit(active, m);
      meta.append(retry);
    }
    const sticker = stickers.get(m.content);
    const bubble = node('div', sticker ? 'bubble sticker' : 'bubble', m.content || '［消息］');
    if (sticker) {
      bubble.setAttribute('role', 'img');
      bubble.setAttribute('aria-label', sticker);
    }
    const content = node('div', 'entry-content');
    if (receipt && delivered) content.append(receipt);
    content.append(bubble);
    body.append(meta, content);
    const icon = node('span', 'avatar');
    avatar(icon, author, m.mine ? 1 : active.color);
    row.append(...(m.mine ? [body, icon] : [icon, body]));
    messages.append(row);
  }
  if (bottom) transcript.scrollTop = transcript.scrollHeight;
  requestAnimationFrame(markVisibleRead);
}
async function api(path, data, token = account?.token) {
  const headers = {};
  if (token) headers.Authorization = 'Bearer ' + token;
  if (data !== undefined) headers['Content-Type'] = 'application/json';
  const res = await fetch(path, { method: data === undefined ? 'GET' : 'POST', headers, body: data === undefined ? undefined : wireBody(data) });
  const result = parseWire(await res.text());
  if (!res.ok || result.code !== 0) {
    if (res.status === 401 && account?.token === token) expireAccount();
    throw new Error(result.message || '请求失败');
  }
  return result.data;
}
async function pages(path, token) {
  const result = [];
  for (let page = 1; ; page++) {
    const data = await api(`${path}?pageNum=${page}&pageSize=100`, undefined, token);
    result.push(...(data.items || []));
    if (!data.hasMore) return result;
  }
}
async function sync() {
  const owner = account;
  if (!owner) return;
  const user = id(owner.userId);
  const results = await Promise.allSettled([
    pages('/api/contact/' + user + '/friend', owner.token),
    pages('/api/group/user/' + user, owner.token),
    api('/api/offline/data?idFormat=string', undefined, owner.token),
  ]);
  if (account !== owner) return;
  const [friends, groups, offline] = results.map((r) => r.value || []);
  for (const f of friends) {
    const t = addThread(id(f.sessionId), {});
    if (t) Object.assign(t, { name: f.nickname || id(f.userId), peer: id(f.userId), kind: 0 });
  }
  for (const g of groups) {
    const t = addThread(id(g.sessionId), {});
    if (t) Object.assign(t, { name: g.name || '群聊', kind: 1, members: g.memberCount });
  }
  for (const item of offline) {
    const key = id(item.sessionId ?? item.SessionID);
    const kind = item.sessionType == null ? undefined : Number(item.sessionType);
    const t = addThread(key, { name: item.name || '会话 ' + key, kind, peer: kind === 0 ? id(item.senderId) : '' });
    if (!t) continue;
    restoreOwnRead(t, item);
    if (!t.time || Date.parse(item.lastMsgTime ?? item.CreatedTime) >= Date.parse(t.time)) {
      t.time = item.lastMsgTime ?? item.CreatedTime;
      t.preview = item.lastMsgContent ?? item.Content;
    }
  }
  render();
  $('notice').textContent = results.some((r) => r.status === 'rejected') ? '部分会话未能同步，请点击刷新重试。' : '';
  try { await restoreOutgoing(owner); }
  catch (error) { if (account === owner) $('notice').textContent = error.message; }
}

let readSummaryRefresh;
async function refreshReadSummaries(owner) {
  // Coalesce a burst of results, but schedule a new fetch if a result arrives
  // while the previous snapshot is in flight.
  if (readSummaryRefresh?.owner === owner) { readSummaryRefresh.again = true; return; }
  const refresh = { owner };
  readSummaryRefresh = refresh;
  try {
    do {
      refresh.again = false;
      const rows = await api('/api/offline/data?idFormat=string', undefined, owner.token);
      if (account !== owner) return;
      for (const row of rows) {
        const t = threads.get(id(row.sessionId ?? row.SessionID));
        if (t) restoreOwnRead(t, row);
      }
      renderList();
    } while (refresh.again);
  } catch (error) { if (account === owner) $('notice').textContent = error.message; }
  finally { if (readSummaryRefresh === refresh) readSummaryRefresh = undefined; }
}

async function restoreOutgoing(owner) {
  const rows = await messageStore.outgoing(id(owner.userId));
  if (account !== owner) return;
  for (const row of rows) {
    const t = addThread(id(row.sessionId), { name: '会话 ' + row.sessionId, kind: row.sessionType, peer: id(row.receiverId) });
    if (!t.messages.some((m) => m.clientMessageId === row.clientMessageId)) {
      t.messages.push({ ...row, mine: true, failed: true, status: '等待重试' });
      t.messages.sort(comparePosition);
    }
  }
  render();
}

async function replayOutgoing(owner, live) {
  if (replaying === live) return;
  replaying = live;
  try {
    await restoreOutgoing(owner);
    for (const row of await messageStore.outgoing(id(owner.userId))) {
      if (account !== owner || socket !== live || live.readyState !== WebSocket.OPEN) break;
      const t = threads.get(id(row.sessionId));
      const m = t?.messages.find((m) => m.clientMessageId === row.clientMessageId);
      if (m?.failed) await transmit(t, m);
      await new Promise((resolve) => setTimeout(resolve, 150));
    }
  } catch (error) { if (account === owner) $('notice').textContent = error.message; }
  finally { if (replaying === live) replaying = undefined; }
}
function merge(t, rows) {
  for (const row of rows) {
    const messageId = id(row.messageId);
    const mine = id(row.senderId) === id(account?.userId);
    const existing = t.messages.find((m) => (messageId && m.messageId === messageId)
      || (mine && row.clientMessageId && m.mine && m.clientMessageId === row.clientMessageId));
    clearTimeout(existing?.timer);
    const status = mine ? (row.read || existing?.status === '已读' ? '已读' : row.delivered ? '已送达' : existing?.failed ? '已发送' : existing?.status === '已送达' ? '已送达' : '已发送') : '';
    const message = { ...row, messageId, mine, failed: false, status };
    if (existing) Object.assign(existing, message);
    else t.messages.push(message);
    if (mine && row.clientMessageId && messageId) {
      messageStore.confirmOutgoing(id(account.userId), row.clientMessageId, row)
        .catch((error) => { $('notice').textContent = error.message; });
    }
  }
  t.messages.sort(comparePosition);
  updateUnread(t);
  if (t.peerRead) applyReadCursor(t.messages, t.peerRead);
  const latest = t.messages.at(-1);
  if (latest) {
    t.time = latest.createdTime;
    t.preview = latest.content;
  }
}
async function history(t, older = false) {
  if (t.loading) return;
  const owner = account;
  const cursor = older ? t.messages[0] || t.cursor : t.cursor;
  const height = transcript.scrollHeight, top = transcript.scrollTop;
  t.loading = true;
  render();
  try {
    const body = { sessionId: t.key, limit: 40,
      beforeCreatedTime: older && cursor ? cursor.createdTime : now(),
      beforeMessageId: older && cursor ? id(cursor.messageId) : '9223372036854775807',
    };
    const rows = await api('/api/offline/historical/messages?idFormat=string', body);
    if (account !== owner) return;
    await messageStore.save(id(owner.userId), t.key, rows || []);
    if (account !== owner) return;
    merge(t, rows || []);
    if (older && rows?.length) {
      t.windowEnd = t.messages.findIndex((m) => m.messageId === id(rows[0].messageId)) + 1;
    } else t.windowEnd = undefined;
    t.cursor = rows?.at(-1);
    t.more = (rows || []).length === 40;
    t.loaded = true;
  } catch (error) {
    if (account === owner && active === t) $('notice').textContent = error.message;
  } finally {
    t.loading = false;
    if (account === owner && active === t) {
      render(!older);
      if (older) transcript.scrollTop = top + transcript.scrollHeight - height;
    }
  }
}
async function recover(t) {
  if (t.recovering) return;
  const owner = account;
  t.recovering = true;
  try {
    while (account === owner && active === t) {
      const batch = await api('/api/offline/messages?idFormat=string', { sessionId: t.key, limit: 100 });
      if (account !== owner || active !== t) return;
      const rows = batch.messages || [];
      if (!rows.length) break;
      await persistAndAcknowledge(messageStore, id(owner.userId), t.key, rows, async (lastAckMessageId) => {
        if (account !== owner) throw new Error('账号已切换，请重新同步');
        await api('/api/offline/messages/ack', { sessionId: t.key, lastAckMessageId }, owner.token);
        t.localCursor = lastAckMessageId;
      });
      if (account !== owner) return;
      merge(t, rows);
      render(true);
      if (rows.length < 100) break;
    }
    if (account === owner && active === t) {
      requestAnimationFrame(markVisibleRead);
    }
  } catch (error) {
    if (account === owner && active === t) $('notice').textContent = error.message;
  } finally {
    t.recovering = false;
  }
}
function select(t) {
  active = t;
  if (!account && t.unread) {
    t.unread = 0;
    $('demo-state').textContent = '已打开会话，未读数清零。';
  }
  setStickerPanel(false);
  workspace.classList.add('open');
  $('notice').textContent = '';
  $('draft').value = t.draft || '';
  render(true);
  if (account) openConversation(t);
}

async function openConversation(t) {
  const owner = account;
  if (!t.localLoaded) {
    try {
      const local = await messageStore.load(id(owner.userId), t.key);
      if (account !== owner) return;
      merge(t, local.rows);
      t.localCursor = local.cursor;
      t.localMore = local.hasMore;
      t.localBefore = local.rows[0];
      t.localLoaded = true;
      if (active === t) render(true);
    } catch (error) {
      if (active === t) $('notice').textContent = error.message;
      return;
    }
  }
  if (!t.loaded) await history(t);
  if (account === owner && active === t) await recover(t);
}

function markVisibleRead() {
  if (!account || !active || document.hidden || !document.hasFocus() || socket?.readyState !== WebSocket.OPEN ||
      (mobile.matches && !workspace.classList.contains('open'))) return;
  const bounds = transcript.getBoundingClientRect();
  const visible = new Set();
  for (const entry of $('messages').querySelectorAll('[data-message-id]')) {
    const box = entry.getBoundingClientRect();
    if (box.bottom > bounds.top && box.top < bounds.bottom) visible.add(entry.dataset.messageId);
  }
  const candidate = latestVisibleIncoming(active.messages, visible);
  if (!candidate) return;
  if (active.confirmedRead && comparePosition(candidate, active.confirmedRead) <= 0) return;
  active.localRead = advancePosition(active.localRead, candidate);
  if (!active.sentRead || comparePosition(active.localRead, active.sentRead) > 0) {
    active.sentRead = active.localRead;
    receipt('read_ack', active.key, active.localRead.messageId, active.localRead.createdTime);
  }
}
transcript.addEventListener('scroll', () => requestAnimationFrame(markVisibleRead), { passive: true });
document.addEventListener('visibilitychange', () => requestAnimationFrame(markVisibleRead));
window.addEventListener('focus', () => requestAnimationFrame(markVisibleRead));
window.addEventListener('resize', () => requestAnimationFrame(markVisibleRead));
function receipt(type, sessionId, messageId, createdTime) {
  const queue = receipts;
  queue?.enqueue(type, sessionId, messageId, createdTime).catch((error) => {
    if (receipts !== queue) return;
    const t = threads.get(sessionId);
    if (t && type === 'read_ack') t.sentRead = undefined;
    $('notice').textContent = error.message;
  });
}
function connect() {
  if (!account) return;
  const live = new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/live`, ['relayim', 'bearer.' + account.token]);
  socket = live;
  $('connection').textContent = '正在连接';
  live.onopen = () => {
    if (socket !== live) return;
    reconnectDelay = 1000;
    $('connection').textContent = '实时连接';
    render();
    sync();
    replayOutgoing(account, live);
    if (active) {
      for (const t of threads.values()) t.sentRead = undefined;
      openConversation(active);
      history(active);
    }
  };
  live.onclose = ({ code } = {}) => {
    if (socket !== live || !account) return;
    $('connection').textContent = '连接中断 · 重试中';
    for (const t of threads.values()) {
      for (const m of t.messages) if (m.status === '发送中') failMessage(m, '发送结果未知');
    }
    render();
    if (code === 1008) {
      expireAccount();
      return;
    }
    reconnect = setTimeout(connect, reconnectDelay);
    reconnectDelay = Math.min(reconnectDelay * 2, 15000);
  };
  live.onmessage = async ({ data }) => {
    if (socket !== live) return;
    let frame;
    try { frame = parseWire(data); } catch { return; }
    const owner = account;
    if (!owner) return;
    if (/^(read_ack|deliver_ack)_(ack|result)$/.test(frame.type)) {
      receipts?.handle(frame).catch((error) => { if (account === owner) $('notice').textContent = error.message; });
    }
    if (frame.type === 'ack' || (frame.type === 'error' && frame.clientMessageId)) {
      if (frame.success) {
        try { await messageStore.confirmOutgoing(id(owner.userId), frame.clientMessageId, frame); }
        catch (error) { if (account === owner) $('notice').textContent = error.message; }
        if (account !== owner) return;
      }
      for (const t of threads.values()) {
        const m = t.messages.find((row) => row.mine && row.clientMessageId === frame.clientMessageId);
        if (!m) continue;
        clearTimeout(m.timer);
        if (frame.success) Object.assign(m, { messageId: id(frame.messageId), createdTime: frame.createdTime || m.createdTime, failed: false, status: ['已读', '已送达'].includes(m.status) ? m.status : '已发送' });
        else failMessage(m, frame.code || '发送失败');
        render();
        return;
      }
    }
    const row = frame.payload;
    if (row?.messageId && row.sessionId) {
      try { await messageStore.save(id(owner.userId), id(row.sessionId), [row]); }
      catch (error) { if (account === owner) $('notice').textContent = error.message; return; }
      if (account !== owner || socket !== live) return;
      const key = id(row.sessionId), mine = id(row.senderId) === id(account.userId);
      const t = addThread(key, { name: '会话 ' + key, kind: row.sessionType, peer: id(mine ? row.receiverId : row.senderId) });
      t.kind ??= row.sessionType;
      if (!t.peer && t.kind === 0) t.peer = id(mine ? row.receiverId : row.senderId);
      merge(t, [row]);
      if (!mine) {
        if (t.kind === 0) receipt('deliver_ack', key, id(row.messageId));
      }
      render(t === active);
    }
    const t = threads.get(id(frame.sessionId));
    if (t && frame.type === 'read_ack') {
      const target = frame.messageCreatedTime
        ? { messageId: id(frame.messageId), createdTime: frame.messageCreatedTime }
        : t.messages.find((row) => row.messageId === id(frame.messageId));
      if (target) {
        t.peerRead = advancePosition(t.peerRead, target);
        applyReadCursor(t.messages, t.peerRead);
      } else {
        history(t);
      }
      render();
    }
    const m = t?.messages.find((row) => row.mine && row.messageId === id(frame.messageId));
    if (m && frame.type === 'delivery_ack') {
      if (m.status !== '已读') m.status = '已送达';
      render();
    }
    if (t && frame.type === 'read_ack_result' && !frame.success) {
      t.sentRead = undefined;
      $('notice').textContent = frame.code || '阅读位置提交失败';
    }
    if (t && frame.type === 'read_ack_result' && frame.success) {
      const target = t.messages.find((row) => row.messageId === id(frame.messageId));
      if (target) {
        t.confirmedRead = advancePosition(t.confirmedRead, target);
        updateUnread(t);
        renderList();
      }
      refreshReadSummaries(owner);
    }
  };
}
function failMessage(m, status) {
  clearTimeout(m.timer);
  m.failed = true;
  m.status = status;
}
async function transmit(t, m) {
  const owner = account;
  if (!owner) return;
  try {
    await messageStore.putOutgoing(id(owner.userId), { ...m, sessionId: t.key, sessionType: t.kind, receiverId: t.peer });
  } catch (error) {
    if (account === owner) { failMessage(m, '本地保存失败'); $('notice').textContent = error.message; render(); }
    return;
  }
  if (account !== owner) return;
  if (socket?.readyState !== WebSocket.OPEN) {
    failMessage(m, '等待重试');
    $('notice').textContent = '实时连接暂不可用';
    return;
  }
  m.failed = false;
  m.status = '发送中';
  socket.send(wireBody({ sessionId: t.key, ...(t.kind ? {} : { receiverId: t.peer }), sessionType: t.kind, type: 1, clientMessageId: m.clientMessageId, content: m.content }));
  m.timer = setTimeout(() => {
    if (m.status === '发送中') {
      failMessage(m, '发送超时');
      render();
    }
  }, 12000);
  render(true);
}
function sendMessage(content) {
  if (!content || !active || $('send').disabled) return false;
  const m = { content, mine: true, createdTime: now(), clientMessageId: crypto.randomUUID() };
  active.messages.push(m);
  active.preview = stickers.has(content) ? '［表情］' + stickers.get(content) : content;
  active.time = m.createdTime;
  if (account) transmit(active, m);
  else {
    m.status = '已送达';
    $('demo-state').textContent = '消息已送达，等待对方阅读。';
    render(true);
  }
  return true;
}
$('composer').onsubmit = (event) => {
  event.preventDefault();
  if (sendMessage($('draft').value.trim())) active.draft = $('draft').value = '';
};

function setStickerPanel(open) {
  $('stickers').hidden = !open;
  $('sticker-toggle').setAttribute('aria-expanded', String(open));
}
$('sticker-toggle').onclick = () => setStickerPanel($('stickers').hidden);
for (const [symbol, name] of stickers) {
  const button = node('button', '', symbol);
  button.type = 'button';
  button.title = name;
  button.setAttribute('aria-label', '发送表情：' + name);
  button.onclick = () => {
    if (sendMessage(symbol)) setStickerPanel(false);
  };
  $('stickers').append(button);
}

function addDemoIncoming(t, message) {
  t.messages.push(message);
  t.preview = message.content;
  t.time = message.createdTime;
  if (t !== active || (mobile.matches && !workspace.classList.contains('open'))) t.unread++;
}

$('demo-incoming').onclick = () => {
  const target = threads.get('2');
  const message = { author: target.name, content: '收到，晚一点发你新版本。', createdTime: now() };
  if (demoOffline) {
    demoQueue.push(message);
    $('demo-state').textContent = `模拟服务端已保存 ${demoQueue.length} 条消息，等待重连。`;
    return;
  }
  addDemoIncoming(target, message);
  $('demo-state').textContent = '陈知夏发来一条消息，打开会话查看。';
  render(active === target);
};

$('demo-offline').onclick = () => {
  demoOffline = !demoOffline;
  if (demoOffline) {
    $('demo-state').textContent = '当前离线。点击「模拟对方发消息」，消息会先存入模拟服务端。';
  } else {
    const target = threads.get('2');
    for (const message of demoQueue) addDemoIncoming(target, { ...message, recovered: true });
    $('demo-state').textContent = demoQueue.length
      ? `重连后补回 ${demoQueue.length} 条消息并确认同步位置。`
      : '已恢复连接，没有待补消息。';
    demoQueue.length = 0;
  }
  render(!demoOffline && active === threads.get('2'));
};

$('demo-read').onclick = () => {
  for (const message of active.messages) {
    if (message.mine && message.status === '已送达') message.status = '已读';
  }
  $('demo-state').textContent = '已收到对方的阅读回执，消息变为已读。';
  render();
};

$('draft').oninput = () => { if (active) active.draft = $('draft').value; };
$('draft').onkeydown = (event) => {
  if (!mobile.matches && event.key === 'Enter' && !event.shiftKey && !event.isComposing && event.keyCode !== 229) {
    event.preventDefault();
    $('composer').requestSubmit();
  }
};
$('filter').oninput = renderList;
for (const button of document.querySelectorAll('[data-tab]')) button.onclick = () => {
  tab = button.dataset.tab;
  for (const sibling of document.querySelectorAll('[data-tab]')) sibling.setAttribute('aria-pressed', String(sibling === button));
  renderList();
};
$('older').onclick = async () => {
  const t = active, owner = account;
  const end = t.windowEnd ?? t.messages.length;
  if (end > RENDER_LIMIT) { t.windowEnd = end - RENDER_LIMIT; render(true); return; }
  if (t.localMore) {
    try {
      const page = await messageStore.load(id(owner.userId), t.key, { before: t.localBefore });
      if (account !== owner || active !== t) return;
      merge(t, page.rows);
      t.localMore = page.hasMore;
      t.localBefore = page.rows[0];
      t.windowEnd = page.rows.length ? t.messages.findIndex((m) => m.messageId === page.rows.at(-1).messageId) + 1 : end;
      render(true);
      return;
    } catch (error) { $('notice').textContent = error.message; return; }
  }
  await history(t, true);
};
$('latest').onclick = () => { active.windowEnd = undefined; render(true); };
$('back').onclick = $('home').onclick = () => {
  $('draft').blur();
  setStickerPanel(false);
  workspace.classList.remove('open');
  if (mobile.matches) $('threads').querySelector('[aria-current="true"]')?.focus({ preventScroll: true });
};
$('reload').onclick = () => { if (account) sync(); else renderList(); };
$('connect').onclick = $('account').onclick = () => {
  $('login-error').textContent = '';
  $('sign-out').hidden = !account;
  $('sign-in').hidden = Boolean(account);
  for (const label of $('credentials').querySelectorAll('label')) label.hidden = Boolean(account);
  $('login').showModal();
};
$('close').onclick = () => $('login').close();
$('credentials').onsubmit = async (event) => {
  event.preventDefault();
  $('sign-in').disabled = true;
  $('login-error').textContent = '';
  try {
    account = await api('/api/user/loginPassword', Object.fromEntries(new FormData(event.currentTarget)));
    clearTimeout(reconnect);
    receipts?.close();
    const owner = account;
    receipts = new ReceiptQueue({ owner: id(owner.userId), store: messageStore,
      send: (frame) => {
        if (account !== owner || socket?.readyState !== WebSocket.OPEN) return false;
        socket.send(wireBody(frame)); return true;
      },
      onError: (error) => { if (account === owner) $('notice').textContent = error.message; },
    });
    await receipts.restore();
    $('credentials').reset();
    $('login').close();
    threads = new Map();
    active = undefined;
    workspace.classList.remove('open');
    $('draft').value = '';
    $('account').textContent = Array.from(account.nickname || account.account || '我')[0];
    $('connect').textContent = '管理账号 ↗';
    connect();
    render();
    sync();
  } catch (error) {
    if (account) expireAccount();
    $('login-error').textContent = error.message;
  } finally {
    $('sign-in').disabled = false;
  }
};
$('sign-out').onclick = async () => {
  $('sign-out').disabled = true;
  try {
    await api('/api/user/logout', { userId: id(account.userId) });
    receipts?.close();
    account = undefined;
    const oldSocket = socket;
    socket = undefined;
    oldSocket?.close();
    clearTimeout(reconnect);
    $('connection').textContent = '演示模式';
    $('connect').textContent = '连接账号 ↗';
    $('account').textContent = '林';
    $('draft').value = $('notice').textContent = '';
    $('login').close();
    demo();
  } catch (error) {
    $('login-error').textContent = error.message;
  } finally {
    $('sign-out').disabled = false;
  }
};

function expireAccount() {
  receipts?.close();
  account = undefined;
  const old = socket;
  socket = undefined;
  old?.close();
  clearTimeout(reconnect);
  $('connection').textContent = '登录已失效，请重新登录';
  $('connect').textContent = '连接账号 ↗';
  $('account').textContent = '我';
  demo();
}
demo();
