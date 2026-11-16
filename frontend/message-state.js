export function comparePosition(a, b) {
  const time = Date.parse(a.createdTime) - Date.parse(b.createdTime);
  if (time) return time;
  const left = String(a.messageId || '0'), right = String(b.messageId || '0');
  return left.length - right.length || (left < right ? -1 : left > right ? 1 : 0);
}

export function advancePosition(current, candidate) {
  return !current || comparePosition(candidate, current) > 0 ? candidate : current;
}

// Restore only server-confirmed reading, never the IndexedDB/Offline sync
// cursor. A response racing a newer ReadAck result cannot roll it backwards.
export function restoreOwnRead(thread, summary) {
  if (!Number.isSafeInteger(summary.unreadMessageCount) || summary.unreadMessageCount < 0) return;
  const cursor = summary.lastReadMessageCreatedTime && String(summary.lastReadMessageId) !== '0'
    ? { messageId: String(summary.lastReadMessageId), createdTime: summary.lastReadMessageCreatedTime } : undefined;
  if (thread.confirmedRead && (!cursor || comparePosition(cursor, thread.confirmedRead) < 0)) return;
  const through = { messageId: String(summary.lastMessageId ?? summary.LastMessageID), createdTime: summary.lastMsgTime ?? summary.CreatedTime };
  if (thread.unreadSnapshot && comparePosition(through, thread.unreadSnapshot.through) < 0) return;
  if (cursor) thread.confirmedRead = advancePosition(thread.confirmedRead, cursor);
  thread.unreadSnapshot = { count: summary.unreadMessageCount, through };
  updateUnread(thread);
}

export function updateUnread(thread) {
  const snapshot = thread.unreadSnapshot;
  // A local page is not the whole conversation. Retain the authoritative
  // count until a confirmed read covers its upper bound or a fresh summary
  // arrives. Add only live rows beyond the snapshot, avoiding double counts.
  const covered = snapshot && thread.confirmedRead && comparePosition(thread.confirmedRead, snapshot.through) >= 0;
  thread.unread = (snapshot && !covered ? snapshot.count : 0) + thread.messages.filter((row) => !row.mine && row.messageId
    && (!thread.confirmedRead || comparePosition(row, thread.confirmedRead) > 0)
    && (!snapshot || comparePosition(row, snapshot.through) > 0)).length;
}

export function applyReadCursor(messages, cursor) {
  for (const message of messages) {
    if (message.mine && message.messageId && comparePosition(message, cursor) <= 0) {
      message.status = '已读';
    }
  }
}

export function latestVisibleIncoming(messages, visibleIDs) {
  return messages.filter((message) => !message.mine && visibleIDs.has(message.messageId))
    .reduce((cursor, message) => advancePosition(cursor, message), undefined);
}

// Local commit must finish before the server is allowed to discard sync work.
export async function persistAndAcknowledge(store, owner, sessionID, rows, acknowledge) {
  if (!rows.length) return;
  const cursor = String(rows.at(-1).messageId);
  await store.save(owner, sessionID, rows, cursor);
  await acknowledge(cursor);
}
