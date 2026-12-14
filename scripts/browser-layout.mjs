// Local, self-contained viewport regression. Use RELAYIM_LAYOUT_ENGINE=webkit
// with the Playwright WebKit browser installed to exercise the second engine.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import net from 'node:net';

const { chromium, webkit } = await import(process.env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
const engine = process.env.RELAYIM_LAYOUT_ENGINE || 'chromium';
assert.ok(['chromium', 'webkit'].includes(engine));
const sizes = [
  [319,726], [320,568], [360,800], [375,667], [390,844], [430,932],
  [640,360], [690,820], [691,780], [768,920], [820,1180], [844,390],
  [960,640], [1023,800], [1024,768], [1180,820], [1269,800], [1270,800],
  [1280,720], [1366,768], [1440,900], [1920,1080],
];

function measure(step) {
  const $ = selector => document.querySelector(selector);
  const errors = new Set();
  const containers = [
    'html', '.workspace', '.auth-page', '#credentials', '.chat', '.chat-head', '.chat-actions',
    '.transcript', '.inbox', '.inbox-title', '.tabs', '#peer', '#info', '.composer', '.compose-box',
    '#threads', '#info-content', '#messages', '#peer-log', '#reply-preview', '.feature-page',
    '.feature-head', '.demo-panel-row', '.bubble:not(.sticker)', '.member-strip', '#demo-tools',
    'dialog[open]', '#search-results', '.search-result', '.directory-head',
  ];
  for (const el of document.querySelectorAll(containers.join(','))) {
    if (el.clientWidth && el.scrollWidth > el.clientWidth + 2) errors.add('horizontal overflow in ' + (el.id || el.className || el.tagName));
  }
  for (const el of document.querySelectorAll('.rail,.workspace')) {
    if (el.clientHeight && el.scrollHeight > el.clientHeight + 2) errors.add('vertical overflow in ' + el.className);
  }
  const controls = '.rail button,.chat-head button,#send,#peer-close,#peer-input,#demo-offline,#demo-read,#info-close';
  for (const el of document.querySelectorAll(controls)) {
    const r = el.getBoundingClientRect();
    if (!r.width || !r.height) continue;
    if (r.right > innerWidth+1 || r.left < -1 || r.bottom > innerHeight+1 || r.top < -1) errors.add(el.id + ' outside viewport');
    if (el.closest('.rail') && r.height < 28) errors.add(el.id + ' too short');
  }
  const transcript = $('.transcript').getBoundingClientRect();
  if (innerWidth > 690 && transcript.width) {
    // Hover actions float beside the bubble. Their bounds must stay in the transcript.
    for (const el of document.querySelectorAll('.entry-tools button')) {
      const r = el.getBoundingClientRect();
      if (r.left < transcript.left - 1 || r.right > transcript.right + 1) errors.add('hover action clipped');
    }
  }
  if (step === 'peer') {
    const peer = $('#peer').getBoundingClientRect();
    if ((innerWidth > 690 || innerHeight >= 510) && transcript.right > peer.left+1 && transcript.bottom > peer.top+1) {
      errors.add('peer panel covers the main conversation');
    }
    if ($('#peer-log').clientHeight < 30) errors.add('peer log too short');
  }
  if (step === 'group') {
    if ($('#chat-title').scrollWidth > $('#chat-title').clientWidth + 1) errors.add('clipped demo title');
    if ($('#draft').clientWidth < 80) errors.add('draft too narrow');
    if (transcript.top < $('.chat-head').getBoundingClientRect().bottom - 1) errors.add('header overlaps transcript');
    for (const el of document.querySelectorAll('.chat-head button:not([hidden]),#send')) {
      const r = el.getBoundingClientRect();
      if (!r.width) continue;
      if (!el.contains(document.elementFromPoint(r.x+r.width/2, r.y+r.height/2))) errors.add(el.id + ' covered');
    }
  }
  return [...errors];
}

async function inspect(browser, origin, [width,height]) {
  const mobile = width < 691;
  const page = await browser.newPage({viewport:{width,height}, hasTouch:width<800, isMobile:mobile});
  page.setDefaultTimeout(6000);
  const errors = [];
  const click = selector => page.locator(selector).first().click();
  const check = async step => {
    for (const error of await page.evaluate(measure, step)) errors.push(step + ' ' + error);
  };
  page.on('pageerror', e => errors.push(e.message));
  page.on('request', r => { if (r.url().includes('/api/') || !r.url().startsWith(origin + '/')) errors.push(r.url()); });
  page.on('websocket', ws => errors.push(ws.url()));
  try {
    await page.goto(origin);
    await check('login');
    await page.selectOption('#auth-mode','register');
    await check('register');
    await click('#enter-demo');
    await check('list');
    if (mobile) await click('.thread');
    await check('group');
    await click('#message-search');
    await check('search');
    await click('#search-close');
    await click('#peer-toggle');
    await check('peer');
    await click('#peer-close');
    if (!await page.isVisible('#info')) await click('#info-toggle');
    await check('info');
    await click('#info-close');

    await page.fill('#draft','TextWithoutBreaks'.repeat(22) + ' 傍晚的照片发我一份');
    await click('#send');
    await page.locator('#messages .entry.mine').last().locator('.message-text').click();
    await click('#action-reply');
    await check('quote');
    await page.fill('#draft','好啊！');
    await click('#send');
    await page.locator('#messages .message-quote').waitFor();
    await page.setInputFiles('#attachment', {
      name:'沿海自驾风景最美的一条路线'.repeat(5)+'.txt', mimeType:'text/plain', buffer:Buffer.from('本地测试'),
    });
    await check('attachment');
    await click('#peer-toggle');
    await check('peer-long');
    await click('#peer-close');

    if (mobile) await click('#back');
    await click('#social-open');
    await check('contacts');
    await click('#notifications-open');
    await check('notices');
    await click('#pending-open');
    await check('pending');
    await click('#settings');
    await page.selectOption('#type-size','19');
    await check('options');
    await click('#options button');
    await click('#home');
    if (mobile) await click('.thread');
    await check('large-type');
    assert.deepEqual(errors, [], width+'×'+height+' '+errors.join(', '));
    console.log('PASS',engine,width+'×'+height);
  } finally { await page.close(); }
}

const listener = net.createServer().listen(0,'127.0.0.1');
await once(listener,'listening');
const port = listener.address().port;
await new Promise(resolve => listener.close(resolve));
const server = spawn(process.execPath,['frontend/server.mjs'],{
  env:{...process.env,RELAYIM_FRONTEND_PORT:String(port)},
});
let browser;
try {
  await once(server.stdout,'data');
  browser = engine === 'webkit' ? await webkit.launch() : await chromium.launch({executablePath:process.env.RELAYIM_CHROME_PATH || undefined});
  const parallel = engine === 'webkit' ? 2 : 3;
  for (let i=0; i<sizes.length; i+=parallel) {
    await Promise.all(sizes.slice(i,i+parallel).map(size => inspect(browser, 'http://127.0.0.1:'+port, size)));
  }
} finally {
  await browser?.close();
  server.kill();
}
