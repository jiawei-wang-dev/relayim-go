// Presentation over the existing authorized social APIs, not a second social
// state store. Every async screen is scoped to its login and open generation.
export function socialPanel({ api, pages, account, refresh, openChat, active, leave, changed }) {
  const panel = document.getElementById('social'), body = document.getElementById('social-body'), notice = document.getElementById('social-notice');
  let generation = 0, profileID;
  const node = (tag, text) => { const value=document.createElement(tag); if(text!==undefined)value.textContent=text; return value; };
  function button(label, action) { const value=node('button',label);value.type='button';value.onclick=action;return value; }
  async function show(screen='friends') {
    const owner=account(); if(!owner) return;
    const version=++generation, current=()=>account()===owner && version===generation && !panel.hidden;
    const call=(path,data,method)=>api(path,data,owner.token,method);
    for(const tab of panel.querySelectorAll('[data-social]'))tab.setAttribute('aria-pressed',String(tab.dataset.social===screen));
    body.replaceChildren(); notice.textContent='正在加载…';
    const task=async(action,success,next=screen)=>{
      if(!current())return;
      const controls=[...body.querySelectorAll('button,input')].filter(el=>!el.disabled);controls.forEach(el=>el.disabled=true);
      try { await action(); if(!current())return; await refresh();if(!current())return;const result=show(next), updated=generation;await result;if(account()===owner && generation===updated && !panel.hidden)notice.textContent=success; }
      catch(error){if(current())notice.textContent=error.message;}
      finally{controls.forEach(el=>el.disabled=false);}
    };
    const row=(name,description,actions=[])=>{const value=node('div');value.className='social-row';const text=node('div');text.append(node('strong',name),node('small',description));value.append(text,...actions);return value;};
    const friendPath='/api/contact/'+owner.userId;
    try {
      if(screen==='friends') {
        const form=node('form'), input=node('input');input.name='keyword';input.required=true;input.placeholder='邮箱或手机号';input.setAttribute('aria-label','搜索用户');
        const submit=node('button','搜索用户');submit.type='submit';const result=node('div');form.append(input,submit);body.append(form,result);
        form.onsubmit=async event=>{
          event.preventDefault();submit.disabled=true;
          try {const user=await call(friendPath+'/user/search?keyword='+encodeURIComponent(input.value.trim()));if(!current())return;
            result.replaceChildren(row(user.nickname,'用户 '+user.userId,[button('发送好友申请',()=>task(()=>call(friendPath+'/friend/'+user.userId,{msg:'希望添加你为好友'}),'好友申请已发送'))]));
          }catch(error){if(current())notice.textContent=error.message;}finally{submit.disabled=false;}
        };
        const friends=await pages(friendPath+'/friend',owner.token);if(!current())return;
        for(const friend of friends)body.append(row(friend.nickname,(Number(friend.status)===1?'已拉黑':'好友')+' · '+friend.userId,[button('查看资料',()=>{profileID=String(friend.userId);show('profile');}),button('发消息',()=>openChat(friend)),button('删除好友',()=>{if(confirm('确认删除好友 '+friend.nickname+'？'))task(()=>call(friendPath+'/friend/'+friend.userId,undefined,'DELETE'),'好友已删除');})]));
        if(!friends.length)body.append(node('p','还没有好友。可以搜索邮箱或手机号发送申请。'));
      } else if(screen==='profile') {
        const friend=await call(friendPath+'/friend/'+profileID);if(!current())return;
        body.append(row(friend.nickname,'用户 '+friend.userId));
        for(const [label,value] of [['邮箱',friend.email],['电话',friend.phone],['签名',friend.signature]])body.append(node('p',label+'：'+(value || '未填写')));
        const status=Number(friend.status);
        body.append(node('p',status===1?'关系：已拉黑':status===0?'关系：好友':'关系：非好友'));
        if(status===0 || status===1){
          body.append(button(status===1?'解除拉黑':'拉黑好友',()=>{if(confirm(status===1?'确认解除拉黑？':'确认拉黑 '+friend.nickname+'？双方发送会受服务端关系校验限制。'))task(()=>call(friendPath+'/block/'+friend.userId,undefined,status===1?'DELETE':'POST'),status===1?'已解除拉黑':'已拉黑好友','profile');}));
          body.append(button('发消息',()=>openChat(friend)));
        }
        body.append(button('返回好友列表',()=>show('friends')));
      } else if(screen==='applications') {
        const applications=await pages(friendPath+'/apply',owner.token);if(!current())return;
        for(const item of applications){
          const actions=[0,3].includes(Number(item.status)) ? [button('同意',()=>task(()=>call(friendPath+'/application/1',{receiveuserIds:[String(item.senderId)]}),'已同意好友申请')),button('拒绝',()=>task(()=>call(friendPath+'/application/2',{receiveuserIds:[String(item.senderId)]}),'已拒绝好友申请'))] : [];
          body.append(row(item.nickname,item.message || ['等待处理','已同意','已拒绝','待处理'][item.status],actions));
        }
        if(!applications.length)body.append(node('p','暂无好友申请'));
      } else if(screen==='create' || screen==='invite') {
        const t=active();if(screen==='invite' && t?.kind!==1)throw new Error('请先选择群聊');
        const friends=await pages(friendPath+'/friend',owner.token);
        const members=screen==='invite'?await pages('/api/group/'+t.key+'/members',owner.token):[];
        if(!current())return;
        const excluded=new Set(members.map(member=>String(member.userId))), form=node('form'), list=node('fieldset');list.append(node('legend',screen==='create'?'选择建群好友':'选择邀请的好友'));
        for(const friend of friends.filter(friend=>!excluded.has(String(friend.userId)))){
          const label=node('label'), input=node('input');input.type='checkbox';input.name='members';input.value=friend.userId;label.append(input,document.createTextNode(friend.nickname));list.append(label);
        }
        const submit=node('button',screen==='create'?'创建群聊':'邀请入群');submit.type='submit';form.append(list,submit);body.append(form);
        form.onsubmit=event=>{event.preventDefault();const ids=new FormData(form).getAll('members');if(!ids.length){notice.textContent='请至少选择一位好友';return;}
          task(async()=>{
            if(screen==='create'){const group=await call('/api/group',{creatorId:String(owner.userId),memberIds:ids});if(!current())return;await refresh();if(!current())return;openChat({sessionId:group.sessionId,name:group.sessionName,kind:1,memberCount:group.membersCount});}
            else {const result=await call('/api/group/invite',{sessionId:t.key,inviterId:String(owner.userId),inviteeIds:ids});if(result.failedIds?.length)throw new Error('部分成员邀请失败：'+result.failedIds.join('、'));}
          },screen==='create'?'群聊已创建':'邀请完成',screen==='invite'?'members':screen);
        };
      } else if(screen==='members') {
        const t=active();if(t?.kind!==1)throw new Error('请先选择群聊');
        const members=await pages('/api/group/'+t.key+'/members',owner.token);if(!current())return;
        t.memberNames=new Map(members.map(member=>[String(member.userId),member.nickname]));
        t.members=members.length;changed();
        const me=members.find(member=>String(member.userId)===String(owner.userId));
        body.append(node('p',t.name+' · '+members.length+' 位成员'));
        for(const member of members){
          const actions=[];
          if(me && Number(me.role)<=1 && Number(member.role)>Number(me.role))actions.push(button('移出群聊',()=>{
            if(confirm('确认将 '+member.nickname+' 移出群聊？'))task(async()=>{
              const result=await call('/api/group/kick',{sessionId:t.key,operatorId:String(owner.userId),memberIds:[String(member.userId)]});
              if(result.failedIds?.length)throw new Error('成员移出失败，请刷新后重试');
            },'成员已移出','members');
          }));
          body.append(row(member.nickname,['群主','管理员','成员'][member.role]+' · '+member.userId,actions));
        }
        if(me && Number(me.role)<=1)body.append(button('邀请好友',()=>show('invite')));
        const exit=button('退出群聊',()=>task(async()=>{await call('/api/group/exit',{sessionId:t.key,userId:String(owner.userId)});if(!current())return;leave(t);},'已退出群聊','friends'));
        exit.disabled=Number(me?.role)===0;exit.title=exit.disabled?'当前服务不允许群主直接退出':'';body.append(exit);
      }
      if(current())notice.textContent='';
    }catch(error){if(current())notice.textContent=error.message;}
  }
  for(const tab of panel.querySelectorAll('[data-social]'))tab.onclick=()=>show(tab.dataset.social);
  return { show, reset:()=>{generation++;profileID=undefined;body.replaceChildren();notice.textContent='';} };
}
