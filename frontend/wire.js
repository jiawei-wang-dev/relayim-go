// Read integer IDs losslessly, including servers that still emit JSON numbers.
export function parseWire(json) {
  return JSON.parse(json.replace(/"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g, (token) =>
    /^-?\d{16,}$/.test(token) ? '"' + token + '"' : token));
}

export function wireBody(data, { stringSessionID = false } = {}) {
  return JSON.stringify(data)
    .replace(/("(?:sessionId|receiverId|messageId|beforeMessageId|lastAckMessageId|userId|creatorId|inviterId|operatorId)"\s*:\s*)"(\d+)"/g,
      (match, key, value) => stringSessionID && key.includes('"sessionId"') ? match : key + value)
    .replace(/("(?:memberIds|inviteeIds|notificationIds)"\s*:\s*)\[([^\]]*)\]/g, (_, key, values) => key + '[' + values.replace(/"(\d+)"/g, '$1') + ']');
}
