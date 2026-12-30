import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fileReference, fileOrdinals, comparePosition, applyReadCursor, readableBubble, latestVisibleIncoming, persistAndAcknowledge, restoreOwnRead, updateUnread } from './message-state.js';
import { commitBatch } from './storage.js';

test('restore own reading independently of sync, loaded pages and live duplicates', () => {
  const time = '2026-11-16T00:00:00.124Z';
  const t = { messages: [], localCursor: '120' };
  const summary = { lastReadMessageId: '100', lastReadMessageCreatedTime: time, unreadMessageCount: 20,
    LastMessageID: '120', CreatedTime: time, Unread: 0 };
  restoreOwnRead(t, summary);
  assert.equal(t.unread, 20);
  assert.equal(t.confirmedRead.messageId, '100');
  assert.equal(t.localCursor, '120');
  restoreOwnRead(t, { ...summary, LastMessageID: '110', unreadMessageCount: 10 });
  assert.equal(t.unread, 20); // Older summary at the same read position.
  t.messages.push({ messageId: '115', createdTime: time, mine: false }, { messageId: '121', createdTime: time, mine: false }, { messageId: '122', createdTime: time, mine: true });
  updateUnread(t);
  assert.equal(t.unread, 21); // History row already included in server count.
  t.confirmedRead = { messageId: '121', createdTime: time };
  updateUnread(t);
  assert.equal(t.unread, 0);
  restoreOwnRead(t, summary); // Delayed HTTP response must not roll back.
  assert.equal(t.confirmedRead.messageId, '121');
  assert.equal(t.unread, 0);
  const otherUser = { messages: [] };
  restoreOwnRead(otherUser, { ...summary, lastReadMessageId: '0', lastReadMessageCreatedTime: null, unreadMessageCount: 25 });
  assert.equal(otherUser.unread, 25);
  assert.equal(otherUser.confirmedRead, undefined);
});

test('timestamp precision and same-millisecond IDs preserve History order', () => {
  const rows = [
    { createdTime: '2026-11-16T00:00:00.001Z', messageId: '9' },
    { createdTime: '2026-11-16T00:00:00Z', messageId: '726913028331520002' },
    { createdTime: '2026-11-16T00:00:00.000Z', messageId: '726913028331520001' },
  ];
  assert.deepEqual(rows.sort(comparePosition).map((m) => m.messageId), ['726913028331520001', '726913028331520002', '9']);
});

test('a peer cursor targeting an inbound message reads all preceding outbound messages', () => {
  const rows = [100, 110, 120, 130].map((n) => ({ messageId: String(n), createdTime: '2026-11-16T00:00:00Z', mine: n !== 120 }));
  applyReadCursor(rows, rows[2]);
  assert.equal(rows[0].status, '已读');
  assert.equal(rows[1].status, '已读');
  assert.equal(rows[2].status, undefined);
  assert.equal(rows[3].status, undefined);
});

test('only visible received rows contribute to a read position', () => {
  const rows = [100, 110, 120].map((n) => ({ messageId: String(n), createdTime: '2026-11-16T00:00:00Z', mine: n === 120 }));
  assert.equal(latestVisibleIncoming(rows, new Set(['110', '120'])).messageId, '110');
  assert.equal(latestVisibleIncoming(rows, new Set()), undefined);
});

test('failed local persistence cannot submit Offline ACK', async () => {
  let acknowledged = false;
  await assert.rejects(persistAndAcknowledge({ save: async () => { throw new Error('quota'); } }, '1', '2',
    [{ messageId: '120' }], async () => { acknowledged = true; }), /quota/);
  assert.equal(acknowledged, false);
});

test('lost ACK response replays a committed page idempotently and accepts a smaller late ID', async () => {
  const persisted = new Map(), order = [];
  const store = { save: async (_, __, rows, cursor) => {
    for (const row of rows) persisted.set(row.messageId, row);
    persisted.set('cursor', cursor);
    order.push('commit');
  } };
  const rows = [{ messageId: '120' }, { messageId: '100' }];
  await assert.rejects(persistAndAcknowledge(store, '1', '2', rows, async () => { throw new Error('response lost'); }));
  await persistAndAcknowledge(store, '1', '2', rows, async (cursor) => {
    assert.equal(cursor, '100');
    assert.equal(persisted.size, 3);
    order.push('ack');
  });
  assert.deepEqual(order, ['commit', 'commit', 'ack']);
});

test('IndexedDB adapter resolves only after transaction completion and reports abort', async () => {
  const transactions = [];
  const db = { transaction: () => {
    const writes = [];
    const tx = { writes, objectStore: (name) => ({ get:()=>({set onsuccess(done){done();}}), put: (value) => writes.push([name, value]) }), abort() { this.onabort(); } };
    transactions.push(tx);
    return tx;
  } };
  let complete = false;
  const commit = commitBatch(db, '1', '2', [{ messageId: '120' }], '120').then(() => { complete = true; });
  await Promise.resolve();
  assert.equal(complete, false);
  assert.equal(transactions[0].writes.length, 2);
  transactions[0].oncomplete();
  await commit;
  const failed = commitBatch(db, '1', '2', [{ messageId: '100' }], '100');
  transactions[1].onabort();
  await assert.rejects(failed, /本地消息保存失败/);
});

test('offline direct receipt candidates exclude own, duplicate, foreign, invalid and group rows', async () => {
  const { offlineDeliveries } = await import('./message-state.js');
  const direct = {kind:0, key:'2001', peer:'1001'};
  const r={sessionId:'2001',sessionType:0,senderId:'1001',messageId:'726913028331520199'};
  const rows=[r, r, {...r,messageId:0}, {...r,senderId:1002,messageId:11},
    {...r,sessionType:1,messageId:12}, {...r,sessionId:2002,messageId:13},
    {...r,senderId:1003,messageId:14}, {...r,messageId:15}];
  assert.deepEqual(offlineDeliveries(direct,'1002',rows),[r.messageId,'15']);
  assert.deepEqual(offlineDeliveries({...direct,kind:1},'1002',rows),[]);
  assert.deepEqual(offlineDeliveries({...direct,peer:undefined},'1001',rows),[]);
});

test('same name and size keep distinct labels even with identical timestamps, history overlap and reversed input',()=>{
  const make=id=>({messageId:id,createdTime:'2026-12-26T01:01:01Z',file:{name:'行程.txt',size:52}});
  const items=[make('10'),make('9'),make('10'),{...make('13'),recalled:true}];
  const other={...make('8'),file:{name:'清单.txt',size:52}};
  const key=m=>m.messageId;
  assert.deepEqual([...fileOrdinals([...items,other],key)],[['9',1],['10',2]]);
  assert.deepEqual(items.map(key),['10','9','10','13']);
  assert.equal(fileOrdinals([...items,{messageId:'9',recalled:true}],key).size,0);
  const first=make(),second=make();
  const pending=fileOrdinals([first,second],key);
  assert.equal(pending.get(first),1);
  assert.equal(pending.get(second),2);
});

test('read position skips clipped edges and permits a message taller than the viewport',()=>{
  const pane={top:60,bottom:460};
  assert.equal(readableBubble({top:452,bottom:490},pane),false);
  assert.equal(readableBubble({top:40,bottom:78},pane),false);
  assert.equal(readableBubble({top:422,bottom:460},pane),true);
  assert.equal(readableBubble({top:112,bottom:490},pane),false);
  assert.equal(readableBubble({top:90,bottom:990},pane),true);
  assert.equal(readableBubble({top:350,bottom:990},pane),false);
  assert.equal(readableBubble({top:0,bottom:0},{top:0,bottom:0}),false);
});

test('references distinguish duplicate files without changing names or wire content',()=>{
  const older={messageId:'726913028331620001',createdTime:'2026-12-26T04:31:01Z',file:{name:'行程.txt'},content:'［文件］行程.txt'};
  const later={...older,messageId:'726913028331620004'};
  const key=m=>m.messageId;
  const order=fileOrdinals([later,older],key);
  assert.equal(fileReference(later,order.get(key(later))),'第 2 份 · 行程.txt');
  assert.equal(fileReference(older,order.get(key(older))),'第 1 份 · 行程.txt');
  assert.equal(fileReference(later),'［文件］行程.txt');
  assert.equal(fileReference({...later,recalled:true,content:'消息已撤回'},2),'消息已撤回');
  assert.equal(fileReference({content:'明天见'},2),'明天见');
  assert.equal(later.content,'［文件］行程.txt');
  assert.equal(later.file.name,'行程.txt');
});
