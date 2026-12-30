import http from 'node:http';
import https from 'node:https';
import { readFile } from 'node:fs/promises';
import { avatarTarget } from './avatar-proxy.mjs';

const previewOnly = process.env.RELAYIM_FRONTEND_PREVIEW_ONLY === '1';
const gateway = new URL(process.env.RELAYIM_FRONTEND_GATEWAY || 'http://127.0.0.1:8080');
const realtime = new URL(process.env.RELAYIM_FRONTEND_REALTIME || 'ws://127.0.0.1:8083/ws/chat');
const port = Number(process.env.RELAYIM_FRONTEND_PORT || 3000);
const origin = `http://localhost:${port}`;
const upstreamOrigin = process.env.RELAYIM_FRONTEND_WS_ORIGIN || origin;
const avatarEndpoint = new URL(process.env.RELAYIM_FRONTEND_AVATAR_ENDPOINT || 'http://minio:9000');
const avatarConnect = new URL(process.env.RELAYIM_FRONTEND_AVATAR_CONNECT || avatarEndpoint.origin);
const avatarBucket = process.env.RELAYIM_FRONTEND_AVATAR_BUCKET || 'relayim';

function request(target, options, onResponse) {
  const secure = ['https:', 'wss:'].includes(target.protocol);
  return (secure ? https : http).request({
    hostname: target.hostname, port: target.port, path: target.pathname + target.search,
    ...options,
  }, onResponse);
}

const assets = {
  '/lake.svg': ['lake.svg','image/svg+xml'],
  ...Object.fromEntries(['ui.js','ui.css','chat-content.js','chat-sync.js','chat-tools.js','mention-picker.js','transfers.js','appearance.js','chat.css','theme.css']
    .map(name=>['/'+name,[name,name.endsWith('.css')?'text/css':'text/javascript']])),
  '/shoreline.svg': ['shoreline.svg', 'image/svg+xml'],
  '/timeline.js': ['timeline.js', 'text/javascript'],
  '/timeline.css': ['timeline.css', 'text/css'],
  '/coast.jpg': ['coast.jpg', 'image/jpeg'],
  '/portraits.jpg': ['portraits.jpg', 'image/jpeg'],
  '/media.js': ['media.js', 'text/javascript'],
  '/': ['index.html', 'text/html'],
  '/style.css': ['style.css', 'text/css'],
  '/app.js': ['app.js', 'text/javascript'],
  '/wire.js': ['wire.js', 'text/javascript'],
  '/message-search.js': ['message-search.js', 'text/javascript'],
  '/message-state.js': ['message-state.js', 'text/javascript'],
  '/storage.js': ['storage.js', 'text/javascript'],
  '/receipt-queue.js': ['receipt-queue.js', 'text/javascript'],
  '/conversation-state.js': ['conversation-state.js', 'text/javascript'],
  '/social.js': ['social.js', 'text/javascript'],
  '/preferences.js': ['preferences.js', 'text/javascript'],
  '/account-center.js': ['account-center.js', 'text/javascript'],
  '/notifications.js': ['notifications.js', 'text/javascript'],
};

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, origin);
  // The isolated walkthrough serves the same assets, without forwarding
  // credentials, uploads or avatar requests to any other local service.
  if(previewOnly && (url.pathname.startsWith('/api/') || url.pathname==='/avatar-object')){
    res.writeHead(503,{'Content-Type':'application/json; charset=utf-8','Cache-Control':'no-store'});
    res.end(JSON.stringify({message:'本机预览未连接账号服务，请使用免登录体验。'}));
    return;
  }
  if (url.pathname === '/avatar-object') {
    const allowedOrigins = [origin, `http://127.0.0.1:${port}`];
    if (!['GET','PUT'].includes(req.method) || req.headers.origin && !allowedOrigins.includes(req.headers.origin)) { res.writeHead(403).end(); return; }
    let target;
    try { target = avatarTarget(req.headers['x-avatar-url'], avatarEndpoint, avatarBucket); }
    catch { res.writeHead(400).end(); return; }
    const length = Number(req.headers['content-length']);
    if (req.method === 'PUT' && (!Number.isSafeInteger(length) || length < 1 || length > 5 * 1024 * 1024)) { res.writeHead(413).end(); return; }
    const headers = { host: target.host };
    if (req.method === 'PUT') { headers['content-length'] = length; headers['content-type'] = req.headers['content-type'] || 'application/octet-stream'; }
    // Preserve signed Host while connecting to the explicitly configured local
    // address (Compose's minio hostname is not resolvable by a host browser).
    const upstream = request(new URL(target.pathname + target.search, avatarConnect), { method: req.method, headers, timeout: 15000 }, reply => {
      const ext = target.pathname.split('.').at(-1), type = {png:'image/png',jpg:'image/jpeg',jpeg:'image/jpeg',webp:'image/webp'}[ext];
      res.writeHead(reply.statusCode, {'Content-Type':type,'Cache-Control':'no-store','X-Content-Type-Options':'nosniff'});
      let bytes=0; reply.on('data',chunk=>{bytes+=chunk.length;if(bytes>5*1024*1024){reply.destroy();res.destroy();}});reply.on('error',()=>res.destroy());reply.pipe(res);
    });
    upstream.on('timeout',()=>upstream.destroy()); upstream.on('error',()=>{if(res.headersSent)res.destroy();else res.writeHead(502).end();});
    res.on('close',()=>upstream.destroy()); req.on('aborted',()=>upstream.destroy()); req.on('error',()=>upstream.destroy()); req.pipe(upstream); return;
  }
  if (url.pathname.startsWith('/api/')) {
    const target = new URL(url.pathname + url.search, gateway);
    const upload=url.pathname==='/api/user/chat/upload';
    const download=url.pathname==='/api/user/chat/file';
    if(upload && Number(req.headers['content-length'])>10*1024*1024+65536){
      res.writeHead(413,{'Content-Type':'application/json'}).end(JSON.stringify({message:'文件须小于等于 10 MB'}));return;
    }
    const headers = { accept: 'application/json' };
    for (const name of ['authorization', 'content-type', 'content-length']) {
      if (req.headers[name]) headers[name] = req.headers[name];
    }
    const upstream = request(target, { method: req.method, headers, timeout: upload?65000:15000 }, (reply) => {
      const response={'Content-Type':'application/json','Cache-Control':'no-store','X-Content-Type-Options':'nosniff'};
      if(download && reply.statusCode===200){
        const type=reply.headers['content-type'];
        response['Content-Type']=/^image\/(png|jpeg|gif|webp)$/.test(type)?type:'application/octet-stream';
        response['Content-Disposition']=reply.headers['content-disposition'] || 'attachment';
        response['Content-Security-Policy']="default-src 'none'; sandbox";
        if(reply.headers['content-length'])response['Content-Length']=reply.headers['content-length'];
      }
      res.writeHead(reply.statusCode,response);
      reply.on('error',()=>res.destroy());
      reply.pipe(res);
    });
    upstream.on('timeout', () => upstream.destroy());
    upstream.on('error', () => {
      if (res.headersSent) return res.destroy();
      res.writeHead(502, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ message: '无法连接 RelayIM 网关' }));
    });
    res.on('close', () => upstream.destroy());
    req.on('aborted',()=>upstream.destroy());req.on('error',()=>upstream.destroy());
    req.pipe(upstream);
    return;
  }

  const asset = assets[url.pathname];
  if (!asset || !['GET', 'HEAD'].includes(req.method)) {
    res.writeHead(404).end();
    return;
  }
  try {
    const body = await readFile(new URL(asset[0], import.meta.url));
    res.writeHead(200, { 'Content-Type': asset[1].startsWith('image/') ? asset[1] : asset[1] + '; charset=utf-8', 'Cache-Control': 'no-store' });
    res.end(req.method === 'HEAD' ? undefined : body);
  } catch {
    res.writeHead(500).end();
  }
});

server.on('upgrade', (req, socket, head) => {
  if(previewOnly){socket.end('HTTP/1.1 503 Service Unavailable\r\nConnection: close\r\n\r\n');return;}
  const allowedOrigins = [origin, `http://127.0.0.1:${port}`];
  const protocols = (req.headers['sec-websocket-protocol'] || '').split(',').map((value) => value.trim());
  const token = protocols.find((value) => /^bearer\.[\w.-]+$/.test(value))?.slice(7);
  const key = req.headers['sec-websocket-key'];
  if (!key || req.headers['sec-websocket-version'] !== '13' || req.url !== '/live' || !allowedOrigins.includes(req.headers.origin) || !protocols.includes('relayim') || !token) {
    socket.end('HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n');
    return;
  }

  const fail = () => socket.end('HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n');
  const upstream = request(realtime, {
    method: 'GET', timeout: 10000,
    headers: {
      connection: 'Upgrade', upgrade: 'websocket', origin: upstreamOrigin,
      'sec-websocket-key': key, 'sec-websocket-protocol': 'relayim.string-ids.v1',
      'sec-websocket-version': '13', authorization: `Bearer ${token}`,
    },
  });
  socket.on('error', () => upstream.destroy());
  socket.on('close', () => upstream.destroy());
  upstream.on('error', fail);
  upstream.on('timeout', () => upstream.destroy());
  upstream.on('response', (reply) => {
    reply.resume();
    fail();
  });
  upstream.on('upgrade', (reply, remote, remoteHead) => {
    remote.setTimeout(0);
    remote.on('error', () => socket.destroy());
    socket.on('close', () => remote.destroy());
    remote.on('close', () => socket.destroy());
    socket.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n'
      + `Sec-WebSocket-Accept: ${reply.headers['sec-websocket-accept']}\r\nSec-WebSocket-Protocol: relayim\r\n\r\n`);
    if (head.length) remote.write(head);
    if (remoteHead.length) socket.write(remoteHead);
    socket.pipe(remote).pipe(socket);
  });
  upstream.end();
});

server.listen(port, '127.0.0.1', () => console.log(`RelayIM frontend at ${origin}`));
