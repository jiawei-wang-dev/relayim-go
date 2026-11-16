import { applyReadCursor } from './message-state.js';

const transient = new Set(['PUBLISH_FAILED', 'PUBLISHER_UNAVAILABLE', 'VALIDATION_UNAVAILABLE', 'DUPLICATE_IN_PROGRESS', 'RATE_LIMITED', 'DEPENDENCY_UNAVAILABLE']);
const reasons = {
  NOT_FRIEND: '对方还不是好友，请先添加好友', BLOCKED_BY_RECEIVER: '对方已屏蔽消息', FRIEND_DELETED: '好友关系已删除',
  NOT_GROUP_MEMBER: '你已不在该群聊中', INVALID_SESSION: '会话已失效', CLIENT_MESSAGE_ID_CONFLICT: '消息身份冲突，不能自动重发',
  UNSUPPORTED_MESSAGE_TYPE: '当前只支持文本消息', INVALID_MESSAGE: '消息内容或参数无效',
};
export function sendFailure(code) {
  return { terminal: !transient.has(code), reason: code, status: reasons[code] || (transient.has(code) ? '暂时未能发送，可重试' : '发送被拒绝：' + code) };
}

// DOM onmessage callbacks don't await each other. Serialize persistence and
// identity binding, while keeping a failed operation from breaking the queue.
export class FrameQueue {
  constructor(handle, onError) { this.handle = handle; this.onError = onError; this.tail = Promise.resolve(); }
  push(value) {
    const result = this.tail.then(() => this.handle(value));
    this.tail = result.catch(this.onError);
    return this.tail;
  }
}

export function recordDelivery(thread, messageID) {
  thread.delivered ||= new Set();
  thread.delivered.add(String(messageID));
  // Unknown identities are only a bounded online projection; History remains
  // the durable recovery source, not an unbounded notification inbox.
  if (thread.delivered.size > 1000) thread.delivered.delete(thread.delivered.values().next().value);
  applyReceipts(thread);
}
export function applyReceipts(thread) {
  for (const row of thread.messages) {
    if (row.mine && thread.delivered?.has(row.messageId) && row.status !== '已读') row.status = '已送达';
  }
  if (thread.peerRead) applyReadCursor(thread.messages, thread.peerRead);
}

export async function collectSummaries(api, token) {
  const rows = [], seen = new Set();
  let cursor = '0';
  for (;;) {
    const page = await api('/api/offline/sessions?idFormat=string&limit=100&afterSessionId=' + cursor, undefined, token);
    for (const row of page.items || []) {
      const key = String(row.sessionId ?? row.SessionID);
      if (!seen.has(key)) { seen.add(key); rows.push(row); }
    }
    if (!page.hasMore) return rows;
    const next = String(page.nextSessionId);
    if (!/^\d+$/.test(next) || next === '0' || next.length < cursor.length || (next.length === cursor.length && next <= cursor)) throw new Error('会话分页游标无效，请刷新重试');
    cursor = next;
  }
}
