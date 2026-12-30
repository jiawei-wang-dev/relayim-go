import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ReceiptQueue } from './receipt-queue.js';

const createdTime = '2026-11-16T00:00:00Z';
function fixture(owner = '1', persisted = new Map()) {
  let time = 0;
  const sent = [], errors = [];
  const store = {
    putReceipt: async (owner, row) => persisted.set(owner + '/' + row.key, structuredClone(row)),
    deleteReceipt: async (owner, key) => persisted.delete(owner + '/' + key),
    pendingReceipts: async (owner) => [...persisted].filter(([key]) => key.startsWith(owner + '/')).map(([, row]) => row),
  };
  const queue = new ReceiptQueue({ owner, store, now: () => time, interval: 0,
    send: (frame) => { sent.push(frame); return true; }, onError: (error) => errors.push(error.message) });
  return { queue, sent, errors, store, persisted, time: (value) => { time = value; } };
}

test('ACK publish failure and missing business result retry the same identity with backoff', async () => {
  const f = fixture();
  await f.queue.enqueue('read_ack', '2', '100', createdTime);
  f.time(500); await f.queue.tick();
  await f.queue.handle({ type: 'read_ack_ack', sessionId: '2', messageId: '100', success: false, code: 'PUBLISH_FAILED' });
  f.time(1000); await f.queue.tick(); assert.equal(f.sent.length, 1);
  f.time(5000); await f.queue.tick(); assert.equal(f.sent.length, 2);
  await f.queue.handle({ type: 'read_ack_ack', sessionId: '2', messageId: '100', success: true });
  assert.equal(f.persisted.size, 1);
  f.time(10000); await f.queue.tick(); assert.equal(f.sent.length, 3);
  assert.deepEqual(f.sent[0], f.sent[2]);
  await f.queue.handle({ type: 'read_ack_result', sessionId: '2', messageId: '100', success: true });
  f.time(60000); await f.queue.tick(); assert.equal(f.sent.length, 3);
  assert.equal(f.persisted.size, 0);
});

test('read positions coalesce monotonically and delayed results cannot remove newer work', async () => {
  const f = fixture();
  await f.queue.enqueue('read_ack', '2', '100', createdTime);
  await f.queue.enqueue('read_ack', '2', '120', createdTime);
  await f.queue.enqueue('read_ack', '2', '110', createdTime);
  assert.equal(f.persisted.size, 1);
  await f.queue.handle({ type: 'read_ack_result', sessionId: '2', messageId: '100', success: true });
  f.time(500); await f.queue.tick();
  assert.equal(f.sent[0].messageId, '120');
  assert.equal(f.persisted.size, 1);
});

test('receipt queue restores after reload, isolates accounts, and terminates permanent errors', async () => {
  const f = fixture();
  await f.queue.enqueue('deliver_ack', '2', '100', createdTime);
  f.queue.close();
  const other = fixture('9', f.persisted); await other.queue.restore(); await other.queue.tick();
  assert.equal(other.sent.length, 0);
  const restored = fixture('1', f.persisted); await restored.queue.restore(); await restored.queue.tick();
  assert.equal(restored.sent[0].messageId, '100');
  await restored.queue.handle({ type: 'deliver_ack_result', sessionId: '2', messageId: '100', success: false, code: 'DELIVERY_ACK_FORBIDDEN' });
  assert.deepEqual(restored.errors, ['DELIVERY_ACK_FORBIDDEN']);
  assert.equal(f.persisted.size, 0);
  restored.time(60000); await restored.queue.tick(); assert.equal(restored.sent.length, 1);
});

test('failed receipt persistence never sends and transport unavailability does not consume work', async () => {
  const f = fixture();
  f.store.putReceipt = async () => { throw new Error('quota'); };
  await assert.rejects(f.queue.enqueue('read_ack', '2', '100', createdTime), /quota/);
  f.time(500); await f.queue.tick(); assert.equal(f.sent.length, 0);
  f.store.putReceipt = async () => {};
  await f.queue.enqueue('read_ack', '2', '100', createdTime);
  f.queue.send = () => false;
  f.time(1000); await f.queue.tick(); assert.equal(f.queue.rows.size, 1);
  f.queue.close();
  f.queue.send = () => { throw new Error('closed queue sent work'); };
  await f.queue.tick();
});

test('only a matching permanent rejection identifies the affected conversation and read position',async()=>{
  const f=fixture();
  const results=[];
  f.queue.onError=(error,row)=>results.push([error.message,row.type,row.sessionId,row.messageId,row.createdTime]);
  await f.queue.enqueue('read_ack','2','100',createdTime);
  await f.queue.enqueue('read_ack','2','120',createdTime);
  await f.queue.enqueue('read_ack','3','130',createdTime);
  const result={type:'read_ack_result',sessionId:'2',messageId:'120',success:false,code:'READ_ACK_FORBIDDEN'};
  await f.queue.handle({...result,messageId:'100'});
  await f.queue.handle({...result,type:'read_ack_ack',success:true,code:''});
  await f.queue.handle({...result,code:'DEPENDENCY_UNAVAILABLE'});
  assert.deepEqual(results,[]);
  assert.equal(f.persisted.size,2);
  await f.queue.handle(result);
  await f.queue.handle(result);
  assert.deepEqual(results,[['READ_ACK_FORBIDDEN','read_ack','2','120',createdTime]]);
  assert.equal(f.persisted.size,1);
  assert.equal(f.queue.rows.get('read_ack:3').messageId,'130');
});
