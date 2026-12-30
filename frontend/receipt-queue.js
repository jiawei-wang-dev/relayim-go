import { comparePosition } from './message-state.js';

const retryable = new Set(['PUBLISH_FAILED', 'RATE_LIMITED', 'DEPENDENCY_UNAVAILABLE']);

// Publish acceptance is not business completion. Timeouts repeat the same
// durable, idempotent request until the matching business result arrives.
export class ReceiptQueue {
  constructor({ owner, store, send, onError = () => {}, now = Date.now, interval = 500 }) {
    Object.assign(this, { owner: String(owner), store, send, onError, now });
    this.rows = new Map();
    this.tail = Promise.resolve();
    this.timer = interval && setInterval(() => this.tick().catch(onError), interval);
  }
  run(action) {
    const promise = this.tail.then(action);
    this.tail = promise.catch(() => {});
    return promise;
  }
  restore() {
    return this.run(async () => {
      for (const row of await this.store.pendingReceipts(this.owner)) this.rows.set(row.key, { ...row, due: 0, attempts: 0 });
    });
  }
  enqueue(type, sessionId, messageId, createdTime) {
    return this.run(async () => {
      if (this.closed) return;
      const key = type + ':' + sessionId + (type === 'deliver_ack' ? ':' + messageId : '');
      const current = this.rows.get(key);
      const row = { key, type, sessionId: String(sessionId), messageId: String(messageId), createdTime };
      if (current && (type === 'deliver_ack' || comparePosition(row, current) <= 0)) return;
      await this.store.putReceipt(this.owner, row);
      this.rows.set(key, { ...row, attempts: 0, due: current ? Math.min(current.due, this.now() + 500) : this.now() + 500 });
    });
  }
  tick() {
    return this.run(async () => {
      if (this.closed) return;
      let sent = 0;
      for (const row of this.rows.values()) {
        if (row.due > this.now()) continue;
        if (!this.send({ type: row.type, sessionId: row.sessionId, messageId: row.messageId })) return;
        row.attempts++;
        row.due = this.now() + Math.min(30000, 2000 * 2 ** Math.min(row.attempts - 1, 4));
        if (++sent === 5) break;
      }
    });
  }
  handle(frame) {
    return this.run(async () => {
      const type = frame.type?.replace(/_(ack|result)$/, '');
      if (type !== 'read_ack' && type !== 'deliver_ack') return;
      const key = type + ':' + frame.sessionId + (type === 'deliver_ack' ? ':' + frame.messageId : '');
      const row = this.rows.get(key);
      if (!row || row.messageId !== String(frame.messageId)) return;
      if (frame.success && frame.type.endsWith('_ack')) return;
      if (!frame.success && retryable.has(frame.code)) {
        row.due = this.now() + Math.min(30000, 2000 * 2 ** Math.min(row.attempts, 4));
        return;
      }
      await this.store.deleteReceipt(this.owner, key);
      this.rows.delete(key);
      if (!frame.success) this.onError(new Error(frame.code || '回执被拒绝'), row);
    });
  }
  close() { this.closed = true; clearInterval(this.timer); }
}
