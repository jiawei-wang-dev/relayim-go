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
  const {account,active,threads,keyOf,avatar,render,renderList,author,select,openContext,sendComment,canSend,referenceText,fileOrder}=options;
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
    if(threadView && discussion.open){
      if(isValid(threadView))drawDiscussion(threadView);
      else discussion.close();
    }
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
    bind('action-comment',!discussion.open || (isDocked() && !m.isComment),()=>openThread(m));
    bind('action-edit',m.mine && !m.attachmentOnly && !m.file && !m.photos,()=>openEditor('edit',t,m));
    bind('action-recall',m.mine,()=>openEditor('recall',t,m));
  }
  function locate(t,m,origin,rows){
    if(!t || !threads().has(t.key))return;
    const key=keyOf(m);
    for(const dialog of [library,discussion])dialog.close();
    if(t!==active() || !document.querySelector('.workspace').classList.contains('open') || document.querySelector('.workspace').classList.contains('feature-open'))select(t);
    openContext(key,origin,rows);
  }
  // Keep the list and focus in place until the requested context exists.
  // A different search, tab, owner or selection invalidates this request.
  async function locateSaved(s,t,m){
    const key=keyOf(m);
    if(!key || s.lookup?.key===key || !library.open || collection!==s)return;
    const request={key};
    s.lookup=request;
    s.resume=undefined;
    const current=()=>library.open && collection===s && account()===s.owner && s.lookup===request &&
      threads().get(t.key)===t && s.items.some(item=>item.t===t && keyOf(item.m)===key && !item.m.recalled);
    try{
      let rows;
      if(s.owner){
        $('library-status').textContent='正在定位…';
        const data=await sync.get(s.owner,'thread',{kind:'context',sessionId:t.key,messageId:key});
        if(!current())return;
        rows=data.items;
        if(!rows.some(row=>String(row.messageId)===key && String(row.sessionId)===t.key))throw new Error();
      }
      if(!current())return;
      // Retain only navigation data. Refresh message text when returning.
      const origin={kind:s.kind,key,input:$('library-query').value,pages:s.pages,scroll:$('library-list').scrollTop};
      locate(t,m,origin,rows);
    }catch{
      if(current())$('library-status').textContent='暂时无法定位，再点一次重试';
    }finally{
      if(s.lookup===request)s.lookup=undefined;
    }
  }
  function drawLibrary(s,start){
    if(!s || s!==collection)return;
    const box=$('library-list'),filter=$('library-query').value.trim().toLocaleLowerCase();
    const favorite=s.kind==='favorites',more=$('library-more');
    const focus=document.activeElement;
    const focused=box.contains(focus) && focus.closest('.library-item');
    const index=focused && [...box.children].indexOf(focused);
    const advance=focus===more && start!==undefined;
    let same,firstAdded;
    // Favorites can load before any corresponding conversation history.
    // Number by session, including prior pages, before applying the text filter.
    const files=new Map(),orders=new Map();
    for(const {t,m} of s.items){
      if(!t || !m.file || m.recalled)continue;
      if(!files.has(t))files.set(t,[]);
      files.get(t).push(m);
    }
    box.replaceChildren();
    for(const [i,{t,m}] of s.items.entries()){
      if(m.recalled || !t || ![t.name,m.content,m.author].some(field=>field?.toLocaleLowerCase().includes(filter)))continue;
      const item=node('div','library-item');
      item.dataset.key=keyOf(m);
      if(focused && item.dataset.key===focused.dataset.key)same=item;
      if(advance && i>=start)firstAdded??=item;
      const btn=node('button','library-link'),face=node('span','avatar');
      avatar(face,t.name,t.color);
      const info=node('span','library-main');
      if(m.file && !orders.has(t))orders.set(t,fileOrder(t,files.get(t)));
      const label=m.file?referenceText(t,m,orders.get(t)):summary(m);
      info.append(node('strong','',t.name),node('time','',stamp(m.createdTime)),
        node('span','',((m.author && !own(m))?m.author+' · ':'')+compact(label)));
      btn.append(face,info);
      btn.title='定位到原消息';
      btn.onclick=()=>locateSaved(s,t,m);
      item.append(btn);
      if(favorite){
        const remove=node('button','unsave');
        remove.setAttribute('aria-label','取消收藏');remove.title='取消收藏';
        remove.setAttribute('aria-description',t.name+' · '+compact(label));
        remove.append($('library-open').querySelector('svg').cloneNode(true));
        remove.onclick=()=>save(t,m,false,s.owner);
        item.append(remove);
      }
      box.append(item);
    }
    box.setAttribute('aria-busy',String(s.loading));
    more.hidden=!(s.more || s.failed);
    more.setAttribute('aria-disabled',String(s.loading));
    more.textContent=s.loading?'加载中…':s.failed?'重试':filter?'继续查找':'加载更多';
    let status='';
    if(s.loading)status=more.hidden?'正在同步…':'';
    else if(s.failed)status=favorite?'收藏加载失败':'提醒加载失败';
    else if(!box.children.length){
      if(filter)status=s.more?'已加载的消息中没有匹配项':'没有匹配的消息';
      else if(s.more)status='此页没有可显示的消息';
      else status=favorite?'还没有收藏。在消息菜单里选择「收藏」。':'没有未读的 @ 提醒';
    }
    $('library-status').textContent=status;
    if(!library.open)return;
    // After removal move to a normal link. Repeating Enter must never
    // remove a second bookmark. Don't steal focus from a new query.
    let next;
    if(focused){
      const item=same || box.children[Math.min(index,box.children.length-1)];
      next=item?.querySelector(same && focus.matches('.unsave')?'.unsave':'.library-link') || $('library-query');
    }else if(advance){
      next=firstAdded?.querySelector('.library-link') || (more.hidden?$('library-query'):more);
    }
    if(next){
      next.focus({preventScroll:true});
      next.scrollIntoView({block:'nearest'});
    }
  }
  async function openLibrary(kind='favorites',more=false,resume) {
    const owner=account(),fav=kind==='favorites';
    if(!enabled())return;
    if(!more){
      collection={owner,kind,items:[],pages:0,resume};
      $('library-title').textContent=fav?'我的收藏':'提到我';
      $('library-query').value=resume?.input || '';$('library-query').placeholder=fav?'搜索收藏、联系人或会话':'搜索未读提醒';
      for(const b of library.querySelectorAll('[data-library]'))b.setAttribute('aria-pressed',String(b.dataset.library===kind));
    }
    const s=collection;
    if(!s || s.loading)return;
    const start=s.items.length;
    s.lookup=undefined;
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
      s.pages++;
      s.failed=false;s.loading=false;drawLibrary(s,more && !s.resume?start:undefined);
      if(s.resume && library.open){
        const pos=s.resume,list=$('library-list');
        const item=list.querySelector('[data-key="'+CSS.escape(pos.key)+'"] .library-link');
        if(!item && s.more && s.pages<pos.pages)return openLibrary(kind,true);
        s.resume=undefined;
        if(document.activeElement===$('library-query'))return;
        list.scrollTop=pos.scroll;
        if(item){
          item.closest('.library-item').classList.add('last-hit');
          item.focus({preventScroll:true});
          item.scrollIntoView({block:'nearest'});
        }else{
          $('library-status').textContent='原消息已不在当前结果中';
          $('library-query').focus({preventScroll:true});
        }
      }
    }catch{
      if(collection!==s || account()!==owner)return;
      s.failed=true;s.loading=false;drawLibrary(s);
    }
  }
  $('library-open').onclick=()=>openLibrary();
  for(const button of library.querySelectorAll('[data-library]'))button.onclick=()=>openLibrary(button.dataset.library);
  $('library-more').onclick=()=>openLibrary(collection.kind,true);
  $('library-query').oninput=()=>{
    if(!collection)return;
    collection.lookup=collection.resume=undefined;
    drawLibrary(collection);
  };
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
    origin.replaceChildren(node('strong','',author(root)),node('span','',compact(referenceText(t,root))),node('small','','定位原消息 ↗'));
    if(root.photos?.length && !root.recalled){
      const tile=node('span','root-preview');
      tile.append(picture(root.photos[0]));origin.prepend(tile);
    }
    origin.disabled=!key || root.recalled;
    origin.onclick=()=>locate(t,root);
    // Keep unchanged controls and selections alive during unrelated frames.
    // Reconcile by message identity, never by comment text or list index.
    const newest=new Map();
    const focused=list.contains(document.activeElement)?document.activeElement.dataset?.commentKey:undefined;
    for(const [index,m] of visible.entries()){
      const key=keyOf(m) || m.clientMessageId;
      const name=author(m);
      const allowed=Boolean(keyOf(m) && !m.failed && !root.sampleComments?.includes(m));
      const fields=[name,m.content,m.createdTime,m.revision,m.failed?m.status:'',allowed];
      let item=state.nodes?.get(key);
      if(!item || !fields.every((f,i)=>item.fields[i]===f)){
        const row=node('div','comment-item');
        const face=node('span','avatar');avatar(face,name,t.color);
        const info=node('div','comment-info');
        const time=node('time','',stamp(m.createdTime)+(m.revision?' · 已编辑':''));
        if(m.createdTime)time.dateTime=m.createdTime;
        info.append(node('strong','',name),time,node('p','',m.content));
        if(m.failed)info.append(node('small','',m.status+'，请在消息列表重试'));
        row.append(face,info);
        if(allowed){
          const menu=node('button','comment-menu','•••');
          menu.dataset.commentKey=key;
          menu.setAttribute('aria-label','评论操作');
          menu.onclick=()=>options.showMenu(t.messages.find(current=>keyOf(current)===key) || m,row);
          row.append(menu);
        }
        item={row,fields};
      }
      newest.set(key,item);
      const at=list.children[index];
      if(at!==item.row)list.insertBefore(item.row,at || null);
    }
    while(list.children.length>visible.length)list.lastElementChild.remove();
    state.nodes=newest;
    if(focused && !list.contains(document.activeElement)){
      const replacement=newest.get(focused)?.row.querySelector('button') || discussion.querySelector('.dialog-head button');
      replacement.focus({preventScroll:true});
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
  const sideBySide=matchMedia('(min-width:1080px)');
  function isDocked(){return discussion.open && discussion.classList.contains('docked');}
  function markDiscussion(){
    const list=$('messages');
    list.querySelector('.comment-source')?.classList.remove('comment-source');
    if(!threadView || !isDocked())return;
    const attr=threadView.owner?'data-message-id':'data-preview-id';
    const row=list.querySelector('['+attr+'="'+CSS.escape(threadView.key)+'"]');
    row?.classList.add('comment-source');
    return row;
  }
  function presentDiscussion(){
    const dock=sideBySide.matches;
    const switching=discussion.open && isDocked()!==dock;
    const focus=switching && discussion.contains(document.activeElement)?document.activeElement:undefined;
    const top=$('discussion-scroll').scrollTop;
    if(switching)discussion.close();
    discussion.classList.toggle('docked',dock);
    if(!discussion.open){
      if(dock)discussion.show();else discussion.showModal();
    }
    if(switching){
      $('discussion-scroll').scrollTop=top;
      focus?.focus({preventScroll:true});
    }
    markDiscussion();
    options.panelChanged();
  }
  function adaptDiscussion(){
    if(discussion.open && isDocked()!==sideBySide.matches &&
       !document.querySelector('dialog[open]:not(#discussion)'))presentDiscussion();
  }
  sideBySide.addEventListener('change',adaptDiscussion);
  document.addEventListener('close',adaptDiscussion,true);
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
    presentDiscussion();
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
    // Posting a comment can replace the opener. Give keyboard users the
    // matching control only if the browser hasn't already restored focus.
    if(threadView && isValid(threadView) && (document.activeElement===document.body || discussion.contains(document.activeElement)) &&
       !document.querySelector('dialog[open]') && discussion.classList.contains('docked')){
      const attr=threadView.owner?'data-message-id':'data-preview-id';
      const row=$('messages').querySelector('['+attr+'="'+CSS.escape(threadView.key)+'"]');
      (row?.querySelector('.thread-link') || row?.querySelector('.message-comment'))?.focus({preventScroll:true});
    }
    threadView=undefined;comment.reset();$('comment-text').value='';
    discussion.classList.remove('docked');
    markDiscussion();
    options.panelChanged();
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
    resumeLibrary:pos=>openLibrary(pos.kind,false,pos),close,isDocked,markDiscussion,resetDraft:draft.reset,hideChoices:draft.close,toast};
}

