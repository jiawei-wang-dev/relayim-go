import { createMessageSearch } from './message-search.js';
import { createChatTools } from './chat-tools.js';
import { connectMedia, upload } from './transfers.js';
import { RICH, COMMENT, MAX_BYTES, encodeContent, viewRow, summary, revisionOf } from './chat-content.js';
import { appearance } from './appearance.js';
import { createTimeline, reactionSummary } from './timeline.js';
import { tripPhotos, surfPhoto, tripFile, attachment, photoGrid, fileButton, clearMedia, forgetAttachment } from './media.js';
import { parseWire, wireBody, apiData } from './wire.js';
import { fileReference, fileOrdinals, comparePosition, advancePosition, applyReadCursor, readableBubble, latestVisibleIncoming, offlineDeliveries, persistAndAcknowledge, restoreOwnRead, updateUnread } from './message-state.js';
import { messageStore } from './storage.js';
import { ReceiptQueue } from './receipt-queue.js';
import { FrameQueue, confirmedStatus, sendFailure, recordDelivery, applyReceipts, collectSummaries, capHistory } from './conversation-state.js';
import { socialPanel } from './social.js';
import { visibleThreads } from './preferences.js';
import { accountCenter, authRequest } from './account-center.js';
import { notificationCenter } from './notifications.js';

import { mountUI, renderInbox, threadRows, renderResourceTabs, renderParticipants, renderEmoji, forgetLocalEmoji } from './ui.js';
mountUI();
const $ = (id) => document.getElementById(id);
const transcript = document.querySelector('.transcript');
const workspace = document.querySelector('.workspace');
const mobile = matchMedia('(max-width: 690px)');
const viewport = window.visualViewport;

function resizeMobileViewport() {
  $('draft').title = mobile.matches ? '' : $('send-key').value==='enter'?'Enter 发送，Shift + Enter 换行':'⌘ / Ctrl + Enter 发送';
  workspace.classList.toggle('short-viewport', mobile.matches && viewport?.height<510);
  // 24px line box plus fixed top and bottom borders. Cap the editor at
  // complete lines without intercepting native selection, IME or scrolling.
  const usable=viewport?.height || innerHeight;
  const lines=Math.min(5,Math.max(1,Math.floor((usable*.24-18)/24)));
  workspace.style.setProperty('--draft-limit',(lines*24+18)+'px');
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
const UNREAD_PAGE = 40;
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
// Use local calendar dates so midnight, year changes and DST do not
// turn an older conversation into today's. Keep full dates in the chat.
function calendarLabel(value,reference,compact=false){
  const date=new Date(value);
  if(!value || !Number.isFinite(+date))return '';
  if(date.toDateString()===reference.toDateString())return compact?format(clock,value):'今天';
  const yesterday=new Date(reference);
  yesterday.setDate(reference.getDate()-1);
  if(date.toDateString()===yesterday.toDateString())return '昨天';
  if(date.getFullYear()!==reference.getFullYear())return compact?
    String(date.getFullYear())+'/'+(date.getMonth()+1):date.getFullYear()+'年'+format(day,value);
  return compact?(date.getMonth()+1)+'/'+date.getDate():format(day,value);
}
let directoryState='ready',directoryRequest=0;
function conversationStart(list=false){
  const group=node('div','conversation-start');
  const logo=document.querySelector('.rail .mark svg').cloneNode(true);
  const hasVisible=[...threads.values()].some(t=>!preferences.get(t.key)?.hidden);
  const error=account && !hasVisible && directoryState==='error';
  const loading=account && !hasVisible && directoryState==='loading';
  const title=loading?'正在同步会话…':error?'会话加载失败':!threads.size?'还没有会话':!hasVisible?'会话已隐藏':'RelayIM';
  const heading=!list && title==='还没有会话'?'开始第一段对话':title;
  group.append(logo,node('h2','',heading));
  if(loading)return group;
  const action=node('button','subtle');
  action.type='button';
  if(error){
    action.textContent='重新加载';
    action.dataset.start='retry';
    action.onclick=()=>sync();
  }else if(!threads.size){
    action.textContent='添加好友';
    action.dataset.start='friend';
    action.onclick=()=>{
      $('new-chat').click();
      $('social-body').querySelector('[name=keyword]')?.focus();
    };
  }else if(!hasVisible){
    action.textContent='查看已隐藏会话';
    action.dataset.start='hidden';
    action.onclick=()=>{
      threadFilter.value='';
      document.querySelector('[data-tab=hidden]').click();
      $('threads').querySelector('button.thread')?.focus();
    };
  }else{
    action.textContent='搜索会话';
    action.dataset.start='filter';
    const hint=document.querySelector('.search kbd');
    if(hint)action.append(hint.cloneNode(true));
    action.onclick=()=>{threadFilter.focus();threadFilter.select();};
  }
  group.append(action);
  return group;
}
// Incoming messages can reorder a row while its menu is focused or open.
// Keep the identity of the control, not its old index in the list.
function threadFocus(){
  const button=document.activeElement?.closest('#threads .thread, #threads .thread-menu');
  if(!button)return;
  const menu=button.classList.contains('thread-menu');
  const row=menu?button.previousElementSibling:button;
  // A user may have manually scrolled away from an old keyboard focus.
  // Do not pull them back on unrelated traffic.
  const box=button.getBoundingClientRect(),pane=$('threads').getBoundingClientRect();
  const reveal=button.matches(':focus-visible') && box.bottom>pane.top && box.top<pane.bottom;
  return {key:row.dataset.threadKey,menu,reveal};
}
function restoreThreadFocus(target){
  if(!target)return;
  const row=$('threads').querySelector('.thread[data-thread-key="'+CSS.escape(target.key)+'"]');
  const control=target.menu?row?.nextElementSibling:row;
  (control || $('filter')).focus({preventScroll:true});
  if(control && target.reveal)row.scrollIntoView({block:'nearest',inline:'nearest'});
}
function renderList() {
  const reference=new Date();
  chat.updateBadge();
  const query = $('filter').value.trim().toLowerCase();
  const list = visibleThreads([...threads.values()], preferences, tab, query);
  $('directory-retry').hidden=!account || directoryState!=='error' ||
    ![...threads.values()].some(t=>!preferences.get(t.key)?.hidden);
  const count=[...threads.values()].reduce((sum,t)=>sum+(preferences.get(t.key)?.muted || preferences.get(t.key)?.hidden?0:Number(t.unread||0)),0);
  $('total-unread').hidden=!count;
  $('total-unread').textContent=count>99?'99+':count;
  const focus=threadFocus();
  const blank={unread:'暂无未读消息',group:'暂无群聊',hidden:'暂无已隐藏的会话',all:'暂无会话'};
  renderInbox({
    sections:tab==='all' && !query,query:$('filter').value,onQuery:filterThreads,
    filter:tab,onFilter:value=>{if(tab!==value){tab=value;renderList();$('threads').scrollTop=0;}},
    selectedId:active?.key ?? '', onSelect:key=>{const t=threads.get(key);if(t)select(t);},
    empty:list.length?undefined:!query && tab==='all'?conversationStart(true):node('p','empty',query?'没有匹配的会话':blank[tab]),
    filtered:list.map(t=>{
      const pref=preferences.get(t.key) || {};
      return {
        id:t.key,sender:{name:t.name,color:t.color},draw:avatar,
        starred:pref.pinned,muted:pref.muted,priority:t.mention?'high':undefined,
        unread:pref.muted?undefined:t.unread || (pref.manualUnread?'·':undefined),
        time:calendarLabel(t.time,reference,true),
        dateTime:t.time && Number.isFinite(Date.parse(t.time))?t.time:undefined,
        showPreview:$('show-preview').checked,draft:t.draft,preview:t.preview || (t.kind?'群聊':'私聊'),
        manage:account?()=>manageConversation(t):undefined,
      };
    }),
  });
  restoreThreadFocus(focus);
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
const preciseClock=new Intl.DateTimeFormat('zh-CN',{hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false});
function fileOrder(t,additional){
  const rows=t.searchView?[...t.messages,...t.searchView.rows]:t.messages;
  return fileOrdinals(additional?.length?[...additional,...rows]:rows,messageKey);
}
function referenceText(t,m,order){
  if(!m.file || m.recalled)return m.content;
  return fileReference(m,(order || fileOrder(t)).get(messageKey(m) || m));
}
function sharedAuthor(m){
  return account && active.kind && !m.mine && !m.author && !active.memberNames?.has(id(m.senderId))?'群成员':messageAuthor(m);
}
function documentFor(m,ordinal,sidebar=false){
  const author=sharedAuthor(m);
  const time=format(ordinal?preciseClock:clock,m.createdTime);
  const date=calendarLabel(m.createdTime,new Date());
  return fileButton(m.file,{ordinal,author,date,time,sidebar});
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
  api,pages,select,render,renderList,referenceText,fileOrder,openContext:(key,origin,rows)=>search.locate(key,origin,rows),patchSearch:(t,c)=>search.patch(t,c),
  showMenu:(m,source)=>renderEntry.openMenu(m,source),panelChanged:updatePanelControls,
  canSend:()=>!$('send').disabled,
  sendComment:(text,parent,mentions)=>sendMessage(text,undefined,false,undefined,{parent,mentions}),
});
const search=createMessageSearch({avatar,
  account:()=>account,active:()=>active,sync:chat.sync,resumeLibrary:source=>source.kind==="shared"?resumeShared(source):chat.resumeLibrary(source),api,author:messageAuthor,keyOf:messageKey,
  stamp:time=>format(day,time)+' '+format(clock,time),render,readVisible:markVisibleRead,limit:RENDER_LIMIT,
});
const renderEntry=createTimeline({
  features:chat,
  getThread:()=>active,isDemo:()=>!account,authorOf:messageAuthor,keyOf:messageKey,avatar,
  showProfile:profileLink,details:showDelivery,stickerName:text=>stickers.get(text),
  clock:value=>format(clock,value),retry:transmit,cancel:cancelOutgoing,peerName,
  reply:quoteMessage,openQuote:search.locate,referenceText,
  change:()=>render(nearBottom()),
  renderMedia(el,m,ordinal){
    if(m.photos)el.append(photoGrid(m.photos));
    if(m.file)el.append(documentFor(m,ordinal));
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
  const attachment=inspected.file || inspected.photos?.length;
  const detail=explanation[state] && attachment && account
    ? explanation[state]+' 这是消息回执，无法判断对方是否下载了附件。'
    : explanation[state];
  const heading=node('div','delivery-state');
  const label=node('div');
  label.append(node('h3','',state),node('p','',detail ||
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
function refreshReadButton(){
  $('demo-read').disabled = demoOffline || !active?.messages.some((m) => m.mine && m.status === '已送达');
}
function refreshReceipts(t){
  if(t!==active)return;
  const follow=!t.searchView && !t.newMessages && !$('discussion').open && nearBottom();
  if(t.searchView)applyReceipts({...t,messages:t.searchView.rows});
  renderEntry.refreshReceipts(t.searchView?.rows || t.messages);
  if($('delivery').open)updateDelivery();
  if(!account)refreshReadButton();
  if(follow)transcript.scrollTop=transcript.scrollHeight;
}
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
  const participants=!active?.kind ? [] : account
    ? Array.from(active.memberNames || [],([key,name])=>({key:String(key),name}))
    : (groups.get(active.name) || []).map((name,index)=>({key:active.key+'-'+index,name,src:people.includes(name)?'/portraits.jpg#face-'+people.indexOf(name):undefined}));
  const showParticipants=participants.length>1;
  $('participant-stack').hidden=!showParticipants;
  renderParticipants(showParticipants?{members:participants}:null);
  $('peer-toggle').hidden = Boolean(account) || !active;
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
  refreshReadButton();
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
  const ordinals=active && fileOrder(active);
  const reply=active?.reply;
  const target=reply && (active.searchView?.rows.find(m=>messageKey(m)===reply.messageId) ||
    active.messages.find(m=>messageKey(m)===reply.messageId));
  const excerpt=target?.file?referenceText(active,target,ordinals):reply?.content;
  $('reply-text').textContent=reply?(account?'引用：':'')+excerpt:'';
  renderRecoveryStatus();
  $('members').hidden = !account || active?.kind !== 1;
  $('attach').disabled=$('send').disabled;
  chat.draw(active);
  $('sticker-toggle').disabled = $('send').disabled;
  if ($('send').disabled) setStickerPanel(false);
  $('older').hidden = !account || Boolean(active?.searchView) || !(active?.more || active?.localMore || (active?.windowEnd ?? active?.messages.length) > RENDER_LIMIT);
  const messages = $('messages');
  messages.replaceChildren();
  transcript.closest('.chat').classList.toggle('unselected',!active);
  if(!active)messages.append(conversationStart());
  else if(!active.messages.length && !active.searchView)messages.append(node('p','empty',active.loading?'正在加载消息…':'暂无消息'));
  let previous;
  const windowEnd = active?.windowEnd ?? active?.messages.length ?? 0;
  const visibleMessages = active?.searchView?.rows || active?.messages.slice(Math.max(0, windowEnd - RENDER_LIMIT), windowEnd) || [];
  let unreadLine=false;
  const reference=new Date();
  const rows=threadRows(visibleMessages,time=>calendarLabel(time,reference),Boolean(active?.kind),!account);
  for (const {message:m,dayBreak,label,first,last} of rows) {
    if(dayBreak)messages.append(node('div','date',label));
    const unread=account
      ? active.hadUnread && !m.mine && m.messageId && (!active.openRead || comparePosition(m,active.openRead)>0)
      : m===active.previewUnread;
    const boundary=active.arrivalMarker;
    if (!unreadLine && !active.searchView && (boundary?messageKey(m)===boundary:unread)) {
      const line=node('div','unread-line',boundary?'从这里开始是新消息':'以下为未读消息');
      line.setAttribute('role','separator');
      line.dataset.unread='true';
      messages.append(line);
      unreadLine=true;
      previous=undefined;
    }
    const row=renderEntry(m,previous,!first && !!previous,ordinals);
    if(last)row.classList.add('group-end');
    messages.append(row);
    previous=m;
  }
  search.afterRender();
  chat.markDiscussion();
  if (bottom && !active?.searchView) {
    // Showing the jump controls changes the transcript's usable height.
    // Resolve them before scrolling, or the last bubble can stay clipped.
    updateJumps();
    transcript.scrollTop = transcript.scrollHeight;
  } else if(place) {
    const replacement=$('messages').querySelector('['+idAttribute+'="'+CSS.escape(place.id)+'"]');
    if(replacement)transcript.scrollTop=previousTop+replacement.getBoundingClientRect().top-place.top;
  }
  updateJumps();
  renderEntry.refreshMenu();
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
  const request=++directoryRequest;
  directoryState='loading';
  $('directory-retry').hidden=true;
  if(!threads.size)render();
  const results = await Promise.allSettled([
    pages('/api/contact/' + user + '/friend', owner.token),
    pages('/api/group/user/' + user, owner.token),
    collectSummaries(api, owner.token),
  ]);
  if (account !== owner || request!==directoryRequest) return;
  directoryState=results.some(r=>r.status==='rejected')?'error':'ready';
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
      updateJumps();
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
    const status = mine ? confirmedStatus(row,existing) : '';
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
function conversationExposed(){
  return !workspace.hidden && !featurePage && !transcript.inert &&
    !document.querySelector('dialog[open]:not(.docked)') &&
    !(chat.isDocked() && $('discussion').contains(document.activeElement)) &&
    !document.hidden && document.hasFocus() &&
    (!mobile.matches || workspace.classList.contains('open'));
}
function followingLatest(t){
  return active===t && !t.searchView && !t.readView && !t.newMessages &&
    t.windowEnd===undefined && nearBottom() && conversationExposed();
}
async function history(t, {older=false,refresh=false}={}) {
  let follow=!older && !refresh;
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
    if(refresh && active===t){
      // Reconnecting is a background refresh. The reader may have scrolled
      // during the request or may be inside another page of the conversation.
      follow=followingLatest(t);
      if(!follow && rows?.length){
        const last=t.messages.findLast(m=>m.messageId);
        const tail=last && t.confirmedRead?advancePosition(last,t.confirmedRead):last || t.confirmedRead;
        if(tail)noteArrivals(t,rows.filter(row=>id(row.senderId)!==id(owner.userId) && comparePosition(row,tail)>0));
        keepReadingWindow(t,false);
      }
    }
    merge(t, rows || []);
    if (older && rows?.length) {
      t.windowEnd = t.messages.findIndex((m) => m.messageId === id(rows[0].messageId)) + 1;
    } else if (!refresh) t.windowEnd = undefined;
    if(!refresh || !t.cursor)t.cursor=rows?.at(-1);
    if(!refresh || rows?.length===40)t.more=rows?.length===40;
    t.loaded = true;
    chat.sync.schedule(t);
  } catch (error) {
    if (account === owner && active === t) $('notice').textContent = error.message;
  } finally {
    t.loading = false;
    if (account === owner && active === t) {
      render(follow);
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
        // IndexedDB committed this page. Queue private delivery independently of the
        // sync cursor; reading is still gated by focus, visibility and dialog state.
        for(const key of offlineDeliveries(t,owner.userId,rows))receipt('deliver_ack',t.key,key);
        await api('/api/offline/messages/ack', { sessionId: t.key, lastAckMessageId }, owner.token);
        t.localCursor = lastAckMessageId;
      });
      if (account !== owner) return;
      const follow=followingLatest(t);
      const known=new Set(t.messages.map(row=>row.messageId));
      const incoming=rows.filter(row=>id(row.senderId)!==id(owner.userId) && !known.has(id(row.messageId)));
      if(active===t && !follow)noteArrivals(t,incoming);
      keepReadingWindow(t,follow);
      // Local display hint only. Do not add UI fields to persisted or acknowledged records.
      const recovered=new Set(incoming);
      merge(t, rows.map(row=>recovered.has(row)?{...row,recovered:true}:row));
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
  if(active!==t && chat.isDocked())$('discussion').close();
  const entering=active!==t || featurePage || (mobile.matches && !workspace.classList.contains('open'));
  search.clearTrail();
  if(active?.searchView)active.searchView=undefined;
  if(active!==t)chat.resetDraft();
  if(!account)t.mention=undefined;
  if(featurePage) navigateWorkspace('');
  active = t;
  if (!wide.matches) {showInfo=false;setPeer(false);}
  if (!account && preferences.get(t.key)?.manualUnread) preferences.get(t.key).manualUnread=false;
  if (!account) $('peer-input').value = t.peerDraft || '';
  if (account && preferences.get(t.key)?.manualUnread) savePreference(t.key, { manualUnread: false }).catch(error=>{$('notice').textContent=error.message;});
  // A mobile list may keep the last thread selected in memory. Entering
  // it again still needs a new read boundary, even with a populated cache.
  if(account && entering){
    clearArrivals(t);
    t.openRead=t.confirmedRead && {...t.confirmedRead};
    t.hadUnread=t.unread>0;
    t.unreadOpened=false;
  }
  if (!account) {
    clearArrivals(t);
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
  const openingUnread=account && entering && t.hadUnread;
  render(!openingUnread);
  if(openingUnread)positionUnread();
  if (account){chat.sync.loadMembers(t);openConversation(t);}
}
function renderRecoveryStatus(){
  const badge=$('recovery-status');
  badge.hidden=!account || !active?.recovering;
  badge.textContent=badge.hidden?'':'正在同步离线消息…';
}

function positionUnread(){
  const line=$('messages').querySelector('[data-unread]');
  if(line)transcript.scrollTop+=line.getBoundingClientRect().top-transcript.getBoundingClientRect().top;
}

async function openConversation(t,{resume=false}={}) {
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
      if (active === t) {
        // Cached rows can end far after the requested reading position.
        const atUnread=t.unread>0 && !t.unreadOpened;
        render(!atUnread);
        if(atUnread)positionUnread();
      }
    } catch (error) {
      if (active === t) $('notice').textContent = error.message;
      return;
    }
  }
  if(t.unread>0 && !t.unreadOpened && (!resume || !t.loaded || t.unreadFailed))await showUnread(t);
  else if(!t.loaded)await history(t);
  if (account === owner && active === t) await recover(t);
  }catch(error){if(account===owner && active===t)$('notice').textContent=error.message;}
  finally{t.opening=false;if(account===owner && active===t){chat.sync.schedule(t);render(false);}}
}

async function showUnread(t) {
  if(t.readLoading)return;
  const owner=account;t.readLoading=true;
  if(active===t)updateJumps();
  try{
    const result=await api('/api/offline/read-window?idFormat=string&sessionId='+t.key+'&limit='+(UNREAD_PAGE+1),undefined,owner.token);
    if(account!==owner || active!==t)return;
    await messageStore.save(id(owner.userId),t.key,result.messages || []);
    if(account!==owner || active!==t)return;
    t.openRead=result.lastReadMessageCreatedTime?{messageId:id(result.lastReadMessageId),createdTime:result.lastReadMessageCreatedTime}:undefined;
    t.hadUnread=true;t.unreadOpened=true;t.unreadFailed=false;
    const rows=result.messages || [];
    merge(t,rows);
    if(!t.searchView){
      // Request one lookahead row. Exactly 40 rows can be the final page.
      // Only the server-confirmed read position advances the next request.
      t.readView=rows.length>UNREAD_PAGE;
      const page=rows.slice(0,UNREAD_PAGE);
      t.readPageEnd=t.readView?id(page.at(-1).messageId):undefined;
      t.windowEnd=t.readView?t.messages.findIndex(row=>row.messageId===t.readPageEnd)+1:undefined;
      t.readPageIncoming=t.readView?page.findLast(row=>id(row.senderId)!==id(owner.userId)):undefined;
      if(!rows.length){await history(t);return;}
      t.loaded=true;t.more=true;
      render();positionUnread();
    }
  }catch(error){
    if(account===owner && active===t){
      // An arbitrary cached tail must never advance the cumulative read cursor.
      if(t.unread>0)t.unreadFailed=true;
      else $('notice').textContent=error.message;
    }
  }finally{
    t.readLoading=false;
    if(account===owner && active===t){updateJumps();requestAnimationFrame(markVisibleRead);}
  }
}

function markVisibleRead() {
  if(!account || !active || active.opening || active.locating || active.readLoading ||
     (active.unreadFailed && active.unread>0) || active.searchView ||
     socket?.readyState!==WebSocket.OPEN || !conversationExposed())return;
  // A modal may cover an entire batch. Resume only if the reader was
  // following the end when the cover appeared. Older reading stays put.
  if(active.resumeArrivals && active.newMessages){
    active.resumeArrivals=false;
    jumpArrivals();
    return;
  }
  const bounds = transcript.getBoundingClientRect();
  const visible = new Set();
  for (const entry of $('messages').querySelectorAll('[data-message-id]')) {
    const box = (entry.querySelector('.bubble') || entry).getBoundingClientRect();
    if (readableBubble(box,bounds)) visible.add(entry.dataset.messageId);
  }
  const candidate = latestVisibleIncoming(active.messages, visible);
  if (!candidate) return;
  if (active.confirmedRead && comparePosition(candidate, active.confirmedRead) <= 0) return;
  active.localRead = advancePosition(active.localRead, candidate);
  // A terminal rejection must not be replayed by scrolling or refocusing.
  if(active.failedRead && comparePosition(active.localRead,active.failedRead)<=0 &&
     (!active.failedRead.local || active.readPageIncoming?.messageId===active.failedRead.messageId))return;
  if (!active.sentRead || comparePosition(active.localRead, active.sentRead) > 0) {
    active.sentRead = active.localRead;
    receipt('read_ack', active.key, active.localRead.messageId, active.localRead.createdTime);
  }
}
let scrollFrame;
transcript.addEventListener('scroll', () => {
  if(scrollFrame)return;
  scrollFrame=requestAnimationFrame(()=>{
    scrollFrame=undefined;
    updateJumps(true);
    markVisibleRead();
  });
}, { passive: true });
document.addEventListener('visibilitychange', () => requestAnimationFrame(markVisibleRead));
window.addEventListener('focus', () => requestAnimationFrame(markVisibleRead));
workspace.addEventListener('focusin',()=>{if(chat.isDocked())requestAnimationFrame(markVisibleRead);});
window.addEventListener('resize', () => requestAnimationFrame(markVisibleRead));
function readFailed(cursor,local){
  const t=threads.get(cursor.sessionId);
  if(!t || (t.confirmedRead && comparePosition(cursor,t.confirmedRead)<=0) ||
     (t.sentRead && comparePosition(cursor,t.sentRead)<0))return;
  t.failedRead={messageId:cursor.messageId,createdTime:cursor.createdTime,local};
  if(local)t.sentRead=undefined;
  if(t!==active)return;
  if(t.readPageIncoming?.messageId!==cursor.messageId && !$('notice').textContent){
    $('notice').textContent='阅读进度暂未同步';
  }
  updateJumps();
}
function receipt(type, sessionId, messageId, createdTime) {
  const queue = receipts;
  queue?.enqueue(type, sessionId, messageId, createdTime).catch((error) => {
    if (receipts !== queue) return;
    if(type==='read_ack')readFailed({sessionId,messageId,createdTime},true);
    else if(active?.key===sessionId)$('notice').textContent=error.message;
  });
}
function connect(initial=false) {
  if (!account) return;
  const live = new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/live`, ['relayim', 'bearer.' + account.token]);
  socket = live;
  $('connection').textContent = reconnectDelay > 1000 ? '正在重连' : '正在连接';
  live.onopen = () => {
    if (socket !== live) return;
    reconnectDelay = 1000;
    $('connection').textContent = '实时连接';
    render();
    // Sign-in also loads the directory when a socket cannot be opened.
    if(!initial)sync();
    notifications.counts();
    replayOutgoing(account, live);
    if (active) {
      for (const t of threads.values()) t.sentRead = undefined;
      const t=active;
      const refresh=t.loaded;
      openConversation(t,{resume:true}).then(()=>{
        if(refresh && socket===live && account && active===t && !t.readView && !t.unreadFailed)history(t,{refresh:true});
      });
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
      const follow=followingLatest(t);
      if(!seen && !mine && t===active && !follow)noteArrivals(t,[row]);
      keepReadingWindow(t,follow);
      merge(t, [row]);
      chat.sync.schedule(t);
      if (!mine) {
        if (t.kind === 0) receipt('deliver_ack', key, id(row.messageId));
      }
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
        history(t,{refresh:true});
      }
      refreshReceipts(t);
    }
    if (t && frame.type === 'delivery_ack') {
      recordDelivery(t,id(frame.messageId));
      refreshReceipts(t);
    }
    if (t && frame.type === 'read_ack_result' && frame.success) {
      const target = t.messages.find((row) => row.messageId === id(frame.messageId));
      if (target) {
        t.confirmedRead = advancePosition(t.confirmedRead, target);
        if(t.failedRead && comparePosition(t.confirmedRead,t.failedRead)>=0){
          t.failedRead=undefined;
          if(t===active && $('notice').textContent==='阅读进度暂未同步')$('notice').textContent='';
        }
        if(t.mention){const seen=t.messages.find(m=>m.messageId===t.mention);if(seen && comparePosition(seen,target)<=0)t.mention=undefined;chat.sync.mentions();}
        updateUnread(t);
        renderList();
        if(t===active)updateJumps();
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
  render(!m.isComment && followingLatest(t));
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
  if(comment)keepReadingWindow(active,false);
  else search.clearTrail();
  active.messages.push(m);
  active.previewID=undefined;
  active.preview = stickers.has(content) ? '［表情］' + stickers.get(content) : summary(m);
  active.time = m.createdTime;
  if (account) {
    const t=active,owner=account,isFile=Boolean(m.uploadFile);
    if(!isFile)t.committing=true;
    render(!comment);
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
    if(!comment){
      thread.previewUnread=undefined;
      thread.windowEnd=undefined;
      clearArrivals(thread);
    }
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
      if(active===thread){
        $('demo-state').textContent='已送达，可模拟对方已读。';
        refreshReceipts(thread);
        renderPeer();
      }
    },450);
    render(!comment);
    if(!comment)$('messages').lastElementChild?.classList.add('just-sent');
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

// The picker is a real modal. A covered transcript may receive messages,
// but is never treated as read until the picker has been dismissed.
const emojiPanel=$('stickers');
let pickerSession;
function placeEmojiPanel(){
  if(!emojiPanel.open)return;
  const view=window.visualViewport;
  const x=view?.offsetLeft || 0,y=view?.offsetTop || 0;
  const w=view?.width || innerWidth,h=view?.height || innerHeight;
  const button=$('sticker-toggle').getBoundingClientRect();
  const inset=mobile.matches?8:12;
  emojiPanel.style.setProperty('--picker-room',Math.max(110,h-2*inset)+'px');
  emojiPanel.style.setProperty('--picker-width',Math.min(370,w-inset*2)+'px');
  const rect=emojiPanel.getBoundingClientRect();
  const left=mobile.matches?(w-rect.width)/2:Math.min(w-inset-rect.width, Math.max(inset,button.x-x-58));
  const above=button.top-y-rect.height-14;
  const top=mobile.matches?h-rect.height-inset:Math.min(h-rect.height-inset,Math.max(inset,above));
  emojiPanel.style.left=Math.round(left+x)+'px';
  emojiPanel.style.top=Math.round(top+y)+'px';
}
function setStickerPanel(open) {
  const toggle=$('sticker-toggle');
  if(!open){
    if(emojiPanel.open)emojiPanel.close();
    toggle.setAttribute('aria-expanded','false');
    return;
  }
  if(!active || $('send').disabled || emojiPanel.open)return;
  chat.hideChoices();
  const draft=$('draft'),session=pickerSession={thread:active,owner:account};
  const valid=()=>emojiPanel.open && session===pickerSession && session.thread===active && session.owner===account && !$('send').disabled;
  const insert=(symbol,keep)=>{
    if(!valid())return;
    const {selectionStart:start,selectionEnd:end}=draft;
    if(draft.value.length-(end-start)+symbol.length>draft.maxLength){
      $('notice').textContent='已达到草稿长度上限，精简后再试。';
      setStickerPanel(false);draft.focus({preventScroll:true});return;
    }
    draft.setRangeText(symbol,start,end,'end');
    draft.dispatchEvent(new InputEvent('input',{bubbles:true,inputType:'insertText',data:symbol}));
    if(!keep){
      setStickerPanel(false);
      draft.focus({preventScroll:true});
    }
  };
  renderEmoji({
    shortcuts:[...stickers],phone:mobile.matches,onInsert:insert,onClose:()=>setStickerPanel(false),
    onSend:async symbol=>{
      if(!valid())return false;
      const sent=await sendMessage(symbol);
      if(sent && pickerSession===session)setStickerPanel(false);
      return Boolean(sent);
    },
  });
  emojiPanel.showModal();
  toggle.setAttribute('aria-expanded','true');
  placeEmojiPanel();
  if(mobile.matches)emojiPanel.querySelector('[aria-pressed="true"]')?.focus({preventScroll:true});
  else emojiPanel.querySelector('input')?.focus({preventScroll:true});
}
$('sticker-toggle').onclick=()=>setStickerPanel(!emojiPanel.open);
emojiPanel.addEventListener('close',()=>{
  if(emojiPanel.open)return;
  pickerSession=undefined;
  $('sticker-toggle').setAttribute('aria-expanded','false');
  renderEmoji(null);
});
new ResizeObserver(placeEmojiPanel).observe(emojiPanel);
window.addEventListener('resize',placeEmojiPanel);
window.visualViewport?.addEventListener('resize',placeEmojiPanel);
window.visualViewport?.addEventListener('scroll',placeEmojiPanel);

function addDemoIncoming(t, message, follow) {
  const here=t===active && (!mobile.matches || workspace.classList.contains('open'));
  if(here && !follow){
    noteArrivals(t,[message]);
    keepReadingWindow(t,false);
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
  const order=fileOrder(active);
  const pending = demoQueue.filter(item => item.thread === active).map(item => item.message);
  log.replaceChildren(...active.messages.filter(m=>m.status!=='已发送' || m.pendingDelivery).concat(pending).slice(-80).map(m => {
    const own = m.author === name;
    const row = node('div', own ? 'outgoing' : '');
    row.append(node('small','',own ? '我' : m.mine ? '林一' : m.author), node('p','',m.content));
    if (m.attachmentOnly) row.lastChild.replaceChildren();
    if(m.localQuote){
      const original=active.messages.find(item=>messageKey(item)===m.localQuote);
      row.lastChild.prepend(node('span','peer-quote',(m.isComment?'评论 · ':'')+(original?referenceText(active,original,order):'引用消息')));
    }
    if(m.revision && !m.recalled)row.lastChild.append(node('small','edited-tag','已编辑'));
    if (m.photos) row.lastChild.append(photoGrid(m.photos));
    if (m.file) row.lastChild.append(documentFor(m,order.get(messageKey(m) || m)));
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
  updatePanelControls();
  if (!open) $('peer-log').replaceChildren();
  renderPeer();
  if (open && !mobile.matches) $('peer-input').focus({preventScroll:true});
  if (open && mobile.matches) $('peer-close').focus({preventScroll:true});
}
$('peer-toggle').onclick = () => {
  const open=chat.isDocked() || $('peer').hidden;
  if(chat.isDocked())$('discussion').close();
  setPeer(open);
};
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
  refreshReceipts(active);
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
const threadFilter=$('filter');
function filterThreads(raw){
  if(threadFilter.value!==raw)threadFilter.value=raw;
  renderList();
  $('threads').scrollTop=0;
}
function chooseFromKeyboard(row){
  threadFilter.value='';
  row.click();
  if(!mobile.matches)$('draft').focus({preventScroll:true});
  else threadFilter.blur();
}
function navigateThreads(event){
  if(event.isComposing || event.keyCode===229 || event.altKey || event.metaKey || event.ctrlKey || event.shiftKey)return;
  const field=event.target===threadFilter;
  const row=event.target.closest('button.thread');
  if(!field && !row)return;
  if(event.key==='Escape'){
    event.preventDefault();
    if(threadFilter.value)filterThreads('');
    threadFilter.focus({preventScroll:true});
    return;
  }
  if(!['ArrowDown','ArrowUp','Enter'].includes(event.key))return;
  const rows=[...$('threads').querySelectorAll('button.thread')];
  event.preventDefault();
  if(!rows.length)return;
  if(event.key==='Enter'){
    if(!event.repeat)chooseFromKeyboard(row || rows[0]);
    return;
  }
  const next=field ? (event.key==='ArrowUp'?rows.length-1:0)
    : rows.indexOf(row)+(event.key==='ArrowDown'?1:-1);
  const item=rows[next] || threadFilter;
  item.focus({preventScroll:true});
  item.scrollIntoView({block:'nearest'});
}
threadFilter.onkeydown=navigateThreads;
$('threads').onkeydown=navigateThreads;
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
  await history(t,{older:true});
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
  search.clearTrail();
  t.readView=false;t.searchView=undefined;t.trimmedTail=false;t.windowEnd=undefined;clearArrivals(t);
  if(reload)await history(t);
  if(active===t)render(true);
}
// Keep the first arrival separate from the durable read cursor. A batch
// can be received out of chronological order, including after a reconnect.
function noteArrivals(t,rows){
  if(!rows.length)return;
  if(!t.newMessages){
    t.firstArrival=undefined;
    // Check before the first append pins a full window. Reaching the bottom
    // of an older local page is not the same as following the live tail.
    const atTail=t.windowEnd===undefined || t.windowEnd===t.messages.length;
    t.resumeArrivals=Boolean(account && active===t && atTail && !t.searchView && !t.readView &&
      !t.trimmedTail && !t.locating && transcript.clientHeight && nearBottom() && !conversationExposed());
  }
  for(const row of rows){
    if(!t.firstArrival || comparePosition(row,t.firstArrival)<0){
      t.firstArrival={createdTime:row.createdTime,messageId:row.messageId,key:messageKey(row)};
    }
  }
  t.newMessages=(t.newMessages || 0)+rows.length;
}
function clearArrivals(t){
  t.newMessages=0;t.resumeArrivals=false;
  t.firstArrival=t.arrivalMarker=undefined;
}
function updateJumps(scrolled=false){
  const t=active;
  const pending=$('new-messages'),latest=$('latest'),unread=$('unread-jump');
  const end=transcript.scrollHeight-transcript.clientHeight-transcript.scrollTop<=3;
  const retry=Boolean(account && t?.unreadFailed && t.unread>0 && !t.searchView);
  const pageEnd=Boolean(account && !retry && end && t?.readView && t.unread>0 && !t.searchView &&
    t.readPageEnd===t.messages[t.windowEnd-1]?.messageId && t.readPageIncoming);
  // The broker's publish ack does not confirm a persisted read position.
  const waitingRead=pageEnd && (!t.confirmedRead || comparePosition(t.confirmedRead,t.readPageIncoming)<0);
  const failed=waitingRead && t.failedRead?.messageId===t.readPageIncoming.messageId;
  const offline=waitingRead && socket?.readyState!==WebSocket.OPEN;
  const retryWrite=failed && t.failedRead.local && !offline;
  unread.disabled=Boolean(t?.readLoading || (waitingRead && !retryWrite));
  unread.dataset.action=retryWrite?'retry-write':'load';
  unread.classList.toggle('continue-reading',pageEnd);
  let caption='首条未读';
  if(retry)caption=t.readLoading?'正在定位未读…':'未读定位失败，点此重试';
  else if(offline)caption='等待重连…';
  else if(failed)caption=retryWrite?'重试同步':'进度未同步';
  else if(waitingRead)caption='确认进度…';
  else if(pageEnd)caption=t.readLoading?'正在加载…':'继续阅读';
  if(unread.textContent!==caption)unread.textContent=caption;
  if(retry){
    pending.hidden=latest.hidden=true;
    unread.hidden=false;
    return;
  }
  const historic=t && (t.readView || t.trimmedTail || t.windowEnd!==undefined || t.searchView);
  if(scrolled && t?.newMessages && !t.resumeArrivals && end && !historic &&
     transcript.clientHeight && conversationExposed())clearArrivals(t);
  // Keep the next unread page reachable even when live rows arrive.
  // The secondary action explicitly skips to the tail, for any batch size.
  const waiting=t?.readView && !t.searchView && t.newMessages;
  const tailLabel=waiting?(waiting>99?'99+':waiting)+' 条新消息 · 到最新 ↓':'回到最新 ↓';
  if(latest.textContent!==tailLabel)latest.textContent=tailLabel;
  pending.hidden=!t?.newMessages || Boolean(t.searchView || t.readView);
  if(!pending.hidden){
    const label=t.newMessages+' 条新消息 ↓';
    if(pending.textContent!==label)pending.textContent=label;
  }
  latest.hidden=!pending.hidden || !(historic || (t?.arrivalMarker && !end));
  unread.hidden=!pending.hidden || (!pageEnd && (!account || !t?.unread || !latest.hidden || Boolean($('messages').querySelector('[data-unread]'))));
}
function jumpArrivals(){
  const t=active;
  if(!t || t.searchView)return;
  if(t.newMessages<2 || !t.firstArrival)return jumpLatest();
  const index=t.messages.findIndex(row=>messageKey(row)===t.firstArrival.key);
  if(index<0 || t.readView || t.trimmedTail){
    if(!account)return jumpLatest();
    clearArrivals(t);
    return showUnread(t);
  }
  // Open the first new row even if the previous 200-row window was pinned.
  t.windowEnd=index+RENDER_LIMIT<t.messages.length?index+RENDER_LIMIT:undefined;
  const key=t.firstArrival.key;
  clearArrivals(t);
  t.arrivalMarker=key;
  search.clearTrail();
  render();
  const marker=$('messages').querySelector('[data-unread]');
  if(marker)transcript.scrollTop+=marker.getBoundingClientRect().top-transcript.getBoundingClientRect().top-8;
  updateJumps();
}
$('latest').onclick=jumpLatest;
$('new-messages').onclick=jumpArrivals;
$('unread-jump').onclick=()=>{
  if(!active)return;
  if($('unread-jump').dataset.action==='retry-write'){
    if(!active.failedRead?.local || !conversationExposed() || socket?.readyState!==WebSocket.OPEN)return;
    active.failedRead=undefined;
    updateJumps();
    markVisibleRead();
    return;
  }
  showUnread(active);
};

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
// A conversation can receive messages while its inspector is being used.
// Keep unrelated text updates from tearing down focus and photo previews.
let inspector,returnToShared,shared;
function resumeShared(source){
  if(!active || source.session!==active.key)return;
  if(!$('peer').hidden)setPeer(false);
  if(chat.isDocked())$('discussion').close();
  showInfo=true;
  shared={thread:active,section:source.section,query:source.query,limit:source.limit};
  renderInfo();
  infoContent.scrollTop=source.scroll;
  const control=findInfoControl(source.control) || $('resource-query') || $('info-close');
  control.focus({preventScroll:true});
  control.scrollIntoView({block:'nearest'});
}
function switchShared(section){
  if(!shared || shared.section===section || shared.thread!==active)return;
  shared.section=section;shared.query='';shared.limit=20;
  renderInfo();
}
function sharedControls(t,photos,files){
  const enabled=Boolean(photos.length || files.length || account || shared.section!=='overview');
  $('info-tabs').hidden=!enabled;
  renderResourceTabs(enabled?{
    value:shared.section,photos:photos.length,files:files.length,query:shared.query,
    onChange:switchShared,
    onQuery:query=>{
      if(!shared || shared.thread!==t || active!==t)return;
      shared.query=query;shared.limit=20;renderInfo();
    },
  }:null);
}
// Entries come from loaded, non-recalled messages. Opening a preview and
// locating its source are separate actions. Search older pages via the
// existing server search, without requesting media just to label a result.
function sharedResults(t,recent){
  const kind=shared.section, isFile=kind==='file';
  const normalize=value=>String(value || '').normalize('NFKC').toLocaleLowerCase();
  const query=normalize(shared.query.trim()),order=fileOrder(t);
  const rows=recent.filter(m=>{
    if(isFile?!m.file:!m.photos?.length)return false;
    const haystack=[sharedAuthor(m),m.content,...(isFile?[m.file.name]:m.photos.map(p=>p.name))];
    return !query || haystack.some(value=>normalize(value).includes(query));
  });
  const count=node('p','resource-summary',rows.length?'已加载的消息中有 '+rows.length+' 条匹配':
    query?'没有匹配的内容':'最近没有共享'+(isFile?'文件':'照片'));
  count.setAttribute('role','status');
  infoContent.append(count);
  let previousDate;
  for(const m of rows.slice(0,shared.limit)){
    const key=messageKey(m), date=calendarLabel(m.createdTime,new Date());
    if(previousDate!==date)infoContent.append(node('h4','resource-day',date));
    previousDate=date;
    const row=node('article','resource-row'), heading=node('div','resource-sender');
    const name=sharedAuthor(m),avatarEl=node('span','avatar');
    avatar(avatarEl,name,t.color);avatarEl.setAttribute('aria-hidden','true');
    const time=node('time','',format(clock,m.createdTime));
    heading.append(avatarEl,node('strong','',name),time);
    if(key){
      const locate=node('button','resource-locate','原消息');
      locate.type='button';locate.title='在聊天中定位这条消息';
      locate.dataset.infoKey='locate-'+key;
      locate.setAttribute('aria-label','定位到原消息 · '+name+' · '+date+' '+time.textContent);
      locate.onclick=()=>{
        if(t!==active || !shared || m.recalled || !t.messages.includes(m))return;
        const source={kind:'shared',session:t.key,section:kind,input:isFile?'共享文件':'共享照片',
          query:shared.query,limit:shared.limit,scroll:infoContent.scrollTop,control:locate.dataset.infoKey};
        if(!wide.matches){showInfo=false;renderInfo();}
        search.locate(key,source);
      };
      heading.append(locate);
    }
    row.append(heading);
    if(!m.attachmentOnly && m.content && m.content!==m.file?.name)row.append(node('p','resource-caption',m.content));
    if(isFile){
      const doc=documentFor(m,order.get(key || m));
      doc.dataset.infoKey='file-'+(key || m.clientMessageId);
      row.append(doc);
    }else{
      const grid=photoGrid(m.photos);
      Array.from(grid.children).forEach((button,i)=>button.dataset.infoKey='photo-'+(key||m.clientMessageId)+'-'+i);
      row.append(grid);
    }
    infoContent.append(row);
  }
  if(rows.length>shared.limit){
    const more=node('button','resource-more','显示更多');
    more.type='button';more.dataset.infoKey='load-more';
    more.onclick=()=>{
      const n=shared.limit;shared.limit+=20;renderInfo();
      const next=infoContent.querySelectorAll('.resource-row')[n]?.querySelector('button');
      next?.focus({preventScroll:true});next?.scrollIntoView({block:'nearest'});
    };
    infoContent.append(more);
  }
  if(account){
    const full=node('button','resource-more',isFile?'搜索全部文件':'搜索全部照片');
    full.type='button';full.dataset.infoKey='history';
    full.onclick=()=>{
      const query=shared.query;
      if(mobile.matches){showInfo=false;renderInfo();}
      search.open(kind,undefined,query);
    };
    infoContent.append(full);
  }
}
const infoContent=$('info-content');
const findInfoControl=key=>key && infoContent.querySelector('[data-info-key="'+CSS.escape(key)+'"]');
infoContent.addEventListener('click',event=>{
  const key=event.target.closest('[data-info-key]')?.dataset.infoKey;
  const preview=['file-view','poster-view','profile'].find(id=>$(id).open);
  if(key && preview)returnToShared={key,preview,thread:active};
});
for(const id of ['file-view','poster-view','profile']){
  $(id).addEventListener('close',()=>{
    if(returnToShared?.preview!==id || $(id).open)return;
    const {key,thread}=returnToShared;
    returnToShared=undefined;
    if(thread!==active || $('info').hidden || document.querySelector('dialog[open]'))return;
    const target=findInfoControl(key) || $('info-close');
    if(document.activeElement!==target){
      target.focus({preventScroll:true});
      target.scrollIntoView({block:'nearest',inline:'nearest'});
    }
  });
}
function updatePanelControls(){
  $('info-toggle').setAttribute('aria-expanded',String(!chat.isDocked() && !$('info').hidden));
  $('peer-toggle').setAttribute('aria-expanded',String(!chat.isDocked() && !$('peer').hidden));
}
function renderInfo(){
  const open=Boolean(chat.enabled() && active && showInfo && $('peer').hidden);
  $('info').hidden=!open;
  // The mobile details pane covers the entire chat, including keyboard controls.
  const hideChat=open && mobile.matches;
  for(const el of [document.querySelector('.chat-heading'),transcript,document.querySelector('.jump-actions'),$('composer')])el.inert=hideChat;
  updatePanelControls();
  const box=infoContent;
  if(!open){
    if(inspector)box.replaceChildren();
    if(shared)renderResourceTabs(null);
    inspector=returnToShared=shared=undefined;
    return;
  }
  const t=active;
  const members=account?(t.kind?[...t.memberNames?.values() || []]:[t.name]):groups.get(t.name) || [t.name];
  const recent=t.messages.filter(m=>!m.recalled && (m.photos || m.file)).reverse();
  const photos=recent.flatMap(m=>m.photos || []);
  const files=recent.filter(m=>m.file);
  const pref=preferences.get(t.key);
  if(shared?.thread!==t)shared={thread:t,section:'overview',query:'',limit:20};
  const fields=[t,shared.section,shared.query,shared.limit,t.name,t.kind,t.role,t.announcement?.text,members.length,...members.slice(0,5),
    ...(t.roster || []).slice(0,5).map(person=>person.role),pref?.pinned,pref?.muted,pref?.hidden,
    photos.length,...photos.slice(0,6),files.length,
    ...(shared.section==="overview"?[]:recent.flatMap(m=>[m,m.content,m.createdTime,messageAuthor(m),m.file,...(m.photos||[])])),
    ...files.slice(0,4).flatMap(m=>[m,m.file,m.createdTime,m.messageId,messageAuthor(m)])];
  if(inspector?.length===fields.length && fields.every((value,i)=>value===inspector[i]))return;
  const same=inspector?.[0]===t && inspector[1]===shared.section && inspector[2]===shared.query;
  const focus=same && box.contains(document.activeElement) && document.activeElement.dataset.infoKey;
  const y=same?box.scrollTop:0;
  const x=same?box.querySelector('.strip')?.scrollLeft:0;
  inspector=fields;
  box.replaceChildren();
  $('info-title').textContent=t.kind?'群聊信息':'会话信息';
  $('info-name').textContent=t.name;
  avatar($('info-picture'),t.name,t.color);
  // Only the local coastal group owns this cover. Other sessions keep
  // their real group icon, contacts and announcements.
  const scenic=!account && t.name==='大洋路周末计划';
  $('info').classList.toggle('scenic',scenic);
  $('info').dataset.section=shared.section;
  sharedControls(t,photos,files);
  if(shared.section!=='overview'){
    sharedResults(t,recent);
    box.scrollTop=y;
    if(focus)(findInfoControl(focus) || $('resource-query'))?.focus({preventScroll:true});
    return;
  }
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
    el.dataset.infoKey='member-'+name;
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
  if(t.kind && chat.enabled()){
    const board=chat.boardButton(t);board.dataset.infoKey='board';team.append(board);
  }
  const sharedSection=(kind,label,count,cutoff)=>{
    const block=section(label,account?undefined:count);
    if(account || count>cutoff || count>0){
      const more=node('button','browse-shared','查看全部 ›');
      more.type='button';more.dataset.infoKey='more-'+kind;more.setAttribute('aria-label','查看全部'+label);
      more.onclick=()=>{
        if(account || count>cutoff){
          if(mobile.matches){showInfo=false;renderInfo();}
          search.open(kind);
        }else{
          switchShared(kind);
          $('resource-query')?.focus({preventScroll:true});
        }
      };
      block.querySelector('h4').append(more);
    }
    return block;
  };
  if(photos.length || account){
    const block=sharedSection('photos','共享照片',photos.length,6);
    if(photos.length){
      const strip=photoGrid(photos.slice(0,6),true);
      const keys=recent.flatMap(m=>(m.photos || []).map((_,i)=>'photo-'+(messageKey(m)||m.clientMessageId)+'-'+i));
      Array.from(strip.children).forEach((button,i)=>button.dataset.infoKey=keys[i]);
      block.append(strip);
    }
    else block.append(node('p','empty-shared','最近没有共享照片'));
  }
  if(files.length || account){
    const block=sharedSection('file','共享文件',files.length,4);
    const ordinals=fileOrder(t);
    for(const m of files.slice(0,4)){
      const doc=documentFor(m,ordinals.get(messageKey(m) || m),true);
      doc.dataset.infoKey='file-'+(messageKey(m) || m.clientMessageId);
      block.append(doc);
    }
    if(!files.length)block.append(node('p','empty-shared','最近没有共享文件'));
  }
  const settings=section('会话设置');
  for(const [key,label] of [['pinned','置顶会话'],['muted','消息免打扰'],['hidden','隐藏会话']]){
    const {wrap,input}=preferenceLine(t,key,label,message=>{
      const alert=settings.querySelector('.setting-error') || node('p','setting-error');
      if(!message){alert.remove();return;}
      alert.setAttribute('role','status');
      alert.textContent=message;
      settings.append(alert);
    });
    input.dataset.infoKey='setting-'+key;
    settings.append(wrap);
  }
  box.scrollTop=y;
  if(x && box.querySelector('.strip'))box.querySelector('.strip').scrollLeft=x;
  if(focus)findInfoControl(focus)?.focus({preventScroll:true});
}
function toggleInfo(){
  const follow=nearBottom();
  showInfo=chat.isDocked() || $('info').hidden;
  if(chat.isDocked())$('discussion').close();
  if(!$('peer').hidden)setPeer(false);
  renderInfo();
  if(follow)transcript.scrollTop=transcript.scrollHeight;
  if(!wide.matches)(showInfo?$('info-close'):account?$('chat-avatar'):$('info-toggle')).focus();
  if(!showInfo)requestAnimationFrame(markVisibleRead);
}
$('participant-stack').onclick=()=>{
  if(!active?.kind)return;
  if(account){$('members').click();return;}
  if(chat.isDocked())$('discussion').close();
  if(!$('peer').hidden)setPeer(false);
  showInfo=true;
  renderInfo();
  switchShared('overview');
  infoContent.scrollTop=0;
  infoContent.querySelector('.member-strip .person')?.focus({preventScroll:true});
};
$('info-back').onclick=$('info-toggle').onclick=$('info-close').onclick=toggleInfo;
$('file-back').onclick=()=>$('file-view').close();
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
  if(workspace.hidden || featurePage || document.querySelector('dialog[open]:not(.docked)'))return;
  if(e.defaultPrevented || e.isComposing || e.keyCode===229)return;
  if(e.key==='Escape' && chat.isDocked()){
    e.preventDefault();$('discussion').close();return;
  }
  if((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase()==='f'
     && active && !$('message-search').hidden && !transcript.inert && (!mobile.matches || workspace.classList.contains('open'))
     && !e.target.closest('#discussion,#info,#peer,.inbox')){
    e.preventDefault();search.open();return;
  }
  if((e.metaKey || e.ctrlKey) && e.key.toLowerCase()==='k'){
    e.preventDefault();
    if(!wide.matches){showInfo=false;setPeer(false);}
    if(mobile.matches)workspace.classList.remove('open');
    threadFilter.focus();threadFilter.select();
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
  if(key && chat.isDocked())$('discussion').close();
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
// Keep transient browser entries free of account, draft and message data.
// The named workspace routes above keep their normal Back/Forward behavior.
const previewLayers=[];
if(window.history.state?.relayDepth){
  window.history.replaceState({...window.history.state,relayDepth:0},'');
}
let returning=false,dockDepth;
function visibleLayers(){
  const layers=[];
  const compactChat=mobile.matches && workspace.classList.contains('open');
  if(compactChat)layers.push($('back'));
  const depth=(compactChat || !mobile.matches) && !$('context-nav').hidden
    ? Number($('context-nav').dataset.depth) : 0;
  // A wide discussion can stay open while a later search creates a new
  // position in the main chat. Back should leave the newer position first.
  dockDepth=chat.isDocked()?Math.min(dockDepth ?? depth,depth):undefined;
  for(let i=0;i<depth;i++){
    if(i===dockDepth)layers.push($('discussion'));
    layers.push($('reading-back'));
  }
  if(compactChat){
    if(!$('info').hidden)layers.push($('info-close'));
    if(!$('peer').hidden)layers.push($('peer-close'));
  }
  return layers.concat(previewLayers.filter(dialog=>dialog.open && !layers.includes(dialog)));
}
function syncLayerHistory(){
  if(workspace.hidden || featurePage || returning)return;
  const depth=visibleLayers().length;
  const current=window.history.state?.relayDepth || 0;
  if(depth<current){
    // The close control, swipe or Escape already dismissed these layers.
    // Wait for the browser traversal before accounting for another opening.
    returning=true;
    window.history.go(depth-current);
    return;
  }
  for(let i=current+1;i<=depth;i++){
    window.history.pushState({...window.history.state,relayDepth:i},'');
  }
}
const previewHistory=new MutationObserver(changes=>{
  for(const {target} of changes){
    if(target.tagName!=='DIALOG')continue;
    const i=previewLayers.indexOf(target);
    if(i>=0)previewLayers.splice(i,1);
    if(target.open)previewLayers.push(target);
  }
  syncLayerHistory();
});
for(const id of ['stickers','poster-view','discussion','file-view','search-dialog','profile','library','message-options','delivery','conversation-settings','options']){
  previewHistory.observe($(id),{attributes:true,attributeFilter:['open']});
}
for(const panel of [$('info'),$('peer')])previewHistory.observe(panel,{attributes:true,attributeFilter:['hidden']});
previewHistory.observe(workspace,{attributes:true,attributeFilter:['class']});
previewHistory.observe($('context-nav'),{attributes:true,attributeFilter:['hidden','data-depth']});
mobile.addEventListener('change',syncLayerHistory);
window.addEventListener('popstate',event=>{
  if(returning){
    returning=false;
    syncLayerHistory();
    return;
  }
  if(workspace.hidden)return;
  if(featurePage || pageFromURL()){
    renderWorkspacePage(pageFromURL(),event.state?.socialScreen);
    return;
  }
  const layers=visibleLayers();
  const requested=event.state?.relayDepth || 0;
  for(const layer of layers.slice(requested).reverse()){
    if(layer.tagName==='DIALOG')layer.close();
    else layer.click();
  }
  // Forward must never resurrect a discarded draft or stale attachment.
  if(requested>layers.length)window.history.replaceState({...event.state,relayDepth:layers.length},'');
});
for(const [key,button] of railPages)if(key)button.onclick=()=>navigateWorkspace(key);
$('notification-live').onclick=()=>navigateWorkspace('notifications');
for(const button of [$('pending-close'),$('notifications-close'),$('social').querySelector('[data-close]')])button.onclick=()=>navigateWorkspace('');
let hideTimer;
function clearHideNotice(){
  clearTimeout(hideTimer);
  const bar=$('undo-hidden');
  bar.hidden=true;bar.onclick=null;bar.removeAttribute('aria-disabled');
}
function offerRestore(t){
  clearHideNotice();
  const bar=$('undo-hidden');
  const owner=account;
  bar.textContent='会话已移至「已隐藏」 · 撤销';
  bar.hidden=false;
  bar.onclick=async()=>{
    if(owner!==account || threads.get(t.key)!==t || bar.hasAttribute('aria-disabled'))return;
    clearTimeout(hideTimer);
    const returnToList=bar===document.activeElement;
    bar.setAttribute('aria-disabled','true');
    try{
      await savePreference(t.key,{hidden:false});
      if(returnToList && owner===account && threads.get(t.key)===t && bar.hidden &&
         (document.activeElement===bar || document.activeElement===document.body) &&
         !workspace.hidden && !featurePage && !(mobile.matches && workspace.classList.contains('open'))){
        restoreThreadFocus({key:t.key,reveal:true});
      }
    }catch{
      if(owner===account && bar.hasAttribute('aria-disabled')){
        bar.removeAttribute('aria-disabled');bar.textContent='恢复失败 · 点击重试';
      }
    }
  };
  hideTimer=setTimeout(clearHideNotice,6500);
}
async function savePreference(key, patch) {
  const owner=account,t=threads.get(key);
  if(!t)return;
  if(owner)await messageStore.patchPreference(id(owner.userId),key,patch);
  if(account!==owner || threads.get(key)!==t)return;
  preferences.set(key,{...preferences.get(key),...patch});
  if(patch.hidden===true){
    if(active===t){
      // Close every part of this conversation without deleting either draft.
      search.clearTrail();
      showInfo=false;
      active=undefined;
      $('draft').value=$('peer-input').value=$('notice').textContent='';
      setPeer(false);
      workspace.classList.remove('open');
      render();
    }
    $('conversation-settings').close();
    offerRestore(t);
    $('undo-hidden').focus({preventScroll:true});
  }else if(patch.hidden===false){
    clearHideNotice();
    if(tab==='hidden')document.querySelector('[data-tab=all]').click();
  }
  renderList();
  if(active===t)renderInfo();
}
// A disabled native checkbox drops keyboard focus. Block duplicate activation
// during the write, leaving the next Tab and retry on the original control.
function preferenceLine(t,key,label,announce,hint){
  const wrap=node('label','switch-line'),input=node('input'),text=node('span','',label);
  input.type='checkbox';
  input.checked=Boolean(preferences.get(t.key)?.[key]);
  if(hint){
    const small=node('small','',hint);
    small.id='preference-hint-'+key;
    input.setAttribute('aria-label',label);
    input.setAttribute('aria-describedby',small.id);
    text.append(small);
  }
  wrap.append(text,input);
  input.onclick=e=>{if(input.hasAttribute('aria-disabled'))e.preventDefault();};
  input.onchange=async()=>{
    const value=input.checked;
    input.setAttribute('aria-disabled','true');
    announce('');
    try{await savePreference(t.key,{[key]:value});}
    catch{
      input.checked=!value;
      if(input.isConnected)announce('「'+label+'」未保存，请重试');
    }finally{input.removeAttribute('aria-disabled');}
  };
  return {wrap,input};
}
function manageConversation(t){
  const owner=account;if(!owner || !t)return;
  const dialog=$('conversation-settings'),body=$('conversation-options'),opener=threadFocus();
  body.replaceChildren();$('conversation-notice').textContent='';
  $('conversation-title').textContent=t.name;
  $('conversation-title').setAttribute('aria-label',t.name+'的会话管理');
  $('conversation-title').title=t.name;
  dialog.addEventListener('close',()=>{
    // Native dialog focus return cannot find an opener replaced by a refresh.
    if(opener?.menu && opener.key===t.key && account===owner && !dialog.open &&
       (document.activeElement===document.body || dialog.contains(document.activeElement)) &&
       !featurePage && !workspace.hidden &&
       !(mobile.matches && workspace.classList.contains('open')))restoreThreadFocus(opener);
  },{once:true});
  if(chat.enabled()){
    if(t.kind)body.append(chat.boardButton(t));
    const details=node('button','subtle','查看共享照片与文件');
    details.onclick=()=>{dialog.close();$('discussion').close();if(active!==t)select(t);showInfo=true;renderInfo();};
    body.append(details);
  }
  const announce=message=>{$('conversation-notice').textContent=message;};
  for(const [key,label,hint] of [
    ['pinned','置顶会话'],
    ['muted','免打扰','正常接收，隐藏未读数量'],
    ['hidden','隐藏会话','保留消息、草稿和待发内容'],
    ['manualUnread','标记为未读','仅作提醒，保留已读进度']
  ]){
    const {wrap,input}=preferenceLine(t,key,label,announce,hint);
    input.dataset.preference=key;
    body.append(wrap);
  }
  dialog.showModal();
}
$('conversation-manage').onclick=()=>manageConversation(active);
$('conversation-close').onclick=()=>$('conversation-settings').close();
$('members').onclick=()=>navigateWorkspace('contacts','members');
for(const dialog of document.querySelectorAll('dialog')){
  dialog.addEventListener('close',()=>requestAnimationFrame(markVisibleRead));
  if(['stickers','message-options','delivery','poster-view','search-dialog','profile','options','file-view'].includes(dialog.id)){
    // Clicking the backdrop dismisses read-only surfaces. Never dismiss an edit form this way.
    const outside=event=>{
      // The spaces between a lifted message and its controls are also backdrop.
      if(dialog.id==='message-options')return event.target===dialog;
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
$('directory-retry').onclick=$('reload').onclick = () => { if (account) sync(); else renderList(); };
$('account').onclick=()=>account?accounts.show():profile('我');
$('connect').onclick = () => {
  if(account){accounts.show();return;}
  showLogin();
};
$('new-chat').onclick=()=>navigateWorkspace('contacts','friends');
function showLogin(message=''){
  setStickerPanel(false);forgetLocalEmoji();
  search.clearTrail();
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
  $('credentials').reset();
  authMode();
  $('login').hidden=true;workspace.hidden=false;
  avatar($('account'),'我',1);
  demo();
  renderWorkspacePage(pageFromURL());
};
function revealPassword(visible){
  const input=$('auth-secret'),button=$('show-password');
  input.type=visible?'text':'password';
  button.title=visible?'隐藏密码':'显示密码';
  button.setAttribute('aria-label',button.title);
}
$('show-password').onclick=()=>revealPassword($('auth-secret').type==='password');
document.addEventListener('visibilitychange',()=>{if(document.hidden)revealPassword(false);});
function authMode(){
  revealPassword(false);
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
  revealPassword(false);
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
      onError: (error,row) => {
        if(account!==owner)return;
        if(row?.type==='read_ack')readFailed(row,false);
        else if(!row || active?.key===row.sessionId)$('notice').textContent=row?'送达状态暂未同步':error.message;
      },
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
    $('notice').textContent='';
    connect(true);
    sync();
    renderWorkspacePage(pageFromURL());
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
  clearHideNotice();
  tab='all';$('filter').value='';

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
