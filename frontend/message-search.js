import { picture } from './media.js';
import { comparePosition } from './message-state.js';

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

function hitFor(row,query,kind,info) {
  if(row.recalled || (kind!=='all' && !row[kind]))return;
  const matches=value=>fold(value).includes(query);
  const photo=row.photos?.find(item=>matches(item.name));
  const caption=row.content || '';
  const filename=photo?.name || row.file?.name;
  if(query && !matches(caption) && !matches(filename))return;
  const text=filename && !row.attachmentOnly && (!query || !matches(caption))?filename+' · '+caption:caption;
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

export function createMessageSearch({active,account,sync,api,author,keyOf,stamp,render,readVisible,limit}) {
  const dialog=$('search-dialog'),form=$('message-search-form'),input=form.elements.query;
  const tabs=$('search-kinds'),buttons=tabs.querySelectorAll('button');
  const results=$('search-results'),status=$('search-status'),more=$('search-more');
  let current;
  const valid=s=>s===current && s.owner===account() && s.t===active() && dialog.open;
  function showContext(t,owner,rows,target){
    if(owner!==account() || t!==active())return;
    t.searchView={target,rows:rows.map(row=>({...sync.projectRow(t,row),messageId:String(row.messageId),
      mine:String(row.senderId)===String(owner.userId) || row.mine===true})).sort(comparePosition)};
    dialog.close();
    render();
    $('messages').querySelector('[data-message-id="'+CSS.escape(target)+'"]')?.scrollIntoView({block:'center'});
    sync.schedule(t);
  }
  // Fetch the current version and its neighbors, even for a very old favorite.
  // This is a history view, so neither read nor offline positions advance here.
  async function locate(key){
    const t=active(),owner=account();
    if(!t || !key)return;
    if(!owner){
      dialog.close();
      const row=$('messages').querySelector('[data-preview-id="'+CSS.escape(key)+'"]');
      if(!row){$('notice').textContent='原消息已超出本地演示的显示范围。';return;}
      row.scrollIntoView({block:'center'});
      for(const prior of $('messages').querySelectorAll('.located'))prior.classList.remove('located');
      requestAnimationFrame(()=>row.classList.add('located'));
      return;
    }
    if(!sync.supported()){open('all',key);return;}
    const request={};
    t.locating=request;
    const source=dialog.open?current:undefined;
    const ready=()=>account()===owner && active()===t && t.locating===request && (!source || valid(source));
    if(source)status.textContent='正在定位…';
    try{
      const page=await sync.get(owner,'thread',{kind:'context',sessionId:t.key,messageId:key});
      if(ready())showContext(t,owner,page.items,key);
    }catch(error){
      if(ready())(source?status:$('notice')).textContent=error.message;
    }finally{
      if(t.locating===request){t.locating=undefined;requestAnimationFrame(readVisible);}
    }
  }

  function result(s,row,page){
    const item=hitFor(row,s.query,s.kind,author(row)+'  ·  '+stamp(row.createdTime));
    if(!item)return;
    const key=keyOf(row);
    item.dataset.key=key;
    item.onclick=()=>{
      if(!valid(s))return;
      if(!s.owner || sync.supported())locate(key);
      else showContext(s.t,s.owner,page,key);
    };
    return item;
  }
  function describe(s){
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
        if(hit)results.append(hit);
      }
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
    next(s);
  }
  function open(kind='all',target){
    if(!active())return;
    $('search-title').textContent='搜索 · '+active().name;
    tabs.hidden=Boolean(account() && !sync.supported());
    input.placeholder=tabs.hidden?'搜索聊天内容':'文字、照片或文件名';
    form.reset();
    if(!dialog.open)dialog.showModal();
    start(kind,target);
    if(!target && kind==='all')input.focus({preventScroll:true});
  }
  $('message-search').onclick=()=>open();
  $('search-close').onclick=()=>dialog.close();
  dialog.addEventListener('close',()=>{if(!dialog.open){current=undefined;results.replaceChildren();}});
  for(const button of buttons)button.onclick=()=>start(button.dataset.kind);
  input.oninput=()=>{if(!account() || !input.value)start(current?.kind);};
  more.onclick=()=>next(current);
  form.onsubmit=event=>{event.preventDefault();start(current?.kind);};
  return {open,locate,patch};
}
