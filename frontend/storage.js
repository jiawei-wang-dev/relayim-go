let database;

function open() {
  if (!database) {
    database = new Promise((resolve, reject) => {
      const request = indexedDB.open('relayim-messages', 5);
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

export function commitBatch(db, owner, sessionID, rows, cursor) {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['messages', 'sync'], 'readwrite');
    tx.oncomplete = () => resolve();
    tx.onabort = () => reject(tx.error || new Error('本地消息保存失败'));
    tx.onerror = () => {}; // onabort owns failure completion.
    try {
      for (const row of rows) {
        tx.objectStore('messages').put(positioned({ ...row, owner, sessionID, messageId: String(row.messageId) }));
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
  async putOutgoing(owner, row, { clearDraft } = {}) {
    // Store only wire intent; never persist timers, DOM objects or tokens.
    const value = { owner: String(owner), key: row.clientMessageId, clientMessageId: row.clientMessageId,
      sessionId: row.sessionId, sessionType: row.sessionType, receiverId: row.receiverId,
      senderId: String(owner), type: 1, content: row.content, createdTime: row.createdTime,
      ...(row.replyMessageId && {replyMessageId: String(row.replyMessageId)}) };
    const db = await open();
    return new Promise((resolve,reject) => {
      const tx = db.transaction(['outbox','drafts'],'readwrite'), store = tx.objectStore('outbox');
      tx.oncomplete = resolve;
      tx.onabort = () => reject(tx.error || new Error('待发送队列已满或保存失败'));
      const existing = store.get([value.owner, value.key]);
      existing.onsuccess = () => {
        const count = store.index('owner').count(value.owner);
        count.onsuccess = () => {
          if (!existing.result && count.result >= 500) { store.transaction.abort(); return; }
          store.put(value);
          if (clearDraft !== undefined) {
            const drafts = tx.objectStore('drafts'), get = drafts.get([value.owner, String(row.sessionId)]);
            get.onsuccess = () => { if (get.result?.body === clearDraft) drafts.delete([value.owner, String(row.sessionId)]); };
          }
        };
      };
    });
  },
  outgoing: (owner) => ownedRows('outbox', owner),
  deleteOutgoing: (owner, key) => mutate('outbox', store => store.delete([String(owner), key])),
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
        if (!row) return;
        tx.objectStore('messages').put(positioned({ ...row, owner: String(owner), sessionID: row.sessionId,
          messageId: String(ack.messageId), createdTime: ack.createdTime || row.createdTime }));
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
