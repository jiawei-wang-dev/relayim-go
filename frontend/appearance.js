const $=id=>document.getElementById(id);
const pref=key=>'relayim.ui.'+key;
const system=matchMedia('(prefers-color-scheme: dark)');

export function appearance(workspace,changed) {
  const root=document.documentElement, picker=$('wallpaper'), custom=picker.querySelector('[value=custom]');
  const preview=$('theme-preview'),choices=document.querySelectorAll('[data-theme-choice]');
  let theme='light',image='',generation=0;
  try{
    theme=localStorage.getItem(pref('theme')) || theme;
    image=localStorage.getItem(pref('image')) || '';
  }catch{}
  if(!['light','dark','system'].includes(theme))theme='light';
  if(!/^data:image\/jpeg;base64,[a-z0-9+/=]+$/i.test(image))image='';
  function apply(){
    root.dataset.theme=theme==='system'?(system.matches?'dark':'light'):theme;
    for(const button of choices)button.setAttribute('aria-pressed',String(button.dataset.themeChoice===theme));
    custom.disabled=!image;
    $('wallpaper-remove').hidden=!image;
    if(!image && picker.value==='custom')picker.value='coast';
    preview.dataset.wallpaper=picker.value;
    if(image)root.style.setProperty('--custom-image','url("'+image+'")');
    else root.style.removeProperty('--custom-image');
    workspace.dataset.wallpaper=picker.value;
    changed();
  }
  function save(key,value){
    try{localStorage.setItem(pref(key),value);return true;}
    catch{$('wallpaper-status').textContent='此浏览器无法保存更多偏好，请清理站点空间后重试。';return false;}
  }
  for(const button of choices)button.onclick=()=>{
    theme=button.dataset.themeChoice;save('theme',theme);apply();
  };
  system.addEventListener('change',apply);
  picker.addEventListener('change',apply);
  $('wallpaper-upload').onclick=()=>$('wallpaper-file').click();
  $('wallpaper-file').onchange=async event=>{
    const file=event.target.files[0];
    event.target.value='';
    if(!file)return;
    const id=++generation;
    const status=$('wallpaper-status');
    status.textContent='正在处理图片…';
    let bitmap;
    try{
      if(!/^image\/(png|jpeg|webp)$/.test(file.type) || file.size>10485760)throw new Error('请选择 10 MB 内的 JPG、PNG 或 WebP 图片。');
      bitmap=await createImageBitmap(file);
      if(id!==generation)return;
      const scale=Math.min(1,1600/Math.max(bitmap.width,bitmap.height));
      const canvas=document.createElement('canvas');
      canvas.width=Math.max(1,Math.round(bitmap.width*scale));canvas.height=Math.max(1,Math.round(bitmap.height*scale));
      const ctx=canvas.getContext('2d',{alpha:false});
      ctx.fillStyle='#e7f0eb';ctx.fillRect(0,0,canvas.width,canvas.height);
      ctx.drawImage(bitmap,0,0,canvas.width,canvas.height);
      const encoded=canvas.toDataURL('image/jpeg',0.8);
      if(!save('image',encoded))return;
      image=encoded;custom.disabled=false;picker.value='custom';
      save('wallpaper','custom');apply();status.textContent='已在本机保存，仅自己可见。';
    }catch(error){
      if(id===generation)status.textContent=error.name==='Error'?error.message:'无法读取图片，请换一张试试。';
    }finally{bitmap?.close();}
  };
  $('wallpaper-remove').onclick=()=>{
    generation++;
    image='';
    try{localStorage.removeItem(pref('image'));}catch{}
    if(picker.value==='custom'){picker.value='coast';save('wallpaper','coast');}
    $('wallpaper-status').textContent='已删除本机背景图。';apply();
  };
  apply();
}
