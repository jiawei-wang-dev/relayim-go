export function comparePosition(a, b) {
  const time = Date.parse(a.createdTime) - Date.parse(b.createdTime);
  if (time) return time;
  const left = String(a.messageId || '0'), right = String(b.messageId || '0');
  return left.length - right.length || (left < right ? -1 : left > right ? 1 : 0);
}

export function advancePosition(current, candidate) {
  return !current || comparePosition(candidate, current) > 0 ? candidate : current;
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
