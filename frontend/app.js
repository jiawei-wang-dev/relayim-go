import { parseWire, wireBody, apiData } from './wire.js';
import { comparePosition, advancePosition, applyReadCursor, latestVisibleIncoming, persistAndAcknowledge, restoreOwnRead, updateUnread } from './message-state.js';
import { messageStore } from './storage.js';
import { ReceiptQueue } from './receipt-queue.js';
import { FrameQueue, sendFailure, recordDelivery, applyReceipts, collectSummaries, capHistory } from './conversation-state.js';
import { socialPanel } from './social.js';
import { visibleThreads } from './preferences.js';
import { accountCenter, authRequest } from './account-center.js';
import { notificationCenter } from './notifications.js';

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
const demoPanels = {
  contacts: [
    ['陈知夏','好友 · 设计协作', '2'],
    ['周远','好友 · 项目协作', '4'],
    ['许安然','好友 · 产品同事', '5'],
  ],
  pending: [
    ['下午三点一起看演示稿？','产品协作组 · 等待重连'],
    ['我把测试结果整理好了。','研发讨论组 · 发送失败样例'],
  ],
  notifications: [
    ['陈知夏已通过你的好友申请','系统通知 · 好友关系', '2'],
    ['你已加入「研发讨论组」','系统通知 · 群聊', '3'],
  ],
};
let threads = new Map(), active, account, socket, tab = 'all', reconnect, reconnectDelay = 1000;
let receipts, replaying;
let preferences = new Map();
const RENDER_LIMIT = 200;
let trimReconcile;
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
  resetFilters();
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
  const list = visibleThreads([...threads.values()], preferences, tab, query);
  $('threads').replaceChildren(...list.map((t) => {
    const row = node('button', 'thread' + (t === active ? ' active' : ''));
    if (t === active) row.setAttribute('aria-current', 'true');
    const icon = node('span', 'avatar');
    avatar(icon, t.name, t.color);
    const details = node('span');
    const pref = preferences.get(t.key) || {};
    details.append(node('strong', '', (pref.pinned ? '↑ ' : '') + t.name), node('small', '', (pref.muted ? '［免打扰］' : '') + (t.draft ? '［草稿］'+t.draft : t.preview || (t.kind ? '群聊' : '私聊'))));
    const meta = node('span', 'thread-meta');
    meta.append(node('time', '', format(clock, t.time)));
    if (!pref.muted && (t.unread || pref.manualUnread)) meta.append(node('span', 'badge', t.unread || '·'));
    row.append(icon, details, meta);
    row.onclick = () => select(t);
    if (!account) return row;
    const holder = node('div', 'thread-item');
    const menu = node('button', 'thread-menu', '⋯');
    menu.type = 'button'; menu.setAttribute('aria-label', '会话选项');menu.title='管理：'+t.name;
    menu.onclick = () => manageConversation(t);
    holder.append(row, menu);
    return holder;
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

let renderedThread;
function nearBottom() { return transcript.scrollHeight - transcript.scrollTop - transcript.clientHeight < 60; }
function keepReadingWindow(t, follow) {
  // Once the DOM window is full, appending would evict its first visible row.
  if(t===active && !follow && t.windowEnd===undefined && t.messages.length>=RENDER_LIMIT)t.windowEnd=t.messages.length;
}
function render(bottom = false) {
  let trimmed=false;
  for(const thread of threads.values())if(capHistory(thread, RENDER_LIMIT * 3, RENDER_LIMIT))trimmed=true;
  if(trimmed && account && !trimReconcile){
    const owner=account;
    trimReconcile=setTimeout(()=>{trimReconcile=undefined;if(account===owner)refreshReadSummaries(owner);},1000);
  }
  const anchor = !bottom && renderedThread === active
    ? [...$('messages').querySelectorAll('[data-message-id]')].find(el=>el.getBoundingClientRect().bottom>transcript.getBoundingClientRect().top) : undefined;
  const place = anchor && { id:anchor.dataset.messageId, top:anchor.getBoundingClientRect().top };
  const previousTop=transcript.scrollTop;
  renderedThread=active;
  renderList();
  $('chat-title').textContent = active?.name || '选择会话';
  $('chat-subtitle').textContent = active ? (active.kind ? (active.members ? `群聊 · ${active.members} 位成员` : '群聊') : active.blocked ? '私聊 · 已拉黑' : '私聊') : '';
  $('chat-avatar').hidden = !active;
  if (active) avatar($('chat-avatar'), active.name, active.color);
  $('demo-tools').hidden = Boolean(account);
  $('demo-offline').textContent = demoOffline ? '恢复连接并拉补' : '模拟离线';
  $('demo-read').disabled = demoOffline || !active?.messages.some((m) => m.mine && m.status === '已送达');
  $('draft').disabled = !active;
  $('send').disabled = !active || active.committing || (account ? socket?.readyState !== WebSocket.OPEN || active.kind !== 1 && (!active.peer || active.blocked) : demoOffline);
  const accountLabel = account ? '账号中心' : '登录账号';
  $('account').dataset.tip = accountLabel;
  $('account').setAttribute('aria-label',accountLabel);
  $('conversation-manage').hidden = !account || !active;
  $('message-search').hidden = !account || !active;
  $('reply-preview').hidden = !account || !active?.reply;
  $('reply-text').textContent = active?.reply ? '引用：' + active.reply.content : '';
  renderRecoveryStatus();
  $('members').hidden = !account || active?.kind !== 1;
  $('unread-jump').hidden = !account || !active || !active.unread;
  $('new-messages').hidden = !active?.newMessages;
  $('new-messages').textContent = '有 '+(active?.newMessages || 0)+' 条新消息 ↓';
  $('sticker-toggle').disabled = $('send').disabled;
  if ($('send').disabled) setStickerPanel(false);
  $('older').hidden = !account || Boolean(active?.searchView) || !(active?.more || active?.localMore || (active?.windowEnd ?? active?.messages.length) > RENDER_LIMIT);
  $('latest').hidden = !account || (active?.windowEnd === undefined && !active?.searchView);
  const messages = $('messages');
  messages.replaceChildren();
  if (!active?.messages.length) messages.append(node('p', 'empty', active ? (active.loading ? '正在加载消息…' : '暂无消息') : '从左侧打开一个会话'));
  let previousDay;
  const windowEnd = active?.windowEnd ?? active?.messages.length ?? 0;
  const visibleMessages = active?.searchView?.rows || active?.messages.slice(Math.max(0, windowEnd - RENDER_LIMIT), windowEnd) || [];
  let unreadLine=false;
  for (const m of visibleMessages) {
    const label = format(day, m.createdTime);
    if (label !== previousDay) messages.append(node('div', 'date', label));
    previousDay = label;
    if (!unreadLine && active?.hadUnread && !m.mine && m.messageId && (!active.openRead || comparePosition(m,active.openRead)>0)) {
      const line=node('div','unread-line','以下为未读消息');line.setAttribute('role','separator');line.dataset.unread='true';messages.append(line);unreadLine=true;
    }
    const row = node('article', 'entry' + (m.mine ? ' mine' : '') + (m.messageId===active?.searchView?.target && m.messageId ? ' search-hit' : ''));
    if (m.messageId) row.dataset.messageId = m.messageId;
    const body = node('div', 'entry-body');
    const meta = node('div', 'entry-meta');
    const author = m.mine ? '我' : (m.author || (active.kind ? active.memberNames?.get(id(m.senderId)) || '成员 ' + m.senderId : active.name));
    meta.append(node('span', '', author), node('time', '', format(clock, m.createdTime)));
    if (m.recovered) meta.append(node('span', 'recovered', '离线补回'));
    const receipt = m.mine && m.status ? renderReceipt(m.status) : null;
    const delivered = m.status === '已送达';
    if (receipt && !delivered) meta.append(receipt);
    if (m.failed) {
      const retry = node('button', 'retry', '重试');
      retry.onclick = () => transmit(active, m);
      retry.title=m.terminal?'明确拒绝不会自动重试；确认条件已恢复后可手动重试':'';
      const cancel=node('button','retry','取消重试');cancel.onclick=()=>cancelOutgoing(active,m);
      meta.append(retry,cancel);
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
    const replyID = id(m.replyMessageId ?? m.replyId);
    if(replyID){
      const target=visibleMessages.find(row=>row.messageId===replyID) || active.messages.find(row=>row.messageId===replyID);
      const quote=node('button','message-quote',target?.content || '查看引用消息');
      quote.type='button'; quote.onclick=()=>openMessageSearch(replyID);
      body.append(quote);
    }
    body.append(meta, content);
    if(account && m.messageId){
      const reply=node('button','message-reply','引用回复');reply.type='button';
      reply.onclick=()=>{active.reply={messageId:m.messageId,content:(m.content || '消息').slice(0,100)};render();$('draft').focus();};
      body.append(reply);
    }
    const icon = node('span', 'avatar');
    avatar(icon, author, m.mine ? 1 : active.color);
    row.append(...(m.mine ? [body, icon] : [icon, body]));
    messages.append(row);
  }
  if (bottom) transcript.scrollTop = transcript.scrollHeight;
  else if(place) {
    const replacement=$('messages').querySelector('[data-message-id="'+CSS.escape(place.id)+'"]');
    if(replacement)transcript.scrollTop=previousTop+replacement.getBoundingClientRect().top-place.top;
  }
  requestAnimationFrame(markVisibleRead);
}
async function api(path, data, token = account?.token, method) {
  const headers = {};
  if (token) headers.Authorization = 'Bearer ' + token;
  if (data !== undefined) headers['Content-Type'] = 'application/json';
  // Legacy kick contract uses a string sessionId, unlike message/invite/exit.
  const res = await fetch(path, { method: method || (data === undefined ? 'GET' : 'POST'), headers, body: data === undefined ? undefined : wireBody(data, {stringSessionID:path==='/api/group/kick'}) });
  if (res.status === 401 && token && account?.token === token) expireAccount();
  return apiData(await res.text(), res);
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
    collectSummaries(api, owner.token),
  ]);
  if (account !== owner) return;
  const [friends, groups, offline] = results.map((r) => r.value || []);
  for (const f of friends) {
    const t = addThread(id(f.sessionId), {});
    if (t) Object.assign(t, { name: f.nickname || id(f.userId), peer: id(f.userId), kind: 0, blocked:Number(f.status)===1 });
  }
  for (const g of groups) {
    const t = addThread(id(g.sessionId), {});
    if (t) Object.assign(t, { name: g.name || '群聊', kind: 1, members: g.memberCount, role:g.role });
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
      const rows = await collectSummaries(api, owner.token);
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
      t.messages.push({ ...row, mine: true, failed: true, status: row.status || '等待重试' });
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
      if (m?.failed && !row.terminal) await transmit(t, m);
      await new Promise((resolve) => setTimeout(resolve, 150));
    }
  } catch (error) { if (account === owner) $('notice').textContent = error.message; }
  finally { if (replaying === live) replaying = undefined; }
}
function merge(t, rows) {
  const windowLast=t.windowEnd===undefined?undefined:t.messages[t.windowEnd-1]?.messageId;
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
  if(windowLast) { const end=t.messages.findIndex(row=>row.messageId===windowLast);if(end>=0)t.windowEnd=end+1; }
  updateUnread(t);
  applyReceipts(t);
  const latest = t.messages.at(-1);
  if (latest && (!t.time || Date.parse(latest.createdTime)>=Date.parse(t.time))) {
    t.time = latest.createdTime;
    t.preview = latest.content;
  }
}
async function history(t, older = false) {
  if (t.loading) return;
  const owner = account;
  const cursor = older ? t.messages.find(row=>row.messageId) || t.cursor : t.cursor;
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
  const indicator=setTimeout(()=>{if(account===owner && active===t)renderRecoveryStatus();},300);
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
      const follow=active===t && !t.searchView && !t.readView && t.windowEnd===undefined && nearBottom();
      const known=new Set(t.messages.map(row=>row.messageId));
      const incoming=rows.filter(row=>id(row.senderId)!==id(owner.userId) && !known.has(id(row.messageId))).length;
      keepReadingWindow(t,follow);
      merge(t, rows);
      if(active===t && !follow)t.newMessages=(t.newMessages || 0)+incoming;
      if(active===t)render(follow);
      if (rows.length < 100) break;
    }
    if (account === owner && active === t) {
      requestAnimationFrame(markVisibleRead);
    }
  } catch (error) {
    if (account === owner && active === t) $('notice').textContent = error.message;
  } finally {
    clearTimeout(indicator);
    t.recovering = false;
    if(account===owner && active===t)renderRecoveryStatus();
  }
}
// Route can observe an offline recipient before Store commits the message.
// A single reconnect Pull can therefore be empty. Reconcile the foreground
// conversation at low frequency without moving its read position or viewport.
setInterval(()=>{
  const t=active;
  if(!account || !t || t.opening || t.loading || document.hidden || socket?.readyState!==WebSocket.OPEN)return;
  recover(t);
},5000);
function select(t) {
  if(featurePage) navigateWorkspace('');
  active = t;
  if (account && preferences.get(t.key)?.manualUnread) savePreference(t.key, { manualUnread: false }).catch(error=>{$('notice').textContent=error.message;});
  if(!t.opened){t.openRead=t.confirmedRead && {...t.confirmedRead};t.hadUnread=t.unread>0;t.opened=true;}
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
function renderRecoveryStatus(){
  const badge=$('recovery-status');
  badge.hidden=!account || !active?.recovering;
  badge.textContent=badge.hidden?'':'正在同步离线消息…';
}

async function openConversation(t) {
  const owner = account;
  if(t.opening)return;
  t.opening=true;
  try {
  if(t.draft===undefined){
    const version=t.draftVersion || 0;
    const restored=await messageStore.draft(id(owner.userId),t.key);
    if(account!==owner)return;
    if((t.draftVersion || 0)===version){t.draft=restored;if(active===t)$('draft').value=t.draft;}
  }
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
  if (!t.loaded) {
    if(t.unread>0 && !t.unreadOpened) await showUnread(t);
    else await history(t);
  }
  if (account === owner && active === t) await recover(t);
  }catch(error){if(account===owner && active===t)$('notice').textContent=error.message;}
  finally{t.opening=false;if(account===owner && active===t)render(false);}
}

async function showUnread(t) {
  if(t.readLoading)return;
  const owner=account;t.readLoading=true;
  try{
    const result=await api('/api/offline/read-window?idFormat=string&sessionId='+t.key+'&limit=40',undefined,owner.token);
    if(account!==owner || active!==t)return;
    await messageStore.save(id(owner.userId),t.key,result.messages || []);
    if(account!==owner || active!==t)return;
    t.openRead=result.lastReadMessageCreatedTime?{messageId:id(result.lastReadMessageId),createdTime:result.lastReadMessageCreatedTime}:undefined;
    t.hadUnread=true;t.unreadOpened=true;
    merge(t,result.messages || []);
    if(result.messages?.length){
      // A short ascending page includes every subsequent persisted message.
      // It is already the latest window, not a historical viewport to pin.
      t.readView=result.messages.length===40;
      t.windowEnd=t.readView?t.messages.findIndex(row=>row.messageId===id(result.messages.at(-1).messageId))+1:undefined;
      t.loaded=true;t.more=true;
      render();$('messages').querySelector('[data-unread]')?.scrollIntoView({block:'start'});
    }else{await history(t);}
  }catch(error){if(account===owner && active===t)$('notice').textContent=error.message;}
  finally{t.readLoading=false;requestAnimationFrame(markVisibleRead);}
}

function markVisibleRead() {
  if (!account || workspace.hidden || featurePage || !active || active.opening || active.readLoading || active.searchView || document.querySelector('dialog[open]') || document.hidden || !document.hasFocus() || socket?.readyState !== WebSocket.OPEN ||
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
  $('connection').textContent = reconnectDelay > 1000 ? '正在重连' : '正在连接';
  live.onopen = () => {
    if (socket !== live) return;
    reconnectDelay = 1000;
    $('connection').textContent = '实时连接';
    render();
    sync();
    notifications.counts();
    replayOutgoing(account, live);
    if (active) {
      for (const t of threads.values()) t.sentRead = undefined;
      const t=active;
      openConversation(t).then(()=>{if(account && active===t && !t.readView)history(t);});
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
  const frames=new FrameQueue(async ({ data }) => {
    if (socket !== live) return;
    let frame;
    try { frame = parseWire(data); } catch { return; }
    const owner = account;
    if (!owner) return;
    if (frame.type==='notification_new' && frame.notificationId) {
      notifications.remind(String(frame.notificationId));
      return;
    }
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
        else {
          const failure=sendFailure(frame.code || 'UNKNOWN_REJECTION');
          await messageStore.failOutgoing(id(owner.userId),m.clientMessageId,failure);
          if(account!==owner)return;
          Object.assign(m,failure);failMessage(m,failure.status);
        }
        t.messages.sort(comparePosition);applyReceipts(t);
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
      const seen=t.messages.some(message=>message.messageId===id(row.messageId));
      const follow=t===active && !t.searchView && !t.readView && t.windowEnd===undefined && nearBottom();
      keepReadingWindow(t,follow);
      merge(t, [row]);
      if (!mine) {
        if (t.kind === 0) receipt('deliver_ack', key, id(row.messageId));
      }
      if(!seen && !mine && t===active && !follow)t.newMessages=(t.newMessages || 0)+1;
      render(follow);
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
    if (t && frame.type === 'delivery_ack') {
      recordDelivery(t,id(frame.messageId));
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
  },error=>{if(socket===live && account)$('notice').textContent=error.message;});
  live.onmessage=event=>frames.push(event);
}
function failMessage(m, status) {
  clearTimeout(m.timer);
  m.failed = true;
  m.status = status;
}
async function transmit(t, m, clearDraft) {
  const owner = account;
  if (!owner) return;
  try {
    await messageStore.putOutgoing(id(owner.userId), { ...m, sessionId: t.key, sessionType: t.kind, receiverId: t.peer }, {clearDraft});
  } catch (error) {
    if (account === owner) { failMessage(m, '本地保存失败'); $('notice').textContent = error.message; render(); }
    return;
  }
  if (account !== owner) return;
  m.terminal=false;m.reason=undefined;
  // Never clear new typing or another conversation's draft while an earlier
  // IndexedDB commit is in flight. Failed persistence preserves the draft.
  if(clearDraft!==undefined && t.draft===clearDraft){t.draft='';if(active===t && $('draft').value===clearDraft)$('draft').value='';}
  if (socket?.readyState !== WebSocket.OPEN) {
    failMessage(m, '等待重试');
    $('notice').textContent = '实时连接暂不可用';
    return;
  }
  m.failed = false;
  m.status = '发送中';
  socket.send(wireBody({ sessionId: t.key, ...(t.kind ? {} : { receiverId: t.peer }), sessionType: t.kind, type: 1, clientMessageId: m.clientMessageId, content: m.content,
    ...(m.replyMessageId && {replyMessageId: m.replyMessageId}) }));
  m.timer = setTimeout(() => {
    if (m.status === '发送中') {
      failMessage(m, '发送超时');
      render();
    }
  }, 12000);
  render(true);
}
async function sendMessage(content, clearDraft, includeReply = false) {
  if (!content || !active || $('send').disabled) return false;
  const m = { content, mine: true, createdTime: now(), clientMessageId: crypto.randomUUID() };
  const selectedReply=includeReply && active.reply;
  if(selectedReply)m.replyMessageId=selectedReply.messageId;
  active.messages.push(m);
  active.preview = stickers.has(content) ? '［表情］' + stickers.get(content) : content;
  active.time = m.createdTime;
  if (account) {
    const t=active;t.committing=true;render();
    try{await transmit(t,m,clearDraft);if(selectedReply===t.reply && !m.failed)t.reply=undefined;}finally{t.committing=false;render();}
  }
  else {
    m.status = '已送达';
    $('demo-state').textContent = '消息已送达，等待对方阅读。';
    render(true);
  }
  return true;
}
$('composer').onsubmit = async (event) => {
  event.preventDefault();
  const raw=$('draft').value;
  const real=Boolean(account);
  if (await sendMessage(raw.trim(),raw,true) && !real) active.draft = $('draft').value = '';
};
$('cancel-reply').onclick=()=>{if(active)active.reply=undefined;render();$('draft').focus();};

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
  button.onclick = async () => {
    if (await sendMessage(symbol)) setStickerPanel(false);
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

$('draft').oninput = () => {
  if(!active)return;
  const t=active,owner=account;
  t.draft=$('draft').value;t.draftVersion=(t.draftVersion || 0)+1;
  if(owner)messageStore.putDraft(id(owner.userId),t.key,t.draft).catch(error=>{if(account===owner)$('notice').textContent='草稿保存失败：'+error.message;});
  renderList();
};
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
      const first=t.messages.find(row=>row.messageId);
      const before=first ? {sortTime:Date.parse(first.createdTime)||0,sortID:id(first.messageId).padStart(19,'0')} : t.localBefore;
      const page = await messageStore.load(id(owner.userId), t.key, { before });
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
async function jumpLatest(){
  if(!active)return;
  const t=active,owner=account,reload=t.readView || t.trimmedTail || t.searchView;
  if(reload){
    try {
      const local=await messageStore.load(id(owner.userId),t.key);
      if(account!==owner || active!==t)return;
      t.messages=t.messages.filter(row=>!row.messageId);
      t.localBefore=local.rows[0];t.localMore=local.hasMore;
      t.windowEnd=undefined;merge(t,local.rows);
    } catch(error){if(account===owner)$('notice').textContent=error.message;return;}
  }
  t.readView=false;t.searchView=undefined;t.trimmedTail=false;t.windowEnd=undefined;t.newMessages=0;
  if(reload)await history(t);
  if(active===t)render(true);
}
$('latest').onclick = $('new-messages').onclick = jumpLatest;
$('unread-jump').onclick=()=>{if(active)showUnread(active);};

let messageSearch;
function openMessageSearch(target){
  if(!account || !active)return;
  messageSearch={owner:account,thread:active,target};
  $('message-search-form').reset();
  $('search-results').replaceChildren();
  $('search-more').hidden=true;
  $('search-status').textContent=target?'正在查找引用的原消息。':'从最近的历史开始搜索，可继续查找更早的消息。';
  $('search-dialog').showModal();
  if(target){
    const rows=active.searchView?.rows?.some(row=>row.messageId===target) ? active.searchView.rows : active.messages;
    const index=rows.findIndex(row=>row.messageId===target);
    if(index>=0)showSearchContext(messageSearch,rows.slice(Math.max(0,index-20),index+21),target);
    else searchMessages(messageSearch);
  }
}
function showSearchContext(state, rows, target){
  if(messageSearch!==state || account!==state.owner || active!==state.thread)return;
  const t=state.thread;
  t.searchView={target,rows:rows.map(row=>({...row,messageId:id(row.messageId),mine:id(row.senderId)===id(state.owner.userId) || row.mine===true})).sort(comparePosition)};
  $('search-dialog').close();
  render();
  const match=$('messages').querySelector('[data-message-id="'+CSS.escape(target)+'"]');
  match?.classList.add('search-hit');match?.scrollIntoView({block:'center'});
}
async function searchMessages(state){
  if(state.busy || state.done)return;
  const valid=()=>messageSearch===state && account===state.owner && active===state.thread && $('search-dialog').open;
  state.busy=true;$('search-more').disabled=true;
  $('search-status').textContent='正在搜索…';
  const body=$('search-results');
  try{
    for(let page=0;page<5;page++){
      const rows=await api('/api/offline/historical/messages?idFormat=string',{sessionId:state.thread.key,limit:40,
        beforeCreatedTime:state.before?.createdTime || now(),beforeMessageId:state.before?.messageId || '9223372036854775807'},state.owner.token);
      if(!valid())return;
      const before=rows.at(-1);
      if(before && state.before && comparePosition(before,state.before)>=0)throw new Error('历史分页没有推进，请重新搜索');
      state.before=before;state.done=rows.length<40;
      const matches=rows.filter(row=> state.target ? id(row.messageId)===state.target : (row.content || '').toLocaleLowerCase().includes(state.query));
      if(state.target && matches.length){showSearchContext(state,rows,state.target);return;}
      for(const row of matches){
        if(body.children.length>=200){state.done=true;break;}
        const hit=node('button','search-result');
        hit.type='button';hit.append(node('strong','',(row.content || '消息').slice(0,160)),node('small','',format(day,row.createdTime)+' '+format(clock,row.createdTime)));
        hit.onclick=()=>showSearchContext(state,rows,id(row.messageId));body.append(hit);
      }
      if(state.done || matches.length)break;
    }
    $('search-more').hidden=state.done;
    $('search-status').textContent=body.children.length ? '找到 '+body.children.length+' 条消息' : state.done?'没有找到匹配的历史消息。':'这批历史没有匹配，可以继续查找更早消息。';
  }catch(error){if(valid()){$('search-status').textContent=error.message;$('search-more').hidden=false;}}
  finally{if(valid())$('search-more').disabled=false;state.busy=false;}
}
$('message-search').onclick=()=>openMessageSearch();
$('search-close').onclick=()=>$('search-dialog').close();
$('search-dialog').addEventListener('close',()=>{if(!$('search-dialog').open){messageSearch=undefined;$('search-results').replaceChildren();}});
$('search-more').onclick=()=>{if(messageSearch)searchMessages(messageSearch);};
$('message-search-form').onsubmit=event=>{
  event.preventDefault();
  const query=event.currentTarget.elements.query.value.trim().toLocaleLowerCase();
  if(!query || !account || !active)return;
  messageSearch={owner:account,thread:active,query};
  $('search-results').replaceChildren();$('search-more').hidden=true;
  searchMessages(messageSearch);
};

async function cancelOutgoing(t,m){
  const owner=account;if(!owner)return;
  try{await messageStore.deleteOutgoing(id(owner.userId),m.clientMessageId);if(account!==owner)return;
    clearTimeout(m.timer);t.messages=t.messages.filter(row=>row!==m || row.messageId);render();
    if(featurePage==='pending')await showPending();
  }catch(error){if(account===owner)$(featurePage==='pending'?'pending-notice':'notice').textContent=error.message;}
}
let pendingLoad=0;
async function showPending(){
  const owner=account;if(!owner)return;
  const request=++pendingLoad;
  const current=()=>account===owner && featurePage==='pending' && request===pendingLoad;
  $('pending-notice').textContent='正在加载…';
  let rows;
  try{rows=await messageStore.outgoing(id(owner.userId));}
  catch(error){if(current())$('pending-notice').textContent=error.message;return;}
  if(!current())return;
  $('pending-notice').textContent='';
  const body=$('pending-body');body.replaceChildren();
  for(const row of rows){
    const box=node('div','social-row'), label=node('div');label.append(node('strong','',row.content),node('small','',row.status || '发送结果未知，可按原身份重试'));
    const t=addThread(id(row.sessionId),{name:'会话 '+row.sessionId,kind:row.sessionType,peer:id(row.receiverId)});
    let m=t.messages.find(m=>m.clientMessageId===row.clientMessageId);
    if(!m){m={...row,mine:true,failed:true};t.messages.push(m);}
    const retry=node('button','','重试'),cancel=node('button','','取消重试');
    retry.onclick=async()=>{retry.disabled=true;await transmit(t,m);if(current())await showPending();};
    cancel.onclick=()=>cancelOutgoing(t,m);box.append(label,retry,cancel);body.append(box);
  }
  if(!rows.length)body.append(node('p','empty','没有待发送消息'));
}
function showDemoPanel(panel,kind){
  const rows=demoPanels[kind];
  panel.querySelector('[data-demo]').replaceChildren(node('p','demo-page-note','演示数据 · 不会发送消息或修改真实账号'),...rows.map(([heading,detail,key])=>{
    const row=node('div','demo-panel-row');
    const description=node('div');
    description.append(node('strong','',heading),node('small','',detail));
    row.append(description);
    if(key){
      const open=node('button','','查看会话');
      open.type='button';
      open.onclick=()=>{const thread=threads.get(key);if(thread && !account)select(thread);};
      row.append(open);
    }
    return row;
  }));
}
const social=socialPanel({api,pages,account:()=>account,refresh:sync,active:()=>active,changed:()=>render(),
  openChat:item=>{const t=addThread(id(item.sessionId),{});Object.assign(t,{name:item.nickname || item.name || '群聊',kind:item.kind ?? 0,peer:id(item.userId),members:item.memberCount,blocked:Number(item.status)===1});select(t);},
  leave:t=>{threads.delete(t.key);if(active===t){active=undefined;workspace.classList.remove('open');$('draft').value='';}render();},
});
const accounts=accountCenter({api,account:()=>account,expired:expireAccount,changed:()=>render()});
const notifications=notificationCenter({api,account:()=>account,applications:()=>navigateWorkspace('contacts','applications'),
  openConversation:async(key,current)=>{await sync();if(!current())return;const t=threads.get(key);if(!t)throw new Error('相关会话已不可用，请刷新通讯录');select(t);},
});
const featurePages=new Map([['contacts',$('social')],['pending',$('pending')],['notifications',$('notifications')]]);
const railPages=new Map([['',$('home')],['contacts',$('social-open')],['pending',$('pending-open')],['notifications',$('notifications-open')]]);
let featurePage='';
function pageFromURL(){const key=location.hash.slice(1);return featurePages.has(key)?key:'';}
function renderWorkspacePage(key='',screen){
  const previous=featurePage;
  if(previous!==key){
    if(previous==='contacts')social.reset();
    if(previous==='notifications')notifications.reset();
    if(previous==='pending'){pendingLoad++;$('pending-body').replaceChildren();$('pending-notice').textContent='';}
  }
  featurePage=key;
  workspace.classList.toggle('feature-open',Boolean(key));
  $('inbox').hidden=document.querySelector('.chat').hidden=Boolean(key);
  for(const [name,panel] of featurePages)panel.hidden=name!==key;
  for(const [name,button] of railPages){
    button.classList.toggle('current',name===key);
    if(name===key)button.setAttribute('aria-current','page');else button.removeAttribute('aria-current');
  }
  const panel=featurePages.get(key);
  if(!panel){
    document.title='RelayIM · 消息';
    if(previous && !workspace.hidden){
      const target=mobile.matches && workspace.classList.contains('open')?$('back'):railPages.get(previous);
      target?.focus({preventScroll:true});
      requestAnimationFrame(markVisibleRead);
    }
    return;
  }
  const title=panel.querySelector('h1');
  if(key==='contacts')title.textContent=screen==='members'?'群成员':'通讯录';
  document.title='RelayIM · '+title.textContent;
  panel.querySelector('[data-live]').hidden=!account;
  panel.querySelector('[data-demo]').hidden=Boolean(account);
  panel.scrollTop=0;
  title.focus({preventScroll:true});
  if(!account)showDemoPanel(panel,key);
  else if(key==='contacts')social.show(screen);
  else if(key==='pending')showPending();
  else notifications.show();
}
function navigateWorkspace(key,screen){
  if(pageFromURL()!==key || window.history.state?.socialScreen!==screen)
    window.history.pushState({socialScreen:screen},'',key?'#'+key:location.pathname+location.search);
  renderWorkspacePage(key,screen);
}
window.addEventListener('popstate',()=>{if(!workspace.hidden)renderWorkspacePage(pageFromURL(),window.history.state?.socialScreen);});
for(const [key,button] of railPages)if(key)button.onclick=()=>navigateWorkspace(key);
$('notification-live').onclick=()=>navigateWorkspace('notifications');
for(const button of [$('pending-close'),$('notifications-close'),$('social').querySelector('[data-close]')])button.onclick=()=>navigateWorkspace('');
async function savePreference(key, patch) {
  const owner=account;if(!owner)return;
  await messageStore.patchPreference(id(owner.userId),key,patch);
  if(account!==owner)return;
  preferences.set(key,{...preferences.get(key),...patch});renderList();
}
function manageConversation(t){
  const owner=account;if(!owner || !t)return;
  const dialog=$('conversation-settings'),body=$('conversation-options');body.replaceChildren();$('conversation-notice').textContent='';
  for(const [key,label] of [['pinned','置顶会话'],['muted','免打扰'],['hidden','隐藏会话'],['manualUnread','标记为未读']]){
    const wrapper=node('label'),input=node('input');input.type='checkbox';input.checked=Boolean(preferences.get(t.key)?.[key]);input.dataset.preference=key;wrapper.append(input,document.createTextNode(label));body.append(wrapper);
    input.onchange=async()=>{input.disabled=true;const value=input.checked;try{await savePreference(t.key,{[key]:value});if(account!==owner)return;
      if(key==='hidden' && value && active===t){active=undefined;$('draft').value='';workspace.classList.remove('open');dialog.close();render();}
    }catch(error){if(account===owner){input.checked=!value;$('conversation-notice').textContent=error.message;}}finally{input.disabled=false;}};
  }
  dialog.showModal();
}
$('conversation-manage').onclick=()=>manageConversation(active);
$('conversation-close').onclick=()=>$('conversation-settings').close();
$('members').onclick=()=>navigateWorkspace('contacts','members');
for(const dialog of document.querySelectorAll('dialog'))dialog.addEventListener('close',()=>requestAnimationFrame(markVisibleRead));
$('back').onclick = $('home').onclick = () => {
  if(featurePage){navigateWorkspace('');return;}
  $('draft').blur();
  setStickerPanel(false);
  workspace.classList.remove('open');
  if (mobile.matches) $('threads').querySelector('[aria-current="true"]')?.focus({ preventScroll: true });
};
$('reload').onclick = () => { if (account) sync(); else renderList(); };
$('connect').onclick = $('account').onclick = () => {
  if(account){accounts.show();return;}
  showLogin();
};
function showLogin(message=''){
  workspace.hidden=true;
  renderWorkspacePage();
  workspace.classList.remove('open');
  $('login').hidden=false;
  $('credentials').reset();
  authMode();
  $('login-error').textContent=message;
}
$('enter-demo').onclick=()=>{
  if($('sign-in').disabled)return;
  $('login').hidden=true;workspace.hidden=false;
  $('connection').textContent='演示模式';$('account').textContent='林';
  demo();
  renderWorkspacePage(pageFromURL());
};
function authMode(){
  const mode=$('auth-mode').value;
  for(const [key,show] of [['password',mode!=='code'],['confirm',mode==='register'],['nickname',mode==='register'],['code',mode!=='password']]){
    const label=$('auth-'+key);label.hidden=!show;for(const input of label.querySelectorAll('input')){input.disabled=!show;input.required=show;}
  }
  $('credentials').elements.password.autocomplete=mode==='register'?'new-password':'current-password';
  $('sign-in').textContent=mode==='register'?'注册并登录':'登录';$('login-error').textContent='';
}
$('auth-mode').onchange=authMode;
let codeDeadline=0, codeSending=false;
$('send-code').onclick=async()=>{
  if(codeSending || Date.now()<codeDeadline)return;
  const value=$('credentials').elements.account.value.trim(),mode=$('auth-mode').value;
  if(!value){$('login-error').textContent='请先输入账号';return;}
  codeSending=true;$('send-code').disabled=true;
  try{await api('/api/user/sendCaptcha?account='+encodeURIComponent(value)+'&purpose='+(mode==='register'?'register':'login'),undefined,null);codeDeadline=Date.now()+60000;$('login-error').textContent='验证码已发送，请检查邮箱或短信';}
  catch(error){$('login-error').textContent=error.message;}
  finally{codeSending=false;if(Date.now()>=codeDeadline)$('send-code').disabled=false;}
};
setInterval(()=>{const seconds=Math.max(0,Math.ceil((codeDeadline-Date.now())/1000));$('send-code').disabled=codeSending || seconds>0;$('send-code').textContent=seconds?seconds+' 秒后重试':'获取验证码';},1000);
$('credentials').onsubmit = async (event) => {
  event.preventDefault();
  $('sign-in').disabled = true;
  $('login-error').textContent = '';
  try {
    const request=authRequest($('auth-mode').value,Object.fromEntries(new FormData(event.currentTarget)));
    account = await api(request.path,request.body,null);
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
    preferences=new Map((await messageStore.preferences(id(owner.userId))).map(row=>[row.sessionID,row]));
    $('credentials').reset();
    authMode();
    $('login').hidden=true;
    threads = new Map();
    resetFilters();
    active = undefined;
    workspace.classList.remove('open');
    $('draft').value = '';
    $('account').textContent = Array.from(account.nickname || account.account || '我')[0];
    $('connect').textContent = '管理账号 ↗';
    workspace.hidden=false;
    connect();
    render();
    renderWorkspacePage(pageFromURL());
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
    closePanels();preferences=new Map();
    receipts?.close();
    account = undefined;
    const oldSocket = socket;
    socket = undefined;
    oldSocket?.close();
    clearTimeout(reconnect);
    $('connection').textContent = '未登录';
    $('connect').textContent = '连接账号 ↗';
    $('account').textContent = '林';
    $('draft').value = $('notice').textContent = '';
    notifications.close();
    threads.clear();active=undefined;
    showLogin();render();
  } catch (error) {
    $('login-error').textContent = error.message;
    if($('account-center').open)$('account-notice').textContent=error.message;
  } finally {
    $('sign-out').disabled = false;
  }
};

function expireAccount() {
  closePanels();preferences=new Map();
  receipts?.close();
  account = undefined;
  const old = socket;
  socket = undefined;
  old?.close();
  clearTimeout(reconnect);
  $('connection').textContent = '登录已失效，请重新登录';
  $('connect').textContent = '连接账号 ↗';
  $('account').textContent = '我';
  $('draft').value='';
  threads.clear();active=undefined;
  showLogin('登录已失效，请重新登录');render();
}
function closePanels(){
  accounts.close();notifications.close();
  renderWorkspacePage();
  if(location.hash)window.history.replaceState(null,'',location.pathname+location.search);
  for(const key of ['conversation-settings','search-dialog'])if($(key).open)$(key).close();
}
function resetFilters(){
  tab='all';$('filter').value='';
  for(const button of document.querySelectorAll('[data-tab]'))button.setAttribute('aria-pressed',String(button.dataset.tab==='all'));
}
authMode();
