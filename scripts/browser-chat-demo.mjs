// Standalone no-service client coverage. Reuse installed browsers via the same
// environment as browser-layout.mjs. Capture screenshots only on explicit opt-in.
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { spawn } from 'node:child_process';
import net from 'node:net';
import { fileURLToPath } from 'node:url';
const env=process.env;
const {chromium,webkit}=await import(env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
const engine=env.RELAYIM_CHAT_ENGINE==='webkit'?webkit:chromium;
const root=fileURLToPath(new URL('..',import.meta.url));
const listener=net.createServer().listen(0,'127.0.0.1');
await once(listener,'listening');
const port=listener.address().port;
await new Promise(resolve=>listener.close(resolve));
const origin='http://127.0.0.1:'+port;
const server=spawn(process.execPath,['frontend/server.mjs'],{cwd:root,env:{...env,RELAYIM_FRONTEND_PORT:String(port)}});
let browser;
try{
  await once(server.stdout,'data');
  browser=await engine.launch({executablePath:engine===chromium?env.RELAYIM_CHROME_PATH || undefined:undefined});
  await checkPendingUpgrade();
  await checkSourceViews();
  for(const [width,height] of [[1440,900],[390,844],[320,568],[768,900],[691,550],[640,360]])await check(width,height);
}finally{await browser?.close();server.kill();}

async function checkSourceViews(){
  const p=await browser.newPage({viewport:{width:1280,height:800}});
  p.setDefaultTimeout(8000);
  try {
    await p.goto(origin+'/#demo');
    await p.locator('#threads .thread[aria-current=true]').waitFor();
    assert.deepEqual(await p.locator('#threads .inbox-section').allTextContents(),['置顶','最近会话']);
    const filter=p.locator('#filter');
    await filter.fill('陈知夏');
    await p.locator('#threads .thread').filter({hasText:'陈知夏'}).waitFor();
    assert.equal(await p.locator('#threads .thread').count(),1);
    await filter.press('ArrowDown');
    await p.locator('#threads .thread:focus').press('Enter');
    await p.locator('#chat-title').filter({hasText:'陈知夏'}).waitFor();

    const draft=p.locator('#draft');
    await draft.fill('周六见！');
    await draft.evaluate(el=>el.setSelectionRange(2,2));
    await p.locator('#sticker-toggle').click();
    await p.locator('#stickers input').fill('海浪');
    await p.locator('#stickers [role=gridcell]').filter({hasText:'🌊'}).first().click();
    await p.locator('#stickers').waitFor({state:'hidden'});
    assert.equal(await draft.inputValue(),'周六🌊见！');
    console.log('PASS inbox groups, keyboard selection and Chinese emoji insertion');
  } finally { await p.close(); }
}

async function checkPendingUpgrade(){
  const p=await browser.newPage();
  try{
    await p.goto(origin);
    const result=await p.evaluate(async()=>{
      await new Promise((resolve,reject)=>{
        const req=indexedDB.open('relayim-messages',5);
        req.onupgradeneeded=()=>{
          const outbox=req.result.createObjectStore('outbox',{keyPath:['owner','key']});
          outbox.createIndex('owner','owner');
          for(const owner of ['alpha','beta'])outbox.put({owner,key:'original',clientMessageId:'original',
            sessionId:'10',type:1,content:'［文件］行程.txt',terminal:true,replyMessageId:'92',
            upload:{name:'行程.txt',lastModified:123,mime:'text/plain',bytes:new TextEncoder().encode(owner).buffer}});
        };
        req.onerror=()=>reject(req.error);
        req.onsuccess=()=>{req.result.close();resolve();};
      });
      const {messageStore:s}=await import('/storage.js');
      const [old]=await s.outgoing('alpha'),[other]=await s.outgoing('beta');
      const before=await s.pendingFile('alpha',old);
      const isolated=await (await s.pendingFile('beta',other)).text();
      const metadataOnly=Boolean(old.terminal && old.replyMessageId==='92' && !old.upload.bytes && !old.uploadFile && old.upload.size===5);
      await s.putOutgoing('alpha',{...old,uploadFile:before});
      const retried=await (await s.pendingFile('alpha',old)).text();
      await s.deleteOutgoing('alpha',old.key);
      const canceled=await s.pendingFile('alpha',old).then(()=>false,()=>true);
      const stale=await s.putOutgoing('alpha',{...old,uploadFile:before}).then(()=>false,()=>true);
      await s.putOutgoing('beta',{...other,type:4,content:'{}'});
      const cleaned=await s.pendingFile('beta',other).then(()=>false,()=>true);
      return {metadataOnly,isolated,retried,canceled,stale,cleaned,remaining:(await s.outgoing('alpha')).length};
    });
    assert.deepEqual(result,{metadataOnly:true,isolated:'beta',retried:'alpha',canceled:true,stale:true,cleaned:true,remaining:0});
    console.log('PASS',engine.name(),'IndexedDB v5 to v6, metadata-only queue, byte isolation, retry, successful upload and cancellation cleanup');
  }finally{await p.close();}
}

async function check(width,height){
  const mobile=width<=690;
  const p=await browser.newPage({viewport:{width,height},hasTouch:mobile});
  p.setDefaultTimeout(5500);
  const errors=[];
  p.on('pageerror',error=>errors.push(error.message));
  p.on('request',r=>{if(r.url().includes('/api/')||!r.url().startsWith(origin+'/') && !/^(blob|data):/.test(r.url()))errors.push('unexpected request');});
  p.on('websocket',()=>errors.push('unexpected socket'));
  const click=s=>p.locator(s).first().click();
  const back=async()=>{if(mobile)await click('#back');};
  const chat=async()=>{if(mobile)await p.locator('button.thread').filter({hasText:'大洋路周末计划'}).click();};
  const shot=async(label,force=false)=>{
    await p.mouse.move(0,0);
    const clips=await p.evaluate(()=>[...document.querySelectorAll('html,.workspace,.inbox,.chat,.chat-head,.composer,dialog[open],.comment-item,.comment-form,.library-item,.dialog-actions,.mention-choices,.entry-body,.entry-content')].filter(el=>{
      const rect=el.getBoundingClientRect();
      if(!rect.width)return false;
      return el.scrollWidth>el.clientWidth+2 && !el.matches('.entry-body,.entry-content') ||
          el.matches('dialog') && (rect.x<-1 || rect.y<-1 || rect.right>innerWidth+1 || rect.bottom>innerHeight+1);
    }).map(el=>[el.id||el.className,el.clientWidth,el.scrollWidth]));
    if(env.RELAYIM_SCREENSHOTS && (force || clips.length || [390,1440].includes(width))){
      await p.screenshot({path:env.RELAYIM_SCREENSHOTS+'/'+label+'-'+width+'.png',animations:'disabled'});
    }
    assert.deepEqual(clips,[],label+' '+width+' overflow '+JSON.stringify(clips));
  };
  try{
    await p.goto(origin+'/#demo');
    await p.locator('#messages .thread-link').waitFor();
    await shot('定版');
    await click('.thread-link');
    assert.equal(await p.locator('.comment-item').count(),2);
    await shot('照片评论');
    const draft='帮我留个位子';
    await p.fill('#comment-text',draft);
    await click('[aria-label=关闭评论]');await click('.thread-link');
    assert.equal(await p.inputValue('#comment-text'),draft);
    await p.fill('#comment-text','');
    await click('#comment-at');
    await shot('评论选人');
    await click('#comment-choices button');
    const mention=await p.inputValue('#comment-text');
    assert.ok(mention.startsWith('@陈知夏 '));
    await p.fill('#comment-text',mention+draft);await click('#comment-send');
    await p.locator('.comment-item').filter({hasText:draft}).waitFor();
    assert.equal(await p.locator('.comment-item').count(),3);
    await click('.comment-menu');await shot('消息菜单');
    await click('#action-edit');await p.fill('#compose-text','带上我吧！');
    await shot('编辑');await click('#compose-confirm');
    await p.locator('.comment-item').filter({hasText:'带上我吧！'}).waitFor();
    await click('.comment-menu');await click('#action-recall');
    await click('#compose-confirm');
    assert.equal(await p.locator('.comment-item').count(),2);
    await click('#discussion-root');
    await p.locator('#messages .located .poster').waitFor();
    await click('#mention-open');await shot('成员选择');
    await p.press('#draft','ArrowDown');await p.press('#draft','Enter');
    assert.equal(await p.inputValue('#draft'),'@周远 ');
    await p.fill('#draft','@周远 我们坐哪一班车？');
    await click('#send');
    await p.locator('article.mine .mentioned').waitFor();
    await click('article.mine .mentioned');await click('#action-save');
    await back();await click('#library-open');
    await p.fill('#library-query','哪一班');
    assert.equal(await p.locator('.library-link').count(),1);
    await shot('收藏');await click('.library-link');
    await p.locator('article.located .mentioned').waitFor();
    if(!await p.isVisible('#info'))await click('#info-toggle');
    await click('#info .board-link');await p.fill('#compose-text','周六早上八点半，南十字星站见。');
    await click('#compose-confirm');
    if(await p.isVisible('#info-close'))await click('#info-close');
    await p.locator('#announcement').waitFor();await shot('群公告');
    await click('#announcement');await click('#compose-remove');
    assert.ok(await p.isHidden('#announcement'));
    await click('article.mine .mentioned');await click('#action-reply');
    await p.setInputFiles('#attachment',{name:'最新路书.txt',mimeType:'text/plain',buffer:Buffer.from('附件操作')});
    const file=p.locator('#messages article.mine').filter({has:p.locator('.document')});
    await file.waitFor();await file.locator('.message-quote').waitFor();await shot('文件');
    if(mobile){
      const menu=await file.locator('.media-menu').boundingBox(),quote=await file.locator('.message-quote').boundingBox();
      assert.ok(menu.y>=quote.y+quote.height-1,'file actions overlap quote');
      await file.locator('.media-menu').tap();
    }
    else await file.locator('.document').click({button:'right'});
    await click('#action-comment');await p.fill('#comment-text','刚看完，谢谢！');
    await click('#comment-send');
    await click('[aria-label=关闭评论]');
    assert.equal(await file.locator('.thread-link').innerText().then(v=>v.includes('1 条评论')),true);
    await back();await click('#library-open');await click('[data-library=mentions]');
    await p.locator('.library-link').filter({hasText:'@我'}).click();
    await p.locator('.located .mentioned').waitFor();
    await back();await click('#settings');
    await click('[data-theme-choice=system]');await p.emulateMedia({colorScheme:'dark'});
    await p.locator('html[data-theme=dark]').waitFor();
    await click('[data-theme-choice=dark]');await p.emulateMedia({colorScheme:'light'});
    await p.selectOption('#wallpaper','dune');await shot('外观');
    await p.setInputFiles('#wallpaper-file',{name:'bad.png',mimeType:'image/png',buffer:Buffer.from('bad')});
    await p.locator('#wallpaper-status').filter({hasText:'无法读取'}).waitFor();
    await p.setInputFiles('#wallpaper-file',root+'/frontend/coast.jpg');
    await p.locator('.workspace[data-wallpaper=custom]').waitFor({state:'attached'});
    await click('[aria-label=关闭设置]');await chat();await shot('自定义背景');
    await p.reload();await p.locator('#login').waitFor();await shot('登录-深色');
    await click('#enter-demo');await chat();
    assert.equal(await p.getAttribute('html','data-theme'),'dark');
    assert.equal(await p.getAttribute('.workspace','data-wallpaper'),'custom');
    await back();await click('#settings');await click('#wallpaper-remove');
    assert.equal(await p.inputValue('#wallpaper'),'coast');
    await click('[aria-label=关闭设置]');await chat();await shot('深色');
    await click('.thread-link');await shot('深色评论');await click('[aria-label=关闭评论]');
    await back();await click('#social-open');await shot('深色通讯录');
    assert.deepEqual(errors,[]);
    console.log('PASS',engine.name(),width+'×'+height,'comments, edit/recall, @, favorites, bulletin, media controls, themes, local wallpaper and isolation');
  }catch(error){
    if(env.RELAYIM_SCREENSHOTS)await p.screenshot({path:env.RELAYIM_SCREENSHOTS+'/调试-'+width+'.png'});
    console.error(width,height,errors);throw error;
  }finally{await p.close();}
}
