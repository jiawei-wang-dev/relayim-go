import { project, revisionOf } from './chat-content.js';
let database;

function open() {
  if (!database) {
    database = new Promise((resolve, reject) => {
      const request = indexedDB.open('relayim-messages', 6);
      request.onupgradeneeded = () => {
        const db = request.result;
        const messages = db.objectStoreNames.contains('messages')
          ? request.transaction.objectStore('messages')
          : db.createObjectStore('messages', { keyPath: ['owner', 'sessionID', 'messageId'] });
        if (!messages.indexNames.contains('conversation')) messages.createIndex('conversation', ['owner', 'sessionID']);
        if (!messages.indexNames.contains('position')) {
          messages.createIndex('position', ['owner', 'sessionID', 'sortTime', 'sortID']);
          const cursor = messages.openCursor();
          cursor.onsuccess = () => {
            const row = cursor.result;
            if (row) { row.update(positioned(row.value)); row.continue(); }
          };
        }
        if (!db.objectStoreNames.contains('sync')) db.createObjectStore('sync', { keyPath: ['owner', 'sessionID'] });
        if (!db.objectStoreNames.contains('drafts')) db.createObjectStore('drafts', { keyPath: ['owner', 'sessionID'] });
        if (!db.objectStoreNames.contains('preferences')) {
          db.createObjectStore('preferences', { keyPath: ['owner', 'sessionID'] }).createIndex('owner', 'owner');
        }
        for (const name of ['outbox', 'receipts']) if (!db.objectStoreNames.contains(name)) {
          const store = db.createObjectStore(name, { keyPath: ['owner', 'key'] });
          store.createIndex('owner', 'owner');
        }
        if (!db.objectStoreNames.contains('uploads')) {
          const uploads = db.createObjectStore('uploads', {keyPath:['owner','key']});
          // v5 kept bytes inline. Move one at a time in the same upgrade
          // transaction so an interrupted migration preserves the old queue.
          const cursor = request.transaction.objectStore('outbox').openCursor();
          cursor.onsuccess = () => {
            const entry = cursor.result;
            if (!entry) return;
            const row = entry.value;
            if (row.upload?.bytes) {
              const {bytes,...metadata}=row.upload;
              uploads.put({owner:row.owner,key:row.key,bytes});
              entry.update({...row,upload:{...metadata,size:bytes.byteLength}});
            }
            entry.continue();
          };
        }
      };
      request.onerror = () => reject(request.error);
      request.onblocked = () => reject(new Error('请关闭其他 RelayIM 标签页后重试'));
      request.onsuccess = () => {
        request.result.onversionchange = () => { request.result.close(); database = undefined; };
        resolve(request.result);
      };
    }).catch((error) => { database = undefined; throw error; });
  }
  return database;
}

function positioned(row) {
  return { ...row, sortTime: Date.parse(row.createdTime) || 0, sortID: String(row.messageId).padStart(19, '0') };
}

async function mutate(name, action) {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(name, 'readwrite');
    tx.oncomplete = resolve;
    tx.onabort = () => reject(tx.error || new Error('本地保存失败'));
    tx.onerror = () => {};
    try { action(tx.objectStore(name)); } catch (error) { tx.abort(); reject(error); }
  });
}

async function ownedRows(name, owner) {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(name, 'readonly');
    const rows = tx.objectStore(name).index('owner').getAll(String(owner));
    tx.oncomplete = () => resolve(rows.result);
    tx.onabort = () => reject(tx.error);
  });
}

// A delayed WS replay or a second tab's older page must never resurrect a
// recalled body. Compare inside the same readwrite transaction as the write.
function putNewest(store,row) {
  const get=store.get([row.owner,row.sessionID,row.messageId]);
  get.onsuccess=()=>{
    const prior=get.result;
    if (!prior || revisionOf(row)>=revisionOf(prior)) store.put(positioned(row));
  };
}
// A reconnect can put a stale socket echo and a newer history record in
// one batch. Coalesce them before queueing any asynchronous IndexedDB reads.
function latestVersions(rows) {
  const latest=new Map();
  for(const row of rows) {
    const key=String(row.messageId);
    if(!latest.has(key) || revisionOf(row)>=revisionOf(latest.get(key)))latest.set(key,row);
  }
  return latest.values();
}

export function commitBatch(db, owner, sessionID, rows, cursor) {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['messages', 'sync'], 'readwrite');
    tx.oncomplete = () => resolve();
    tx.onabort = () => reject(tx.error || new Error('本地消息保存失败'));
    tx.onerror = () => {}; // onabort owns failure completion.
    try {
      for (const row of latestVersions(rows)) {
        putNewest(tx.objectStore('messages'),{...row,owner,sessionID,messageId:String(row.messageId)});
      }
      if (cursor) tx.objectStore('sync').put({ owner, sessionID, cursor });
    } catch (error) {
      tx.abort();
      reject(error);
    }
  });
}

export const messageStore = {
  preferences: (owner) => ownedRows('preferences', owner),
  patchPreference: (owner, sessionID, patch) => mutate('preferences', store => {
    const get = store.get([String(owner), String(sessionID)]);
    get.onsuccess = () => {
      const fields = Object.fromEntries(['pinned', 'muted', 'hidden', 'manualUnread'].filter(key => key in patch).map(key => [key, Boolean(patch[key])]));
      store.put({ ...get.result, ...fields, owner: String(owner), sessionID: String(sessionID) });
    };
  }),
  async save(owner, sessionID, rows, cursor) {
    return commitBatch(await open(), String(owner), sessionID, rows, cursor);
  },
  applyChanges: (owner,sessionID,changes) => mutate('messages',store=>{
    for(const patch of latestVersions(changes)){
      const get=store.get([String(owner),String(sessionID),String(patch.messageId)]);
      get.onsuccess=()=>{if(get.result)store.put(project(get.result,patch));};
    }
  }),
  async load(owner, sessionID, { limit = 200, before } = {}) {
    if (!Number.isInteger(limit) || limit < 1 || limit > 200) throw new Error('invalid local page size');
    const db = await open();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(['messages', 'sync'], 'readonly');
      const lower = [String(owner), sessionID, 0, ''];
      const upper = [String(owner), sessionID, before?.sortTime ?? Number.MAX_SAFE_INTEGER, before?.sortID ?? '\uffff'];
      const range = IDBKeyRange.bound(lower, upper, false, Boolean(before));
      const rows = [], cursor = tx.objectStore('messages').index('position').openCursor(range, 'prev');
      let hasMore = false;
      cursor.onsuccess = () => {
        const entry = cursor.result;
        if (!entry) return;
        if (rows.length === limit) { hasMore = true; return; }
        rows.push(entry.value);
        entry.continue();
      };
      const sync = tx.objectStore('sync').get([String(owner), sessionID]);
      tx.oncomplete = () => resolve({ rows: rows.reverse(), cursor: sync.result?.cursor, hasMore });
      tx.onabort = () => reject(tx.error);
    });
  },
  async putOutgoing(owner, row, { clearDraft, canceled } = {}) {
    // Some WebKit private stores reject File/Blob values. Store bytes and
    // metadata explicitly, then reconstruct a File only for pending uploads.
    const file=row.uploadFile;
    const upload=file && {name:file.name,mime:file.type,lastModified:file.lastModified,size:file.size};
    const bytes=file && !row.upload ? await file.arrayBuffer() : undefined;
    if(canceled?.())return;
    // Store only wire intent; never persist timers, DOM objects or tokens.
    const value = { owner: String(owner), key: row.clientMessageId, clientMessageId: row.clientMessageId,
      sessionId: row.sessionId, sessionType: row.sessionType, receiverId: row.receiverId,
      senderId: String(owner), type: row.type || 1, content: row.wireContent ?? row.content, createdTime: row.createdTime,
      ...(upload && {upload}),
      ...(row.replyMessageId && {replyMessageId: String(row.replyMessageId)}) };
    const db = await open();
    return new Promise((resolve,reject) => {
      if(canceled?.()){resolve();return;}
      const tx = db.transaction(['outbox','drafts','uploads'],'readwrite'), store = tx.objectStore('outbox');
      tx.oncomplete = resolve;
      tx.onabort = () => reject(tx.error || new Error('待发送队列已满或保存失败'));
      const existing = store.get([value.owner, value.key]);
      existing.onsuccess = () => {
        const count = store.index('owner').count(value.owner);
        count.onsuccess = () => {
          if (!existing.result && count.result >= 500) { store.transaction.abort(); return; }
          // A canceled or already completed item in another tab cannot
          // reappear from a stale retry that only has a metadata reference.
          if (row.upload && !existing.result?.upload) { tx.abort(); return; }
          if (bytes) tx.objectStore('uploads').put({owner:value.owner,key:value.key,bytes});
          else if (!upload && existing.result?.upload) tx.objectStore('uploads').delete([value.owner,value.key]);
          store.put(value);
          if (clearDraft !== undefined) {
            const drafts = tx.objectStore('drafts'), get = drafts.get([value.owner, String(row.sessionId)]);
            get.onsuccess = () => { if (get.result?.body === clearDraft) drafts.delete([value.owner, String(row.sessionId)]); };
          }
        };
      };
    });
  },
  // Listing pending work never deserializes the accompanying file bytes.
  outgoing: owner => ownedRows('outbox',owner),
  async pendingFile(owner,row) {
    const db=await open();
    return new Promise((resolve,reject)=>{
      const tx=db.transaction('uploads','readonly');
      const request=tx.objectStore('uploads').get([String(owner),row.clientMessageId]);
      tx.onabort=()=>reject(tx.error || new Error('无法读取待发附件'));
      tx.oncomplete=()=>{
        const bytes=request.result?.bytes;
        const {name,mime,lastModified,size}=row.upload;
        if (!bytes || bytes.byteLength!==size) {reject(new Error('待发附件不可用，请重新选择文件'));return;}
        resolve(new File([bytes],name,{type:mime,lastModified}));
      };
    });
  },
  async deleteOutgoing(owner,key) {
    const db=await open();
    return new Promise((resolve,reject)=>{
      const tx=db.transaction(['outbox','uploads'],'readwrite');
      tx.oncomplete=resolve;
      tx.onabort=()=>reject(tx.error || new Error('取消待发消息失败'));
      for (const store of ['outbox','uploads'])tx.objectStore(store).delete([String(owner),key]);
    });
  },
  failOutgoing: (owner, key, failure) => mutate('outbox', store => {
    const get=store.get([String(owner),key]);
    get.onsuccess=()=>{ if(get.result) store.put({...get.result,terminal:failure.terminal,reason:failure.reason,status:failure.status}); };
  }),
  putDraft: (owner, sessionID, body) => mutate('drafts', store => body ? store.put({owner:String(owner),sessionID:String(sessionID),body}) : store.delete([String(owner),String(sessionID)])),
  async draft(owner, sessionID) {
    const db=await open();
    return new Promise((resolve,reject)=>{
      const tx=db.transaction('drafts','readonly'), get=tx.objectStore('drafts').get([String(owner),String(sessionID)]);
      tx.oncomplete=()=>resolve(get.result?.body || '');tx.onabort=()=>reject(tx.error);
    });
  },
  async confirmOutgoing(owner, clientID, ack) {
    const db = await open();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(['outbox', 'messages'], 'readwrite');
      const pending = tx.objectStore('outbox'), get = pending.get([String(owner), clientID]);
      get.onsuccess = () => {
        const row = get.result;
        if (!row || row.upload) return;
        putNewest(tx.objectStore('messages'),{ ...row, owner: String(owner), sessionID: row.sessionId,
          messageId: String(ack.messageId), createdTime: ack.createdTime || row.createdTime });
        pending.delete([String(owner), clientID]);
      };
      tx.oncomplete = resolve;
      tx.onabort = () => reject(tx.error || new Error('发送状态保存失败'));
    });
  },
  pendingReceipts: (owner) => ownedRows('receipts', owner),
  putReceipt: (owner, row) => mutate('receipts', (store) => store.put({ ...row, owner: String(owner) })),
  deleteReceipt: (owner, key) => mutate('receipts', (store) => store.delete([String(owner), key])),
};
