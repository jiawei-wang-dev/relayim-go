import { createMessageSearch } from './message-search.js';
import { createChatTools } from './chat-tools.js';
import { connectMedia, upload } from './transfers.js';
import { RICH, COMMENT, MAX_BYTES, encodeContent, viewRow, summary, revisionOf } from './chat-content.js';
import { appearance } from './appearance.js';
import { createTimeline, reactionSummary } from './timeline.js';
import { tripPhotos, surfPhoto, tripFile, attachment, photoGrid, fileButton, clearMedia, forgetAttachment } from './media.js';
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
  $('draft').title = mobile.matches ? '' : $('send-key').value==='enter'?'Enter 发送，Shift + Enter 换行':'⌘ / Ctrl + Enter 发送';
  workspace.classList.toggle('short-viewport', mobile.matches && viewport?.height<510);
  if (!mobile.matches || !viewport || viewport.scale !== 1) {
    workspace.style.removeProperty('--mobile-height');
    document.documentElement.style.removeProperty('--usable');
    document.documentElement.style.removeProperty('--keyboard');
    return;
  }
  const nearBottom = transcript.scrollHeight - transcript.scrollTop - transcript.clientHeight < 48;
  workspace.style.setProperty('--mobile-height', Math.round(viewport.height) + 'px');
  document.documentElement.style.setProperty('--usable',Math.round(viewport.height)+'px');
  document.documentElement.style.setProperty('--keyboard',Math.max(0,Math.round(window.innerHeight-viewport.height-viewport.offsetTop))+'px');
  if (nearBottom) transcript.scrollTop = transcript.scrollHeight;
}

viewport?.addEventListener('resize', resizeMobileViewport);
mobile.addEventListener('change', resizeMobileViewport);
resizeMobileViewport();
// Move the same account controls between the desktop rail and phone header.
function placeNavigation(){
  if(mobile.matches){
    document.querySelector('.inbox-title').prepend($('account'));
    $('new-chat').before($('reload'));
  }else{
    document.querySelector('.rail').append($('reload'),$('account'));
  }
}
mobile.addEventListener('change',placeNavigation);
placeNavigation();
const colors = [['#dcebdc','#365744'], ['#eee4f2','#654873'], ['#f6e6d8','#784d36'], ['#e0e9f4','#3b5879']];
const clock = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false });
const day = new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric' });
const people = ['陈知夏','我','许安然','周远','小满','Mia','林屿','沈月','Alex'];
const groups = new Map([
  ['大洋路周末计划',['陈知夏','周远','许安然','林屿','我']],
  ['产品协作组',['沈月','周远','陈知夏','我']],
  ['周三羽毛球',['小满','林屿','Mia','我']],
]);
const stickers = new Map([
  ['🙌', '击掌'], ['🐱', '猫猫'], ['🥳', '庆祝'], ['👀', '围观'], ['🫶', '比心'], ['😂', '笑哭'],
]);
let demoOffline = false;
const demoQueue = [];
const demoRows = [
  ['大洋路周末计划', 1, '陈知夏：好，记得带相机 📷', 0],
  ['陈知夏', 0, '照片都传好啦，挑喜欢的就好', 2],
  ['产品协作组', 1, '周远：这版可以发给客户了', 3],
  ['周远', 0, '好的，下午三点见', 0],
  ['许安然', 0, '我来带咖啡 ☕️', 0],
  ['林屿', 0, '［图片］冲浪日记', 1],
  ['周三羽毛球', 1, '小满：场地订好了，还是七点', 0],
  ['Mia', 0, 'See you on Saturday!', 0],
  ['沈月', 0, '明天一起吃午饭吧', 0],
  ['Alex', 0, '收到，谢谢！', 0],
  ['小满', 0, '给你看我家小猫', 0],
];
const demoPanels = {
  contacts: people.filter(name=>name!=='我').map(name=>[name,'好友',String(demoRows.findIndex(row=>row[0]===name)+1)]),
  pending: [
    ['下午三点一起看演示稿？','产品协作组 · 等待重连','3'],
    ['我把测试结果整理好了。','周远 · 发送失败样例','4'],
  ],
  notifications: [
    ['陈知夏已通过你的好友申请','系统通知 · 好友关系','2'],
    ['你已加入「产品协作组」','系统通知 · 群聊','3'],
    ['周远邀请你加入「大洋路周末计划」','群聊邀请 · 已加入','1'],
  ],
};
const handled = new Set();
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
  el.replaceChildren();
  delete el.dataset.face;
  el.classList.remove('mosaic','coastal-avatar');
  if(!account && name==='大洋路周末计划'){
    el.classList.add('coastal-avatar');
    return;
  }
  if (!account && groups.has(name)) {
    el.classList.add('mosaic');
    for(const member of groups.get(name).slice(0,4)){
      const tile=node('i','avatar');
      avatar(tile,member,0);
      el.append(tile);
    }
  } else if (!account && people.includes(name)) el.dataset.face=people.indexOf(name);
  else el.textContent=Array.from(name || '？')[0];
}
function addThread(key, fields) {
  if (!key) return;
  if (!threads.has(key)) threads.set(key, { key, messages: [], unread: 0, color: threads.size, ...fields });
  return threads.get(key);
}
function demo() {
  resetFilters();
  demoOffline = false;
  handled.clear();
  updateDemoBadge();
  preferences=new Map([['1',{pinned:true}],['7',{muted:true}]]);
  showInfo=wide.matches;
  clearMedia();
  demoQueue.length = 0;
  $('draft').value = $('notice').textContent = '';
  setStickerPanel(false);
  $('demo-state').textContent = '从这里回复，或试试断线补收。';
  setPeer(false);
  threads = new Map();
  demoRows.forEach(([name, kind, preview, unread], index) => {
    const minutes=[1,8,19,37,64,97,190,400,1460,1710,2880][index];
    const time = new Date(Date.now()-minutes*60000).toISOString();
    const t = addThread(String(index + 1), {name,kind,preview,unread,time,members:groups.get(name)?.length});
    const lines = index===0 ? [
      ['周远','周六去大洋路，先去哪儿？'],
      ['陈知夏','海边！上次拍的，给你们看 ☀️',{photos:tripPhotos,responses:{'❤️':2}}],
      ['我','第一张好像电影截图！'],
      ['许安然','路线排好啦，下午去灯塔。',{file:tripFile}],
      ['我','八点半南十字星站见？我开车。'],
      ['陈知夏','好，记得带相机 📷'],
    ] : index===1 ? [
      [name,'你上次在海边拍的那张呢？',{earlier:true}],
      ['我','冲浪的那张？',{earlier:true}],
      ['我','找到了！',{earlier:true,photos:[surfPhoto]}],
      [name,'就是这张！可以给我当壁纸吗？',{earlier:true}],
      ['我','当然，原图发你啦。',{earlier:true}],
      ['我','你拍的露营车也发我一张吧。'],
      [name,'正好在导出，等我一下～'],
      [name,'这三张我都很喜欢。',{photos:tripPhotos}],
      [name,preview],
    ] : index===2 ? [
      ['我','刚改完最后两页，帮我过一眼？'],
      ['沈月','最后的文案改好了'],['陈知夏','我也看过了，没问题'],['周远','这版可以发给客户了']]
      : index===3 ? [[name,'今天下午能过一下设计稿吗？'],['我','可以，还是上次那家咖啡馆？'],[name,preview]]
      : index===4 ? [[name,'周六路上的早餐怎么安排？'],['我','我买好面包，带上车。'],[name,preview]]
      : index===5 ? [['我','今天下水了吗？'],[name,'今天的浪刚刚好！',{photos:[surfPhoto]}]]
      : index===6 ? [['林屿','周三还打吗？'],['我','打，我带球！'],['小满','场地订好了，还是七点']]
      : [['我',['','','','','','','','Saturday at the beach?','好久没见啦！','文件发到你邮箱了。','换头像了？'][index]],[name,preview]];
    t.messages=lines.map(([author,content,media],i)=>({
      ...media,author,content,mine:author==='我',status:author==='我'?'已读':'',
      createdTime:new Date(Date.parse(time)-(media?.earlier?86400000:0)-(lines.length-1-i)*64000).toISOString(),
    }));
    chat.demo(t,groups.get(name));
  });
  active = threads.get('1');
  render(true);
}
function format(formatter, value) {
  const date = new Date(value);
  return value && Number.isFinite(+date) ? formatter.format(date) : '';
}
function renderList() {
  chat.updateBadge();
  const query = $('filter').value.trim().toLowerCase();
  const list = visibleThreads([...threads.values()], preferences, tab, query);
  const count=[...threads.values()].reduce((sum,t)=>sum+(preferences.get(t.key)?.muted || preferences.get(t.key)?.hidden?0:Number(t.unread||0)),0);
  $('total-unread').hidden=!count;
  $('total-unread').textContent=count>99?'99+':count;
  $('threads').replaceChildren(...list.map((t) => {
    const row = node('button', 'thread' + (t === active ? ' active' : ''));
    if (t === active) row.setAttribute('aria-current', 'true');
    const icon = node('span', 'avatar');
    avatar(icon, t.name, t.color);
    const details = node('span');
    const pref = preferences.get(t.key) || {};
    const title=node('strong','',t.name);
    if(pref.pinned) title.append(node('span','pin'));
    if(pref.muted) title.append(node('span','mute'));
    details.append(title,node('small','',!$('show-preview').checked?'消息预览已隐藏':t.draft?'［草稿］'+t.draft:t.preview || (t.kind?'群聊':'私聊')));
    if(t.mention && $('show-preview').checked && !t.draft)details.lastChild.prepend(node('b','mention-flag','@我 '));
    const meta=node('span','thread-meta');
    const today=format(day,now()), date=format(day,t.time);
    meta.append(node('time','',date===today?format(clock,t.time):date===format(day,Date.now()-86400000)?'昨天':date));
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
// Demo keys never enter the server ID space, storage layer or wire protocol.
const demoKeys=new WeakMap();
function messageKey(message) {
  if(account)return id(message.messageId);
  if(!demoKeys.has(message))demoKeys.set(message,crypto.randomUUID());
  return demoKeys.get(message);
}
function messageAuthor(m){
  if(m.mine)return '我';
  if(!active.kind)return active.name;
  return m.author || active.memberNames?.get(id(m.senderId)) || (m.senderId?'成员 '+m.senderId:'原消息');
}
function quoteMessage(m){
  if(mobile.matches && !$('peer').hidden)setPeer(false);
  const follow=nearBottom();
  active.reply={messageId:messageKey(m),author:messageAuthor(m),content:(m.content || '消息').slice(0,120)};
  setStickerPanel(false);
  render(follow);
  $('draft').focus({preventScroll:true});
}
connectMedia(()=>account,expireAccount);
const chat=createChatTools({
  account:()=>account,active:()=>active,threads:()=>threads,avatar,keyOf:messageKey,author:messageAuthor,
  api,pages,select,render,renderList,openContext:key=>search.locate(key),patchSearch:(t,c)=>search.patch(t,c),
  showMenu:m=>renderEntry.openMenu(m),
  canSend:()=>!$('send').disabled,
  sendComment:(text,parent,mentions)=>sendMessage(text,undefined,false,undefined,{parent,mentions}),
});
const search=createMessageSearch({
  account:()=>account,active:()=>active,sync:chat.sync,api,author:messageAuthor,keyOf:messageKey,
  stamp:time=>format(day,time)+' '+format(clock,time),render,readVisible:markVisibleRead,limit:RENDER_LIMIT,
});
const renderEntry=createTimeline({
  features:chat,
  getThread:()=>active,isDemo:()=>!account,authorOf:messageAuthor,keyOf:messageKey,avatar,
  showProfile:profileLink,details:showDelivery,stickerName:text=>stickers.get(text),
  clock:value=>format(clock,value),retry:transmit,cancel:cancelOutgoing,peerName,
  reply:quoteMessage,openQuote:search.locate,
  change:()=>render(nearBottom()),
  renderMedia(el,m){
    if(m.photos)el.append(photoGrid(m.photos));
    if(m.file)el.append(fileButton(m.file));
  }
});

// Render only the latest state the client knows. A read cursor is not a delivery timestamp.
let inspected;
function showDelivery(message){
  inspected=message;
  updateDelivery();
  $('delivery').showModal();
}
$('delivery').onclose=()=>{
  if($('delivery').open)return;
  inspected=undefined;
  $('delivery-body').replaceChildren();
};
function updateDelivery(){
  if(!inspected || !active)return;
  const state=inspected.recovered?'离线补回':inspected.status;
  const who=account?'对方':peerName();
  const explanation={
    '已发送':(account?'服务器已接收消息。':'已模拟服务器接收。')+(active.kind && account?'群聊不提供个人送达或已读回执。':'还没有收到送达或阅读回执。'),
    '已送达':who+'的设备已收到这条消息，尚未确认阅读。',
    '已读':who+'的阅读位置已到达或超过这条消息。'+(active.kind?'仅代表这位群成员。':''),
    '离线补回':'这条消息通过离线同步补收。同步确认和阅读确认分开处理。',
  };
  const body=$('delivery-body');
  const heading=node('div','delivery-state');
  const label=node('div');
  label.append(node('h3','',state),node('p','',explanation[state] ||
    (inspected.failed?'可在会话或待发送列表中重试。取消重试只会移除本地待发项。':'等待状态更新。')));
  if(!account && ['已送达','已读'].includes(state)){
    const pic=node('span','avatar');
    avatar(pic,who,0);
    heading.append(pic);
  }
  heading.append(label);
  body.replaceChildren(node('p','',format(day,inspected.createdTime)+' '+format(clock,inspected.createdTime)+(account?'':' · 本地模拟')),
    node('div','excerpt',inspected.content),heading);
  if(account && inspected.messageId)body.append(node('small','','消息 ID · '+inspected.messageId));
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
  const idAttribute=account?'data-message-id':'data-preview-id';
  const anchor = !bottom && renderedThread === active
    ? [...$('messages').querySelectorAll('['+idAttribute+']')].find(el=>el.getBoundingClientRect().bottom>transcript.getBoundingClientRect().top) : undefined;
  const place = anchor && { id:anchor.getAttribute(idAttribute), top:anchor.getBoundingClientRect().top };
  const previousTop=transcript.scrollTop;
  renderedThread=active;
  if($('delivery').open)updateDelivery();
  renderList();
  $('chat-title').textContent = active?.name || '选择会话';
  $('chat-subtitle').textContent = active ? (active.kind ? (active.members ? `群聊 · ${active.members} 位成员` : '群聊') : active.blocked ? '私聊 · 已拉黑' : '私聊') : '';
  $('chat-avatar').hidden = !active;
  if (active) avatar($('chat-avatar'), active.name, active.color);
  $('peer-toggle').hidden = Boolean(account);
  renderSubtitle();
  $('attach').hidden=!chat.enabled();
  const attachLabel=account?'添加图片或文件':'添加本地附件';
  $('attach').setAttribute('aria-label',attachLabel);
  $('attach').title=account?'添加图片或文件 · 最高 10 MB':'添加图片或文件 · 仅本地演示';
  $('info-toggle').hidden=Boolean(account) || !active;
  renderInfo();
  $('reload').hidden = !account;
  workspace.classList.toggle('live',Boolean(account));
  workspace.classList.toggle('connected',Boolean(account && socket?.readyState===WebSocket.OPEN));
  const disconnected=account && socket?.readyState!==WebSocket.OPEN;
  if(disconnected && active)$('chat-subtitle').textContent+=' · '+$('connection').textContent;
  $('draft').placeholder=disconnected?'重连中，可先写草稿':!account && demoOffline?'离线中，可先写草稿':'发消息…';
  if (!account) {
    $('connection').textContent = demoOffline ? '模拟离线' : '本地演示';
    $('peer-toggle').classList.toggle('offline',demoOffline);
    $('peer-toggle').title=demoOffline?'主端离线 · 打开模拟对端重连':'双端演示 · 本地模拟';
    $('peer-label').textContent = demoOffline ? '模拟离线' : '双端演示';
    renderPeer();
  }
  $('demo-offline').textContent = demoOffline ? '重连并补收' : '模拟断线';
  $('demo-read').disabled = demoOffline || !active?.messages.some((m) => m.mine && m.status === '已送达');
  $('draft').disabled = !active;
  $('send').disabled = !active || active.committing || (account ? socket?.readyState !== WebSocket.OPEN || active.kind !== 1 && (!active.peer || active.blocked) : demoOffline);
  const accountLabel = account ? '账号中心' : '我的资料';
  if(account)$('chat-subtitle').classList.remove('is-typing');
  if(account)delete $('account').dataset.face;
  $('account').dataset.tip = accountLabel;
  $('account').setAttribute('aria-label',accountLabel);
  $('conversation-manage').hidden = !account || !active;
  $('message-search').hidden = !active;
  $('reply-preview').hidden = !active?.reply;
  $('reply-author').textContent=active?.reply?'回复 '+active.reply.author:'';
  $('reply-text').textContent = active?.reply ? (account?"引用：":"")+active.reply.content : "";
  renderRecoveryStatus();
  $('members').hidden = !account || active?.kind !== 1;
  $('unread-jump').hidden = !account || !active || !active.unread || Boolean(active.searchView);
  $('new-messages').hidden = !active?.newMessages || Boolean(active.searchView);
  $('new-messages').textContent = '有 '+(active?.newMessages || 0)+' 条新消息 ↓';
  $('attach').disabled=$('send').disabled;
  chat.draw(active);
  $('sticker-toggle').disabled = $('send').disabled;
  if ($('send').disabled) setStickerPanel(false);
  $('older').hidden = !account || Boolean(active?.searchView) || !(active?.more || active?.localMore || (active?.windowEnd ?? active?.messages.length) > RENDER_LIMIT);
  $('latest').hidden = !account || (active?.windowEnd === undefined && !active?.searchView);
  const messages = $('messages');
  messages.replaceChildren();
  if (!active?.messages.length && !active?.searchView) messages.append(node('p', 'empty', active ? (active.loading ? '正在加载消息…' : '暂无消息') : '从左侧打开一个会话'));
  let previousDay, previous;
  const windowEnd = active?.windowEnd ?? active?.messages.length ?? 0;
  const visibleMessages = active?.searchView?.rows || active?.messages.slice(Math.max(0, windowEnd - RENDER_LIMIT), windowEnd) || [];
  let unreadLine=false;
  for (const m of visibleMessages) {
    const label = format(day, m.createdTime);
    const splitDay=label!==previousDay;
    if (splitDay) messages.append(node('div','date',label===format(day,now())?'今天':label));
    previousDay=label;
    const unread=account
      ? active.hadUnread && !m.mine && m.messageId && (!active.openRead || comparePosition(m,active.openRead)>0)
      : m===active.previewUnread;
    if (!unreadLine && unread) {
      const line=node('div','unread-line','以下为未读消息');
      line.setAttribute('role','separator');
      line.dataset.unread='true';
      messages.append(line);
      unreadLine=true;
      previous=undefined;
    }
    messages.append(renderEntry(m,previous,splitDay));
    previous=m;
  }
  if (bottom && !active?.searchView) transcript.scrollTop = transcript.scrollHeight;
  else if(place) {
    const replacement=$('messages').querySelector('['+idAttribute+'="'+CSS.escape(place.id)+'"]');
    if(replacement)transcript.scrollTop=previousTop+replacement.getBoundingClientRect().top-place.top;
  }
  requestAnimationFrame(markVisibleRead);
}
async function api(path, data, token = account?.token, method) {
  const headers = {};
  if (token) headers.Authorization = 'Bearer ' + token;
  if (data !== undefined) headers['Content-Type'] = 'application/json';
  // Legacy kick contract uses a string sessionId, unlike message/invite/exit.
  const res = await fetch(path, { method: method || (data === undefined ? 'GET' : 'POST'), headers, body: data === undefined ? undefined : path.startsWith('/api/user/chat/') ? JSON.stringify(data) : wireBody(data, {stringSessionID:path==='/api/group/kick'}) });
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
    applySnapshot(t,item);
  }
  render();
  $('notice').textContent = results.some((r) => r.status === 'rejected') ? '部分会话未能同步，请点击刷新重试。' : '';
  chat.sync.mentions();
  try { await restoreOutgoing(owner); }
  catch (error) { if (account === owner) $('notice').textContent = error.message; }
}

function applySnapshot(t,row) {
  restoreOwnRead(t,row);
  const at=row.lastMsgTime ?? row.CreatedTime;
  const messageId=id(row.lastMessageId ?? row.LastMessageID);
  if(t.time && comparePosition({createdTime:at,messageId},{createdTime:t.time,messageId:t.previewID})<0)return;
  t.time=at;
  t.previewID=messageId;
  const projected=t.changes?.get(messageId);
  t.preview=projected?summary(viewRow(projected)):row.lastMsgContent ?? row.Content;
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
        if (t) applySnapshot(t, row);
      }
      renderList();
    } while (refresh.again);
  } catch (error) { if (account === owner) $('notice').textContent = error.message; }
  finally { if (readSummaryRefresh === refresh) readSummaryRefresh = undefined; }
}

function restorePending(row) {
  return {...viewRow(row),mine:true,failed:true,status:row.status || '等待重试'};
}
async function restoreOutgoing(owner) {
  const rows = await messageStore.outgoing(id(owner.userId));
  if (account !== owner) return [];
  for (const row of rows) {
    const t = addThread(id(row.sessionId), { name: '会话 ' + row.sessionId, kind: row.sessionType, peer: id(row.receiverId) });
    if (!t.messages.some((m) => m.clientMessageId === row.clientMessageId)) {
      t.messages.push(restorePending(row));
      t.messages.sort(comparePosition);
    }
  }
  render();
  return rows;
}

async function replayOutgoing(owner, live) {
  if (replaying === live) return;
  replaying = live;
  try {
    for (const row of await restoreOutgoing(owner)) {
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
    const message = { ...chat.sync.projectRow(t,row), messageId, mine, failed: false, status };
    if(existing && revisionOf(existing)>revisionOf(message))Object.assign(message,viewRow(existing),{status});
    if(message.recalled && existing && !existing.recalled)forgetAttachment(existing);
    if(!mine && message.mentions?.includes(id(account.userId)) && (!t.confirmedRead || comparePosition(message,t.confirmedRead)>0))t.mention=messageId;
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
    t.previewID = latest.messageId;
    t.preview = summary(latest);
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
    chat.sync.schedule(t);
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
      const incoming=rows.filter(row=>id(row.senderId)!==id(owner.userId) && !known.has(id(row.messageId)));
      keepReadingWindow(t,follow);
      // Local display hint only. Do not add UI fields to persisted or acknowledged records.
      const recovered=new Set(incoming);
      merge(t, rows.map(row=>recovered.has(row)?{...row,recovered:true}:row));
      if(active===t && !follow)t.newMessages=(t.newMessages || 0)+incoming.length;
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
  if(active!==t)chat.resetDraft();
  if(!account)t.mention=undefined;
  if(featurePage) navigateWorkspace('');
  active = t;
  if (!wide.matches) {showInfo=false;setPeer(false);}
  if (!account && preferences.get(t.key)?.manualUnread) preferences.get(t.key).manualUnread=false;
  if (!account) $('peer-input').value = t.peerDraft || '';
  if (account && preferences.get(t.key)?.manualUnread) savePreference(t.key, { manualUnread: false }).catch(error=>{$('notice').textContent=error.message;});
  if(!t.opened){t.openRead=t.confirmedRead && {...t.confirmedRead};t.hadUnread=t.unread>0;t.opened=true;}
  if (!account) {
    t.newMessages=0;
    t.windowEnd=undefined;
    t.previewUnread=t.unread?t.messages.filter(m=>!m.mine).slice(-t.unread)[0]:undefined;
    t.unread = 0;
    if (!demoOffline) $('demo-state').textContent = t.messages.some(m=>m.mine && m.status==='已送达')
      ? '已送达，可模拟对方已读。' : '从这里回复，或试试断线补收。';
  }
  setStickerPanel(false);
  workspace.classList.add('open');
  $('notice').textContent = '';
  $('draft').value = t.draft || '';
  render(true);
  if (account){chat.sync.loadMembers(t);openConversation(t);}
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
    if(chat.enabled())await chat.sync.state(t);
    if(account!==owner || threads.get(t.key)!==t)return;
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
  finally{t.opening=false;if(account===owner && active===t){chat.sync.schedule(t);render(false);}}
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
    if(result.messages?.length && !t.searchView){
      // A short ascending page includes every subsequent persisted message.
      // It is already the latest window, not a historical viewport to pin.
      t.readView=result.messages.length===40;
      t.windowEnd=t.readView?t.messages.findIndex(row=>row.messageId===id(result.messages.at(-1).messageId))+1:undefined;
      t.loaded=true;t.more=true;
      render();$('messages').querySelector('[data-unread]')?.scrollIntoView({block:'start'});
    }else if(!t.searchView){await history(t);}
  }catch(error){if(account===owner && active===t)$('notice').textContent=error.message;}
  finally{t.readLoading=false;requestAnimationFrame(markVisibleRead);}
}

function markVisibleRead() {
  if (!account || workspace.hidden || featurePage || transcript.inert || !active || active.opening || active.locating || active.readLoading || active.searchView || document.querySelector('dialog[open]') || document.hidden || !document.hasFocus() || socket?.readyState !== WebSocket.OPEN ||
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
        if(frame.success){
          if(t.messages.at(-1)===m){t.previewID=m.messageId;t.time=m.createdTime;}
          chat.sync.schedule(t);
        }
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
      chat.sync.schedule(t);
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
        if(t.mention){const seen=t.messages.find(m=>m.messageId===t.mention);if(seen && comparePosition(seen,target)<=0)t.mention=undefined;chat.sync.mentions();}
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
async function transmit(t,m,clearDraft){
  if(m.transmitting || m.canceled)return;
  m.transmitting=true;
  try{await persistAndSend(t,m,clearDraft);}
  finally{m.transmitting=false;}
}
async function persistAndSend(t, m, clearDraft) {
  const owner = account;
  if (!owner) return;
  try {
    if(m.upload && !m.uploadFile){
      const file=await messageStore.pendingFile(id(owner.userId),m);
      if(m.canceled || account!==owner)return;
      Object.assign(m,attachment(file),{uploadFile:file,attachmentOnly:true});
    }
    await messageStore.putOutgoing(id(owner.userId), { ...m, sessionId: t.key, sessionType: t.kind, receiverId: t.peer }, {clearDraft,canceled:()=>m.canceled});
  } catch (error) {
    if (account === owner && !m.canceled) { failMessage(m, '本地保存失败'); $('notice').textContent = error.message; render(); }
    return;
  }
  if (account !== owner) return;
  if(m.canceled)return;
  if(m.uploadFile){
    m.progress=0;m.status='上传中';m.failed=false;
    render(active===t && nearBottom());
    try{
      const file=await upload(t,m,percent=>{
        m.progress=percent;
        if(active!==t || account!==owner)return;
        const bar=$('messages').querySelector('[data-transfer="'+CSS.escape(m.clientMessageId)+'"]');
        if(bar?.querySelector('progress')){
          bar.querySelector('progress').value=percent;
          bar.querySelector('.transfer-percent').textContent=percent+'%';
        }
      });
      if(account!==owner || m.canceled)return;
      const content=encodeContent({file});
      const sent=viewRow({type:RICH,sessionId:t.key,content});
      // Replace the pending File only after its immutable object has been
      // verified. A crash before this commit simply retries the same upload.
      await messageStore.putOutgoing(id(owner.userId),{...m,...sent,sessionType:t.kind,receiverId:t.peer,uploadFile:undefined},{canceled:()=>m.canceled});
      if(account!==owner || m.canceled)return;
      forgetAttachment(m);
      Object.assign(m,sent);delete m.uploadFile;delete m.upload;
    }catch(error){
      if(account===owner && !m.canceled){
        if(m.upload){
          forgetAttachment(m);
          delete m.uploadFile;delete m.photos;delete m.file;delete m.attachmentOnly;
        }
        failMessage(m,error.message || '上传失败');
        m.terminal=Boolean(error.terminal);
        await messageStore.failOutgoing(id(owner.userId),m.clientMessageId,{terminal:m.terminal,status:m.status}).catch(()=>{
          if(account===owner)$('notice').textContent='无法保存上传失败状态，请检查浏览器可用空间';
        });
        render();
      }
      return;
    }
  }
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
  socket.send(wireBody({ sessionId: t.key, ...(t.kind ? {} : { receiverId: t.peer }), sessionType: t.kind, type: m.type || 1, clientMessageId: m.clientMessageId, content: m.wireContent ?? m.content,
    ...(m.replyMessageId && {replyMessageId: m.replyMessageId}) }));
  m.timer = setTimeout(() => {
    if (m.status === '发送中') {
      failMessage(m, '发送超时');
      render();
    }
  }, 12000);
  render(active===t);
}
async function sendMessage(content, clearDraft, includeReply = false, media, comment) {
  if (!content || !active || active.seekingLatest || $('send').disabled) return false;
  const m = { content, mine: true, createdTime: now(), clientMessageId: crypto.randomUUID() };
  const mentions=comment?.mentions || (includeReply?chat.ids(active,content):[]);
  if(mentions.length>20){$('notice').textContent='一条消息最多提醒 20 位成员';return false;}
  if(comment){
    m.isComment=true;
    if(account)m.replyMessageId=comment.parent;else m.localQuote=comment.parent;
  }
  if(mentions.length)m.mentions=mentions;
  if(account && (comment || mentions.length)){
    m.type=comment?COMMENT:RICH;m.wireContent=encodeContent({text:content,mentions});
  }
  if(media)Object.assign(m,media);
  const selectedReply=includeReply && active.reply;
  if(selectedReply){
    if(account)m.replyMessageId=selectedReply.messageId;
    else m.localQuote=selectedReply.messageId;
  }
  if(account && !comment && (active.searchView || active.readView || active.windowEnd!==undefined)){
    const source=active,owner=account;
    source.seekingLatest=true;
    try{await jumpLatest();}
    finally{source.seekingLatest=false;}
    if(active!==source || account!==owner || active.searchView || active.readView || $('send').disabled){
      if(media)forgetAttachment(m);
      return false;
    }
  }
  active.messages.push(m);
  active.previewID=undefined;
  active.preview = stickers.has(content) ? '［表情］' + stickers.get(content) : summary(m);
  active.time = m.createdTime;
  if (account) {
    const t=active,owner=account,isFile=Boolean(m.uploadFile);
    if(!isFile)t.committing=true;
    render(true);
    try{
      await transmit(t,m,clearDraft);
      if(selectedReply && selectedReply===t.reply && !m.failed)t.reply=undefined;
    }finally{
      if(!isFile)t.committing=false;
      if(account===owner)render();
    }
    if(m.canceled || m.failed)return false;
  }
  else {
    const thread=active;
    if(selectedReply)thread.reply=undefined;
    m.status='已发送';
    thread.previewUnread=undefined;
    thread.windowEnd=undefined;
    thread.newMessages=0;
    $('demo-state').textContent='消息已发送。';
    setTimeout(()=>{
      if(account || threads.get(thread.key)!==thread || m.status!=='已发送')return;
      // The peer can see a message while the sender cannot receive its receipt.
      if(demoOffline){
        m.pendingDelivery=true;
        if(active===thread)renderPeer();
        return;
      }
      m.status='已送达';
      if(active===thread)$('demo-state').textContent='已送达，可模拟对方已读。';
      if(active===thread)render(nearBottom() && !thread.newMessages);
    },450);
    render(true);
    $('messages').lastElementChild?.classList.add('just-sent');
  }
  return true;
}
$('composer').onsubmit = async (event) => {
  event.preventDefault();
  const raw=$('draft').value;
  const real=Boolean(account);
  const thread=active;
  if (await sendMessage(raw.trim(),raw,true) && active===thread) {
    chat.resetDraft();
    if(!real){active.draft=$('draft').value='';renderList();}
  }
};
$('cancel-reply').onclick=()=>{if(active)active.reply=undefined;render();$('draft').focus();};

function setStickerPanel(open) {
  const follow=nearBottom();
  if(open)chat.hideChoices();
  $('stickers').hidden = !open;
  $('sticker-toggle').setAttribute('aria-expanded', String(open));
  if(follow)transcript.scrollTop=transcript.scrollHeight;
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

function addDemoIncoming(t, message, follow) {
  const here=t===active && (!mobile.matches || workspace.classList.contains('open'));
  if(here && !follow){
    keepReadingWindow(t,false);
    t.newMessages=(t.newMessages || 0)+1;
  }
  if(t.kind && /(^|[^a-z0-9_.-])@(我|林一)(?![\p{Letter}\p{Number}_])/iu.test(message.content)){
    const who=message.content.includes('@林一')?'林一':'我';
    message.mentions=[who];
    if(!here || !follow || message.recovered)t.mention=messageKey(message);
  }
  t.messages.push(message);
  t.preview = t.kind ? message.author + '：' + message.content : message.content;
  t.time = message.createdTime;
  if(!here)t.unread++;
}

function peerName() {
  return groups.get(active.name)?.[0] || active.name;
}
function renderPeer() {
  if ($('peer').hidden || !active) return;
  const name = peerName();
  $('peer-title').textContent = name;
  avatar($('peer-avatar'),name,0);
  const log = $('peer-log');
  const pending = demoQueue.filter(item => item.thread === active).map(item => item.message);
  log.replaceChildren(...active.messages.filter(m=>m.status!=='已发送' || m.pendingDelivery).concat(pending).slice(-80).map(m => {
    const own = m.author === name;
    const row = node('div', own ? 'outgoing' : '');
    row.append(node('small','',own ? '我' : m.mine ? '林一' : m.author), node('p','',m.content));
    if (m.attachmentOnly) row.lastChild.replaceChildren();
    if(m.localQuote){
      const original=active.messages.find(item=>messageKey(item)===m.localQuote);
      row.lastChild.prepend(node('span','peer-quote',(m.isComment?'评论 · ':'')+(original?.content || '引用消息')));
    }
    if(m.revision && !m.recalled)row.lastChild.append(node('small','edited-tag','已编辑'));
    if (m.photos) row.lastChild.append(photoGrid(m.photos));
    if (m.file) row.lastChild.append(fileButton(m.file));
    if(reactionSummary(m))row.append(node('small','peer-responses',reactionSummary(m)));
    return row;
  }));
  log.scrollTop = log.scrollHeight;
}
function setPeer(open) {
  const follow = nearBottom();
  $('peer').hidden = !open;
  renderInfo();
  if(open){setStickerPanel(false);chat.hideChoices();}
  if (follow) transcript.scrollTop = transcript.scrollHeight;
  renderSubtitle();
  $('peer-toggle').setAttribute('aria-expanded',String(open));
  if (!open) $('peer-log').replaceChildren();
  renderPeer();
  if (open && !mobile.matches) $('peer-input').focus({preventScroll:true});
  if (open && mobile.matches) $('peer-close').focus({preventScroll:true});
}
$('peer-toggle').onclick = () => setPeer($('peer').hidden);
$('peer-close').onclick = () => { setPeer(false); $('peer-toggle').focus(); };
$('peer').onkeydown = event => {
  if (event.key === 'Escape') $('peer-close').click();
};
function renderSubtitle(){
  if(account || !active)return;
  const typing=!demoOffline && !$('peer').hidden && $('peer-input').value.trim();
  $('chat-subtitle').textContent=typing ? peerName()+' 正在输入…' :
    (active.kind ? active.members+' 位成员 · ' : '') + (demoOffline?'模拟离线':'本地演示');
  $('chat-subtitle').classList.toggle('is-typing', Boolean(typing));
}
$('peer-input').oninput = () => {
  active.peerDraft = $('peer-input').value;
  renderSubtitle();
};
$('peer-form').onsubmit = event => {
  event.preventDefault();
  const content = $('peer-input').value.trim();
  if (account || !active || !content) return;
  const message = {author:peerName(), content, createdTime:now()};
  active.peerDraft = $('peer-input').value = '';
  if (demoOffline) {
    demoQueue.push({thread:active, message});
    $('demo-state').textContent = '主端离线，等待补收 ' + demoQueue.length + ' 条消息。';
    renderPeer();
    return;
  }
  const follow=nearBottom() && !active.newMessages;
  addDemoIncoming(active,message,follow);
  $('demo-state').textContent = '主端已收到回复。';
  render(follow);
  if(follow)$('messages').lastElementChild?.classList.add('just-received');
};

$('demo-offline').onclick = () => {
  const follow=nearBottom() && !active.newMessages;
  demoOffline = !demoOffline;
  if (demoOffline) {
    $('demo-state').textContent = '主端已断线，回复后重连即可补收。';
  } else {
    let restoredReceipts=0;
    for(const t of threads.values()){
      for(const m of t.messages){
        if(!m.pendingDelivery)continue;
        delete m.pendingDelivery;
        if(m.status==='已发送'){m.status='已送达';restoredReceipts++;}
      }
    }
    for (const {thread,message} of demoQueue) addDemoIncoming(thread,{...message,recovered:true},follow);
    const recovered=[];
    if(demoQueue.length)recovered.push(demoQueue.length+' 条消息');
    if(restoredReceipts)recovered.push(restoredReceipts+' 条送达回执');
    $('demo-state').textContent = recovered.length?'已重连，模拟补收 '+recovered.join('、')+'。':'主端已重连。';
    demoQueue.length = 0;
  }
  render(follow);
};

$('demo-read').onclick = () => {
  for (const message of active.messages) {
    if (message.mine && message.status === '已送达') message.status = '已读';
  }
  $('demo-state').textContent = '已收到对方的阅读回执，消息变为已读。';
  render();
};

// Resizing the composer (a multi-line draft, emoji or keyboard) must not cover
// the newest message. Preserve the reader's position if they scrolled away.
let lastTranscriptHeight=0;
new ResizeObserver(()=>{
  const height=transcript.clientHeight;
  if(!height){lastTranscriptHeight=0;return;}
  if(lastTranscriptHeight>height && transcript.scrollHeight-transcript.scrollTop-lastTranscriptHeight<3 &&
      !active?.newMessages && !active?.searchView && !active?.windowEnd){
    transcript.scrollTop=transcript.scrollHeight;
  }
  lastTranscriptHeight=height;
}).observe(transcript);
$('draft').oninput = () => {
  if(!active)return;
  const t=active,owner=account;
  t.draft=$('draft').value;t.draftVersion=(t.draftVersion || 0)+1;
  if(owner)messageStore.putDraft(id(owner.userId),t.key,t.draft).catch(error=>{if(account===owner)$('notice').textContent='草稿保存失败：'+error.message;});
  renderList();
};
$('draft').onkeydown = (event) => {
  if (!mobile.matches && event.key === 'Enter' && ($('send-key').value==='enter' || event.ctrlKey || event.metaKey) && !event.shiftKey && !event.isComposing && event.keyCode !== 229) {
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
  if (end > RENDER_LIMIT) { t.windowEnd = end - RENDER_LIMIT; render(true); chat.sync.schedule(t,0); return; }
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
      chat.sync.schedule(t,0);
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

async function cancelOutgoing(t,m){
  const owner=account;if(!owner)return;
  m.canceled=true;m.request?.abort();forgetAttachment(m);
  try{await messageStore.deleteOutgoing(id(owner.userId),m.clientMessageId);if(account!==owner)return;
    clearTimeout(m.timer);
    if(t.messages.at(-1)===m && !m.messageId){
      const prior=t.messages.at(-2);
      t.preview=prior?summary(prior):'';
      t.time=prior?.createdTime;
      t.previewID=prior?.messageId;
    }
    t.messages=t.messages.filter(row=>row!==m || row.messageId);render();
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
    const box=node('div','social-row'), label=node('div');label.append(node('strong','',viewRow(row).content),node('small','',row.status || '发送结果未知，可按原身份重试'));
    const t=addThread(id(row.sessionId),{name:'会话 '+row.sessionId,kind:row.sessionType,peer:id(row.receiverId)});
    let m=t.messages.find(m=>m.clientMessageId===row.clientMessageId);
    if(!m){m=restorePending(row);t.messages.push(m);}
    const retry=node('button','','重试'),cancel=node('button','','取消重试');
    retry.onclick=async()=>{retry.disabled=true;await transmit(t,m);if(current())await showPending();};
    cancel.onclick=()=>cancelOutgoing(t,m);box.append(label,retry,cancel);body.append(box);
  }
  if(!rows.length)body.append(node('p','empty','没有待发送消息'));
}
const wide=matchMedia('(min-width: 1270px)');
let showInfo=false;
wide.onchange=()=>{showInfo=wide.matches;renderInfo();};
mobile.addEventListener('change',renderInfo);
function profileLink(el,name){
  el.tabIndex=0;
  el.setAttribute('role','button');
  el.setAttribute('aria-label','查看'+name+'的资料');
  el.onclick=()=>profile(name);
  el.onkeydown=e=>{if(e.key==='Enter' || e.key===' '){e.preventDefault();profile(name);}};
}
function profile(name){
  if(account)return;
  const own=name==='我', pic=node('span','avatar');
  avatar(pic,name,0);
  const action=node('button','primary',own?'偏好设置':'发消息');
  action.onclick=()=>{
    $('profile').close();
    if(own)$('options').showModal();
    else {
      const t=[...threads.values()].find(row=>row.name===name);
      if(t)select(t);
    }
  };
  $('profile-body').replaceChildren(pic,node('h3','',own?'林一':name),node('p','',own?'我的资料 · 演示账号':'好友 · 本地演示'),action);
  if(own){
    const exit=node('button','secondary','结束演示，登录账号');
    exit.onclick=()=>{$('profile').close();showLogin();};
    $('profile-body').append(exit);
  }
  $('profile').showModal();
}
function renderInfo(){
  const open=Boolean(chat.enabled() && active && showInfo && $('peer').hidden);
  $('info').hidden=!open;
  // The mobile details pane covers the entire chat, including keyboard controls.
  const hideChat=open && mobile.matches;
  for(const el of [document.querySelector('.chat-heading'),transcript,$('composer')])el.inert=hideChat;
  $('info-toggle').setAttribute('aria-expanded',String(open));
  const box=$('info-content');
  box.replaceChildren();
  if(!open)return;
  const t=active;
  $('info-title').textContent=t.kind?'群聊信息':'会话信息';
  const members=account?(t.kind?[...t.memberNames?.values() || []]:[t.name]):groups.get(t.name) || [t.name];
  const section=(label,count)=>{
    const block=node('section'), heading=node('h4','',label);
    if(count!==undefined)heading.append(node('small','',count));
    block.append(heading);box.append(block);return block;
  };
  const team=section(t.kind?'群成员':'联系人',t.kind?members.length:undefined);
  const names=node('div',t.kind?'member-strip':'private-person');
  team.append(names);
  members.slice(0,5).forEach((name,i)=>{
    const el=node('button','person');
    const pic=node('span','avatar');
    avatar(pic,name,0);
    el.append(pic,node('span','',name));
    if((account?t.roster?.[i]?.role===0:!i) && t.kind){
      el.classList.add('owner');
      el.title='群主';
      el.setAttribute('aria-label',name+' · 群主');
    }
    if(!account && t.kind && name==='我'){el.title='管理员';el.setAttribute('aria-label','我 · 管理员');}
    if(!account)el.onclick=()=>profile(name);
    else if(t.kind)el.onclick=()=>$('members').click();
    else el.onclick=()=>manageConversation(t);
    names.append(el);
  });
  if(t.kind && chat.enabled())team.append(chat.boardButton(t));
  const recent=[...t.messages].filter(m=>!m.recalled).reverse();
  const photos=recent.flatMap(m=>m.photos || []);
  const files=recent.filter(m=>m.file);
  const shared=(kind,label,count,cutoff)=>{
    const block=section(label,account?undefined:count);
    if(account || count>cutoff){
      const more=node('button','browse-shared','查看全部 ›');
      more.type='button';more.setAttribute('aria-label','查看全部'+label);
      more.onclick=()=>{
        if(mobile.matches){showInfo=false;renderInfo();}
        search.open(kind);
      };
      block.querySelector('h4').append(more);
    }
    return block;
  };
  if(photos.length || account){
    const block=shared('photos','共享照片',photos.length,6);
    if(photos.length)block.append(photoGrid(photos.slice(0,6),true));
    else block.append(node('p','empty-shared','最近没有共享照片'));
  }
  if(files.length || account){
    const block=shared('file','共享文件',files.length,4);
    for(const m of files.slice(0,4))block.append(fileButton(m.file));
    if(!files.length)block.append(node('p','empty-shared','最近没有共享文件'));
  }
  const settings=section('会话设置');
  for(const [key,label] of [['pinned','置顶会话'],['muted','消息免打扰'],['hidden','隐藏会话']]){
    const wrap=node('label','switch-line',label), input=node('input');
    input.type='checkbox';input.checked=Boolean(preferences.get(t.key)?.[key]);
    input.onchange=()=>{
      if(account){savePreference(t.key,{[key]:input.checked}).catch(e=>{$('notice').textContent=e.message;});return;}
      preferences.set(t.key,{...preferences.get(t.key),[key]:input.checked});
      renderList();
    };
    wrap.append(input);settings.append(wrap);
  }
}
function toggleInfo(){
  const follow=nearBottom();
  showInfo=$('info').hidden;
  if(!$('peer').hidden)setPeer(false);
  renderInfo();
  if(follow)transcript.scrollTop=transcript.scrollHeight;
  if(!wide.matches)(showInfo?$('info-close'):account?$('chat-avatar'):$('info-toggle')).focus();
  if(!showInfo)requestAnimationFrame(markVisibleRead);
}
$('info-toggle').onclick=$('info-close').onclick=toggleInfo;
$('chat-avatar').onclick=()=>{
  if(!active)return;
  if(chat.enabled())toggleInfo();
  else if(active.kind)$('members').click();
  else manageConversation(active);
};
$('info').onkeydown=e=>{if(e.key==='Escape')toggleInfo();};
$('settings').onclick=()=>$('options').showModal();
function updateOptions(){
  document.documentElement.style.setProperty('--text-size',$('type-size').value+'px');
  workspace.dataset.wallpaper=$('wallpaper').value;
  $('draft').title=mobile.matches?'':$('send-key').value==='enter'?'Enter 发送，Shift + Enter 换行':'⌘ / Ctrl + Enter 发送';
  if(!workspace.hidden)renderList();
}
for(const key of ['type-size','send-key','show-preview','wallpaper']){
  const input=$(key);
  try{
    const saved=localStorage.getItem('relayim.ui.'+key);
    if(saved!==null){
      if(input.type==='checkbox')input.checked=saved==='true';
      else if([...input.options].some(o=>o.value===saved))input.value=saved;
    }
  }catch{}
  input.onchange=()=>{
    try{localStorage.setItem('relayim.ui.'+key,input.type==='checkbox'?input.checked:input.value);}catch{}
    updateOptions();
  };
}
appearance(workspace,updateOptions);
updateOptions();
window.addEventListener('keydown',e=>{
  if(workspace.hidden || featurePage || document.querySelector('dialog[open]'))return;
  if((e.metaKey || e.ctrlKey) && e.key.toLowerCase()==='k'){
    e.preventDefault();
    if(!wide.matches){showInfo=false;setPeer(false);}
    if(mobile.matches)workspace.classList.remove('open');
    $('filter').focus();
  }
});
$('attach').onclick=()=>{if(chat.enabled() && active)$('attachment').click();};
function sendFile(file){
  if(!file || !chat.enabled() || !active || active.seekingLatest || $('send').disabled)return;
  if(!file.size || file.size>MAX_BYTES){$('notice').textContent='请选择 1 字节到 10 MB 之间的文件。';return;}
  $('notice').textContent='';
  const media={...attachment(file),attachmentOnly:true,...account&&{uploadFile:file}};
  sendMessage((media.photos?'［图片］':'［文件］')+file.name,undefined,Boolean(active.reply),media);
}
$('attachment').onchange=()=>{
  const file=$('attachment').files[0];$('attachment').value='';sendFile(file);
};
$('draft').addEventListener('paste',event=>{
  const file=event.clipboardData.files[0];
  if(file && chat.enabled() && !$('send').disabled){event.preventDefault();sendFile(file);}
});
const dropArea=document.querySelector('.chat');
dropArea.addEventListener('dragover',event=>{
  if(!event.dataTransfer.types.includes('Files'))return;
  event.preventDefault();
  if(chat.enabled() && !$('send').disabled)dropArea.classList.add('can-drop');
});
dropArea.addEventListener('dragleave',event=>{
  if(!dropArea.contains(event.relatedTarget))dropArea.classList.remove('can-drop');
});
dropArea.addEventListener('drop',event=>{
  event.preventDefault();dropArea.classList.remove('can-drop');
  if(event.dataTransfer.files.length>1){$('notice').textContent='每次请拖入一个文件';return;}
  sendFile(event.dataTransfer.files[0]);
});

function updateDemoBadge(){
  const total=demoPanels.notifications.filter(([name])=>!handled.has(name)).length;
  $('notification-badge').textContent=String(total);
  $('notification-badge').hidden=!total;
}
function showDemoPanel(panel,kind){
  const root=panel.querySelector('[data-demo]');
  const list=node('div','directory');
  const head=node('div','directory-head');
  head.append(node('small','','本地演示'));
  root.replaceChildren(head,list);
  const filter=node('input');
  if(kind==='notifications'){
    const all=node('button','secondary','全部标为已读');
    all.onclick=()=>{for(const [name] of demoPanels.notifications)handled.add(name);refresh();};
    head.append(all);
  }
  if(kind==='contacts'){
    filter.type='search';filter.placeholder='搜索好友';filter.setAttribute('aria-label','搜索好友');
    head.append(filter);
  }
  function refresh(){
    updateDemoBadge();
    if(kind==='notifications')head.lastChild.disabled=$('notification-badge').hidden;
    const rows=demoPanels[kind].filter(([name])=>!(kind==='pending' && handled.has(name)) && name.toLowerCase().includes(filter.value.trim().toLowerCase()));
    list.replaceChildren();
    for(const [name,detail,key] of rows){
      const row=node('div','demo-panel-row');
      const pic=node('span','avatar');
      avatar(pic,threads.get(key).name,0);
      const desc=node('div');
      desc.append(node('strong','',name),node('small','',detail));
      const go=node('button','secondary',kind==='contacts'?'发消息':'查看会话');
      go.onclick=()=>select(threads.get(key));
      row.append(pic,desc);
      if(kind==='contacts')profileLink(pic,name);
      if(kind==='pending'){
        const retry=node('button','secondary','模拟重试');
        retry.disabled=demoOffline;
        retry.onclick=()=>{
          if(account || demoOffline)return;
          handled.add(name);
          select(threads.get(key));
          sendMessage(name);
        };
        row.append(retry);
      }
      if(kind==='notifications'){
        const ack=node('button','secondary',handled.has(name)?'已读':'标记已读');
        ack.disabled=handled.has(name);
        ack.onclick=()=>{handled.add(name);refresh();};
        row.append(ack);
      }
      row.append(go);
      list.append(row);
    }
    if(!rows.length)list.append(node('p','empty',kind==='pending'?'没有待发送消息':'没有找到好友'));
  }
  filter.oninput=refresh;
  refresh();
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
  if(chat.enabled()){
    if(t.kind)body.append(chat.boardButton(t));
    const details=node('button','subtle','查看共享照片与文件');
    details.onclick=()=>{dialog.close();if(active!==t)select(t);showInfo=true;renderInfo();};
    body.append(details);
  }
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
for(const dialog of document.querySelectorAll('dialog')){
  dialog.addEventListener('close',()=>requestAnimationFrame(markVisibleRead));
  if(['message-options','delivery','poster-view','search-dialog','profile','options','file-view'].includes(dialog.id)){
    // Clicking the backdrop dismisses read-only surfaces. Never dismiss an edit form this way.
    const outside=event=>{
      const r=dialog.getBoundingClientRect();
      return event.target===dialog && (event.clientX<r.left || event.clientX>r.right || event.clientY<r.top || event.clientY>r.bottom);
    };
    let startedOutside=false;
    dialog.addEventListener('pointerdown',e=>{startedOutside=outside(e);});
    dialog.addEventListener('click',e=>{if(startedOutside && outside(e))dialog.close();startedOutside=false;});
  }
}
$('back').onclick = $('home').onclick = () => {
  if(featurePage){navigateWorkspace('');return;}
  $('draft').blur();
  if(!wide.matches){showInfo=false;setPeer(false);}
  setStickerPanel(false);
  workspace.classList.remove('open');
  if (mobile.matches) $('threads').querySelector('[aria-current="true"]')?.focus({ preventScroll: true });
};
$('reload').onclick = () => { if (account) sync(); else renderList(); };
$('account').onclick=()=>account?accounts.show():profile('我');
$('connect').onclick = () => {
  if(account){accounts.show();return;}
  showLogin();
};
$('new-chat').onclick=()=>navigateWorkspace('contacts','friends');
function showLogin(message=''){
  chat.close();
  showInfo=false;
  setPeer(false);
  clearMedia();
  $('attachment').value='';
  $('notification-badge').hidden=true;
  $('peer-input').value='';
  $('draft').value='';
  demoQueue.length=0;
  if(!account){threads.clear();active=undefined;$('messages').replaceChildren();}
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
  avatar($('account'),'我',1);
  demo();
  renderWorkspacePage(pageFromURL());
};
function authMode(){
  const mode=$('auth-mode').value;
  for(const [key,show] of [['password',mode!=='code'],['confirm',mode==='register'],['nickname',mode==='register'],['code',mode!=='password']]){
    const label=$('auth-'+key);label.hidden=!show;for(const input of label.querySelectorAll('input')){input.disabled=!show;input.required=show;}
  }
  $('credentials').elements.password.autocomplete=mode==='register'?'new-password':'current-password';
  $('auth-title').textContent=mode==='register'?'创建账号':'欢迎回来';
  document.querySelector('.auth-help').textContent=mode==='register'?'使用邮箱或手机号加入 RelayIM。':'登录 RelayIM，继续上次的对话。';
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
  chat.close();accounts.close();notifications.close();
  renderWorkspacePage();
  if(location.hash)window.history.replaceState(null,'',location.pathname+location.search);
  for(const key of ['conversation-settings','search-dialog','options','delivery','message-options'])if($(key).open)$(key).close();
}
function resetFilters(){
  tab='all';$('filter').value='';
  for(const button of document.querySelectorAll('[data-tab]'))button.setAttribute('aria-pressed',String(button.dataset.tab==='all'));
}
authMode();
// Shareable preview link. The normal entry point still starts at sign-in.
if (location.hash === '#demo') {
  window.history.replaceState(null, '', location.pathname + location.search);
  $('enter-demo').click();
  // Embedded browsers may start wide and immediately narrow to a side panel.
  // Keep the requested conversation open across both sides of the breakpoint.
  select(active);
}
