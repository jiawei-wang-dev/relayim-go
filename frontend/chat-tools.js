import { chatSync } from './chat-sync.js';
import { mentionPicker } from './mention-picker.js';
import { mentionIDs, revisionOf, summary, viewRow } from './chat-content.js';
import { comparePosition } from './message-state.js';
import { forgetAttachment, picture } from './media.js';

const $=id=>document.getElementById(id);
const node=(tag,cls,text)=>{
  const el=document.createElement(tag);
  if(cls)el.className=cls;
  if(text!==undefined)el.textContent=text;
  return el;
};
const date=new Intl.DateTimeFormat('zh-CN',{month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit'});
const stamp=s=>s?date.format(new Date(s)):'';
const compact=s=>String(s || '').replace(/\s+/g,' ').slice(0,160);
const remembered=new WeakMap();

export function createChatTools(options) {
  const {account,active,threads,keyOf,avatar,render,renderList,author,select,openContext,sendComment,canSend}=options;
  const library=$('library'),discussion=$('discussion'),editor=$('compose-action');
  let collection,threadView,editing,toastTimer;
  const sync=chatSync({...options,onPatch});
  const enabled=()=>!account() || sync.supported();
  const self=()=>String(account()?.userId ?? '我');
  const own=(row)=>row.mine || Boolean(account() && String(row.senderId)===self());
  const isValid=s=>s && s.owner===account() && threads().get(s.t.key)===s.t &&
    (s.t===active() || s.action==='announcement');
  function toast(message){
    const bar=$('copy-status');
    clearTimeout(toastTimer);bar.textContent=message;
    toastTimer=setTimeout(()=>{if(bar.textContent===message)bar.textContent='';},1900);
  }
  function picker(id,button,list) {
    return mentionPicker({input:$(id),button:button && $(button),popup:$(list),thread:active,enabled,self,load:sync.loadMembers,avatar});
  }
  const draft=picker('draft','mention-open','mention-choices');
  const comment=picker('comment-text','comment-at','comment-choices');
  const edit=picker('compose-text',null,'edit-choices');
  function ids(t,text,p=draft){
    if(!enabled() || !t?.kind)return [];
    return mentionIDs(text,t.memberNames,self(),p.chosen);
  }
  function demo(t,names){
    t.memberNames=new Map((names || []).map(name=>[name,name]));
    if(t.kind)t.role=1;
    if(t.key==='1'){
      const photo=t.messages[1];
      photo.sampleComments=[['许安然','这把红伞好上镜！'],['林屿','这里是托尔坎吗？']].map(([author,content],i)=>({
        author,content,createdTime:new Date(Date.parse(photo.createdTime)+16000*(i+1)).toISOString()
      }));
      t.messages[3].saved=true;
    }else if(t.key==='3'){
      t.announcement={text:'周五下午两点，会议室 B 评审最终稿。',revision:1,authorName:'沈月',updated:t.time};
      t.messages[1].content='@我 最后的文案改好了，帮我看看？';
      t.messages[1].mentions=['我'];
      t.mention=keyOf(t.messages[1]);
    }
  }
  function updateBadge(){
    const flagged=[...threads().values()].some(t=>t.mention);
    $('mention-badge').hidden=!enabled() || !flagged;
    $('library-open').hidden=!enabled();
  }
  const counts=new WeakMap();
  function draw(t){
    if(t){
      const totals=new Map();
      for(const m of t.messages)if(m.isComment && !m.recalled && !m.failed){
        const key=parent(m);totals.set(key,(totals.get(key) || 0)+1);
      }
      counts.set(t,totals);
    }
    const group=enabled() && t?.kind===1;
    const text=group?t.announcement?.text:'';
    $('announcement').hidden=!text;
    $('announcement-text').textContent=text || '';
    $('mention-open').hidden=!group;
    $('mention-open').disabled=$('send').disabled;
    if(!group)draft.close();
    updateBadge();
    if(threadView && isValid(threadView) && discussion.open)drawDiscussion(threadView);
  }
  async function openBoard(t){
    if(!t?.kind || !enabled() || t.readingBoard)return;
    const owner=account();
    if(owner){
      t.readingBoard=true;
      try{await Promise.all([sync.loadMembers(t,true),sync.state(t)]);}
      finally{t.readingBoard=false;}
      if(account()!==owner || threads().get(t.key)!==t || editor.open)return;
    }
    openEditor('announcement',t);
  }
  $('announcement').onclick=()=>openBoard(active());
  function boardButton(t){
    const button=node('button','board-link');
    button.type='button';
    button.append($('announcement').querySelector('svg').cloneNode(true),node('strong','','群公告'),
      node('span','',t.announcement?.text || (Number(t.role)<=1?'发布':'暂无公告')),node('b','','›'));
    button.onclick=()=>openBoard(t);
    return button;
  }

  function onPatch(t,change){
    const key=change.messageId;
    options.patchSearch(t,change);
    if(collection){
      const item=collection.items.find(row=>row.t===t && keyOf(row.m)===key);
      if(item){item.m=sync.projectRow(t,item.m);drawLibrary(collection);}
    }
    if(threadView?.t===t){
      if(keyOf(threadView.root)===key)threadView.root=sync.projectRow(t,threadView.root);
      threadView.rows=threadView.rows.map(m=>keyOf(m)===key?sync.projectRow(t,m):m);
      drawDiscussion(threadView);
    }
    // History can return a newer row before the state cursor catches up.
    // Keep the menu on a duplicate version, but never act on a stale excerpt.
    const menu=$('message-options');
    if(menu.open && menu.dataset.session===t.key && menu.dataset.key===String(key) &&
        revisionOf(change)>Number(menu.dataset.revision))menu.close();
    if(t.reply?.messageId===key){
      const d=viewRow(change);
      if(d.recalled)t.reply=undefined;
      else t.reply.content=d.content.slice(0,120);
    }
  }
  async function save(t,m,saved,owner=account()){
    if(m.recalled || !keyOf(m))return;
    t.saving??=new Set();
    const key=keyOf(m);
    if(t.saving.has(key))return;
    t.saving.add(key);
    try{
      if(owner)await sync.post(owner,'favorite',{sessionId:t.key,messageId:key,saved});
      if(account()!==owner || threads().get(t.key)!==t || m.recalled)return;
      for(const item of [m,...t.messages,...t.searchView?.rows || []]){
        if(keyOf(item)===key){item.saved=saved;item.savedAt=saved?Date.now():0;}
      }
      if(collection && !saved){
        collection.items=collection.items.filter(item=>item.t!==t || keyOf(item.m)!==key);
        drawLibrary(collection);
      }
      if(!library.open)toast(saved?'已加入我的收藏':'已取消收藏');
      render();
    }catch(e){
      if(account()===owner)$(library.open?'library-status':'notice').textContent=e.message;
    }finally{t.saving.delete(key);t.saveEpoch=(t.saveEpoch || 0)+1;t.hintIDs=undefined;sync.schedule(t);}
  }
  function bindActions(m,valid) {
    const t=active(),key=keyOf(m);
    Object.assign($('message-options').dataset,{session:t.key,key,revision:m.revision || 0});
    const allowed=Boolean(enabled() && key && !m.recalled && !m.failed);
    const bind=(id,show,action)=>{
      const button=$(id);
      button.hidden=!allowed || !show;
      button.onclick=()=>{if(!valid() || m.recalled)return;$('message-options').close();action();};
    };
    $('action-save').querySelector('span').textContent=m.saved?'取消收藏':'收藏';
    $('action-comment').querySelector('span').textContent=m.isComment?'查看全部评论':'评论';
    bind('action-save',true,()=>save(t,m,!m.saved));
    bind('action-comment',!discussion.open,()=>openThread(m));
    bind('action-edit',m.mine && !m.attachmentOnly && !m.file && !m.photos,()=>openEditor('edit',t,m));
    bind('action-recall',m.mine,()=>openEditor('recall',t,m));
  }
  function locate(t,m){
    if(!t || !threads().has(t.key))return;
    const key=keyOf(m);
    for(const dialog of [library,discussion])dialog.close();
    if(t!==active() || !document.querySelector('.workspace').classList.contains('open') || document.querySelector('.workspace').classList.contains('feature-open'))select(t);
    openContext(key);
  }
  function drawLibrary(s){
    if(!s || s!==collection)return;
    const box=$('library-list'),filter=$('library-query').value.trim().toLocaleLowerCase();
    const favorite=s.kind==='favorites';
    box.replaceChildren();
    for(const {t,m} of s.items){
      if(m.recalled || !t || ![t.name,m.content,m.author].some(field=>field?.toLocaleLowerCase().includes(filter)))continue;
      const item=node('div','library-item');
      const btn=node('button','library-link'),face=node('span','avatar');
      avatar(face,t.name,t.color);
      const info=node('span','library-main');
      info.append(node('strong','',t.name),node('time','',stamp(m.createdTime)),
        node('span','',((m.author && !own(m))?m.author+' · ':'')+compact(summary(m))));
      btn.append(face,info);
      btn.title='定位到原消息';
      btn.onclick=()=>locate(t,m);
      item.append(btn);
      if(favorite){
        const remove=node('button','unsave');
        remove.setAttribute('aria-label','取消收藏');remove.title='取消收藏';
        remove.append($('library-open').querySelector('svg').cloneNode(true));
        remove.onclick=()=>save(t,m,false,s.owner);
        item.append(remove);
      }
      box.append(item);
    }
    $('library-more').hidden=!s.more || s.loading;
    $('library-status').textContent=s.loading?'正在同步…':box.children.length?'':filter?'没有匹配的消息':
      favorite?'还没有收藏。在消息菜单里选择「收藏」。':'没有未读的 @ 提醒';
  }
  async function openLibrary(kind='favorites',more=false) {
    const owner=account(),fav=kind==='favorites';
    if(!enabled())return;
    if(!more){
      collection={owner,kind,items:[]};
      $('library-title').textContent=fav?'我的收藏':'提到我';
      $('library-query').value='';$('library-query').placeholder=fav?'搜索收藏、联系人或会话':'搜索未读提醒';
      for(const b of library.querySelectorAll('[data-library]'))b.setAttribute('aria-pressed',String(b.dataset.library===kind));
    }
    const s=collection;
    if(!s || s.loading)return;
    s.loading=true;drawLibrary(s);
    if(!library.open)library.showModal();
    try{
      if(!owner){
        for(const t of threads().values())for(const m of t.messages){
          if((fav?m.saved:t.mention===keyOf(m)) && !m.recalled)s.items.push({m,t});
        }
        s.items.sort((a,b)=>(b.m.savedAt || Date.parse(b.m.createdTime))-(a.m.savedAt || Date.parse(a.m.createdTime)));
      }else{
        const data=await sync.get(owner,'library',{kind,...s.before&&{before:s.before}});
        if(collection!==s || account()!==owner)return;
        for(const row of data.items){
          const t=threads().get(row.sessionId);
          if(t)s.items.push({t,m:sync.projectRow(t,row)});
        }
        s.more=data.hasMore;s.before=data.items.at(-1)?.cursor;
      }
      s.loading=false;drawLibrary(s);
    }catch(error){if(collection===s){s.loading=false;$('library-status').textContent=error.message;}}
  }
  $('library-open').onclick=()=>openLibrary();
  for(const button of library.querySelectorAll('[data-library]'))button.onclick=()=>openLibrary(button.dataset.library);
  $('library-more').onclick=()=>openLibrary(collection.kind,true);
  $('library-query').oninput=()=>drawLibrary(collection);
  library.onclose=()=>{if(!library.open){collection=undefined;$('library-list').replaceChildren();}};

  function openEditor(action,t,m){
    const board=action==='announcement',recall=action==='recall';
    const canEdit=!board || Number(t.role)<=1;
    const text=board?t.announcement?.text || '':m.content;
    editing={owner:account(),t,m,action,revision:(board?t.announcement:m)?.revision || 0,canEdit};
    edit.reset();
    $('compose-title').textContent=board?'群公告':recall?'撤回这条消息？':'编辑消息';
    $('compose-text').hidden=recall || !canEdit;
    $('compose-text').maxLength=board?600:Math.max(2000,text.length);
    $('compose-text').placeholder=board?'写下所有群成员都能看到的公告':'输入修改后的内容';
    $('compose-text').value=recall?'':text;
    $('compose-hint').textContent=recall?(m.file||m.photos?'撤回后将无法再次下载。已保存的副本会保留。':'撤回后，对方会看到一条撤回提示。'):
      board?(canEdit?'公告会置顶在群聊中。':text || '暂时没有公告。'):'';
    $('compose-meta').textContent=board && t.announcement?.updated?
      [t.announcement.authorName,stamp(t.announcement.updated)].filter(Boolean).join(' · '):'';
    $('compose-status').textContent='';
    $('compose-confirm').textContent=board?(text?'更新公告':'发布公告'):recall?'确认撤回':'保存修改';
    $('compose-confirm').classList.toggle('danger-fill',recall);
    $('compose-confirm').hidden=!canEdit;
    $('compose-confirm').disabled=false;
    $('compose-cancel').textContent=canEdit?'取消':'关闭';
    $('compose-remove').hidden=!board || !canEdit || !text;
    $('compose-remove').disabled=false;
    editor.showModal();
    if(!recall && canEdit)$('compose-text').focus();
    else $('compose-cancel').focus();
  }
  editor.onclose=()=>{
    if(!editor.open){editing=undefined;edit.reset();$('compose-text').value='';$('compose-hint').textContent='';}
  };
  $('compose-cancel').onclick=()=>editor.close();
  $('compose-remove').onclick=()=>commitEdit(true);
  $('compose-action-form').onsubmit=e=>{e.preventDefault();commitEdit(false);};
  async function commitEdit(remove){
    const state=editing;
    if(!isValid(state) || state.busy || state.stale || !state.canEdit)return;
    const {owner,action,t,m,revision}=state;
    const board=action==='announcement';
    const text=remove?'':$('compose-text').value.trim();
    if(!text && !remove && action!=='recall'){$('compose-status').textContent='请输入内容';return;}
    state.busy=true;
    $('compose-confirm').disabled=$('compose-remove').disabled=true;
    const mentions=ids(t,text,edit);
    try{
      if(board){
        const value=owner?await sync.post(owner,'announcement',{sessionId:t.key,text,revision}):
          {text,revision:revision+1,authorName:'我',updated:new Date().toISOString()};
        if(!isValid(state))return;
        if(value.revision>=(t.announcement?.revision || 0))t.announcement=value;
        if($('conversation-settings').open)$('conversation-settings').close();
      }else if(owner){
        const change=await sync.post(owner,'revise',{sessionId:t.key,messageId:keyOf(m),action,revision,text,mentions});
        if(!isValid(state))return;
        await sync.applyChanges(t,owner,[change]);
        sync.schedule(t);
      }else{
        if(action==='recall'){
          forgetAttachment(m);
          Object.assign(m,{content:'消息已撤回',recalled:true,photos:undefined,file:undefined,saved:false,
            attachmentOnly:false,localQuote:undefined,myResponse:undefined,responses:undefined,mentions:[]});
          if(t.reply?.messageId===keyOf(m))t.reply=undefined;
        }else{
          Object.assign(m,{content:text,mentions,revision:revision+1});
          if(t.reply?.messageId===keyOf(m))t.reply.content=text.slice(0,120);
        }
        if(t.messages.at(-1)===m)t.preview=summary(m);
      }
      if(editing===state)editor.close();
      if(isValid(state)){
        render();
        toast(board?(remove?'公告已移除':'公告已置顶'):action==='recall'?'已撤回':'已保存修改');
      }
    }catch(e){
      if(e.status===409)state.stale=true;
      if(editing===state){
        $('compose-status').textContent=state.stale?'内容已在别处更新。请保留需要的文字，关闭后重新打开最新版本。':e.message;
        if(state.stale)$('compose-cancel').textContent='关闭';
      }
      sync.schedule(t,0);
    }finally{
      state.busy=false;
      if(editing===state)$('compose-confirm').disabled=$('compose-remove').disabled=Boolean(state.stale);
    }
  }

  function parent(m){
    return account()?String(m.replyId ?? m.replyMessageId ?? ''):m.localQuote;
  }
  function localComments(t,key) {
    return t.messages.filter(m=>m.isComment && parent(m)===key && !m.recalled);
  }
  function commentCount(t,m){
    if(m.isComment || m.recalled)return 0;
    return Math.max(m.comments || 0,(m.sampleComments?.length || 0)+(counts.get(t)?.get(keyOf(m)) || 0));
  }
  function drawDiscussion(state,follow=false) {
    if(threadView!==state || !isValid(state) || !discussion.open)return;
    const {t,root,key}=state;
    const scroll=$('discussion-scroll');
    const stay=follow || scroll.scrollHeight-scroll.scrollTop-scroll.clientHeight<45;
    const oldTop=scroll.scrollTop;
    const list=$('discussion-list');
    const rows=new Map();
    // A cached conversation may already contain older pages. Respect the
    // discussion cursor while keeping new and pending replies immediately visible.
    const local=localComments(t,key);
    const recent=state.owner && !state.loaded?local.slice(-50):local;
    for(const m of [...root.sampleComments || [],...recent]){
      if(state.more && state.oldest && m.messageId && comparePosition(m,state.oldest)<0)continue;
      const id=keyOf(m) || m.clientMessageId;
      if(id)rows.set(id,m);
    }
    for(const m of state.rows){
      const id=keyOf(m);
      if((rows.get(id)?.revision || 0)<=(m.revision || 0))rows.set(id,m);
    }
    const visible=[...rows.values()].filter(m=>!m.recalled).sort(comparePosition);
    $('discussion-title').textContent='消息评论'+(visible.length?' · '+Math.max(root.comments||0,visible.length):'');
    const origin=$('discussion-root');
    origin.replaceChildren(node('strong','',author(root)),node('span','',compact(root.content)),node('small','','定位原消息 ↗'));
    if(root.photos?.length && !root.recalled){
      const tile=node('span','root-preview');
      tile.append(picture(root.photos[0]));origin.prepend(tile);
    }
    origin.disabled=!key || root.recalled;
    origin.onclick=()=>locate(t,root);
    list.replaceChildren();
    for(const m of visible){
      const row=node('div','comment-item'),name=author(m);
      const face=node('span','avatar');avatar(face,name,t.color);
      const info=node('div','comment-info');
      info.append(node('strong','',name),node('time','',stamp(m.createdTime)+(m.revision?' · 已编辑':'')),node('p','',m.content));
      if(m.failed)info.append(node('small','',m.status+'，请在消息列表重试'));
      row.append(face,info);
      if(keyOf(m) && !m.failed && !root.sampleComments?.includes(m)){
        const menu=node('button','comment-menu','•••');
        menu.setAttribute('aria-label','评论操作');
        menu.onclick=()=>{
          const actual=t.messages.find(item=>keyOf(item)===keyOf(m)) || m;
          options.showMenu(actual);
        };
        row.append(menu);
      }
      list.append(row);
    }
    if(!visible.length)list.append(node('p','empty',state.loading?'正在加载评论…':'还没有评论，来聊聊这条消息吧。'));
    $('discussion-more').hidden=!state.more;
    $('comment-form').hidden=Boolean(root.recalled);
    $('comment-at').hidden=!t.kind;
    $('comment-send').disabled=state.busy || !canSend();
    if(root.recalled)$('discussion-status').textContent='原消息已撤回，无法新增评论。';
    else if(!canSend())$('discussion-status').textContent='重连后即可评论。';
    else if($('discussion-status').textContent==='重连后即可评论。')$('discussion-status').textContent='';
    scroll.scrollTop=stay?scroll.scrollHeight:oldTop;
  }
  async function loadThread(s,older=false){
    if(!s?.owner || s.loading || !isValid(s))return;
    s.loading=true;
    try{
      const data=await sync.get(s.owner,'thread',{sessionId:s.t.key,messageId:s.key,...older && s.before && {before:s.before}});
      if(threadView!==s || !isValid(s))return;
      const convert=r=>({...sync.projectRow(s.t,r),mine:own(r)});
      const scroll=$('discussion-scroll'),height=scroll.scrollHeight,top=scroll.scrollTop;
      s.root=convert(data.root);
      const items=data.items.map(convert);
      if(!older && !s.loadedOlder)s.rows=items;
      else {
        const current=new Map(s.rows.map(m=>[keyOf(m),m]));
        for(const m of items)current.set(keyOf(m),m);
        s.rows=[...current.values()];
      }
      if(!s.loadedOlder || older){s.more=data.hasMore;s.oldest=items.at(-1);s.before=s.oldest?.messageId;}
      if(older)s.loadedOlder=true;
      const first=!s.loaded;
      s.loaded=true;s.loading=false;
      $('discussion-status').textContent='';
      drawDiscussion(s,first);
      if(older)scroll.scrollTop=top+scroll.scrollHeight-height;
    }catch(e){
      if(threadView===s)$('discussion-status').textContent=e.message;
    }finally{s.loading=false;}
  }
  function openThread(m) {
    const t=active();
    if(!enabled() || !t)return;
    const key=m.isComment?parent(m):keyOf(m);
    if(!key)return;
    const root=m.isComment?t.messages.find(row=>keyOf(row)===key) || {messageId:key,content:'正在获取原消息…'}:m;
    threadView={owner:account(),t,root,key,rows:[],loading:false};
    comment.reset();
    $('discussion-status').textContent='';
    $('comment-text').value=remembered.get(t)?.get(key) || '';
    discussion.showModal();
    loadThread(threadView);
    drawDiscussion(threadView,true);
    if(!matchMedia('(max-width:690px)').matches)$('comment-text').focus({preventScroll:true});
  }
  $('discussion-more').onclick=()=>loadThread(threadView,true);
  $('comment-text').oninput=()=>{
    const s=threadView;
    if(!s)return;
    if(!remembered.has(s.t))remembered.set(s.t,new Map());
    remembered.get(s.t).set(s.key,$('comment-text').value);
  };
  $('comment-text').onkeydown=e=>{
    if(e.key==='Enter'&&!e.shiftKey&&!e.isComposing&&e.keyCode!==229&&!matchMedia('(max-width:690px)').matches){
      e.preventDefault();$('comment-form').requestSubmit();
    }
  };
  $('comment-form').onsubmit=async event=>{
    event.preventDefault();
    const s=threadView;
    const text=$('comment-text').value.trim();
    if(!text || !isValid(s) || s.busy || s.root.recalled || !canSend())return;
    s.busy=true;$('comment-send').disabled=true;
    try{
      const ok=await sendComment(text,s.key,ids(s.t,text,comment));
      if(!ok || threadView!==s)return;
      if($('comment-text').value.trim()===text){
        $('comment-text').value='';remembered.get(s.t)?.delete(s.key);comment.reset();
      }
      drawDiscussion(s,true);
      $('comment-text').focus({preventScroll:true});
    }catch(error){if(threadView===s)$('discussion-status').textContent=error.message;}
    finally{
      s.busy=false;
      if(threadView===s)$('comment-send').disabled=!canSend();
    }
  };
  discussion.onclose=()=>{
    if(discussion.open)return;
    threadView=undefined;comment.reset();$('comment-text').value='';
    $('discussion-root').replaceChildren();$('discussion-root').onclick=null;$('discussion-list').replaceChildren();
  };
  function close(){
    for(const d of [library,discussion,editor])d.close();
    draft.reset();edit.reset();comment.reset();
    collection=threadView=editing=undefined;
    clearTimeout(toastTimer);$('copy-status').textContent='';
  }
  let lastMentions=0;
  function refresh(){
    if(!sync.supported() || document.hidden)return;
    const t=active();
    if(t && (!matchMedia('(max-width:690px)').matches || document.querySelector('.workspace.open'))){
      sync.state(t);
      if(discussion.open && threadView)loadThread(threadView);
    }
    if(Date.now()-lastMentions>15000){lastMentions=Date.now();sync.mentions();}
  }
  setInterval(refresh,3200);
  document.addEventListener('visibilitychange',refresh);
  return {sync,enabled,demo,draw,ids,updateBadge,boardButton,bindActions,commentCount,openThread,save,
    close,resetDraft:draft.reset,hideChoices:draft.close,toast};
}

