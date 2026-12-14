// Each editor owns its caret and choices. Insert plain text so clipboard,
// dictation, undo, IME and the stored draft keep working.
export function mentionPicker({input,button,popup,thread,enabled,self,load,avatar}) {
  let members=[],index=0,range,version=0,bound;
  const chosen=new Map();
  function close() {
    version++;popup.hidden=true;popup.replaceChildren();
    button?.setAttribute('aria-expanded','false');
    input.removeAttribute('aria-activedescendant');
  }
  function reset(){close();chosen.clear();bound=undefined;}
  function choose(member){
    if(!member || bound!==thread())return close();
    const [id,label]=member;
    chosen.set(label,id);
    input.setRangeText('@'+label+' ',range.start,range.end,'end');
    close();
    input.focus({preventScroll:true});
    input.dispatchEvent(new Event('input',{bubbles:true}));
  }
  function mark(){
    [...popup.children].forEach((el,i)=>el.setAttribute('aria-selected',String(i===index)));
    const el=popup.children[index];
    if(el){input.setAttribute('aria-activedescendant',el.id);el.scrollIntoView({block:'nearest'});}
  }
  async function suggest(){
    const t=thread();
    if(!t?.kind || !enabled())return close();
    if(bound!==t){reset();bound=t;}
    const end=input.selectionStart;
    const m=/(?:^|[^a-zA-Z0-9_.-])@([^@\s]{0,30})$/u.exec(input.value.slice(0,end));
    if(!m || input.selectionEnd!==end)return close();
    const v=++version;
    range={start:end-1-m[1].length,end};
    await load(t);
    if(v!==version || t!==thread())return;
    members=[...t.memberNames || []].filter(([id,label])=>id!==self() && label && label.toLocaleLowerCase().includes(m[1].toLocaleLowerCase())).slice(0,50);
    popup.replaceChildren();
    popup.hidden=false;index=0;
    button?.setAttribute('aria-expanded','true');
    if(!members.length){
      popup.textContent=t.memberNames?'未找到匹配的成员':'暂时无法获取群成员';
      return;
    }
    for(const [i,member] of members.entries()){
      const [id,name]=member;
      const el=document.createElement('button');
      el.id=popup.id+'-'+i;el.type='button';
      el.setAttribute('role','option');
      const face=document.createElement('span');face.className='avatar';avatar(face,name,i);
      el.append(face,document.createTextNode(name));
      if(members.some(([other,label])=>other!==id && name===label)){
        const note=document.createElement('small');note.textContent='尾号 '+id.slice(-4);el.append(note);
      }
      el.onmousedown=e=>e.preventDefault();
      el.onclick=()=>choose(member);
      popup.append(el);
    }
    mark();
  }
  input.addEventListener('input',e=>{if(!e.isComposing)suggest();});
  input.addEventListener('compositionend',suggest);
  input.addEventListener('keydown',event=>{
    if(popup.hidden || event.isComposing || event.keyCode===229)return;
    if(event.key==='Escape')close();
    else if(!members.length){close();return;}
    else if(event.key==='ArrowUp'||event.key==='ArrowDown'){
      index=(index+(event.key==='ArrowUp'?-1:1)+members.length)%members.length;mark();
    }else if(event.key==='Enter' || event.key==='Tab')choose(members[index]);
    else return;
    event.preventDefault();event.stopImmediatePropagation();
  },true);
  if(button)button.onclick=()=>{
    if(!popup.hidden){close();input.focus();return;}
    const prefix=/[a-z0-9_.-]$/i.test(input.value.slice(0,input.selectionStart))?' @':'@';
    input.setRangeText(prefix,input.selectionStart,input.selectionEnd,'end');
    input.focus({preventScroll:true});
    input.dispatchEvent(new Event('input',{bubbles:true}));
  };
  document.addEventListener('pointerdown',event=>{
    if(!popup.hidden && !popup.contains(event.target) && !button?.contains(event.target) && event.target!==input)close();
  },true);
  return {chosen,close,reset};
}
