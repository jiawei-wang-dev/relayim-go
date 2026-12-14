import { test } from 'node:test';
import assert from 'node:assert/strict';
import { RICH, COMMENT, MAX_BYTES, encodeContent, mentionIDs, revisionOf, summary, validFile, viewRow } from './chat-content.js';
import { commitBatch } from './storage.js';
import { parseWire, wireBody } from './wire.js';

const large='9223372036854775807';
const message={sessionId:'10',messageId:large,senderId:'1',clientMessageId:'send-1',createdTime:'2026-11-14T12:00:00Z'};
const file={id:'b'.repeat(32),mime:'image/jpeg',name:'周末 & 海岸.jpg',size:MAX_BYTES,sha256:'1'.repeat(64)};
const recall={...message,type:RICH,content:'{"revision":2,"recalled":true}'};

test('wire payloads keep 64-bit identities and canonical text including special characters',()=>{
  const text='@王 & <陈> \u2028 ☀';
  const content=encodeContent({text,mentions:[large]});
  assert.equal(content,'{"text":"@王 & <陈> \\u2028 ☀","mentions":["9223372036854775807"]}');
  const wire=parseWire(wireBody({...message,type:RICH,content}));
  assert.equal(wire.messageId,large);
  assert.deepEqual(viewRow(wire).mentions,[large]);
  assert.equal(viewRow(wire).content,text);
  assert.equal(viewRow({...message,type:1,content}).content,content);
});

test('file details are allowlisted and rendered without persisting credentials or object URLs',()=>{
  assert.ok(validFile(file));
  for(const changes of [{size:0},{size:MAX_BYTES+1},{sha256:'bad'},{mime:'text/html'},{name:''},{id:'../a'}])assert.equal(validFile({...file,...changes}),false);
  const content=encodeContent({file:{...file,url:'blob:local',token:'local-only'}});
  const row=viewRow({...message,messageType:RICH,content});
  assert.equal(row.photos[0].sessionId,'10');
  assert.equal(row.attachmentOnly,true);
  assert.equal(row.content,'［图片］周末 & 海岸.jpg');
  assert.doesNotMatch(content,/blob:local|local-only/);
  assert.equal(viewRow({...message,type:RICH,content:'{' }).content,'［消息不可用］');
  const removed=viewRow(row,recall);
  assert.equal(removed.photos,undefined);
  assert.ok(!removed.file && removed.recalled);
  assert.doesNotMatch(removed.wireContent,/周末/);
});

test('revisions preserve reply, author, position and client identity, ignore stale changes',()=>{
  const raw={...message,type:COMMENT,replyId:'99',content:'{"text":"原文"}'};
  const edit={type:COMMENT,content:'{"text":"改好了","revision":1}'};
  const row=viewRow(raw,edit);
  assert.equal(summary(row),'［评论］改好了');
  assert.equal(row.replyId,'99');
  assert.equal(revisionOf(row),1);
  const removed=viewRow(row,{...recall,type:COMMENT});
  assert.equal(viewRow(removed,edit).content,'消息已撤回');
  assert.equal(viewRow(removed,raw).recalled,true);
  for(const key of Object.keys(message))assert.equal(removed[key],message[key]);
});

test('mentions exclude self and emails, respect name boundaries and explicit duplicate-name choice',()=>{
  const names=new Map([['1','我'],['2','王'],['3','王二'],['4','Mia'],['5','Mia']]);
  const text='@王二 @王 @我 @Mia hi@王.com @王一 @王！';
  assert.deepEqual(mentionIDs(text,names,'1'),['3','2']);
  assert.deepEqual(mentionIDs(text,names,'1',new Map([['Mia','5']])),['3','2','5']);
  names.delete('5');
  assert.deepEqual(mentionIDs('@Mia',names,'1',new Map([['Mia','5']])),[]);
});

test('IndexedDB commit rejects a stale echo in the same batch and in a later transaction',async()=>{
  const entries=new Map(),state={};
  const db={transaction(){
    const tx={objectStore:name=>({
      get([,,key]){const req={result:entries.get(key)};queueMicrotask(()=>req.onsuccess());return req;},
      put(row){if(name==='messages')entries.set(row.messageId,row);else state.cursor=row.cursor;},
    })};
    setTimeout(()=>tx.oncomplete(),0);return tx;
  }};
  const old={...message,type:1,content:'这句已经被撤回'};
  await commitBatch(db,'a','10',[recall,old],'17');
  await commitBatch(db,'a','10',[old],'9');
  assert.equal(entries.size,1);
  assert.equal(viewRow(entries.get(large)).recalled,true);
  assert.equal(state.cursor,'9');
});
