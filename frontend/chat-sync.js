import { viewRow, revisionOf, project, summary } from './chat-content.js';
import { messageStore } from './storage.js';
import { forgetAttachment } from './media.js';

export function chatSync({account,active,threads,api,pages,render,renderList,onPatch}) {
  const supported=()=>Number(account()?.chatVersion)>=1;
  const current=(owner,t)=>account()===owner && threads().get(t.key)===t;
  const get=(owner,path,query)=>api('/api/user/chat/'+path+'?'+new URLSearchParams(query),undefined,owner.token);
  const post=(owner,path,body)=>api('/api/user/chat/'+path,body,owner.token);
  const projectRow=(t,row)=>viewRow(row,t.changes?.get(String(row.messageId)));
  let mentionsLoad;
  function patch(t,change) {
    t.changes??=new Map();
    const key=String(change.messageId);
    if(revisionOf(t.changes.get(key))>=revisionOf(change))return false;
    t.changes.set(key,change);
    t.hintIDs=undefined;
    let modified=false;
    for(const m of [...t.messages,...t.searchView?.rows || []]){
      if(String(m.messageId)!==key || revisionOf(m)>=revisionOf(change))continue;
      const next=viewRow(project(m,change));
      if(next.recalled){
        forgetAttachment(m);
        if(t.reply?.messageId===key)t.reply=undefined;
        m.saved=false;
      }else if(t.reply?.messageId===key)t.reply.content=next.content.slice(0,120);
      Object.assign(m,next);
      if(t.previewID===key || (!t.previewID && t.messages.at(-1)===m))t.preview=summary(m);
      modified=true;
    }
    if(t.previewID===key){t.preview=summary(viewRow(change));modified=true;}
    onPatch(t,change);
    return modified;
  }

  async function applyChanges(t,owner,changes) {
    if(!current(owner,t)||!changes.length)return false;
    let changed=false;
    for(const change of changes)changed=patch(t,change)||changed;
    await messageStore.applyChanges(owner.userId,t.key,changes);
    return changed;
  }
  async function loadMembers(t,force=false) {
    const owner=account();
    if(!supported() || !t?.kind || t.rosterRequest || (t.memberNames && !force && Date.now()-t.rosterAt<60000))return t?.rosterRequest;
    t.rosterRequest=(async()=>{
      try {
        const roster=await pages('/api/group/'+t.key+'/members',owner.token);
        if(!current(owner,t))return;
        t.memberNames=new Map(roster.map(m=>[String(m.userId),m.nickname]));
        t.roster=roster;
        t.role=roster.find(m=>String(m.userId)===String(owner.userId))?.role;
        t.members=roster.length;t.rosterAt=Date.now();
        if(active()===t)render();
      }catch{ /* A transient roster failure must not disable plain text. */ }
      finally{t.rosterRequest=undefined;}
    })();
    return t.rosterRequest;
  }

  // Poll only the visible conversation. SendAck can precede the Store commit.
  // Never advance the durable offline cursor or a read receipt from this path.
  async function state(t) {
    const owner=account();
    if(!supported() || !t || !current(owner,t))return;
    if(t.updating){t.again=true;return t.updating;}
    t.updating=(async()=>{
      let redraw=false;
      try{
        const visible=t.searchView?.rows || t.messages.slice(0,t.windowEnd ?? t.messages.length);
        const ids=visible.slice(-200).filter(m=>m.messageId).map(m=>m.messageId).join(',');
        const epoch=t.saveEpoch;
        const requestHints=ids && (ids!==t.hintIDs || Date.now()-t.hintedAt>30000);
        for(let page=0;page<10;page++){
          const board=t.announcement?.revision;
          const data=await get(owner,'state',{sessionId:t.key,...board&&{board},...t.changeSeq&&{after:t.changeSeq},...!page&&requestHints&&{ids}});
          if(!current(owner,t))return;
          if(t.kind)t.role=data.role;
          if(data.announcement?.revision>(t.announcement?.revision || 0)){
            t.announcement=data.announcement;redraw=true;
          }
          if(await applyChanges(t,owner,data.changes))redraw=true;
          if(!current(owner,t))return;
          if(data.changes.length)t.changeSeq=data.changes.at(-1).seq;
          if(!page && requestHints && t.saveEpoch===epoch){
            if(!t.saving?.size && data.hints.length===ids.split(',').length && !data.hasMore){
              t.hintIDs=ids;t.hintedAt=Date.now();
            }
            const hints=new Map(data.hints.map(h=>[h.messageId,h]));
            for(const m of [...t.messages,...t.searchView?.rows || []]){
              const h=hints.get(m.messageId);
              if(!h || m.recalled || t.saving?.has(m.messageId))continue;
              if(Boolean(m.saved)!==h.saved || (m.comments || 0)!==h.comments)redraw=true;
              m.saved=h.saved;m.comments=h.comments;
            }
          }
          if(!data.hasMore)break;
        }
        t.refreshFailed=false;
      }catch{
        if(current(owner,t) && active()===t && !t.refreshFailed){
          document.getElementById('notice').textContent='消息更新暂未同步，将自动重试';
          t.refreshFailed=true;
        }
      }finally{
        t.updating=undefined;
        if(current(owner,t) && active()===t){
          if(redraw)render();
          if(t.again){t.again=false;schedule(t);}
        }
      }
    })();
    return t.updating;
  }
  function schedule(t,delay=260) {
    if(!supported() || !t)return;
    if(t!==active() || document.hidden)return;
    clearTimeout(t.updateTimer);
    t.updateTimer=setTimeout(()=>{if(active()===t)state(t);},delay);
  }
  async function mentions(){
    const owner=account();
    if(!supported() || mentionsLoad===owner)return;
    mentionsLoad=owner;
    try{
      const watched=new Map();
      for(const t of [...threads().values()].sort((a,b)=>Date.parse(b.time)-Date.parse(a.time))){
        if(t!==active() && t.previewID)watched.set(t.previewID,t);
        if(watched.size===200)break;
      }
      const data=await get(owner,'library',{kind:'badges',...watched.size && {ids:[...watched.keys()].join(',')}});
      if(owner!==account())return;
      let changed=false;
      for(const change of data.changes){
        const t=watched.get(change.messageId);
        if(!t || !current(owner,t))continue;
        if(patch(t,change)){
          changed=true;
          if(t===active())render();
        }
      }
      const reminders=new Map();
      for(const row of data.items)if(!reminders.has(row.sessionId))reminders.set(row.sessionId,row.messageId);
      for(const t of threads().values()){
        const key=reminders.get(t.key);
        if(t.mention!==key){t.mention=key;changed=true;}
      }
      if(changed)renderList();
    }catch{/* A visible notification can also be recovered from the next poll. */}
    finally{if(mentionsLoad===owner)mentionsLoad=undefined;}
  }
  return {supported,get,post,applyChanges,projectRow,loadMembers,state,schedule,mentions};
}
