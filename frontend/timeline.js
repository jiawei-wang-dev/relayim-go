// One article per message: grouping never changes read, search or scroll anchors.
const $ = id => document.getElementById(id);
const node = (tag, cls, text) => {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text !== undefined) el.textContent = text;
  return el;
};
const glyphs = {
  sent:'m5 12 5 5L20 6',
  delivered:'m1 12 5 5L16 6m-6 9 2.5 2.5L23 6',
  read:'m1 12 5 5L16 6m-6 9 2.5 2.5L23 6',
  reply:'m9 5-7 7 7 7v-4q9-1 13 5Q22 8 9 9Z',
  comment:'M6 4h12q3 0 3 3v8q0 3-3 3h-7l-5 3v-3q-3 0-3-3V7q0-3 3-3Zm2 5h8m-8 4h5',
  save:'M6 4q0-1.5 1.5-1.5h9Q18 2.5 18 4v17l-6-4-6 4Z',
  more:'M5 12h.1M12 12h.1M19 12h.1',
};
function glyph(type) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg','svg');
  const path = document.createElementNS(svg.namespaceURI,'path');
  svg.setAttribute('viewBox','0 0 24 24');
  svg.setAttribute('aria-hidden','true');
  svg.setAttribute('class','icon '+type);
  path.setAttribute('d',glyphs[type]);
  svg.append(path);
  return svg;
}
function control(cls,label,action,icon) {
  const el = node('button',cls);
  el.type='button';
  el.title=label;
  el.setAttribute('aria-label',label);
  if(icon) el.append(glyph(icon));
  el.onclick=action;
  return el;
}

const states = new Map([['已发送','sent'],['已送达','delivered'],['已读','read']]);
function receipt(m,who,details) {
  const code=states.get(m.status);
  if(!code) return node('span','status-text',m.status);
  const el=control('receipt receipt--'+code,m.status,()=>details(m),code);
  el.title=(who ? who+' · ' : '')+m.status+' · 查看详情';
  el.append(node('span','receipt-label',m.status));
  return el;
}
function reactions(m) {
  const counts=new Map(Object.entries(m.responses || {}));
  if(m.myResponse) counts.set(m.myResponse, (counts.get(m.myResponse) || 0)+1);
  return counts;
}
export function reactionSummary(m) {
  return [...reactions(m)].map(([emoji,n])=>emoji+' '+n).join('  ');
}

export function createTimeline({ getThread, isDemo, authorOf, keyOf, avatar, showProfile,
  features, details, renderMedia, stickerName, clock, change, retry, cancel, openQuote, reply, peerName }) {
  const sheet=$('message-options');
  const choices=['❤️','👍','😂','😍','👏','🙌'];
  let copyTimer, selected;
  sheet.addEventListener('close',()=>{
    if(sheet.open)return;
    selected=undefined;
    for(const id of ['action-author','action-excerpt','action-error','reaction-palette'])$(id).replaceChildren();
    for(const id of ['action-reply','action-copy','action-details','action-save','action-comment','action-edit','action-recall'])$(id).onclick=null;
  });
  function react(m,emoji){
    if(!isDemo() || !getThread()?.messages.includes(m))return;
    m.myResponse=m.myResponse===emoji?'':emoji;
    change(m);
  }
  function openSheet(m,canReply=Boolean(isDemo()||m.messageId)) {
    if(m.recalled)return;
    const thread=getThread();
    const demo=isDemo();
    selected=m;
    const valid=()=>selected===m && thread===getThread() && demo===isDemo();
    features.bindActions(m,valid);
    $('action-author').textContent=authorOf(m)+'  ·  '+clock(m.createdTime);
    $('action-excerpt').textContent=m.content;
    $('action-error').textContent='';
    $('action-reply').hidden=!canReply;
    $('action-reply').onclick=()=>{sheet.close();if(valid()){$('discussion').close();reply(m);}};
    $('action-copy').hidden=!m.content;
    $('action-copy').onclick=async()=>{
      if(!valid())return;
      try{
        await navigator.clipboard.writeText(m.content);
        if(sheet.open && valid()){
          sheet.close();
          const status=$('copy-status');
          status.textContent='已复制';
          clearTimeout(copyTimer);
          copyTimer=setTimeout(()=>{status.textContent='';},1400);
        }
      }catch{
        const range=document.createRange();
        range.selectNodeContents($('action-excerpt'));
        const selection=window.getSelection();
        selection.removeAllRanges();
        selection.addRange(range);
        $('action-error').textContent='文字已选中，请用系统菜单复制。';
      }
    };
    $('action-details').hidden=!(m.recovered || (m.mine && m.status));
    $('action-details').onclick=()=>{sheet.close();if(valid())details(m);};
    const bar=$('reaction-palette');
    bar.hidden=!demo;
    bar.replaceChildren();
    if(demo)for(const emoji of choices) {
      const button=control('', '回应 '+emoji,()=>{sheet.close();if(valid())react(m,emoji);});
      button.textContent=emoji;
      button.setAttribute('aria-pressed',String(m.myResponse===emoji));
      bar.append(button);
    }
    sheet.showModal();
  }

  function entry(m,previous,dayBreak) {
    const t=getThread(), demo=isDemo();
    const author=authorOf(m);
    const gap=Date.parse(m.createdTime)-Date.parse(previous?.createdTime);
    const joined=!dayBreak && previous && gap>=0 && gap<180000 &&
      Boolean(m.mine)===Boolean(previous.mine) && (m.mine || !t.kind ||
      (demo ? m.author===previous.author : m.senderId!=null && String(m.senderId)===String(previous.senderId)));
    const row=node('article','entry');
    if(m.mine)row.classList.add('mine');
    if(joined)row.classList.add('joined');
    if(m.messageId){
      row.dataset.messageId=m.messageId;
      if(m.messageId===t.searchView?.target)row.classList.add('search-hit');
    }
    if(demo)row.dataset.previewId=keyOf(m);
    const body=node('div','entry-body');
    const canReply=Boolean(!m.recalled && (demo || m.messageId));
    const actions=()=>openSheet(m,canReply);
    if(m.recalled)row.classList.add('recalled');
    if(m.saved)row.classList.add('saved');
    if(m.isComment)row.classList.add('comment-message');
    if(m.clientMessageId && m.uploadFile)row.dataset.transfer=m.clientMessageId;
    const time=node('time','stamp',clock(m.createdTime));
    time.dateTime=m.createdTime || '';
    if(!m.mine && !joined){
      const icon=node('span','avatar');
      avatar(icon,author,t.color);
      if(demo)showProfile(icon,author);
      row.append(icon);
    }
    const content=node('div','entry-content');
    const sticker=stickerName(m.content);
    const bubble=node('div',sticker?'bubble sticker':'bubble');
    if(!m.mine && t.kind && !joined){
      const by=node('div','byline');
      by.append(node('strong','sender',author),time);
      by.dataset.tone=String([...author].reduce((n,c)=>n+c.codePointAt(0),0)%5);
      body.append(by);
    }

    const parent=item=>demo?item.localQuote:String(item.replyMessageId ?? item.replyId ?? '');
    const quoteID=parent(m);
    if(!m.recalled && m.isComment && joined && previous.isComment && !previous.recalled && quoteID && quoteID===parent(previous)){
      bubble.append(control('thread-continuation','查看评论串',()=>features.openThread(m),'comment'));
    }else if(!m.recalled && quoteID && quoteID!=='0'){
      const target=t.searchView?.rows?.find(x=>keyOf(x)===quoteID) || t.messages.find(x=>keyOf(x)===quoteID);
      const quote=control('message-quote',m.isComment?'查看评论串':'查看引用消息',()=>m.isComment?features.openThread(m):openQuote(quoteID));
      if(target || m.isComment)quote.append(node('strong','',(m.isComment?'评论 · ':'')+(target?authorOf(target):'原消息')));
      quote.append(node('span','',target?.content || (m.isComment?'查看全部评论':'查看引用消息')));
      bubble.append(quote);
    }
    if(!m.attachmentOnly) {
      const text=node('span','message-text',m.content || '［消息］');
      if(m.mentions?.length && t.memberNames){
        const labels=m.mentions.map(key=>t.memberNames.get(String(key)) || (demo && key==='林一'?'林一':'')).filter(Boolean).sort((a,b)=>b.length-a.length);
        if(labels.length){
          text.replaceChildren();
          let left=m.content;
          while(left){
            const at=left.indexOf('@');
            if(at<0){text.append(left);break;}
            const name=labels.find(label=>left.startsWith(label,at+1));
            text.append(left.slice(0,at),name?node('mark','mentioned','@'+name):'@');
            left=left.slice(at+1+(name?.length || 0));
          }
        }
      }
      if(sticker){text.setAttribute('role','img');text.setAttribute('aria-label',sticker);}
      bubble.append(text);
    }
    if(!m.recalled)renderMedia(bubble,m);
    if(m.revision && !m.recalled)bubble.append(node('span','edited-tag','已编辑'));
    if(m.uploadFile && !m.failed){
      const strip=node('div','transfer');
      const progress=node('progress');progress.max=100;progress.value=m.progress || 0;
      progress.setAttribute('aria-label','上传进度');
      const cancelButton=control('','取消上传',()=>cancel(t,m));cancelButton.textContent='取消';
      strip.append(progress,node('span','transfer-percent',(m.progress || 0)+'%'),cancelButton);
      bubble.append(strip);
    }

    // Keep timestamps out of the way for short runs. Their exact time is in the message menu.
    if(!m.recalled && !m.uploadFile && (m.mine || !t.kind || joined)){
      const meta=node('span','entry-meta');
      if(!joined)meta.append(time);
      if(m.mine && m.status && !m.failed)meta.append(receipt(m,demo && t.kind?peerName():'',details));
      if(meta.hasChildNodes()){
        if(sticker)content.append(meta);
        else bubble.append(meta);
      }
    }
    content.append(bubble);
    body.append(content);
    if(m.attachmentOnly && canReply){
      const menu=control('media-menu','附件消息操作',actions,'more');
      const doc=bubble.querySelector('.document');
      if(doc){
        // Keep the menu aligned with the file even below a multi-line quote.
        const line=node('div','document-line');
        doc.replaceWith(line);line.append(doc,menu);
      }else body.append(menu);
    }
    if(m.saved&&!m.recalled){const badge=node('span','saved-mark');badge.append(glyph('save'));badge.title='已收藏';body.append(badge);}
    if(m.recovered){
      const recovered=control('recovered','离线补回',()=>details(m));
      recovered.textContent='离线补回';
      body.append(recovered);
    }
    if(m.failed) {
      const error=node('div','failed-state',m.status);
      const again=control('retry','重试',()=>retry(t,m));
      again.textContent='重试';
      const stop=control('retry','取消重试',()=>cancel(t,m));
      stop.textContent='取消重试';
      error.append(again,stop);
      body.append(error);
    }
    if(demo && !m.recalled){
      const counts=reactions(m);
      if(counts.size){
        const bar=node('div','responses');
        for(const [emoji,n] of counts){
          const button=control('response','回应 '+emoji+' · '+n+' 人',()=>react(m,emoji));
          button.setAttribute('aria-pressed',String(m.myResponse===emoji));
          button.append(node('span','',emoji),node('b','',n));
          bar.append(button);
        }
        body.append(bar);
      }
    }
    const count=features.commentCount(t,m);
    if(count && features.enabled()){
      const bar=body.querySelector('.responses') || node('div','responses');
      const open=control('thread-link',count+' 条评论',()=>features.openThread(m),'comment');
      open.append(node('span','',count+' 条评论'),node('b','','›'));
      bar.append(open);
      if(!bar.parentNode)body.append(bar);
    }
    if(m.recalled){row.append(body);return row;}
    const tools=node('div','entry-tools');
    if(canReply)tools.append(control('message-reply','引用回复',()=>reply(m),'reply'));
    if(canReply && features.enabled()){
      tools.append(control('message-comment',m.isComment?'查看全部评论':'评论',()=>features.openThread(m),'comment'));
      const bookmark=control('message-save',m.saved?'取消收藏':'收藏',()=>features.save(t,m,!m.saved),'save');
      bookmark.setAttribute('aria-pressed',String(!!m.saved));tools.append(bookmark);
    }
    tools.append(control('message-menu','更多消息操作',actions,'more'));
    body.append(tools);
    row.append(body);
    bindGestures(row,bubble,actions,canReply?()=>reply(m):null);
    return row;
  }
  entry.openMenu=openSheet;
  return entry;
}

function bindGestures(row,bubble,menu,reply) {
  let swipe;
  bubble.oncontextmenu=event=>{
    if(!window.getSelection().isCollapsed)return;
    event.preventDefault();menu();
  };
  bubble.onclick=event=>{
    if(!event.target.closest('button') && window.getSelection().isCollapsed)menu();
  };
  if(!reply)return;
  bubble.addEventListener('touchstart',event=>{
    if(event.touches.length!==1 || event.target.closest('.receipt,.message-quote')){reset();return;}
    const {clientX:x,clientY:y}=event.touches[0];
    if(x>20)swipe={x,y,dist:0};
  },{passive:true});
  function reset(){
    swipe=null;
    row.classList.remove('swiping','swipe-ready');
    row.style.removeProperty('--swipe');
  }
  bubble.addEventListener('touchmove',event=>{
    if(!swipe)return;
    const p=event.touches[0], x=p.clientX-swipe.x, y=Math.abs(p.clientY-swipe.y);
    if(event.touches.length!==1 || y>Math.max(10,x*.7) || x<0){reset();return;}
    if(x<8 && !swipe.dist)return;
    if(event.cancelable)event.preventDefault();
    swipe.dist=x;
    row.style.setProperty('--swipe',Math.min(55,x*.75)+'px');
    row.classList.add('swiping');
    row.classList.toggle('swipe-ready',x>=48);
  },{passive:false});
  bubble.addEventListener('touchcancel',reset);
  bubble.addEventListener('touchend',event=>{
    if(!swipe)return;
    const ok=swipe.dist>=48;
    if(swipe.dist && event.cancelable)event.preventDefault();
    reset();
    if(ok)reply();
  });
}
