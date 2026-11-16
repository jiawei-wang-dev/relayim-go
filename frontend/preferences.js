// Local bookmarks/presentation only: never change read/sync cursors or outbox.
export function visibleThreads(threads, preferences, tab, query = '') {
  return threads.filter(t => {
    const p = preferences.get(t.key) || {};
    return Boolean(p.hidden) === (tab === 'hidden') && (tab !== 'unread' || t.unread || p.manualUnread)
      && (tab !== 'group' || t.kind === 1) && t.name.toLowerCase().includes(query.toLowerCase());
  }).sort((a, b) => Number(Boolean(preferences.get(b.key)?.pinned)) - Number(Boolean(preferences.get(a.key)?.pinned))
    || (Date.parse(b.time) || 0) - (Date.parse(a.time) || 0) || a.key.localeCompare(b.key));
}
