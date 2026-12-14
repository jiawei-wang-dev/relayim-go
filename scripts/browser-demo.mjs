import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import net from 'node:net';

const { chromium } = await import(process.env.RELAYIM_PLAYWRIGHT_MODULE || 'playwright');
const listener = net.createServer().listen(0, '127.0.0.1');
await once(listener,'listening');
const port = listener.address().port;
await new Promise(resolve => listener.close(resolve));
const origin = 'http://127.0.0.1:' + port;
const server = spawn(process.execPath,['frontend/server.mjs'], {
  env: {...process.env, RELAYIM_FRONTEND_PORT:String(port)},
});
let browser;
try {
  await once(server.stdout,'data');
  browser = await chromium.launch({executablePath:process.env.RELAYIM_CHROME_PATH || undefined});
  for (const [width,height] of [[1440,900],[1024,768],[390,844],[320,640]]) {
    const page = await browser.newPage({viewport:{width,height}});
    page.setDefaultTimeout(4000);
    const errors = [];
    page.on('pageerror',error => errors.push(error.message));
    page.on('request',req => { if(req.url().includes('/api/')) errors.push(req.url()); });
    const click = selector => page.locator(selector).click();
    const reply = async text => {
      await page.fill('#peer-input',text);
      await click('#peer-form button');
    };
    const checkWidth = async () => assert.deepEqual(await page.evaluate(() =>
      [...document.querySelectorAll('html,.chat,.chat-head,.transcript,.inbox,.tabs,#peer,.composer')]
        .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className || el.id || el.tagName)), []);
    await page.goto(origin);
    await checkWidth();
    await click('#enter-demo');
    await checkWidth();
    if (width < 691) await page.locator('.thread').first().click();
    await checkWidth();
    await click('.poster');
    await click('#next-photo');
    assert.equal(await page.innerText('#photo-counter'),'2 / 3');
    await click('#poster-view [aria-label=关闭大图]');
    await click('#messages .document');
    await page.locator('#file-text').filter({hasText:'灯塔'}).waitFor();
    const download=page.waitForEvent('download');
    await click('#download-file');
    assert.equal((await download).suggestedFilename(),'大洋路周末行程.txt');
    await click('#file-view [aria-label=关闭文件]');
    await page.fill('#draft','四点见！');
    await click('#send');
    await page.locator('#messages .receipt--sent').waitFor();
    await page.locator('#messages .receipt--delivered').waitFor();
    await click('#messages .receipt--delivered');
    assert.match(await page.innerText('#delivery-body'),/已送达/);
    await click('#delivery button');
    await click('#peer-toggle');
    await checkWidth();
    await page.locator('#peer-log').getByText('四点见！').waitFor();
    await click('#demo-read');
    assert.equal(await page.locator('.receipt--delivered').count(),0);
    await reply('好呀');
    await page.locator('#messages').getByText('好呀').waitFor();
    await click('#demo-offline');
    assert.ok(await page.isDisabled('#send'));
    await reply('带上相机');
    await reply('还有三脚架');
    assert.ok(!(await page.innerText('#messages')).includes('带上相机'));
    await click('#demo-offline');
    assert.equal(await page.locator('#messages .recovered').count(),2);
    if (process.env.RELAYIM_SCREENSHOTS) await page.screenshot({path:process.env.RELAYIM_SCREENSHOTS+'/双端'+width+'.png'});
    await click('#peer-close');
    await page.locator('#messages .recovered').first().click();
    assert.match(await page.innerText('#delivery-body'),/离线补回/);
    await click('#delivery button');
    await click('#message-search');
    await page.fill('[name=query]','相机');
    await click('#message-search-form button');
    assert.equal(await page.locator('.search-result').count(),2);
    await page.locator('.search-result').filter({hasText:'带上相机'}).click();
    assert.ok(!(await page.isVisible('#search-dialog')));
    await page.setInputFiles('#attachment',{name:'备忘.txt',mimeType:'text/plain',buffer:Buffer.from('本地附件')});
    await page.locator('#messages .document').filter({hasText:'备忘.txt'}).click();
    assert.equal(await page.innerText('#file-name'),'备忘.txt');
    await click('#file-view [aria-label=关闭文件]');
    if(!await page.isVisible('#info'))await click('#info-toggle');
    assert.equal(await page.locator('#info .document').count(),2);
    await page.locator('#info .person').first().click();
    await click('#profile-body .primary');
    assert.equal(await page.innerText('#chat-title'),'陈知夏');
    await checkWidth();
    if(width<691)await click('#back');
    await click('#settings');
    await page.selectOption('#type-size','17');
    await click('#show-preview');
    await click('#options [aria-label=关闭设置]');
    assert.equal(await page.locator('.thread small').first().innerText(),'消息预览已隐藏');
    await click('#notifications-open');
    await page.getByRole('button',{name:'标记已读'}).first().click();
    await checkWidth();
    await click('#notifications-close');
    await click('#social-open');
    await page.fill('.directory-head input','周远');
    assert.equal(await page.locator('#social .demo-panel-row').count(),1);
    await click('#social .demo-panel-row button.secondary');
    assert.equal(await page.innerText('#chat-title'),'周远');
    await page.reload();
    await page.locator('#login').waitFor();
    assert.deepEqual(errors,[]);
    console.log('PASS demo',width,height);
    await page.close();
  }
  for (const [width,height] of [[319,726],[1280,720]]) await exerciseTimeline(browser,origin,width,height);
} finally {
  await browser?.close();
  server.kill();
}

// Run direct-entry scenarios with real browser touch events on a narrow phone
// and mouse/keyboard controls on a laptop. No real chat service is contacted.
async function exerciseTimeline(browser, origin, width, height) {
  const mobile = width < 691;
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: mobile });
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  page.on('request', request => {
    if (request.url().includes('/api/') || !request.url().startsWith(origin + '/')) errors.push(request.url());
  });
  page.on('websocket', ws => errors.push(ws.url()));
  // Keep this test independent of the developer's OS clipboard.
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true, value: { writeText: async value => { window.copiedByTest = value; } },
    });
  });
  const click = selector => page.locator(selector).first().click();
  const atBottom = async () => page.waitForFunction(() => {
    const el = document.querySelector('.transcript');
    return el.scrollHeight - el.scrollTop - el.clientHeight < 2;
  });
  const swipe = async (selector, dx, dy = 0) => {
    const el = page.locator(selector).first();
    await el.scrollIntoViewIfNeeded();
    const box = await el.boundingBox();
    const session = await page.context().newCDPSession(page);
    try {
      const x = box.x + box.width * (dx > 0 ? 0.35 : 0.65);
      const y = box.y + box.height / 2;
      for (let i = 0; i <= 6; i++) {
        await session.send('Input.dispatchTouchEvent', {
          type: i ? 'touchMove' : 'touchStart',
          touchPoints: [{ x: x + dx * i / 6, y: y + dy * i / 6 }],
        });
      }
      await session.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    } finally { await session.detach(); }
  };
  try {
    await page.goto(origin + '/#demo');
    const source = page.locator('#messages article').first();
    await source.waitFor();
    const original = await source.locator('.message-text').innerText();
    const count = await page.locator('#messages article').count();
    assert.equal(await page.locator('#messages [data-message-id]').count(), 0);
    assert.equal(await page.locator('#messages [data-preview-id]').count(), count);
    assert.ok(await page.locator('#chat-avatar').isVisible());
    assert.ok(await page.locator('.date').first().evaluate(el =>
      el.getBoundingClientRect().top >= document.querySelector('.transcript').getBoundingClientRect().top));

    if (!mobile) {
      await page.fill('#draft', '切换宽度时保留当前对话');
      for (const [w,h] of [[319,726],[768,920],[390,844],[width,height]]) {
        await page.setViewportSize({width:w,height:h});
        await page.locator('#draft').waitFor();
        assert.equal(await page.inputValue('#draft'), '切换宽度时保留当前对话');
        assert.equal(await page.innerText('#chat-title'), '大洋路周末计划');
        await source.locator('.bubble').hover();
        const opacity = await source.locator('.entry-tools').evaluate(async el => {
          await Promise.all(el.getAnimations().map(animation => animation.finished));
          return getComputedStyle(el).opacity;
        });
        assert.equal(opacity, w < 691 ? '0' : '1');
        await page.mouse.move(0, 0);
      }
      await page.fill('#draft', '');
    }

    if (mobile) {
      await click('.poster');
      await swipe('#photo-stage', -82);
      assert.equal(await page.innerText('#photo-counter'), '2 / 3');
      await swipe('#photo-stage', 82);
      assert.equal(await page.innerText('#photo-counter'), '1 / 3');
      await click('#poster-view [aria-label=关闭大图]');
      await swipe('#messages .message-text', 17, 50);
      assert.equal(await page.isVisible('#reply-preview'), false);
      await swipe('#messages .message-text', 74);
      assert.equal(await page.innerText('#reply-text'), original);
      await click('#cancel-reply');
    }
    await click('#message-search');
    await page.fill('[name=query]', '灯塔');
    assert.equal(await page.locator('#search-results mark').count(), 2);
    await click('[data-kind=photos]');
    assert.equal(await page.locator('#search-results .search-result').count(), 1);
    assert.equal(await page.locator('#search-results .coast').getAttribute('data-photo'), '3');
    await click('[data-kind=file]');
    assert.equal(await page.locator('#search-results .search-result').count(), 1);
    await click('#search-results button');
    await page.locator('#messages .located .document').waitFor();

    await click('.response');
    assert.equal(await page.innerText('.response b'), '3');
    await click('.response');
    assert.equal(await page.innerText('.response b'), '2');
    if (mobile) await source.locator('.bubble').tap();
    else await source.locator('.bubble').click({ button: 'right' });
    await click('#reaction-palette [aria-label="回应 👍"]');
    assert.equal(await source.locator('.response').getAttribute('aria-pressed'), 'true');
    await click('#messages .message-text');
    await click('#action-copy');
    await page.waitForFunction(text => window.copiedByTest === text, original);
    await page.locator('#message-options').waitFor({state:'hidden'});
    assert.equal(await page.innerText('#copy-status'), '已复制');
    await click('#messages .message-text');
    await click('#action-reply');
    assert.equal(await page.innerText('#reply-text'), original);
    const text = '先去听海浪。\n然后去灯塔。\n' + '长消息'.repeat(30);
    await page.fill('#draft', text);
    await atBottom();
    await click('#send');
    await page.locator('.receipt--delivered').waitFor();
    const quote = page.locator('#messages .message-quote');
    assert.equal(await quote.locator('span').innerText(), original);
    await quote.click();
    await source.locator('.bubble').waitFor();
    await page.locator('article.located').first().waitFor();
    assert.equal(await page.locator('article.located .message-text').first().innerText(), original);
    await page.locator('.transcript').evaluate(el => { el.scrollTop = el.scrollHeight; });

    await click('#peer-toggle');
    assert.equal(await page.locator('#peer-log .peer-quote').innerText(), original);
    assert.match(await page.innerText('#peer-log'), /👍 1/);
    if (mobile) {
      const main = await page.locator('.transcript').boundingBox();
      const peer = await page.locator('#peer').boundingBox();
      assert.ok(main.height > 150 && main.y + main.height <= peer.y + 1 && peer.y + peer.height <= height + 1);
    }
    await page.fill('#peer-input', '我现在正在回复你');
    assert.match(await page.innerText('#chat-subtitle'), /正在输入/);
    await click('#peer-form button');
    assert.doesNotMatch(await page.innerText('#chat-subtitle'), /正在输入/);
    await page.locator('.transcript').evaluate(el => { el.scrollTop = 0; });
    await page.fill('#peer-input', '这条消息不应该打断阅读');
    await click('#peer-form button');
    assert.equal(await page.locator('.transcript').evaluate(el => el.scrollTop), 0);
    await click('#new-messages');
    await atBottom();
    await click('#peer-close');
    assert.equal(await page.locator('#messages article.joined:last-child').count(), 1);
    assert.equal(await page.locator('#messages article.joined:last-child .avatar').count(), 0);

    // Send and disconnect in one browser turn, before the simulated delivery.
    const delayed = '送达回执晚于断线';
    await page.fill('#draft', delayed);
    await page.evaluate(() => {
      document.querySelector('#composer').requestSubmit();
      document.querySelector('#peer-toggle').click();
      document.querySelector('#demo-offline').click();
    });
    await page.locator('#peer-log').getByText(delayed).waitFor();
    const last = page.locator('#messages article').last();
    assert.ok(await last.locator('.receipt--sent').isVisible());
    assert.ok(await page.isDisabled('#demo-read'));
    await click('#demo-offline');
    assert.match(await page.innerText('#demo-state'), /1 条送达回执/);
    assert.ok(await last.locator('.receipt--delivered').isVisible());
    await click('#demo-read');
    assert.ok(await last.locator('.receipt--read').isVisible());
    await click('#peer-close');

    await page.fill('#draft', '请保留我这条未发草稿');
    if (mobile) await click('#back');
    await click('#settings');
    await page.selectOption('#wallpaper', 'plain');
    await click('#options [aria-label=关闭设置]');
    await page.locator('.thread').filter({hasText:'陈知夏'}).filter({hasNotText:'大洋路'}).first().click();
    assert.equal(await page.inputValue('#draft'), '');
    if (mobile) await click('#back');
    await page.locator('.thread').filter({hasText:'大洋路周末计划'}).click();
    assert.equal(await page.inputValue('#draft'), '请保留我这条未发草稿');
    await page.reload();
    await click('#enter-demo');
    if (mobile) await click('.thread');
    assert.equal(await page.locator('.workspace').getAttribute('data-wallpaper'), 'plain');
    assert.equal(await page.inputValue('#draft'), '');
    assert.equal(await page.locator('#messages article').count(), count);
    assert.deepEqual(errors, []);
    console.log('PASS timeline', width, height, 'media, search, reply, reactions, scroll, grouping and isolation');
  } finally { await page.close(); }
}
