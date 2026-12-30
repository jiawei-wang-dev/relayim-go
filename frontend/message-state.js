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

// Don't mark a clipped edge as read. For a long message that cannot fit
// in one screen, require a substantial portion of the reading area instead.
export function readableBubble(box,viewport){
  const height=box.bottom-box.top;
  const available=viewport.bottom-viewport.top;
  const shown=Math.min(box.bottom,viewport.bottom)-Math.max(box.top,viewport.top);
  return height>0 && available>0 && shown>0 && shown+1>=(height<=available?height:available*.75);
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

// Pull can overlap both the unread window and live delivery. Only the recipient of
// a direct message can confirm delivery. The queue and server deduplicate retries.
export function offlineDeliveries(thread, owner, rows) {
  if (thread.kind !== 0 || !thread.peer) return [];
  const ids = new Set();
  for (const row of rows) {
    const sender = String(row.senderId), key = String(row.messageId);
    if (row.sessionType !== 0 || String(row.sessionId) !== thread.key) continue;
    if (sender === String(owner) || sender !== String(thread.peer)) continue;
    if (/^[1-9]\d*$/.test(sender) && /^[1-9]\d*$/.test(key)) ids.add(key);
  }
  return [...ids];
}

// Ordinals identify otherwise indistinguishable files in the currently
// loaded conversation. Keep order independent of the sidebar's reverse sort.
// A message can occur in both a history page and the active search window.
export function fileOrdinals(rows,keyOf){
  const unique=new Map();
  for(const row of rows){
    if(row.file || row.recalled)unique.set(keyOf(row) || row,row);
  }
  const groups=new Map(),ordinals=new Map();
  for(const row of unique.values()){
    if(!row.file || row.recalled)continue;
    const name=row.file.name.normalize('NFC');
    if(!groups.has(name))groups.set(name,[]);
    groups.get(name).push(row);
  }
  for(const group of groups.values()){
    if(group.length<2)continue;
    group.sort(comparePosition).forEach((row,i)=>ordinals.set(keyOf(row) || row,i+1));
  }
  return ordinals;
}

// Context belongs to the local view. Never include a page-relative number
// in message content, the original filename or a quoted message's identity.
export function fileReference(row,ordinal){
  return ordinal && row.file && !row.recalled ? '第 '+ordinal+' 份 · '+row.file.name : row.content;
}
