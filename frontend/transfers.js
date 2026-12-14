import { apiData } from './wire.js';
import { MAX_BYTES, validFile } from './chat-content.js';

let owner, expire;
const requests=new Set();
const images=new Map();

export function connectMedia(current,onExpire) {
  owner=current;
  expire=onExpire;
}
export function stopTransfers() {
  for(const request of requests) request.abort();
  requests.clear();
  for(const id of images.keys()) discardImage(id);
}
export function discardImage(id) {
  const entry=images.get(id);
  if(!entry)return;
  images.delete(id);
  entry.abort.abort();
  if(entry.url)URL.revokeObjectURL(entry.url);
}
async function digest(file) {
  const hash=await crypto.subtle.digest('SHA-256',await file.arrayBuffer());
  return [...new Uint8Array(hash)].map(byte=>byte.toString(16).padStart(2,'0')).join('');
}

export async function upload(t,m,progress) {
  const account=owner(),file=m.uploadFile;
  if(!account || !file || file.size<1 || file.size>MAX_BYTES)throw new Error('附件大小须在 1 字节到 10 MB 之间');
  const form=new FormData();
  form.append('file',file);
  const query=new URLSearchParams({sessionId:t.key,clientMessageId:m.clientMessageId});
  const meta=await new Promise((resolve,reject)=>{
    const xhr=new XMLHttpRequest();
    requests.add(xhr);
    m.request=xhr;
    xhr.open('POST','/api/user/chat/upload?'+query);
    xhr.setRequestHeader('Authorization','Bearer '+account.token);
    xhr.timeout=60000;
    xhr.upload.onprogress=e=>{if(e.lengthComputable)progress(Math.min(99,Math.round(100*e.loaded/e.total)));};
    xhr.onload=()=>{
      if(xhr.status===401 && owner()===account)expire();
      try { resolve(apiData(xhr.responseText,{status:xhr.status,ok:xhr.status===200})); }
      catch(error){
        // Reconnecting will not repair invalid names, revoked membership,
        // oversized payloads or a key already bound to different bytes.
        error.terminal=[400,403,409,413,422].includes(xhr.status);
        reject(error);
      }
    };
    xhr.onabort=()=>reject(new Error('已取消上传'));
    xhr.onerror=()=>reject(new Error('上传中断，请检查网络'));
    xhr.ontimeout=()=>reject(new Error('上传超时'));
    xhr.onloadend=()=>{requests.delete(xhr);if(m.request===xhr)delete m.request;};
    xhr.send(form);
  });
  if(!validFile(meta) || meta.size!==file.size || meta.sha256!==await digest(file))throw new Error('上传校验失败，请重试');
  progress(100);
  return meta;
}

// Resolve private bytes through the signed gateway. No bearer token, object URL
// or external URL is persisted in message content or an image's src attribute.
export async function fetchAttachment(file,abort=new AbortController()) {
  const account=owner();
  if(!account || !validFile(file))throw new Error('附件信息无效');
  const query=new URLSearchParams({sessionId:file.sessionId,fileId:file.id});
  requests.add(abort);
  const timer=setTimeout(()=>abort.abort(),30000);
  try {
    let res;
    for(let attempt=0;attempt<4;attempt++){
      res=await fetch('/api/user/chat/file?'+query,{headers:{Authorization:'Bearer '+account.token},signal:abort.signal,cache:'no-store'});
      // Route and Store consume in parallel. A live image can arrive before its row.
      if(![404,429,503].includes(res.status) || attempt===3)break;
      await res.body?.cancel();
      await new Promise(resolve=>setTimeout(resolve,170*2**attempt+Math.random()*100));
    }
    if(res.status===401 && owner()===account)expire();
    if(!res.ok)throw new Error(res.status===404?'附件未就绪或已撤回':'获取附件失败，请稍后重试');
    const blob=await res.blob();
    if(blob.size!==file.size || await digest(blob)!==file.sha256)throw new Error('下载校验失败，请重试');
    if(account!==owner() || abort.signal.aborted)throw new Error('已取消下载');
    return new File([blob],file.name,{type:file.mime});
  } finally { clearTimeout(timer);requests.delete(abort); }
}

// Leave a transfer slot available for uploads and explicit downloads.
const imageQueue=[];
let loading=0;
function nextImage(){
  while(loading<3 && imageQueue.length){
    const {photo,entry,resolve,reject}=imageQueue.shift();
    if(entry.abort.signal.aborted){reject(new Error('已取消下载'));continue;}
    loading++;
    fetchAttachment(photo,entry.abort).then(resolve,reject).finally(()=>{loading--;nextImage();});
  }
}
export function imageUrl(photo) {
  if(!photo.id)return Promise.resolve(photo.url);
  if(images.has(photo.id)){
    const cached=images.get(photo.id);
    images.delete(photo.id);images.set(photo.id,cached);
    return cached.promise;
  }
  const entry={abort:new AbortController(),size:photo.size};
  images.set(photo.id,entry);
  entry.promise=new Promise((resolve,reject)=>{
    imageQueue.push({photo,entry,resolve,reject});
    nextImage();
  }).then(file=>{
    if(!images.has(photo.id) || entry.abort.signal.aborted)throw new Error('已取消下载');
    entry.url=URL.createObjectURL(file);
    let bytes=[...images.values()].reduce((n,x)=>n+(x.url?x.size:0),0);
    for(const [id,stored] of images){
      if(bytes<=48*1024*1024 && images.size<=64)break;
      if(id===photo.id||!stored.url)continue;
      bytes-=stored.size;discardImage(id);
    }
    return entry.url;
  }).catch(err=>{if(images.get(photo.id)===entry)images.delete(photo.id);throw err;});
  return entry.promise;
}
