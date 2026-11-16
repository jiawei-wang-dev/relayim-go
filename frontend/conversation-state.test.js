import { test } from 'node:test';
import assert from 'node:assert/strict';
import { FrameQueue, sendFailure, recordDelivery, applyReceipts, collectSummaries } from './conversation-state.js';
import { wireBody, parseWire } from './wire.js';

test('frame persistence completes before following receipts; failure does not poison the queue', async()=>{
  const order=[];let release;
  const queue=new FrameQueue(async value=>{if(value==='ack')await new Promise(resolve=>{release=resolve;});if(value==='bad')throw new Error('storage');order.push(value);},()=>order.push('error'));
  const first=queue.push('ack');await Promise.resolve();const next=queue.push('delivery');await Promise.resolve();assert.deepEqual(order,[]);
  release();await Promise.all([first,next]);assert.deepEqual(order,['ack','delivery']);
  await queue.push('bad');await queue.push('read');assert.deepEqual(order,['ack','delivery','error','read']);
});
test('early delivery and peer read apply after canonical ID binding without status regression',()=>{
  const t={messages:[{mine:true,clientMessageId:'c',createdTime:'2026-11-16T00:00:00Z',status:'发送中'}]};
  recordDelivery(t,'100');Object.assign(t.messages[0],{messageId:'100',status:'已发送'});applyReceipts(t);assert.equal(t.messages[0].status,'已送达');
  t.peerRead={messageId:'100',createdTime:t.messages[0].createdTime};applyReceipts(t);recordDelivery(t,'100');assert.equal(t.messages[0].status,'已读');
});
test('terminal refusals do not become reconnect retry work',()=>{
  for(const code of ['NOT_FRIEND','NOT_GROUP_MEMBER','INVALID_SESSION','CLIENT_MESSAGE_ID_CONFLICT','UNSUPPORTED_MESSAGE_TYPE'])assert.equal(sendFailure(code).terminal,true);
  for(const code of ['PUBLISH_FAILED','VALIDATION_UNAVAILABLE','RATE_LIMITED','DUPLICATE_IN_PROGRESS'])assert.equal(sendFailure(code).terminal,false);
});
test('summary pagination restores more than 100 sessions and rejects non-advancing cursors',async()=>{
  const calls=[];
  const rows=await collectSummaries(async path=>{calls.push(path);return calls.length===1?{items:Array.from({length:100},(_,i)=>({SessionID:String(i+1)})),hasMore:true,nextSessionId:'100'}:{items:[{SessionID:'101'}],hasMore:false};},'token');
  assert.equal(rows.length,101);assert.match(calls[1],/afterSessionId=100/);
  await assert.rejects(collectSummaries(async()=>({items:[],hasMore:true,nextSessionId:'0'})),/分页游标/);
});
test('social numeric ID arrays are exact without converting message or application strings',()=>{
  const body=wireBody({creatorId:'726913028331520001',memberIds:['726913028331520002'],inviteeIds:['726913028331520003'],receiveuserIds:['726913028331520004'],content:'123'});
  assert.match(body,/"memberIds":\[726913028331520002\]/);assert.match(body,/"receiveuserIds":\["726913028331520004"\]/);
  assert.equal(parseWire(body).content,'123');
});
