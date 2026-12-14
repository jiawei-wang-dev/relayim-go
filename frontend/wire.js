// Read integer IDs losslessly, including servers that still emit JSON numbers.
export function parseWire(json) {
  return JSON.parse(json.replace(/"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g, (token) =>
    /^-?\d{16,}$/.test(token) ? '"' + token + '"' : token));
}

export function apiData(text, { ok, status }) {
  let result;
  try { result = parseWire(text); }
  catch { throw new Error(ok ? '服务端返回了无效响应' : '请求失败（HTTP ' + status + '）'); }
  if (!ok || result?.code !== 0) {
    const error=new Error(result?.message || '请求失败');
    error.status=status;
    throw error;
  }
  return result.data;
}

export function wireBody(data, { stringSessionID = false } = {}) {
  return JSON.stringify(data)
    .replace(/("(?:sessionId|receiverId|messageId|beforeMessageId|lastAckMessageId|userId|creatorId|inviterId|operatorId)"\s*:\s*)"(\d+)"/g,
      (match, key, value) => stringSessionID && key.includes('"sessionId"') ? match : key + value)
    .replace(/("(?:memberIds|inviteeIds|notificationIds)"\s*:\s*)\[([^\]]*)\]/g, (_, key, values) => key + '[' + values.replace(/"(\d+)"/g, '$1') + ']');
}
