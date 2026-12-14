import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import net from 'node:net';
import { parseWire } from '../frontend/wire.js';
const { chromium } = await import(process.env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
const listener=net.createServer();listener.listen(0,'127.0.0.1');await once(listener,'listening');const port=listener.address().port;await new Promise(resolve=>listener.close(resolve));
const server=spawn(process.execPath,['frontend/server.mjs'],{env:{...process.env,RELAYIM_FRONTEND_PORT:String(port)},stdio:'ignore'}),origin='http://127.0.0.1:'+port;
let browser;
try {
  for(let i=0;;i++){try{if((await fetch(origin)).ok)break;}catch{}if(i>50)throw new Error('frontend unavailable');await new Promise(resolve=>setTimeout(resolve,100));}
  browser=await chromium.launch({headless:true,executablePath:process.env.RELAYIM_CHROME_PATH || undefined});
  const context=await browser.newContext({viewport:{width:1280,height:900}}),page=await context.newPage(),errors=[];
  page.on('pageerror',error=>errors.push(error.message));page.setDefaultTimeout(15000);
  await context.addInitScript(()=>{window.framesSent=[];window.WebSocket=class{static OPEN=1;constructor(){this.readyState=1;setTimeout(()=>this.onopen?.(),20);}send(body){window.framesSent.push(body);}close(){this.readyState=3;}};});
  let owner='1001', blocked=false, role=0, avatarSaved=false, delayedProfile, delayProfile=false, notifications=['726913028331520155','726913028331520156','726913028331520157'];
  const avatarBytes=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aX1cAAAAASUVORK5CYII=','base64');
  const calls=[];
  await context.route('**/avatar-object',async route=>{
    if(route.request().method()==='PUT'){assert.deepEqual(route.request().postDataBuffer(),avatarBytes);await route.fulfill({status:200,body:''});}
    else await route.fulfill({status:200,contentType:'image/png',body:avatarBytes});
  });
  await context.route('**/api/**',async route=>{
    const request=route.request(),url=new URL(request.url()),path=url.pathname,body=request.postData()?parseWire(request.postData()):undefined;calls.push({path,body,method:request.method()});
    if(path==='/api/user/getUserInfo' && delayProfile){delayProfile=false;await new Promise(resolve=>{delayedProfile=resolve;});await route.fulfill({status:401,json:{code:1,message:'expired previous login'}});return;}
    let data;
    if(['/api/user/loginPassword','/api/user/loginCode','/api/user/register'].includes(path)){owner=body.account.startsWith('other')?'1009':'1001';data={userId:owner,token:'fixture-'+owner,nickname:'Test'};}
    else if(path==='/api/user/sendCaptcha')data='event';
    else if(path==='/api/user/logout' || path==='/api/user/updatePassword')data=true;
    else if(path==='/api/user/getUserInfo')data={userId:owner,nickname:'Test',account:'te***@example.com',description:'My profile',...(avatarSaved?{avatarPreviewUrl:'http://minio:9000/private-preview'}:{})};
    else if(path==='/api/user/uploadUrl')data={uploadUrl:'http://minio:9000/fixture-upload',downloadUrl:'http://localhost:19000/relayim/avatar/'+owner+'/owned.png'};
    else if(path==='/api/user/update/avatar'){assert.deepEqual(Object.keys(body),['uri']);avatarSaved=true;data=true;}
    else if(path.endsWith('/applyCount'))data=2;
    else if(path.endsWith('/unread/count'))data=notifications.length;
    else if(path.endsWith('/unread'))data=notifications.map(notificationId=>({notificationId,type:1,createdTime:'2026-11-17',content:{sessionId:'2001'}}));
    else if(path.includes('/notification/') && path.includes('/read/')){if(path.endsWith('/all'))notifications=[];else if(path.endsWith('/batch'))notifications=notifications.filter(id=>!body.notificationIds.includes(id));else notifications=notifications.filter(id=>id!==path.split('/').at(-1));data={updated:1};}
    else if(path.includes('/block/')){blocked=request.method()!=='DELETE';data={success:true};}
    else if(path.endsWith('/friend/1002'))data={userId:'1002',nickname:'Peer',status:blocked?1:0,signature:'Profile card',sessionId:'2001'};
    else if(path.endsWith('/friend'))data={items:[{userId:'1002',nickname:'Peer',sessionId:'2001',status:blocked?1:0}],hasMore:false};
    else if(path.startsWith('/api/group/user/'))data={items:[{sessionId:'2002',name:'Team',role,memberCount:3}],hasMore:false};
    else if(path==='/api/group/2002/members')data={items:[{userId:owner,nickname:'Me',role},{userId:'1002',nickname:'Owner',role:0},{userId:'1003',nickname:'Member',role:2}],hasMore:false};
    else if(path==='/api/group/kick'){
      assert.match(request.postData(),/"sessionId":"2002"/);assert.match(request.postData(),/"memberIds":\[1003\]/);
      data={successIds:body.memberIds.map(String)};
    }
    else if(path==='/api/offline/sessions')data={items:[{SessionID:'2001',lastReadMessageId:'120',lastReadMessageCreatedTime:'2026-11-17',unreadMessageCount:0}],hasMore:false,nextSessionId:'0'};
    else if(path==='/api/offline/historical/messages')data=[];
    else if(path==='/api/offline/messages')data={messages:[],lastAckMessageId:'0'};
    else throw new Error('unexpected API '+path);
    await route.fulfill({json:{code:0,message:'ok',data}});
  });
  async function login(email='test@example.com',mode='password'){
    await page.locator('#login').waitFor();
    if(await page.locator('#auth-mode').inputValue()==='password'){
      assert.equal(await page.locator('#auth-code').isVisible(),false);assert.equal(await page.locator('#auth-confirm').isVisible(),false);
    }
    await page.locator('#auth-mode').selectOption(mode);await page.locator('#credentials [name=account]').fill(email);
    if(mode!=='code')await page.locator('#credentials [name=password]').fill('Relay1234');
    if(mode==='register'){await page.locator('#credentials [name=confirmPassword]').fill('Relay1234');await page.locator('[name=nickname]').fill('Test');}
    if(mode!=='password')await page.locator('[name=code]').fill('123456');
    await page.locator('#sign-in').click();await page.getByRole('button',{name:/Team/}).waitFor();await page.waitForFunction(()=>document.querySelector('#connection').textContent==='实时连接');
  }
  async function logout(){await page.locator('#account').click();await page.locator('#account-sign-out').click();await page.locator('#login').waitFor();}
  await page.goto(origin);await page.locator('#login').waitFor();
  assert.equal(await page.locator('.workspace').isVisible(),false);
  assert.equal(await page.locator('#threads .thread').count(),0);
  await page.locator('#enter-demo').click();await page.getByRole('button',{name:/产品协作组/}).waitFor();
  for(const [selector,label,sample,panel,hash] of [
    ['#social-open','通讯录与好友申请','陈知夏','#social','#contacts'],
    ['#pending-open','待发送与失败消息','产品协作组 · 等待重连','#pending','#pending'],
    ['#notifications-open','通知中心','陈知夏已通过你的好友申请','#notifications','#notifications'],
  ]){
    const shortcut=page.locator(selector);
    await shortcut.hover();
    assert.deepEqual(await shortcut.evaluate(el=>{
      const tip=getComputedStyle(el,'::after');
      return [tip.display,JSON.parse(tip.content)];
    }),['block',label]);
    await shortcut.click();
    await page.locator(panel).getByText(sample,{exact:true}).waitFor();
    assert.equal(new URL(page.url()).hash,hash);
    assert.equal(await shortcut.getAttribute('aria-current'),'page');
    assert.equal(await page.locator('.chat').isVisible(),false);
    assert.equal(await page.locator('dialog[open]').count(),0);
    await page.goBack();await page.locator('#inbox').waitFor();
    await page.goForward();await page.locator(panel).waitFor();
    await page.goBack();await page.locator('#inbox').waitFor();
  }
  await page.setViewportSize({width:390,height:844});
  await page.locator('#notifications-open').click();
  await page.locator('#notifications h1').waitFor();
  assert.equal(await page.locator('#notifications').evaluate(el=>el.scrollWidth<=el.clientWidth),true);
  await page.locator('#notifications-close').click();
  await page.locator('#inbox').waitFor();
  await page.setViewportSize({width:1280,height:900});
  console.log('PASS standalone demo pages, tooltips, browser history and mobile return to messages');
  assert.equal(await page.locator('#login').isVisible(),false);
  await page.locator('#connect').click();assert.equal(await page.locator('.workspace').isVisible(),false);
  await login();await page.getByRole('button',{name:/Peer/}).click();
  await page.locator('#draft').fill('retained draft');
  await page.evaluate(async()=>{const {messageStore}=await import('/storage.js');await messageStore.putOutgoing('1001',{clientMessageId:'keep-pending',sessionId:'2001',content:'pending',createdTime:new Date().toISOString()});});
  await page.locator('#pending-open').click();
  await page.locator('#pending-body').getByText('pending',{exact:true}).waitFor();
  await page.locator('#pending-close').click();
  assert.equal(await page.locator('#draft').inputValue(),'retained draft');
  await page.locator('#conversation-manage').click();
  for(const pref of ['pinned','muted','manualUnread']){await page.locator('[data-preference='+pref+']').check();await page.locator('[data-preference='+pref+']:enabled').waitFor();}
  await page.locator('[data-preference=hidden]').check();await page.waitForFunction(()=>!document.querySelector('#conversation-settings').open);
  assert.equal(await page.locator('#threads .thread').filter({hasText:'Peer'}).count(),0);
  await page.locator('[data-tab=hidden]').click();await page.getByRole('button',{name:/Peer/}).waitFor();
  const stored=await page.evaluate(async()=>{const {messageStore}=await import('/storage.js');return {prefs:await messageStore.preferences('1001'),draft:await messageStore.draft('1001','2001'),outbox:await messageStore.outgoing('1001')};});
  assert.equal(stored.prefs[0].manualUnread,true);assert.equal(stored.draft,'retained draft');assert.equal(stored.outbox.length,1);
  assert.ok(!calls.some(call=>call.path.endsWith('/messages/ack')));
  assert.ok(!(await page.evaluate(()=>window.framesSent)).some(frame=>JSON.parse(frame).type==='read_ack'));
  await page.reload();await login();await page.locator('[data-tab=hidden]').click();await page.getByRole('button',{name:/Peer/}).click();
  await page.locator('#conversation-manage').click();assert.equal(await page.locator('[data-preference=pinned]').isChecked(),true);
  await page.locator('[data-preference=hidden]').uncheck();await page.locator('[data-preference=hidden]:enabled').waitFor();await page.locator('#conversation-close').click();await page.locator('[data-tab=all]').click();
  console.log('PASS management real IndexedDB v6 upgrade/reload, hidden restore, manual unread isolation and draft/outbox retention');
  await page.locator('#notifications-open').click();await page.getByText('好友申请已通过',{exact:true}).first().waitFor();
  const start=calls.length;
  await page.locator('#notification-list input').nth(0).check();await page.locator('#notification-list input').nth(1).check();await page.locator('#notification-batch').click();
  await page.waitForFunction(()=>document.querySelectorAll('#notification-list input').length===1);
  assert.deepEqual(calls.find(call=>call.path.endsWith('/read/batch')).body.notificationIds,['726913028331520155','726913028331520156']);
  await page.getByRole('button',{name:'标记已读',exact:true}).click();await page.getByText('暂无未读系统通知',{exact:true}).waitFor();
  notifications=['726913028331520158'];await page.locator('#notification-refresh').click();await page.locator('#notification-list input').waitFor();page.once('dialog',dialog=>dialog.accept());await page.locator('#notification-all').click();await page.getByText('暂无未读系统通知',{exact:true}).waitFor();
  assert.ok(calls.slice(start).every(call=>!call.path.endsWith('/messages/ack')));await page.locator('#notifications-close').click();
  console.log('PASS notification single/batch/all read exact int64 IDs and independent chat/sync state');
  await page.locator('#social-open').click();await page.getByRole('button',{name:'查看资料',exact:true}).click();await page.getByText('签名：Profile card',{exact:true}).waitFor();
  page.once('dialog',dialog=>dialog.accept());await page.getByRole('button',{name:'拉黑好友',exact:true}).click();await page.getByRole('button',{name:'解除拉黑',exact:true}).waitFor();
  assert.equal(await page.locator('#send').isDisabled(),true);
  page.once('dialog',dialog=>dialog.accept());await page.getByRole('button',{name:'解除拉黑',exact:true}).click();await page.getByRole('button',{name:'拉黑好友',exact:true}).waitFor();await page.locator('#social [data-close]').click();
  assert.equal(await page.locator('#send').isEnabled(),true);
  await page.getByRole('button',{name:/Team/}).click();await page.locator('#members').click();await page.getByText('Team · 3 位成员',{exact:true}).waitFor();assert.equal(await page.getByRole('button',{name:'移出群聊',exact:true}).count(),1);assert.equal(await page.getByRole('button',{name:'退出群聊',exact:true}).isDisabled(),true);await page.locator('#social [data-close]').click();
  await page.locator('#members').click();await page.getByText('Team · 3 位成员',{exact:true}).waitFor();page.once('dialog',dialog=>dialog.accept());await page.getByRole('button',{name:'移出群聊',exact:true}).click();await page.getByText('成员已移出',{exact:true}).waitFor();await page.locator('#social [data-close]').click();
  role=2;await page.locator('#members').click();await page.getByText('Team · 3 位成员',{exact:true}).waitFor();assert.equal(await page.getByRole('button',{name:'移出群聊',exact:true}).count(),0);await page.locator('#social [data-close]').click();
  console.log('PASS relationship profile, block/unblock and group role-gated controls');
  await logout();await login('other@example.com','code');
  const other=await page.evaluate(async()=>{const {messageStore}=await import('/storage.js');return messageStore.preferences('1009');});assert.deepEqual(other,[]);assert.ok(calls.some(call=>call.path==='/api/user/loginCode'));
  delayProfile=true;const requested=page.waitForRequest(request=>request.url().endsWith('/api/user/getUserInfo'));await page.locator('#account').click();await requested;
  // Keep the previous profile request outstanding across logout/login. A late
  // 401 for its token must not expire the new authenticated account.
  await page.locator('#account-sign-out').click();await page.locator('#login').waitFor();
  await login('test@example.com','register');assert.ok(calls.some(call=>call.path==='/api/user/register'));
  assert.equal(typeof delayedProfile,'function');delayedProfile();await page.waitForTimeout(150);assert.equal(await page.locator('#connection').textContent(),'实时连接');
  await page.locator('#account').click();await page.getByText('简介：My profile',{exact:true}).waitFor();
  await page.setViewportSize({width:390,height:844});
  const bounds=await page.locator('#account-center').evaluate(el=>({width:el.clientWidth,content:el.scrollWidth,right:el.getBoundingClientRect().right,viewport:innerWidth}));
  assert.ok(bounds.content<=bounds.width && bounds.right<=bounds.viewport,'mobile account fields overflow their dialog');
  await page.locator('[name=avatar]').setInputFiles({name:'avatar.png',mimeType:'image/png',buffer:avatarBytes});await page.locator('#avatar-form button').click();await page.getByText('头像已更新',{exact:true}).waitFor();
  await page.waitForFunction(()=>document.querySelector('.profile-avatar')?.naturalWidth>0);
  assert.equal(avatarSaved,true);
  await page.locator('[name=oldPassword]').fill('Relay1234');await page.locator('[name=newPassword]').fill('Relay5678');await page.locator('#password-form [name=confirmPassword]').fill('Relay5678');await page.locator('#password-form button').click();
  await page.getByText('密码已修改，原登录已失效，请使用新密码登录',{exact:true}).waitFor();assert.equal(await page.locator('#login').isVisible(),true);assert.equal(await page.locator('.workspace').isVisible(),false);
  assert.deepEqual(errors,[]);
  console.log('PASS account registration/code login/profile/password invalidation, stale-login isolation and mobile layout');
} finally { await browser?.close();if(server.exitCode===null){const stopped=once(server,'exit');server.kill();await stopped;} }
