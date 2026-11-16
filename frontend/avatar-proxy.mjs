// A narrow local-development relay, not a caller-controlled HTTP proxy.
// Presigned capabilities come from the authorized User API. MinIO verifies
// expiry/signature/method; only one configured endpoint and avatar namespace
// are reachable. Do not log this URL or forward application credentials.
export function avatarTarget(raw, endpoint, bucket) {
  const target = new URL(raw);
  if (target.origin !== endpoint.origin || target.username || target.password || target.hash
    || !['http:', 'https:'].includes(target.protocol)
    || !new RegExp('^/' + bucket.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '/avatar/[1-9][0-9]*/[a-f0-9]{32}\\.(png|jpg|jpeg|webp)$').test(target.pathname)
    || !/^[a-f0-9]{64}$/.test(target.searchParams.get('X-Amz-Signature') || '')
    || target.searchParams.get('X-Amz-Algorithm') !== 'AWS4-HMAC-SHA256') throw new Error('invalid avatar capability');
  return target;
}
