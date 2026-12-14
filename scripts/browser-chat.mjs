// Real two-node browser test. Use fresh fixture accounts, A owns a group with B.
// Interrupt selected HTTP uploads and close one sender tab. No fabricated
// server response, socket, object URL, message ID or receipt is used.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile } from 'node:fs/promises';
import net from 'node:net';
import { fileURLToPath } from 'node:url';

const env=process.env;
const {chromium,webkit}=await import(env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
for(const name of ['RELAYIM_BROWSER_ACCOUNT_A','RELAYIM_BROWSER_ACCOUNT_B','RELAYIM_BROWSER_PASSWORD',
  'RELAYIM_FRONTEND_GATEWAY','RELAYIM_BROWSER_WS_A','RELAYIM_BROWSER_WS_B']){
  assert.ok(env[name],'Missing '+name);
}
const root=fileURLToPath(new URL('..',import.meta.url));
const servers=[],errors=[];
const engine=env.RELAYIM_CHAT_ENGINE==='webkit'?webkit:chromium;
const browser=await engine.launch({executablePath:engine===chromium?env.RELAYIM_CHROME_PATH || undefined:undefined});
async function serve(ws){
  const probe=net.createServer().listen(0,'127.0.0.1');
  await once(probe,'listening');
  const port=probe.address().port;
  await new Promise(resolve=>probe.close(resolve));
  const server=spawn(process.execPath,['frontend/server.mjs'],{cwd:root,env:{...env,
    RELAYIM_FRONTEND_PORT:String(port),RELAYIM_FRONTEND_REALTIME:ws,
    RELAYIM_FRONTEND_WS_ORIGIN:env.RELAYIM_TEST_WS_ORIGIN || 'http://localhost:3000'}});
  servers.push(server);await once(server.stdout,'data');
  return 'http://127.0.0.1:'+port;
}
async function signIn(user){
  const page=await user.context.newPage();
  user.page=page;page.setDefaultTimeout(16000);
  page.on('pageerror',error=>errors.push(error.message));
  await page.goto(user.origin);
  await page.fill('#credentials [name=account]',user.email);
  await page.fill('#credentials [name=password]',env.RELAYIM_BROWSER_PASSWORD);
  await page.click('#sign-in');
  await page.locator('#connection').filter({hasText:'实时连接'}).waitFor({state:'attached'});
  await page.locator('.thread').first().waitFor();
  return page;
}
const click=(p,selector)=>p.locator(selector).click();
const row=(p,text)=>p.locator('#messages article').filter({has:p.locator('.message-text').filter({hasText:text})});
const own=(p,selector)=>p.locator('#messages .mine[data-message-id]').filter({has:p.locator(selector)});
const closeDiscussion=p=>click(p,'#discussion [aria-label=关闭评论]');
const snap=async(p,label)=>{
  if(env.RELAYIM_SCREENSHOTS)await p.screenshot({animations:'disabled',path:env.RELAYIM_SCREENSHOTS+'/'+label+'.png'});
};
async function select(p,group=false){
  if(await p.isVisible('#back'))await click(p,'#back');
  const list=p.locator('.thread');
  await (group?list.filter({hasText:'RelayIM 群聊'}):list.filter({hasNotText:'RelayIM 群聊'})).click();
  await p.locator('#draft:enabled').waitFor();
  await p.locator('#send:enabled').waitFor();
  if(group)await p.locator('#mention-open').waitFor();
}
async function send(p,text){
  await p.fill('#draft',text);
  await click(p,'#send');
  await row(p,text).locator('.receipt').waitFor();
  return row(p,text);
}
async function action(p,message,id){
  await message.locator('.message-text').click();
  await click(p,'#action-'+id);
}
async function download(p,selector,bytes){
  const file=p.waitForEvent('download');
  await click(p,selector);
  const actual=await readFile(await (await file).path());
  assert.ok(actual.equals(bytes),'Downloaded bytes differ');
}
const a={},b={};
try{
  a.origin=await serve(env.RELAYIM_BROWSER_WS_A);
  b.origin=await serve(env.RELAYIM_BROWSER_WS_B);
  a.email=env.RELAYIM_BROWSER_ACCOUNT_A;b.email=env.RELAYIM_BROWSER_ACCOUNT_B;
  a.context=await browser.newContext({viewport:{width:1340,height:880}});
  b.context=await browser.newContext({viewport:{width:390,height:844},hasTouch:true});
  let A=await signIn(a);
  let B=await signIn(b);
  await select(A);await select(B);
  const first='周六早上在车站见，带上相机。';
  const updated='周六八点半，南十字星站见。';
  const original=await send(A,first);
  await row(B,first).waitFor();
  await original.locator('.receipt--read').waitFor();
  await action(B,row(B,first),'save');
  await row(B,first).locator('.saved-mark').waitFor();
  assert.equal(await original.locator('.saved-mark').count(),0);
  await action(B,row(B,first),'reply');
  const quote=await send(B,'好，我带三脚架。');
  assert.equal(await quote.locator('.message-quote span').innerText(),first);
  await action(A,original,'edit');
  await A.fill('#compose-text',updated);
  await click(A,'#compose-confirm');
  await row(B,updated).locator('.edited-tag').waitFor();
  assert.equal(await quote.locator('.message-quote span').innerText(),updated);
  await click(B,'#back');await click(B,'#library-open');
  await B.locator('.library-link').filter({hasText:updated}).click();
  await row(B,updated).and(B.locator('.search-hit')).waitFor();
  await click(B,'#latest');
  console.log('PASS private conversation, read, quote, revision propagation and exact saved-message navigation');
  await action(B,row(B,updated),'comment');
  const reply='那我坐第一班电车过去。';
  await B.fill('#comment-text',reply);
  await click(B,'#comment-send');
  await B.locator('.comment-item').filter({hasText:reply}).waitFor();
  await closeDiscussion(B);
  await row(A,updated).locator('.thread-link').click();
  await A.locator('.comment-item').filter({hasText:reply}).waitFor();
  await A.fill('#comment-text','没问题，在门口等你。');
  await click(A,'#comment-send');
  await row(B,updated).locator('.thread-link').filter({hasText:'2 条评论'}).waitFor();
  await snap(A,'真服务-评论');
  await closeDiscussion(A);
  await B.close();
  const bytes=Buffer.from('周六 08:30 南十字星站集合\n'.repeat(50000));
  const name='行程备份.txt';
  const uploadURLs=[];
  a.context.on('request',r=>{if(r.url().includes('/chat/upload?'))uploadURLs.push(r.url());});
  await A.route('**/api/user/chat/upload?*',r=>r.abort('failed'),{times:1});
  await A.setInputFiles('#attachment',{buffer:bytes,name,mimeType:'text/plain'});
  await click(A,'.failed-state [aria-label=重试]');
  await own(A,'.document').locator('.receipt--sent').waitFor();
  assert.equal(uploadURLs.length,2);
  assert.equal(uploadURLs[0],uploadURLs[1]);
  await A.setInputFiles('#attachment',root+'/frontend/coast.jpg');
  await own(A,'.remote-picture').locator('.receipt--sent').waitFor();
  B=await signIn(b);await select(B);
  await B.locator('#messages .remote-picture:not(.loading):not(.error)').waitFor();
  await B.locator('#messages .document').filter({hasText:name}).click();
  await download(B,'#download-file',bytes);
  await click(B,'#file-view [aria-label=关闭文件]');
  await B.locator('#messages .remote-picture').click();
  await download(B,'#download-image[href]',await readFile(root+'/frontend/coast.jpg'));
  await click(B,'#poster-view [aria-label=关闭大图]');
  await snap(B,'真服务-离线文件');
  await click(B,'#chat-avatar');
  await B.locator('#info .document').filter({hasText:name}).waitFor();
  await snap(B,'真服务-共享附件');
  await click(B,'[aria-label=查看全部共享照片]');
  await B.locator('#search-results .hit-media img:not(.loading):not(.error)').waitFor();
  await click(B,'#search-kinds [data-kind=file]');
  await B.fill('#message-search-form input','备份');
  await click(B,'#message-search-form button');
  await B.locator('#search-results mark').filter({hasText:'备份'}).waitFor();
  assert.equal(await B.locator('#search-results .search-result').count(),1);
  await snap(B,'真服务-文件搜索');
  await click(B,'#search-results .search-result');
  await B.locator('.search-hit .document').filter({hasText:name}).waitFor();
  await click(B,'#latest');
  await B.locator('#latest').waitFor({state:'hidden'});
  await click(B,'#chat-avatar');
  await B.locator('#info').waitFor();
  const covered='请确认一下行程备份。';
  const letter=await send(A,covered);
  await B.bringToFront();
  await row(B,covered).waitFor({state:'attached'});
  await letter.locator('.receipt--delivered').waitFor();
  await B.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))));
  assert.equal(await letter.locator('.receipt--read').count(),0);
  await click(B,'#info-close');
  await letter.locator('.receipt--read').waitFor();
  console.log('PASS shared image and file filters, exact history hit, delivery under mobile details without a false read');
  await click(B,'#back');await click(B,'#library-open');
  await B.locator('.library-link').filter({hasText:updated}).click();
  await row(B,updated).and(B.locator('.search-hit')).waitFor();
  await click(B,'#latest');
  console.log('PASS threaded comments, upload interruption/retry with stable identity, offline image and >1MiB file, byte comparison and durable favorite');
  await click(B,'#message-search');
  await B.fill('#message-search-form input','周六八点半');
  await click(B,'#message-search-form button');
  await B.locator('#search-results .search-result').waitFor();
  await action(A,row(A,updated),'recall');
  await click(A,'#compose-confirm');
  await B.locator('#messages .recalled').waitFor();
  await B.locator('#search-results .search-result').waitFor({state:'detached'});
  await click(B,'#search-close');
  assert.equal(await quoteIn(B,'好，我带三脚架。'),'消息已撤回');
  await click(B,'#back');await click(B,'#library-open');
  await B.locator('#library-status').filter({hasText:'还没有收藏'}).waitFor();
  await click(B,'[aria-label=关闭收藏]');
  await select(A,true);
  await click(A,'#conversation-manage');
  await click(A,'#conversation-options .board-link');
  const board='周六出发，记得带水和防晒。';
  await A.fill('#compose-text',board);
  await click(A,'#compose-confirm');
  await A.locator('#announcement-text').filter({hasText:board}).waitFor();
  await click(A,'#mention-open');
  await A.locator('#mention-choices button').first().click();
  const mention=await A.inputValue('#draft')+'能帮忙订一下餐厅吗？';
  assert.match(mention,/^@.+ /);
  const group=await send(A,mention);
  await group.locator('mark.mentioned').waitFor();
  await B.locator('.thread .mention-flag').waitFor();
  await click(B,'#library-open');await click(B,'[data-library=mentions]');
  await B.locator('.library-link').filter({hasText:mention}).click();
  await B.locator('#messages .search-hit mark.mentioned').waitFor();
  await B.locator('#announcement-text').filter({hasText:board}).waitFor();
  await click(B,'#latest');
  await click(B,'#announcement');
  await B.locator('#compose-action[open]').waitFor();
  assert.ok(await B.isHidden('#compose-confirm'));
  assert.equal(await B.innerText('#compose-hint'),board);
  await click(B,'#compose-cancel');
  await row(B,mention).locator('mark.mentioned').waitFor();
  await snap(B,'真服务-群提醒');
  assert.equal(await group.locator('.receipt--delivered,.receipt--read').count(),0);
  await click(A,'#announcement');await click(A,'#compose-remove');
  await B.locator('#announcement').waitFor({state:'hidden'});
  console.log('PASS recall removes search text, quote body and favorite, group @ inbox, owner pin/clear and read-only member, no invented group receipts');
  const resumeName='关页后继续发送.txt',cancelName='取消后不得发送.txt';
  const resumeBytes=Buffer.from('随手记录的路线与时间。'.repeat(5000));
  await A.route('**/api/user/chat/upload?*',r=>r.abort('failed'),{times:2});
  await A.setInputFiles('#attachment',{buffer:resumeBytes,name:cancelName,mimeType:'text/plain'});
  await click(A,'.failed-state [aria-label=取消重试]');
  await A.locator('#messages .document').filter({hasText:cancelName}).waitFor({state:'detached'});
  await A.setInputFiles('#attachment',{buffer:resumeBytes,name:resumeName,mimeType:'text/plain'});
  await A.locator('.failed-state [aria-label=重试]').waitFor();
  const beforeClose=uploadURLs.at(-1),count=uploadURLs.length;
  await A.close();
  A=await signIn(a);
  await select(A,true);
  const resumed=B.locator('#messages .document').filter({hasText:resumeName});
  await resumed.waitFor();
  await resumed.click();
  await download(B,'#download-file',resumeBytes);
  await click(B,'#file-view [aria-label=关闭文件]');
  assert.equal(uploadURLs.length,count+1);
  assert.equal(uploadURLs.at(-1),beforeClose);
  assert.equal(await B.locator('#messages .document').filter({hasText:cancelName}).count(),0);
  assert.equal(await resumed.count(),1);
  await resumed.click();
  await B.locator('#download-file[href]').waitFor();
  const sentFile=own(A,'.document');
  await sentFile.locator('.document').hover();
  await sentFile.locator('.message-menu').click();
  await click(A,'#action-recall');
  await click(A,'#compose-confirm');
  await B.locator('#file-view').waitFor({state:'hidden'});
  await resumed.waitFor({state:'detached'});
  assert.equal(await B.locator('#download-file[href]').count(),0);
  assert.deepEqual(errors,[]);
  console.log('PASS canceled upload stays canceled, closed tab restores identical bytes and send key once, recall closes remote viewer');

  // Force History to win a race against the state cursor. Delay the real
  // request without stubbing either response or advancing the read position.
  const oldPlan='我们十点到海边。',plan='我们九点半到海边。';
  const planRow=await send(A,oldPlan);
  await row(B,oldPlan).waitFor();
  let resume;
  const gate=new Promise(resolve=>{resume=resolve;});
  const hold=async route=>{await gate;await route.continue();};
  const stateRoute='**/api/user/chat/state?*';
  await B.route(stateRoute,hold);
  try {
    await action(A,planRow,'edit');
    await A.fill('#compose-text',plan);
    await click(A,'#compose-confirm');
    await row(A,plan).locator('.edited-tag').waitFor();
    await click(B,'#message-search');
    await B.fill('#message-search-form input',plan);
    await click(B,'#message-search-form button');
    await click(B,'#search-results .search-result');
    await row(B,plan).and(B.locator('.search-hit')).locator('.message-text').click();
    await B.locator('#action-comment').waitFor();
    // The group has two changes, the file recall and the plan edit.
    const caughtUp=B.waitForRequest(r=>r.url().includes('/chat/state?') && new URL(r.url()).searchParams.get('after')==='2');
    resume();
    await caughtUp;
    assert.ok(await B.isVisible('#action-comment'),'equivalent state patch closed the message menu');
    await action(A,row(A,plan),'recall');
    await click(A,'#compose-confirm');
    await B.locator('#message-options').waitFor({state:'hidden'});
    await B.locator('#messages .search-hit.recalled').waitFor();
  } finally { resume();await B.unroute(stateRoute,hold); }
  assert.deepEqual(errors,[]);
  console.log('PASS state replay preserves a menu opened from newer history, subsequent recall closes it');
} catch(error) {
  for(const client of [a,b])if(client.page && !client.page.isClosed()){
    const p=client.page;
    console.error('UI error surfaces',await p.locator('#notice,#login-error,#compose-status,#discussion-status,#library-status,.failed-state').allTextContents());
    await snap(p,'诊断-'+(client===a?'桌面':'手机'));
  }
  console.error('Browser errors',errors);
  throw error;
} finally {
  await browser.close();for(const s of servers)s.kill();
}
async function quoteIn(p,text){return row(p,text).locator('.message-quote span').innerText();}
