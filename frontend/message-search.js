import { confirmedStatus, applyReceipts } from './conversation-state.js';
import { picture } from './media.js';
import { comparePosition, fileOrdinals } from './message-state.js';

const $=id=>document.getElementById(id);
const fold=s=>String(s || '').toLocaleLowerCase();

// Search never parses HTML or constructs object URLs from message content.
function titleFor(text,query) {
  const title=document.createElement('strong');
  const offset=query?fold(text).indexOf(query):-1;
  if(offset<0)title.textContent=text.slice(0,150);
  else{
    const start=Math.max(0,offset-24),end=offset+query.length;
    const highlight=document.createElement('mark');
    highlight.textContent=text.slice(offset,end);
    title.append((start?'…':'')+text.slice(start,offset),highlight,text.slice(end,end+80));
    if(text.length>end+80)title.append('…');
  }
  return title;
}

function matching(row,query,kind) {
  if(row.recalled || (kind!=='all' && !row[kind]))return;
  const matches=value=>fold(value).includes(query);
  const photo=row.photos?.find(item=>matches(item.name));
  const caption=row.content || '';
  const filename=photo?.name || row.file?.name;
  if(query && !matches(caption) && !matches(filename))return;
  const text=filename && !row.attachmentOnly && (!query || !matches(caption))?filename+' · '+caption:caption;
  return {text,photo};
}

function hitFor(row,query,kind,info) {
  const match=matching(row,query,kind);
  if(!match)return;
  const {text,photo}=match;
  const hit=document.createElement('button'),label=document.createElement('small');
  hit.type='button';hit.className='search-result';
  label.textContent=info;
  hit.append(label,titleFor(text || '消息',query));
  if(row.photos || row.file){
    const icon=document.createElement('span');
    icon.className='hit-media';
    if(row.photos)icon.append(picture(photo || row.photos[0]));
    else icon.textContent=row.file.name.split('.').pop().slice(0,4).toUpperCase();
    hit.append(icon);
  }
  return hit;
}

export function createMessageSearch({avatar,active,account,sync,resumeLibrary,api,author,keyOf,stamp,render,readVisible,limit}) {
  const dialog=$('search-dialog'),form=$('message-search-form'),input=form.elements.query;
  const tabs=$('search-kinds'),buttons=tabs.querySelectorAll('button');
  const results=$('search-results'),status=$('search-status'),more=$('search-more');
  const transcript=document.querySelector('.transcript'),nav=$('context-nav');
  const back=$('return-context'),restore=$('reading-back');
  let current,trail,highlight,locating,stepping;
  const stepper=$('match-nav'),previous=$('match-prev'),following=$('match-next');
  function updateSteps(){
    const q=trail?.query,keys=q?.keys;
    const index=keys?.indexOf(q.key) ?? -1;
    stepper.hidden=!(index>=0 && keys.length>1 && trail.path.length===1);
    $('match-index').textContent=stepper.hidden?'':(index+1)+' / '+keys.length;
    previous.disabled=Boolean(stepping) || index<1;
    following.disabled=Boolean(stepping) || index<0 || index>=keys.length-1;
  }
  // Jump between matches without growing the quotation/back stack. Only
  // result keys survive closing the search. Fetch live context on each hop.
  async function step(direction){
    const q=trail?.query;
    if(!q?.keys || stepping || trail.path.length!==1 || trail.t!==active() || trail.owner!==account())return;
    const index=q.keys.indexOf(q.key);
    if(index<0)return;
    const key=q.keys[index+direction];
    if(!key)return;
    const request=stepping={q,key};
    updateSteps();
    try{await locate(key,undefined,undefined,request);}
    finally{
      if(stepping===request){
        stepping=undefined;updateSteps();
        const same=direction>0?following:previous;
        if(!stepper.hidden && document.activeElement===document.body)
          (same.disabled?(direction>0?previous:following):same).focus({preventScroll:true});
      }
    }
  }
  previous.onclick=()=>step(-1);
  following.onclick=()=>step(1);
  function stillMatches(jump,row){
    if(!jump)return true;
    const q=jump.q;
    if(q!==trail?.query || jump!==stepping || dialog.open)return false;
    if(row && matching(row,fold(q.input.trim()),q.kind))return true;
    q.keys=q.keys.filter(key=>key!==jump.key);
    $('notice').textContent='这条记录已变更或不在当前范围内。';
    return false;
  }
  function clearTrail(){
    if(locating)locating.locating=undefined;
    locating=undefined;
    trail=highlight=stepping=undefined;
    updateSteps();
    nav.hidden=true;
    nav.removeAttribute('data-match');
    $('context-label').textContent='';
    $('messages').querySelector('.located')?.classList.remove('located');
  }
  function remember(target,origin,jump){
    const t=active(),owner=account();
    if(trail && (t!==trail.t || owner!==trail.owner))clearTrail();
    if(!trail){
      const top=transcript.getBoundingClientRect().top;
      const anchor=[...$('messages').querySelectorAll('[data-preview-id],[data-message-id]')]
        .find(el=>el.getBoundingClientRect().bottom>top);
      trail={t,owner,path:[],y:transcript.scrollTop,view:t.searchView,
        key:anchor?.dataset.previewId || anchor?.dataset.messageId,
        offset:anchor && anchor.getBoundingClientRect().top-top};
    }
    if(jump){
      trail.path=[];
      trail.query.key=target;
    }else if(origin){
      trail.path=[];
      trail.query=undefined;
      trail.library=origin;
    }else if(dialog.open && current && !current.target && current.t===t){
      trail.library=undefined;
      trail.path=[];
      trail.query={input:input.value,kind:current.kind,scroll:results.scrollTop,key:target,
        depth:results.childElementCount,
        keys:!owner || sync.supported() ? Array.from(current.rows.keys()) : undefined};
    }
    // Retain identifiers only. Returning to a quoted ancestor reloads its
    // current version, without retaining copies of corrected or recalled text.
    const index=trail.path.indexOf(target);
    if(index>=0)trail.path.length=index+1;
    else{
      trail.path.push(target);
      if(trail.path.length>12)trail.path.shift();
    }
    nav.dataset.depth=String(trail.path.length);
    restore.textContent=trail.path.length>1?'返回上一条':'回到原位置';
    const source=trail.library;
    back.hidden=!(trail.query || source);
    back.textContent=source?.kind==='shared'?(source.section==='photos'?'‹ 返回照片':'‹ 返回文件'):
      source?(source.kind==='favorites'?'‹ 返回收藏':'‹ 返回提醒'):'‹ 返回搜索';
    $('context-label').textContent=(source || trail.query)?.input.trim() || (trail.query?'搜索结果':'查看原消息');
    nav.toggleAttribute('data-match',Boolean(trail.query && trail.path.length===1));
    updateSteps();
    nav.hidden=false;
  }
  function afterRender(){
    if(!trail)return;
    if(active()!==trail.t || account()!==trail.owner){clearTrail();return;}
    if(highlight && (trail.query?.key===highlight.key || performance.now()<highlight.until))
      $('messages').querySelector('[data-preview-id="'+CSS.escape(highlight.key)+'"]')?.classList.add('located');
  }
  function restorePlace(){
    const saved=trail;
    clearTrail();
    if(!saved || saved.t!==active() || saved.owner!==account())return;
    saved.t.searchView=saved.view;
    render();
    const attr=saved.owner?'data-message-id':'data-preview-id';
    const item=saved.key && $('messages').querySelector('['+attr+'="'+CSS.escape(saved.key)+'"]');
    if(item)transcript.scrollTop+=item.getBoundingClientRect().top-transcript.getBoundingClientRect().top-saved.offset;
    else transcript.scrollTop=saved.y;
    if(saved.owner)sync.schedule(saved.t);
  }
  restore.onclick=()=>{
    const previous=trail?.path.at(-2);
    if(previous)return locate(previous);
    restorePlace();
  };
  back.onclick=async()=>{
    const q=trail?.query,source=trail?.library;
    restorePlace();
    if(source)return resumeLibrary(source);
    if(!q)return;
    // Run a fresh query so edits and recalls are respected. Never reuse old message bodies.
    open(q.kind,undefined,q.input);
    const s=current;
    await s.loading;
    const prior=()=>results.querySelector('[data-key="'+CSS.escape(q.key)+'"]');
    while(valid(s) && !s.done && !s.busy && !prior() && results.childElementCount<q.depth){
      const count=results.childElementCount;
      await next(s);
      if(count===results.childElementCount)break;
    }
    if(!valid(s))return;
    const item=prior();
    results.scrollTop=q.scroll;
    if(item){
      item.classList.add('last-hit');
      item.focus({preventScroll:true});
      item.scrollIntoView({block:'nearest'});
    }
  };
  const valid=s=>s===current && s.owner===account() && s.t===active() && dialog.open;
  function showContext(t,owner,rows,target,origin,jump){
    if(owner!==account() || t!==active())return;
    if(jump){
      const raw=rows.find(row=>String(row.messageId)===target);
      if(!stillMatches(jump,raw && sync.projectRow(t,raw)))return;
    }
    remember(target,origin,jump);
    const loaded=new Map(t.messages.filter(m=>m.messageId).map(m=>[m.messageId,m]));
    const context=rows.map(raw=>{
      const row=sync.projectRow(t,raw),messageId=String(raw.messageId);
      const mine=String(raw.senderId)===String(owner.userId) || raw.mine===true;
      const known=loaded.get(messageId);
      return {...row,messageId,mine,status:mine?confirmedStatus(row,known):'',
        recovered:!mine && Boolean(known?.recovered)};
    }).sort(comparePosition);
    applyReceipts({messages:context,delivered:t.delivered,peerRead:t.peerRead});
    t.searchView={target,rows:context};
    dialog.close();
    render();
    $('messages').querySelector('[data-message-id="'+CSS.escape(target)+'"]')?.scrollIntoView({block:'center'});
    sync.schedule(t);
  }
  // Fetch the current version and its neighbors, even for a very old favorite.
  // This is a history view, so neither read nor offline positions advance here.
  async function locate(key,origin,rows,jump){
    const t=active(),owner=account();
    if(!t || !key)return;
    if(!owner){
      const row=$('messages').querySelector('[data-preview-id="'+CSS.escape(key)+'"]');
      if(jump && !stillMatches(jump,row && t.messages.find(m=>keyOf(m)===key)))return;
      if(!row){$('notice').textContent='原消息已超出本地演示的显示范围。';return;}
      remember(key,origin,jump);
      dialog.close();
      highlight={key,until:performance.now()+1700};
      row.scrollIntoView({block:'center'});
      for(const prior of $('messages').querySelectorAll('.located'))prior.classList.remove('located');
      requestAnimationFrame(()=>{if(highlight?.key===key)row.classList.add('located');});
      return;
    }
    if(origin && rows)return showContext(t,owner,rows,key,origin);
    if(!sync.supported()){open('all',key);return;}
    const request={};
    locating=t;
    t.locating=request;
    const source=dialog.open?current:undefined;
    const ready=()=>account()===owner && active()===t && t.locating===request && (!source || valid(source));
    if(source)status.textContent='正在定位…';
    try{
      const page=await sync.get(owner,'thread',{kind:'context',sessionId:t.key,messageId:key});
      if(ready())showContext(t,owner,page.items,key,origin,jump);
    }catch(error){
      if(ready())(source?status:$('notice')).textContent=error.message;
    }finally{
      if(t.locating===request){t.locating=locating=undefined;requestAnimationFrame(readVisible);}
    }
  }

  function result(s,row,page){
    const item=hitFor(row,s.query,s.kind,author(row)+'  ·  '+stamp(row.createdTime));
    if(!item)return;
    const key=keyOf(row);
    const pic=document.createElement('span');
    pic.className='avatar result-avatar';pic.setAttribute('aria-hidden','true');
    avatar(pic,author(row),s.t.color);
    item.prepend(pic);
    item.dataset.key=key;
    item.onclick=()=>{
      if(!valid(s))return;
      if(!s.owner || sync.supported())locate(key);
      else showContext(s.t,s.owner,page,key);
    };
    return item;
  }
  function labelFiles(s){
    const matches=[...s.rows.values()].filter(item=>item.row.file);
    if(!matches.length)return;
    const order=fileOrdinals([...s.t.messages,...matches.map(item=>item.row)],keyOf);
    for(const {row,hit} of matches){
      const number=order.get(keyOf(row) || row);
      hit.querySelector('small').textContent=[author(row),stamp(row.createdTime),number && '第 '+number+' 份'].filter(Boolean).join(' · ');
    }
  }
  function describe(s){
    labelFiles(s);
    more.hidden=s.done;
    const n=results.childElementCount;
    status.textContent=n>=limit?'已显示 '+n+' 条消息，可缩小搜索范围。':n?'找到 '+n+' 条消息':
      s.done?'没有找到匹配的历史消息。':'这批历史没有匹配，可以继续查找更早消息。';
  }
  function patch(t,change){
    const s=current;
    if(!s || !valid(s) || s.t!==t)return;
    const key=String(change.messageId),old=s.rows.get(key);
    if(!old)return;
    const latest=sync.projectRow(t,old.row);
    const hit=result(s,latest);
    if(!hit){
      old.hit.remove();
      s.rows.delete(key);
    }else{
      old.hit.replaceWith(hit);
      s.rows.set(key,{row:latest,hit});
    }
    if(!s.busy)describe(s);
  }
  async function next(s){
    if(!s || s.busy || s.done || !valid(s))return;
    s.busy=true;more.disabled=true;
    status.textContent='正在搜索…';
    try{
      for(let page=0;page<5;page++){
        const rows=await api('/api/offline/historical/messages?idFormat=string',{sessionId:s.t.key,limit:40,
          beforeCreatedTime:s.before?.createdTime || new Date().toISOString(),
          beforeMessageId:s.before?.messageId || '9223372036854775807'},s.owner.token);
        if(!valid(s))return;
        const before=rows.at(-1);
        if(before && s.before && comparePosition(before,s.before)>=0)throw new Error('历史分页没有推进，请重新搜索');
        s.before=before;s.done=rows.length<40;
        const count=s.rows.size;
        for(const raw of rows){
          const key=String(raw.messageId);
          if(s.target){
            if(s.target===key){showContext(s.t,s.owner,rows,key);return;}
            continue;
          }
          if(s.rows.has(key))continue;
          const row={...sync.projectRow(s.t,raw),mine:String(raw.senderId)===String(s.owner.userId)};
          const hit=result(s,row,rows);
          if(!hit)continue;
          s.rows.set(key,{row,hit});results.append(hit);
          if(s.rows.size===limit){s.done=true;break;}
        }
        if(s.done || s.rows.size>count)break;
      }
      describe(s);
    }catch(error){
      if(valid(s)){status.textContent=error.message;more.hidden=false;}
    }finally{
      if(valid(s))more.disabled=false;
      s.busy=false;
    }
  }
  function start(kind='all',target){
    for(const button of buttons)button.setAttribute('aria-pressed',String(button.dataset.kind===kind));
    input.required=Boolean(account() && kind==='all');
    const query=fold(input.value.trim());
    const s=current={owner:account(),t:active(),query,kind,target,rows:new Map()};
    results.replaceChildren();results.scrollTop=0;more.hidden=true;
    if(!s.owner){
      for(const row of s.t.messages.slice(-limit).reverse()){
        const hit=result(s,row);
        if(hit){s.rows.set(keyOf(row),{row,hit});results.append(hit);}
      }
      labelFiles(s);
      const n=results.childElementCount;
      status.textContent=n?(query?'找到 ':'')+n+' 条消息 · 本地演示':'没有匹配的消息，试试其他关键词或类型。';
      return;
    }
    if(target){
      const rows=s.t.searchView?.rows?.some(row=>row.messageId===target)?s.t.searchView.rows:s.t.messages;
      const i=rows.findIndex(row=>row.messageId===target);
      if(i>=0){showContext(s.t,s.owner,rows.slice(Math.max(0,i-20),i+21),target);return;}
    }
    if(!target && !query && kind==='all'){
      status.textContent=tabs.hidden?'从最近的历史开始搜索，可继续查找更早的消息。':'输入关键词，或选择照片、文件浏览聊天记录。';
      return;
    }
    s.loading=next(s);
  }
  function open(kind='all',target,query=''){
    if(!active())return;
    if(stepping && locating){locating.locating=undefined;locating=stepping=undefined;updateSteps();}
    $('search-title').textContent='搜索 · '+active().name;
    tabs.hidden=Boolean(account() && !sync.supported());
    input.placeholder=tabs.hidden?'搜索聊天内容':'文字、照片或文件名';
    form.reset();input.value=query;
    if(!dialog.open)dialog.showModal();
    start(kind,target);
    if(!target && !query && kind==='all')input.focus({preventScroll:true});
  }
  function fitSearch(){
    const view=window.visualViewport;
    if(!view)return;
    dialog.style.setProperty('--search-room',Math.floor(view.height)+'px');
    dialog.style.setProperty('--search-top',Math.floor(view.offsetTop)+'px');
  }
  window.visualViewport?.addEventListener('resize',fitSearch);
  window.visualViewport?.addEventListener('scroll',fitSearch);
  fitSearch();
  $('message-search').onclick=()=>open();
  $('search-close').onclick=()=>dialog.close();
  dialog.addEventListener('close',()=>{if(!dialog.open){current=undefined;results.replaceChildren();}});
  for(const button of buttons)button.onclick=()=>start(button.dataset.kind);
  input.oninput=()=>{
    const kind=current?.kind || 'all';
    if(!account() || !input.value.trim()){start(kind);return;}
    // A live history query is submitted explicitly. Never leave clickable
    // results for an earlier term beneath a newly typed, unsent query.
    current={owner:account(),t:active(),query:fold(input.value.trim()),kind,rows:new Map(),done:true};
    results.replaceChildren();more.hidden=true;
    status.textContent='按回车或点搜索，查找历史消息。';
  };
  more.onclick=()=>next(current);
  form.onsubmit=event=>{event.preventDefault();start(current?.kind);};
  return {open,locate,patch,clearTrail,afterRender};
}
