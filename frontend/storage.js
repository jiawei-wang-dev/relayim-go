let database;

function open() {
  if (!database) {
    database = new Promise((resolve, reject) => {
      const request = indexedDB.open('relayim-messages', 1);
      request.onupgradeneeded = () => {
        const db = request.result;
        const messages = db.createObjectStore('messages', { keyPath: ['owner', 'sessionID', 'messageId'] });
        messages.createIndex('conversation', ['owner', 'sessionID']);
        db.createObjectStore('sync', { keyPath: ['owner', 'sessionID'] });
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

export function commitBatch(db, owner, sessionID, rows, cursor) {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['messages', 'sync'], 'readwrite');
    tx.oncomplete = () => resolve();
    tx.onabort = () => reject(tx.error || new Error('本地消息保存失败'));
    tx.onerror = () => {}; // onabort owns failure completion.
    try {
      for (const row of rows) {
        tx.objectStore('messages').put({ ...row, owner, sessionID, messageId: String(row.messageId) });
      }
      if (cursor) tx.objectStore('sync').put({ owner, sessionID, cursor });
    } catch (error) {
      tx.abort();
      reject(error);
    }
  });
}

export const messageStore = {
  async save(owner, sessionID, rows, cursor) {
    return commitBatch(await open(), String(owner), sessionID, rows, cursor);
  },
  async load(owner, sessionID) {
    const db = await open();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(['messages', 'sync'], 'readonly');
      const rows = tx.objectStore('messages').index('conversation').getAll([String(owner), sessionID]);
      const sync = tx.objectStore('sync').get([String(owner), sessionID]);
      tx.oncomplete = () => resolve({ rows: rows.result, cursor: sync.result?.cursor });
      tx.onabort = () => reject(tx.error);
    });
  },
};
