import { stopTransfers, imageUrl, fetchAttachment, discardImage } from './transfers.js';
// Built-in photos and the sample itinerary belong to the local preview only.
const $ = id => document.getElementById(id);
const coast = ['托尔坎海滩','海边的露营车','冲浪日记','斯普利特角灯塔'].map((name,index)=>({name,index}));
const itinerary = `大洋路 · 周末路书
周六  08:30   南十字星车站集合
      10:00   托尔坎海滩
      12:30   安格尔西午餐
      15:00   斯普利特角灯塔
      17:30   洛恩海边集合

带上防晒、外套和充电宝。出发前在群里确认天气和路况。
（本地演示行程）`;
export const tripPhotos = [coast[0],coast[1],coast[3]];
export const surfPhoto = coast[2];
export const tripFile = new File([itinerary],'大洋路周末行程.txt',{type:'text/plain'});
const urls = new Set();
function localUrl(file){
  const url=URL.createObjectURL(file);
  urls.add(url);
  return url;
}
export function clearMedia(){
  stopTransfers();
  viewer.close();
  $('file-view').close();
  fileRequest?.abort();
  for (const url of urls) URL.revokeObjectURL(url);
  urls.clear();
  $('download-file').removeAttribute('href');
  $('photo-stage').replaceChildren();
  gallery=[];
}
export function attachment(file) {
  if (/^image\/(jpeg|png|webp|gif)$/.test(file.type)) {
    return {photos:[{name:file.name,url:localUrl(file)}]};
  }
  return {file};
}
export function forgetAttachment(m){
  const f=m.file || m.photos?.[0];
  if(!f)return;
  if(f.id)discardImage(f.id);
  if(f.url && urls.delete(f.url))URL.revokeObjectURL(f.url);
  if(gallery.some(row=>row===f || row.id && row.id===f.id)){
    viewer.close();gallery=[];$('photo-stage').replaceChildren();
  }
  if(fileViewed===f || f.id && fileViewed?.id===f.id)$('file-view').close();
}
// Re-rendering a long conversation can remove offscreen thumbnails before
// their first intersection. Release the old observations as the DOM changes.
const pending=new Map();
const prune=new MutationObserver(()=>{
  for(const target of pending.keys()){
    if(!target.isConnected)unwatch(target);
  }
});
function unwatch(target){
  observeImages.unobserve(target);
  pending.delete(target);
  if(!pending.size)prune.disconnect();
}
const observeImages=new IntersectionObserver(entries=>{
  for(const entry of entries){
    if(!entry.isIntersecting)continue;
    const load=pending.get(entry.target);
    unwatch(entry.target);
    if(entry.target.isConnected)load?.();
  }
});
export function picture(photo){
  if(photo.id){
    const img=new Image();
    img.alt=photo.name;
    img.className='remote-picture loading';
    const resolve=()=>imageUrl(photo).then(url=>{
      if(!img.isConnected)return;
      img.onload=()=>img.classList.remove('loading');
      img.onerror=()=>{img.className='remote-picture error';img.alt='无法显示，点开可下载';};
      img.src=url;
    }).catch(()=>{img.className='remote-picture error';img.alt='点按重新获取图片';});
    if(!pending.size){
      for(const id of ['messages','info-content','search-results','discussion-root','photo-stage']){
        prune.observe($(id),{childList:true,subtree:true});
      }
    }
    pending.set(img,resolve);observeImages.observe(img);
    return img;
  }
  if (photo.url) {
    const img=new Image();
    img.alt=photo.name;
    img.src=photo.url;
    return img;
  }
  const image=document.createElement('span');
  image.className='coast';
  image.dataset.photo=photo.index;
  return image;
}
let gallery=[], current=0;
const viewer=$('poster-view');
function show(index){
  current=(index+gallery.length)%gallery.length;
  const photo=gallery[current];
  $('photo-stage').replaceChildren(picture(photo));
  $('photo-counter').textContent=(current+1)+' / '+gallery.length;
  $('photo-title').textContent=photo.name;
  const download=$('download-image');
  download.hidden=!(photo.id || photo.url);
  download.removeAttribute('href');
  download.download=photo.name;
  if(!download.hidden)imageUrl(photo).then(url=>{if(viewer.open&&gallery[current]===photo)download.href=url;}).catch(()=>{if(gallery[current]===photo)download.hidden=true;});
  $('prev-photo').hidden=$('next-photo').hidden=gallery.length<2;
  if(!viewer.open)viewer.showModal();
}
viewer.querySelector('button').onclick=()=>viewer.close();
viewer.addEventListener('close',()=>{
  if(viewer.open)return;
  gallery=[];$('photo-stage').replaceChildren();$('download-image').removeAttribute('href');
});
$('prev-photo').onclick=()=>show(current-1);
$('next-photo').onclick=()=>show(current+1);
viewer.onkeydown=e=>{
  if(e.key==='ArrowLeft')show(current-1);
  if(e.key==='ArrowRight')show(current+1);
};
// Keep native two-finger zoom and vertical panning available in the lightbox.
const stage=$('photo-stage');
function swipeSurface(surface,dialog,slide){
  let touch;
  surface.addEventListener('touchstart',event=>{
    touch=event.touches.length===1 && !event.target.closest('button') && !(window.visualViewport?.scale>1)?event.touches[0]:undefined;
  },{passive:true});
  surface.addEventListener('touchcancel',()=>{touch=undefined;});
  surface.addEventListener('touchend',event=>{
    const start=touch;
    touch=undefined;
    if(!start || window.visualViewport?.scale>1)return;
    const end=event.changedTouches[0];
    const x=end.clientX-start.clientX;
    const y=end.clientY-start.clientY;
    if(y>64 && y>Math.abs(x)*1.6 && matchMedia('(max-width:690px)').matches)dialog.close();
    else if(slide && Math.abs(x)>44 && Math.abs(x)>Math.abs(y)*1.5)slide(x);
  },{passive:true});
}
swipeSurface(stage,viewer,x=>{if(gallery.length>1)show(current+(x>0?-1:1));});
swipeSurface($('discussion').querySelector('.dialog-head'),$('discussion'));
export function photoGrid(photos,sidebar=false){
  const grid=document.createElement('div');
  grid.className=sidebar?'strip':'album';
  for(const [index,photo] of photos.entries()){
    const button=document.createElement('button');
    button.type='button';
    button.className=index===0 && !sidebar?'poster':'photo';
    button.setAttribute('aria-label','查看照片 · '+photo.name);
    button.append(picture(photo));
    button.onclick=()=>{gallery=photos;show(index);};
    grid.append(button);
  }
  return grid;
}
let fileViewed,fileRequest;
export function sizeLabel(size){
  if(size>=1024*1024)return (size/1024/1024).toFixed(1)+' MB';
  return size<1024?size+' B':(size/1024).toFixed(1)+' KB';
}
function closeFile(){
  fileRequest?.abort();fileRequest=undefined;fileViewed=undefined;
  const a=$('download-file');
  if(a.hasAttribute('href')){URL.revokeObjectURL(a.href);urls.delete(a.href);a.removeAttribute('href');}
  $('file-text').textContent=$('file-name').textContent=$('file-source').textContent='';
}
$('file-view').addEventListener('close',()=>{if(!$('file-view').open)closeFile();});
async function openFile(file,source) {
  closeFile();
  const a=$('download-file'),text=$('file-text'),viewer=$('file-view');
  fileViewed=file;
  const request=fileRequest=new AbortController();
  const valid=()=>fileRequest===request && viewer.open;
  $('file-name').textContent=file.name;
  $('file-source').textContent=source;
  $('file-retry').hidden=a.hidden=true;
  $('file-retry').onclick=()=>openFile(file,source);
  text.textContent='正在获取文件…';
  if(!viewer.open)viewer.showModal();
  try {
    const blob=file.id?await fetchAttachment(file,request):file;
    if(!valid())return;
    const preview=/\.(txt|md|csv|log|json)$/i.test(blob.name) ? await blob.slice(0,8192).text() : '';
    if(!valid())return;
    text.textContent=preview ? preview+(blob.size>8192?'\n… 仅预览前 8 KB':'') :
      (file.id?'已校验 · ':'本地附件 · ')+sizeLabel(blob.size);
    a.href=localUrl(blob);a.download=file.name;a.hidden=false;
  }catch(err){
    if(!valid())return;
    text.textContent=err.name==='AbortError'?'下载超时，请重试':err.message;
    $('file-retry').hidden=false;
  }
}
export function fileButton(file,{author,date,time,ordinal,sidebar}={}){
  const button=document.createElement('button');
  button.type='button';
  button.className='document';
  const ext=document.createElement('span');
  ext.textContent=file.name.includes('.')?file.name.split('.').pop().toUpperCase().slice(0,4):'FILE';
  const title=document.createElement('strong');
  title.textContent=file.name;
  const size=document.createElement('small');
  const label=ordinal?'第 '+ordinal+' 份':'';
  const bytes=sizeLabel(file.size);
  const source=[author,date,time,label,bytes].filter(Boolean).join(' · ');
  if(ordinal){
    const order=document.createElement('b');
    order.className='file-order';
    order.title='按当前已加载的同名文件发送顺序排列';
    order.textContent=label;
    size.append(order,' ');
  }
  const detail=[sidebar && author, (sidebar || ordinal) && time, bytes].filter(Boolean).join(' · ');
  size.append(detail);
  button.title=file.name+' · '+source;
  button.setAttribute('aria-label',[file.name,source].join(' · '));
  button.append(ext,title,size);
  button.onclick=()=>openFile(file,source);
  return button;
}
