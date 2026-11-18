// Notification read endpoints never enqueue chat ReadAck or Offline ACK.
export function notificationCenter({ api, account, applications, openConversation }) {
  const $ = id => document.getElementById(id), dialog = $('notifications');
  let generation = 0, page = 1, rows = [], busy = false, countsRequest;
  const seenHints=new Set();
  const root = owner => '/api/offline/notification/' + owner.userId;
  const node = (tag, text) => { const el = document.createElement(tag); if (text !== undefined) el.textContent = text; return el; };
  const button = (text, action) => { const el = node('button', text); el.type = 'button'; el.onclick = action; return el; };
  async function counts(force = false) {
    const owner = account(); if (!owner) { $('notification-badge').hidden = true; return; }
    if (countsRequest?.owner === owner) {
      if(force)countsRequest.again=true;
      return countsRequest.promise;
    }
    const request = { owner }; countsRequest = request;
    request.promise = (async () => {
      const results = await Promise.allSettled([api(root(owner) + '/unread/count', undefined, owner.token), api('/api/contact/' + owner.userId + '/applyCount', undefined, owner.token)]);
      if (account() !== owner) return;
      const [notifications, requests] = results.map(result => result.status === 'fulfilled' ? Number(result.value) || 0 : undefined);
      // Do not paint failed count requests as a truthful zero.
      const total = (notifications || 0) + (requests || 0), badge = $('notification-badge');
      badge.hidden = !total && results.every(result => result.status === 'fulfilled'); badge.textContent = total ? String(total) : '!';
      $('notification-applications').textContent = '好友申请' + (requests === undefined ? '（暂不可用）' : '（' + requests + '）');
    })().finally(() => {
      if (countsRequest !== request) return;
      countsRequest = undefined;
      if(request.again && account()===owner)counts();
    });
    return request.promise;
  }
  async function show(more = false) {
    const owner = account(); if (!owner || busy) return;
    const version = ++generation, next = more ? page + 1 : 1;
    if (!dialog.open) dialog.showModal();
    $('notification-live').hidden=true;
    const operation = {}; $('notification-notice').textContent = '正在加载…'; busy = operation;
    try {
      const data = await api(root(owner) + '/unread?pageNum=' + next + '&pageSize=50', undefined, owner.token);
      if (account() !== owner || generation !== version || !dialog.open) return;
      const unique = new Map((more ? rows : []).map(row => [String(row.notificationId), row]));
      for (const row of data) unique.set(String(row.notificationId), row);
      rows = [...unique.values()]; page = next; $('notification-more').hidden = data.length < 50;
      const body = $('notification-list'); body.replaceChildren();
      for (const row of rows) {
        const box = node('div'), label = node('label'), check = node('input'); box.className = 'social-row'; check.type = 'checkbox'; check.value = String(row.notificationId); check.setAttribute('aria-label', '选择通知 ' + row.notificationId);
        const title = row.type === 1 ? '好友申请已通过' : '系统通知'; label.append(check, document.createTextNode(title));
        const text = node('div'); text.append(label, node('small', row.createdTime));
        const actions = [button('标记已读', () => mark('/read/' + row.notificationId))];
        if (row.content?.sessionId) actions.unshift(button('打开相关会话', async () => {
          try { await openConversation(String(row.content.sessionId), owner); if (account() === owner && dialog.open) dialog.close(); }
          catch (error) { if (account() === owner && dialog.open) $('notification-notice').textContent = error.message; }
        }));
        box.append(text, ...actions); body.append(box);
      }
      if (!rows.length) body.append(node('p', '暂无未读系统通知'));
      $('notification-notice').textContent = ''; await counts();
    } catch (error) { if (account() === owner && generation === version) $('notification-notice').textContent = error.message; }
    finally { if (busy === operation) busy = false; }
  }
  async function mark(path, data) {
    const owner = account(), version = generation; if (!owner || busy) return;
    const operation = {}; busy = operation; $('notification-notice').textContent = '正在保存…';
    try {
      await api(root(owner) + path, data ?? {}, owner.token);
      if (account() !== owner || generation !== version || !dialog.open) return;
      busy = false; await show();
    } catch (error) { if (account() === owner && generation === version) $('notification-notice').textContent = error.message; }
    finally { if (busy === operation) busy = false; }
  }
  $('notifications-close').onclick = () => dialog.close();
  $('notification-live').onclick = () => show();
  $('notification-refresh').onclick = () => show(); $('notification-more').onclick = () => show(true);
  $('notification-applications').onclick = () => { dialog.close(); applications(); };
  $('notification-all').onclick = () => { if (confirm('将当前账号所有系统通知标记已读？好友申请和聊天未读不受影响。')) mark('/read/all'); };
  $('notification-batch').onclick = () => {
    const ids = [...$('notification-list').querySelectorAll('input:checked')].map(el => el.value);
    if (!ids.length) { $('notification-notice').textContent = '请先选择通知'; return; }
    mark('/read/batch', { notificationIds: ids });
  };
  dialog.addEventListener('close', () => { generation++; busy=false; rows = []; $('notification-list').replaceChildren(); });
  const timer = setInterval(() => { if (!document.hidden && account()) counts(); }, 30000);
  window.addEventListener('pagehide', () => clearInterval(timer), { once: true });
  document.addEventListener('visibilitychange', () => { if (!document.hidden) counts(); });
  function remind(notificationId){
    if(!account() || seenHints.has(notificationId))return;
    seenHints.add(notificationId);
    if(seenHints.size>200)seenHints.delete(seenHints.values().next().value);
    $('notification-live').hidden=false;
    counts(true);
  }
  return { show, counts, remind, close: () => { if (dialog.open) dialog.close(); seenHints.clear(); $('notification-live').hidden=$('notification-badge').hidden=true; } };
}
