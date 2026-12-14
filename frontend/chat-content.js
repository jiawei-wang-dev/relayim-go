// Keep wire rows immutable. A revision changes the view, never clientMessageId,
// message position, Offline ACK sequence, or delivery/read receipt identity.
export const RICH = 4, COMMENT = 5, MAX_BYTES = 10 * 1024 * 1024;
const typeOf = row => Number(row.type ?? row.messageType ?? 1);
const isRich = type => type === RICH || type === COMMENT;
const fileId = /^[a-f0-9]{32}$/;
const image = /^image\/(?:png|jpeg|webp|gif)$/;
export function validFile(f) {
  return !!f && fileId.test(f.id) && typeof f.name==='string' && f.name.length>0 &&
    Number.isSafeInteger(f.size) && f.size>0 && f.size<=MAX_BYTES && /^[a-f0-9]{64}$/.test(f.sha256) &&
    (image.test(f.mime) || f.mime==='application/octet-stream');
}
export function detail(row) {
  if (!row || !isRich(typeOf(row))) return;
  try {
    const d=JSON.parse(row.wireContent ?? row.content);
    return d && typeof d==='object' ? d : {};
  } catch { return {}; }
}
const version=r=>Number.isSafeInteger(r) && r>0 ? r : 0;
export function revisionOf(row) {
  return version(detail(row)?.revision);
}
export function project(row,patch) {
  if (!patch || revisionOf(patch)<=revisionOf(row)) return row;
  const {wireContent,...base}=row;
  return {...base,type:typeOf(patch),content:patch.content};
}
export function viewRow(row,patch) {
  row=project(row,patch);
  const type=typeOf(row), d=detail(row);
  if (!d) return {...row,type};
  const revision=version(d.revision), recalled=Boolean(d.recalled && revision);
  const f=!recalled && validFile(d.file) ? d.file : undefined;
  const photos=f && image.test(f.mime) ? [{...f,sessionId:String(row.sessionId)}] : undefined;
  const file=f && !photos ? {...f,sessionId:String(row.sessionId)} : undefined;
  const content=recalled ? '消息已撤回' : f ? (photos?'［图片］':'［文件］')+f.name :
    typeof d.text==='string' ? d.text : '［消息不可用］';
  return {...row,type,wireContent:row.wireContent ?? row.content,content,revision,recalled,
    mentions:!recalled && Array.isArray(d.mentions)?d.mentions.map(String):[],
    isComment:type===COMMENT,attachmentOnly:Boolean(f),photos,file};
}
export function encodeContent({text,mentions,file}) {
  // Wire field order mirrors chatmsg.Detail. JSON.stringify leaves JS line
  // separators literal, whereas Go's JSON encoder always escapes them.
  const data = file ? {file:{id:file.id,name:file.name,size:file.size,mime:file.mime,sha256:file.sha256}} :
    {text,...mentions?.length && {mentions}};
  return JSON.stringify(data).replace(/\u2028/g,'\\u2028').replace(/\u2029/g,'\\u2029');
}
export function mentionIDs(text,members,self,chosen=new Map()) {
  if (!members) return [];
  const names = new Map();
  for (const [key,label] of members) {
    if (!label || String(key)===String(self)) continue;
    names.set(label,names.has(label)?null:key);
  }
  const labels=[...names.keys()].sort((a,b)=>b.length-a.length);
  const ids=new Set();
  for(let i=text.indexOf('@');i>=0;i=text.indexOf('@',i+1)) {
    if(i>0 && /[a-z0-9_.-]/i.test(text[i-1]))continue;
    const label=labels.find(name=>text.startsWith(name,i+1) && !/[\p{Letter}\p{Number}_]/u.test(text[i+1+name.length] || ''));
    if (!label)continue;
    const key=chosen.get(label) || names.get(label);
    if(key && members.get(key)===label)ids.add(String(key));
    i+=label.length;
  }
  return [...ids];
}
export function summary(row) {
  return row.isComment && !row.recalled ? '［评论］'+row.content : row.content;
}
