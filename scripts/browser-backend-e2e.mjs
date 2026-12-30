import assert from 'node:assert/strict';
import { spawn, execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { once } from 'node:events';
import net from 'node:net';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

// No route.fulfill, fake WebSocket, synthetic receipt or business response:
// three real users drive the checked-in client through Gateway and both nodes.
const { chromium } = await import(process.env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
for (const key of ['RELAYIM_BROWSER_ACCOUNT_A','RELAYIM_BROWSER_ACCOUNT_B','RELAYIM_BROWSER_ACCOUNT_C','RELAYIM_BROWSER_PASSWORD','RELAYIM_FRONTEND_GATEWAY','RELAYIM_BROWSER_WS_A','RELAYIM_BROWSER_WS_B']) {
  if (!process.env[key]) throw new Error('missing browser E2E configuration: '+key);
}
const servers=[], contexts=[];
const execute=promisify(execFile);
// The test-only FileSender remains container-private (0600). Obtain an actual
// delivered code without mocking API responses, bypassing verification, or
// writing credentials into logs. Production has no such hook.
async function verificationCode(account,purpose){
  const localFile = process.env.RELAYIM_TEST_VERIFICATION_FILE;
  if(!localFile && (!process.env.RELAYIM_BROWSER_COMPOSE_PROJECT || !process.env.RELAYIM_BROWSER_COMPOSE_ENV_FILE))throw new Error('verification delivery fixture is required');
  const args=['compose','--project-name',process.env.RELAYIM_BROWSER_COMPOSE_PROJECT,'--env-file',process.env.RELAYIM_BROWSER_COMPOSE_ENV_FILE,'-f','deploy/compose/docker-compose.yml','-f','deploy/compose/docker-compose.e2e.yml','exec','-T','relayim-user-api','awk','-F|','-v','account='+account,'-v','purpose='+purpose,'$1==account&&$2==purpose{v=$3}END{print v}','/runtime/verification.delivery'];
  for(let i=0;i<40;i++){
    try{
      const code = localFile
        ? (await readFile(localFile,'utf8')).split('\n').map(line=>line.split('|'))
            .findLast(([target,reason])=>target===account && reason===purpose)?.[2]
        : (await execute('docker',args)).stdout.trim();
      if(/^\d{6}$/.test(code))return code;
    }catch{}
    await new Promise(resolve=>setTimeout(resolve,200));
  }
  throw new Error('verification delivery unavailable');
}
let browser;
async function serve(realtime) {
  const listener=net.createServer();listener.listen(0,'127.0.0.1');await once(listener,'listening');
  const port=listener.address().port;await new Promise(resolve=>listener.close(resolve));
  const server=spawn(process.execPath,['frontend/server.mjs'],{cwd:fileURLToPath(new URL('..',import.meta.url)),env:{...process.env,RELAYIM_FRONTEND_PORT:String(port),RELAYIM_FRONTEND_REALTIME:realtime,RELAYIM_FRONTEND_WS_ORIGIN:'http://localhost:3000'},stdio:'ignore'});
  servers.push(server);const origin='http://127.0.0.1:'+port;
  for(let attempt=0;;attempt++){try{if((await fetch(origin)).ok)return origin;}catch{}if(attempt>50)throw new Error('browser proxy not ready');await new Promise(resolve=>setTimeout(resolve,100));}
}
async function signIn(page,origin,email){
  await page.goto(origin);await page.locator('#login').waitFor();await page.locator('[name=account]').fill(email);await page.locator('[name=password]').fill(process.env.RELAYIM_BROWSER_PASSWORD);
  await page.locator('#sign-in').click();await page.waitForFunction(()=>document.querySelector('#connection').textContent==='实时连接' || document.querySelector('#login-error').textContent);
  const loginError=await page.locator('#login-error').textContent();if(loginError)throw new Error('browser login failed: '+loginError);
}
async function makePage(origin,email){
  const context=await browser.newContext({viewport:{width:1280,height:900}});contexts.push(context);
  await context.addInitScript(()=>{
    const Native=window.WebSocket;window.__sent=[];window.__received=[];window.__connections=0;window.__sentByContent=new Map();
    const decode=payload=>JSON.parse(payload.replace(/"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g, token=>/^-?\d{16,}$/.test(token)?'"'+token+'"':token));
    window.WebSocket=new Proxy(Native,{construct(Target,args){
      const socket=Reflect.construct(Target,args);window.__live=socket;window.__connections++;
      const send=socket.send.bind(socket);
      socket.send=payload=>{
        let frame;try{frame=decode(payload);window.__sent.push({type:frame.type,clientMessageId:frame.clientMessageId,messageId:frame.messageId,sessionId:frame.sessionId});}catch{}
        send(payload);
        if(frame?.type===1 && typeof frame.content==='string')window.__sentByContent.set(frame.content,{clientMessageId:frame.clientMessageId,sessionId:frame.sessionId,replyMessageId:frame.replyMessageId});
      };
      socket.addEventListener('message',({data})=>{try{const frame=JSON.parse(data);window.__received.push({type:frame.type,success:frame.success,code:frame.code,clientMessageId:frame.clientMessageId,messageId:frame.messageId ?? frame.payload?.messageId,sessionId:frame.sessionId ?? frame.payload?.sessionId});}catch{}});
      return socket;
    }});
  });
  const page=await context.newPage();page.setDefaultTimeout(30000);page.setDefaultNavigationTimeout(30000);
  await signIn(page,origin,email);return {page,context,origin,email};
}
async function closeSocial(page){if(await page.locator('#social').isVisible())await page.locator('#social [data-close]').click();}
async function requestFriend(sender,receiver){
  const page=sender.page;await page.locator('#social-open').click();await page.getByRole('textbox',{name:'搜索用户',exact:true}).fill(receiver.email);
  await page.locator('#social-body button[type=submit]').click();await page.getByRole('button',{name:'发送好友申请',exact:true}).click();
  await page.getByText('好友申请已发送',{exact:true}).waitFor();await closeSocial(page);
}
async function acceptFriend(receiver,senderName){
  const page=receiver.page;await page.locator('#social-open').click();await page.locator('[data-social=applications]').click();
  const row=page.locator('#social-body .social-row').filter({hasText:senderName});await row.getByRole('button',{name:'同意',exact:true}).click();
  await page.getByText('已同意好友申请',{exact:true}).waitFor();await closeSocial(page);
}
async function conversation(user,name){
  await user.page.locator('#reload').click();
  try{await user.page.getByRole('button',{name:new RegExp(name)}).click();await user.page.locator('#draft:enabled').waitFor();}
  catch(error){console.error('conversation UI diagnostic',await user.page.evaluate(()=>({notice:document.querySelector('#notice').textContent,threads:document.querySelector('#threads').textContent})));throw error;}
}
async function send(page,text){
  await page.bringToFront();
  await page.locator('#draft').fill(text);await page.locator('#send:enabled').click();
  const row=page.locator('#messages article').filter({hasText:text});await row.waitFor();
  // The optimistic bubble precedes IndexedDB commit and socket.send. Wait for
  // this exact intent, never read the previous message's "last sent" identity.
  await page.waitForFunction(content=>window.__sentByContent.has(content),text);return row;
}

try{
  const originA=await serve(process.env.RELAYIM_BROWSER_WS_A), originB=await serve(process.env.RELAYIM_BROWSER_WS_B);
  browser=await chromium.launch({headless:true,executablePath:process.env.RELAYIM_CHROME_PATH || undefined});
  const a=await makePage(originA,process.env.RELAYIM_BROWSER_ACCOUNT_A),b=await makePage(originB,process.env.RELAYIM_BROWSER_ACCOUNT_B),c=await makePage(originB,process.env.RELAYIM_BROWSER_ACCOUNT_C);
  await requestFriend(a,b);await acceptFriend(b,'Full browser-a');await conversation(a,'Full browser-b');
  await a.page.locator('#notification-live').waitFor();
  const first='real-browser-message-'+Date.now();const outgoing=await send(a.page,first);
  await outgoing.locator('[aria-label="已送达"]').waitFor(); // B has NOT opened this conversation.
  await conversation(b,'Full browser-a');await b.page.bringToFront();
  await b.page.locator('#messages article').filter({hasText:first}).waitFor();await outgoing.locator('[aria-label="已读"]').waitFor();
  console.log('PASS real UI friend request/accept and cross-node Kafka/Stream DeliverAck + ReadAck');

  // Notification read is a different API/fact from the chat's Read Cursor.
  await a.page.locator('#notifications-open').click();await a.page.getByText('好友申请已通过',{exact:true}).first().waitFor();
  await a.page.getByRole('button',{name:'打开相关会话',exact:true}).first().click();await a.page.locator('#notifications').waitFor({state:'hidden'});
  await a.page.locator('#notifications-open').click();await a.page.getByRole('button',{name:'标记已读',exact:true}).first().click();await a.page.getByText('暂无未读系统通知',{exact:true}).waitFor();await a.page.locator('#notifications-close').click();
  await a.page.locator('#draft').fill('management-retained-draft');await a.page.locator('.thread-item').filter({hasText:'Full browser-b'}).getByRole('button',{name:'会话选项'}).click();
  for(const pref of ['pinned','manualUnread']){await a.page.locator('[data-preference='+pref+']').check();await a.page.locator('[data-preference='+pref+']:enabled').waitFor();}
  await a.page.locator('[data-preference=hidden]').check();await a.page.waitForFunction(()=>!document.querySelector('#conversation-settings').open);
  await signIn(a.page,originA,a.email);await a.page.locator('[data-tab=hidden]').click();await a.page.getByRole('button',{name:/Full browser-b/}).click();
  await a.page.locator('#conversation-manage').click();assert.equal(await a.page.locator('[data-preference=pinned]').isChecked(),true);
  await a.page.locator('[data-preference=hidden]').uncheck();await a.page.locator('[data-preference=hidden]:enabled').waitFor();await a.page.locator('#conversation-close').click();await a.page.locator('[data-tab=all]').click();
  assert.equal(await a.page.locator('#draft').inputValue(),'management-retained-draft');await a.page.locator('#draft').fill('');
  console.log('PASS real system notification navigation/read and account-scoped conversation preferences across reload');

  await b.page.locator('#social-open').click();await b.page.locator('#social-body .social-row').filter({hasText:'Full browser-a'}).getByRole('button',{name:'查看资料',exact:true}).click();
  b.page.once('dialog',dialog=>dialog.accept());await b.page.getByRole('button',{name:'拉黑好友',exact:true}).click();await b.page.getByRole('button',{name:'解除拉黑',exact:true}).waitFor();
  b.page.once('dialog',dialog=>dialog.accept());await b.page.getByRole('button',{name:'解除拉黑',exact:true}).click();await b.page.getByRole('button',{name:'拉黑好友',exact:true}).waitFor();await closeSocial(b.page);
  console.log('PASS real relationship profile and block/unblock lifecycle');

  // Compact message groups can fit entirely at 900px. Create a real
  // off-screen reading position before checking that it is preserved.
  await b.page.setViewportSize({width:1280,height:540});
  for(let i=0;i<16;i++)await send(a.page,'reading-context-'+i+'-'+Date.now());
  await b.page.waitForFunction(()=>{
    const el=document.querySelector('.transcript');
    return el.querySelectorAll('article').length>=17 && el.scrollHeight-el.clientHeight>120;
  });
  await b.page.locator('.transcript').evaluate(el=>{el.scrollTop=0;});
  const before=await b.page.locator('.transcript').evaluate(el=>el.scrollTop);
  const anchorText='preserve-reading-anchor-'+Date.now();const anchorRow=await send(a.page,anchorText);
  await b.page.locator('#messages article').filter({hasText:anchorText}).waitFor();await b.page.bringToFront();
  const after=await b.page.locator('.transcript').evaluate(el=>el.scrollTop);
  assert.ok(Math.abs(after-before)<4,'incoming message moved the reading anchor');
  await b.page.locator('#new-messages').waitFor();await b.page.waitForTimeout(700);
  assert.equal(await anchorRow.locator('[aria-label="已读"]').count(),0);
  await b.page.locator('#new-messages').click();await anchorRow.locator('[aria-label="已读"]').waitFor();
  console.log('PASS real incoming message preserves historical reading position and requires navigation before ReadAck');

  await b.page.evaluate(async()=>{
    const el=document.querySelector('.transcript');window.__readingTrace=[];
    const trace=(kind,messageID)=>{
      const target=messageID && document.querySelector('[data-message-id="'+CSS.escape(String(messageID))+'"]');
      window.__readingTrace.push({kind,messageID,top:el.scrollTop,height:el.clientHeight,total:el.scrollHeight,focus:document.activeElement.id,bounds:el.getBoundingClientRect().toJSON(),target:target?.getBoundingClientRect().toJSON(),stack:new Error().stack});
      if(window.__readingTrace.length>40)window.__readingTrace.shift();
    };
    const descriptor=Object.getOwnPropertyDescriptor(Element.prototype,'scrollTop');
    if(descriptor?.set)Object.defineProperty(Element.prototype,'scrollTop',{...descriptor,set(value){descriptor.set.call(this,value);if(this===el)trace('scrollTop='+value);}});
    el.addEventListener('scroll',()=>trace('scroll'),{passive:true});
    const {ReceiptQueue}=await import('/receipt-queue.js'), enqueue=ReceiptQueue.prototype.enqueue;
    ReceiptQueue.prototype.enqueue=function(...args){if(args[0]==='read_ack')trace('read_enqueue',args[2]);return enqueue.apply(this,args);};
  });
  // Independent headless contexts may each report focus. Keep B away from the
  // new row explicitly so a legitimate ReadAck cannot supersede DeliverAck.
  await b.page.setViewportSize({width:1280,height:600});
  await b.page.locator('.transcript').evaluate(el=>{el.scrollTop=0;});
  await b.page.waitForFunction(()=>{const el=document.querySelector('.transcript');return el.scrollHeight-el.clientHeight-el.scrollTop>100;});
  await a.page.evaluate(async()=>{const {messageStore}=await import('/storage.js');const original=messageStore.confirmOutgoing;let gate=true;messageStore.confirmOutgoing=async(...args)=>{const row=(await messageStore.outgoing(args[0])).find(row=>row.clientMessageId===args[1] && row.content.startsWith('delayed-real-SendAck-'));if(gate && row){gate=false;await new Promise(resolve=>window.__releaseAck=resolve);}return original(...args);};});
  const delayed='delayed-real-SendAck-'+Date.now();const delayedRow=await send(a.page,delayed);
  const delayedID=await a.page.evaluate(content=>window.__sentByContent.get(content).clientMessageId,delayed);
  await a.page.waitForFunction(clientID=>{const ack=window.__received.find(frame=>frame.type==='ack'&&frame.clientMessageId===clientID);return typeof window.__releaseAck==='function' && ack && window.__received.some(frame=>frame.type==='delivery_ack'&&frame.messageId===ack.messageId);},delayedID);
  const delayedMessageID=await a.page.evaluate(clientID=>window.__received.find(frame=>frame.type==='ack' && frame.clientMessageId===clientID).messageId,delayedID);
  assert.equal(await b.page.evaluate(messageID=>window.__sent.some(frame=>frame.type==='read_ack' && frame.messageId===messageID),delayedMessageID),false);
  await a.page.evaluate(()=>window.__releaseAck());await delayedRow.locator('[aria-label="已送达"]').waitFor();
  console.log('PASS real DeliverAck remains applied when SendAck persistence is deliberately delayed');

  // Reject unsupported types before publishing; a subsequent valid send must
  // remain deliverable. This is the real authenticated socket, not a stub.
  const session=await a.page.locator('#messages article').first().evaluate(async()=>{
    const {messageStore}=await import('/storage.js');
    const db=await new Promise((resolve,reject)=>{const open=indexedDB.open('relayim-messages');open.onsuccess=()=>resolve(open.result);open.onerror=()=>reject(open.error);});
    const rows=await new Promise(resolve=>{const tx=db.transaction('messages','readonly'),get=tx.objectStore('messages').getAll();tx.oncomplete=()=>resolve(get.result);});db.close();
    return rows.find(row=>row.content.startsWith('real-browser-message-'));
  });
  await a.page.evaluate(row=>window.__live.send(JSON.stringify({type:200,clientMessageId:'browser-invalid-type',sessionId:row.sessionID,receiverId:row.receiverId,sessionType:0,content:'must reject'})),session);
  await a.page.waitForFunction(()=>window.__received.some(frame=>frame.clientMessageId==='browser-invalid-type' && frame.code==='UNSUPPORTED_MESSAGE_TYPE'));

  const draft='durable browser draft';await a.page.locator('#draft').fill(draft);
  await a.page.waitForFunction(async ({owner,sessionID,draft})=>{const {messageStore}=await import('/storage.js');return await messageStore.draft(owner,sessionID)===draft;},{owner:session.owner,sessionID:session.sessionID,draft});
  await signIn(a.page,originA,a.email);await conversation(a,'Full browser-b');
  await a.page.waitForFunction(value=>document.querySelector('#draft').value===value,draft);
  await a.page.locator('#draft').fill('');
  await a.page.locator('#messages article').filter({hasText:first}).locator('[aria-label="已读"]').waitFor();
  console.log('PASS real reload restores account-scoped draft and persisted peer read state');

  await b.page.close();const offline='real-offline-'+Date.now();await send(a.page,offline);
  b.page=await b.context.newPage();b.page.setDefaultTimeout(30000);await signIn(b.page,originB,b.email);
  await conversation(b,'Full browser-a');await b.page.bringToFront();
  await b.page.locator('#messages article').filter({hasText:offline}).waitFor();
  await a.page.locator('#messages article').filter({hasText:offline}).locator('[aria-label="已读"]').waitFor();
  await b.page.waitForFunction(async content=>{
    const {messageStore}=await import('/storage.js');
    const request=indexedDB.open('relayim-messages');const db=await new Promise(resolve=>{request.onsuccess=()=>resolve(request.result);});
    const rows=await new Promise(resolve=>{const tx=db.transaction('messages','readonly'),get=tx.objectStore('messages').getAll();tx.oncomplete=()=>resolve(get.result);});db.close();
    const row=rows.find(row=>row.content===content);if(!row)return false;return String((await messageStore.load(row.owner,row.sessionID)).cursor)===String(row.messageId);
  },offline);
  console.log('PASS real offline pull commits IndexedDB and synchronization ACK separately from reading');

  await a.page.locator('#message-search').click();
  await a.page.getByRole('searchbox',{name:'消息关键词'}).fill(first);
  await a.page.locator('#message-search-form button').click();
  await a.page.locator('#search-results button').filter({hasText:first}).click();
  const hit=a.page.locator('#messages .search-hit');await hit.waitFor();
  const quotedID=await hit.getAttribute('data-message-id');
  await hit.getByRole('button',{name:'引用回复'}).click();
  // Search remains an inspection view; the reply is displayed in the normal timeline.
  await a.page.locator('#latest').click();
  const response='quoted-reply-'+Date.now();await send(a.page,response);
  await a.page.locator('#messages article').filter({hasText:response}).locator('.message-quote').waitFor();
  await b.page.locator('#messages article').filter({hasText:response}).locator('.message-quote').waitFor();
  const replyID=await a.page.evaluate(content=>window.__sentByContent.get(content).replyMessageId,response);
  assert.equal(String(replyID),quotedID);
  console.log('PASS real historical search context, exact stored quote and recipient rendering');

  await requestFriend(a,c);await acceptFriend(c,'Full browser-a');
  await a.page.locator('#social-open').click();await a.page.locator('[data-social=create]').click();
  await a.page.locator('#social-body').getByRole('checkbox',{name:'Full browser-b',exact:true}).check();await a.page.locator('#social-body button[type=submit]').click();
  await a.page.waitForFunction(()=>document.querySelector('#social').hidden && document.querySelector('#chat-subtitle').textContent.includes('群聊'));
  await a.page.locator('#members').click();await a.page.getByRole('button',{name:'邀请好友',exact:true}).click();
  await a.page.locator('#social-body').getByRole('checkbox',{name:'Full browser-c',exact:true}).check();await a.page.locator('#social-body button[type=submit]').click();
  await a.page.locator('#social-body .social-row').filter({hasText:'Full browser-c'}).waitFor();await closeSocial(a.page);
  const groupText='real-group-read-'+Date.now(), groupRow=await send(a.page,groupText);
  await groupRow.locator('[aria-label="已发送"]').waitFor();
  const groupMessageID=await groupRow.getAttribute('data-message-id');
  const groupSessionID=await a.page.evaluate(content=>window.__sentByContent.get(content).sessionId,groupText);
  await conversation(b,'RelayIM 群聊');await b.page.bringToFront();
  await b.page.locator('#messages article').filter({hasText:groupText}).waitFor();
  await b.page.waitForFunction(messageID=>window.__received.some(frame=>frame.type==='read_ack_result' && frame.success && frame.messageId===messageID),groupMessageID);
  assert.equal(await b.page.evaluate(messageID=>window.__sent.some(frame=>frame.type==='deliver_ack' && frame.messageId===messageID),groupMessageID),false);
  assert.equal(await a.page.evaluate(sessionID=>window.__received.some(frame=>frame.type==='read_ack' && frame.sessionId===sessionID),groupSessionID),false);
  assert.equal(await groupRow.locator('[aria-label="已读"], [aria-label="已送达"]').count(),0);
  console.log('PASS real group message stores per-user ReadAck without group DeliverAck or read fan-out');
  await conversation(c,'RelayIM 群聊');await c.page.locator('#members').click();await c.page.getByRole('button',{name:'退出群聊',exact:true}).click();
  await c.page.getByText('已退出群聊',{exact:true}).waitFor();await closeSocial(c.page);
  await a.page.locator('#members').click();await a.page.getByText('RelayIM 群聊 · 2 位成员',{exact:true}).waitFor();assert.equal(await a.page.locator('#social-body .social-row').filter({hasText:'Full browser-c'}).count(),0);await closeSocial(a.page);
  console.log('PASS real UI group creation, member list, invitation and member exit');
  await a.page.locator('#members').click();await a.page.getByRole('button',{name:'邀请好友',exact:true}).click();await a.page.locator('#social-body').getByRole('checkbox',{name:'Full browser-c',exact:true}).check();await a.page.locator('#social-body button[type=submit]').click();
  const kickRow=a.page.locator('#social-body .social-row').filter({hasText:'Full browser-c'});await kickRow.waitFor();a.page.once('dialog',dialog=>dialog.accept());await kickRow.getByRole('button',{name:'移出群聊',exact:true}).click();await a.page.getByText('成员已移出',{exact:true}).waitFor();await closeSocial(a.page);
  await b.page.locator('#members').click();await b.page.getByText('RelayIM 群聊 · 2 位成员',{exact:true}).waitFor();assert.equal(await b.page.getByRole('button',{name:'移出群聊',exact:true}).count(),0);await closeSocial(b.page);
  console.log('PASS real group owner kick and ordinary-member permission-gated management');

  // A definite server rejection must survive reload/reconnect as terminal work,
  // not silently become another automatic publish attempt.
  await b.page.locator('#social-open').click();
  b.page.once('dialog',dialog=>dialog.accept());
  await b.page.locator('#social-body .social-row').filter({hasText:'Full browser-a'}).getByRole('button',{name:'删除好友',exact:true}).click();
  await b.page.getByText('好友已删除',{exact:true}).waitFor();await closeSocial(b.page);
  await conversation(a,'Full browser-b');const refused='terminal-browser-'+Date.now();await send(a.page,refused);
  const failed=await a.page.waitForFunction(async content=>{const {messageStore}=await import('/storage.js');
    const request=indexedDB.open('relayim-messages');const db=await new Promise(resolve=>request.onsuccess=()=>resolve(request.result));
    const rows=await new Promise(resolve=>{const tx=db.transaction('outbox','readonly'),get=tx.objectStore('outbox').getAll();tx.oncomplete=()=>resolve(get.result);});db.close();return rows.find(row=>row.content===content && row.terminal) || false;
  },refused);
  const failure=await failed.jsonValue();
  const connections=await a.page.evaluate(()=>window.__connections);await a.page.evaluate(()=>window.__live.close());
  await a.page.waitForFunction(before=>window.__connections>before && document.querySelector('#connection').textContent==='实时连接',connections);
  await a.page.waitForTimeout(1000);
  assert.equal(await a.page.evaluate(clientID=>window.__sent.filter(frame=>frame.clientMessageId===clientID).length,failure.clientMessageId),1);
  await signIn(a.page,originA,a.email);await a.page.waitForTimeout(1000);
  assert.equal(await a.page.evaluate(clientID=>window.__sent.filter(frame=>frame.clientMessageId===clientID).length,failure.clientMessageId),0);
  await a.page.locator('#pending-open').click();await a.page.locator('#pending-body .social-row').filter({hasText:refused}).getByRole('button',{name:'取消重试',exact:true}).click();
  await a.page.getByText('没有待发送消息',{exact:true}).waitFor();await a.page.locator('#pending-close').click();
  console.log('PASS real permanent rejection persists, does not replay on reconnect, and supports cancel retry');

  const accountContext=await browser.newContext();contexts.push(accountContext);const accountPage=await accountContext.newPage();accountPage.setDefaultTimeout(30000);
  const newEmail='browser-account-'+Date.now()+'@example.com';await accountPage.goto(originA);await accountPage.locator('#login').waitFor();await accountPage.locator('#auth-mode').selectOption('register');
  await accountPage.locator('#credentials [name=account]').fill(newEmail);await accountPage.locator('#credentials [name=password]').fill('Relay1234');await accountPage.locator('#credentials [name=confirmPassword]').fill('Relay1234');await accountPage.locator('[name=nickname]').fill('Account E2E');
  await accountPage.locator('#send-code').click();await accountPage.getByText('验证码已发送，请检查邮箱或短信',{exact:true}).waitFor();await accountPage.locator('[name=code]').fill(await verificationCode(newEmail,'register'));await accountPage.locator('#sign-in').click();
  await accountPage.waitForFunction(()=>document.querySelector('#connection').textContent==='实时连接');await accountPage.locator('#account').click();await accountPage.getByText('昵称：Account E2E',{exact:true}).waitFor();
  await accountPage.locator('input[name=avatar]').setInputFiles({name:'avatar.png',mimeType:'image/png',buffer:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aX1cAAAAASUVORK5CYII=','base64')});await accountPage.locator('#avatar-form button').click();await accountPage.getByText('头像已更新',{exact:true}).waitFor();
  await accountPage.waitForFunction(()=>document.querySelector('.profile-avatar')?.complete && document.querySelector('.profile-avatar')?.naturalWidth>0);
  await accountPage.locator('#account-sign-out').click();await accountPage.locator('#login').waitFor();
  // Reset only the presentation timer by reloading; server-side purpose/rate
  // checks are still authoritative and the verification code is real.
  await accountPage.reload();await accountPage.locator('#auth-mode').selectOption('code');await accountPage.locator('#credentials [name=account]').fill(newEmail);await accountPage.locator('#send-code').click();await accountPage.getByText('验证码已发送，请检查邮箱或短信',{exact:true}).waitFor();
  await accountPage.locator('[name=code]').fill(await verificationCode(newEmail,'login'));await accountPage.locator('#sign-in').click();await accountPage.waitForFunction(()=>document.querySelector('#connection').textContent==='实时连接');
  await accountPage.locator('#account').click();await accountPage.getByAltText('当前头像').waitFor();await accountPage.waitForFunction(()=>document.querySelector('.profile-avatar')?.naturalWidth>0);
  await accountPage.locator('[name=oldPassword]').fill('Relay1234');await accountPage.locator('[name=newPassword]').fill('Relay5678');await accountPage.locator('#password-form [name=confirmPassword]').fill('Relay5678');await accountPage.locator('#password-form button').click();await accountPage.getByText('密码已修改，原登录已失效，请使用新密码登录',{exact:true}).waitFor();
  await accountPage.locator('#credentials [name=account]').fill(newEmail);await accountPage.locator('#credentials [name=password]').fill('Relay5678');await accountPage.locator('#sign-in').click();await accountPage.waitForFunction(()=>document.querySelector('#connection').textContent==='实时连接');
  console.log('PASS real account registration, verification login, private MinIO avatar preview and password rotation/re-login');
}catch(error){
  // Fixture-only UI and frame identities; never log bearer protocols, tokens
  // or HTTP headers. Keep enough evidence to distinguish send vs receipt bugs.
  for(const context of contexts)for(const page of context.pages()){
    console.error('browser failure state',await page.evaluate(()=>({
      connection:document.querySelector('#connection')?.textContent,
      notice:document.querySelector('#notice')?.textContent,
      loginError:document.querySelector('#login-error')?.textContent,
      socialNotice:document.querySelector('#social-notice')?.textContent,
      accountNotice:document.querySelector('#account-notice')?.textContent,
      messages:[...document.querySelectorAll('#messages article')].map(el=>el.textContent),
      readingTrace:window.__readingTrace,connections:window.__connections,
      sent:window.__sent,received:window.__received,
    })).catch(()=>({closed:true})));
  }
  throw error;
}finally{
  for(const context of contexts)await context.close();await browser?.close();
  for(const server of servers){if(server.exitCode===null && server.signalCode===null){const stopped=once(server,'exit');server.kill('SIGTERM');await stopped;}}
}
