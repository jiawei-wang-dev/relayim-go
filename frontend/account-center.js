export function authRequest(mode, values) {
  const account = values.account?.trim();
  if (!account) throw new Error('请输入账号');
  if (mode === 'code') return { path: '/api/user/loginCode', body: { account, code: values.code } };
  if (mode === 'register') {
    if (values.password !== values.confirmPassword) throw new Error('两次密码不一致');
    return { path: '/api/user/register', body: { ...values, account, nickname: values.nickname?.trim() } };
  }
  return { path: '/api/user/loginPassword', body: { account, password: values.password } };
}

export function accountCenter({ api, account, expired, changed }) {
  const $ = id => document.getElementById(id), dialog = $('account-center');
  let generation = 0, preview, busy = false;
  const clearPreview = () => { if (preview) URL.revokeObjectURL(preview); preview = undefined; };
  async function show() {
    const owner = account(); if (!owner) return;
    const version = ++generation, current = () => account() === owner && version === generation && dialog.open;
    clearPreview(); $('account-profile').replaceChildren(); $('account-notice').textContent = '正在加载…';
    if (!dialog.open) dialog.showModal();
    try {
      const profile = await api('/api/user/getUserInfo', undefined, owner.token);
      if (!current()) return;
      for (const [label, value] of [['昵称', profile.nickname], ['账号', profile.account], ['用户 ID', profile.userId], ['简介', profile.description || '暂无简介']]) {
        const p = document.createElement('p'); p.textContent = label + '：' + value; $('account-profile').append(p);
      }
      if (profile.avatarPreviewUrl) {
        try {
          const response = await fetch('/avatar-object', { headers: { 'X-Avatar-URL': profile.avatarPreviewUrl } });
          if (!response.ok) throw new Error('头像预览暂不可用');
          const blob = await response.blob(); if (!current()) return;
          preview = URL.createObjectURL(blob); const img = document.createElement('img'); img.src = preview; img.alt = '当前头像'; img.className = 'profile-avatar'; $('account-profile').prepend(img);
        } catch (error) { if (current()) $('account-notice').textContent = error.message; return; }
      }
      if (current()) $('account-notice').textContent = '';
    } catch (error) { if (current()) $('account-notice').textContent = error.message; }
  }
  async function submit(form, action) {
    const owner = account(), version = generation;
    if (!owner || busy) return;
    const operation = {}; busy = operation; const button = form.querySelector('button'); button.disabled = true;
    const current = () => account() === owner && generation === version && dialog.open;
    $('account-notice').textContent = '正在保存…';
    try { await action(owner, current); }
    catch (error) { if (current()) $('account-notice').textContent = error.message; }
    finally { if (busy === operation) busy = false; button.disabled = false; }
  }
  $('avatar-form').onsubmit = event => {
    event.preventDefault(); const form = event.currentTarget, file = form.elements.avatar.files[0];
    submit(form, async (owner, current) => {
      if (!file || !['image/png','image/jpeg','image/webp'].includes(file.type) || !/\.(png|jpe?g|webp)$/i.test(file.name) || file.size < 1 || file.size > 5 * 1024 * 1024) throw new Error('请选择 5 MiB 以内的 PNG、JPEG 或 WebP 图片');
      const target = await api('/api/user/uploadUrl?fileName=' + encodeURIComponent(file.name) + '&fileSize=' + file.size, undefined, owner.token);
      if (!current()) return;
      const response = await fetch('/avatar-object', { method: 'PUT', headers: { 'X-Avatar-URL': target.uploadUrl, 'Content-Type': file.type }, body: file });
      if (!response.ok) throw new Error('头像上传失败，请重试');
      if (!current()) return;
      // Runtime handler accepts only URI; authenticated identity owns the object.
      await api('/api/user/update/avatar', { uri: target.downloadUrl }, owner.token);
      if (!current()) return;
      owner.avatar = target.downloadUrl; form.reset(); changed(); await show();
      if (account() === owner && dialog.open) $('account-notice').textContent = '头像已更新';
    });
  };
  $('password-form').onsubmit = event => {
    event.preventDefault(); const form = event.currentTarget, values = Object.fromEntries(new FormData(form));
    submit(form, async (owner, current) => {
      if (values.newPassword !== values.confirmPassword) throw new Error('两次新密码不一致');
      await api('/api/user/updatePassword', { oldPassword: values.oldPassword, newPassword: values.newPassword }, owner.token);
      if (!current()) return;
      form.reset(); expired(); document.getElementById('connect').click(); $('login-error').textContent = '密码已修改，原登录已失效，请使用新密码登录';
    });
  };
  $('account-close').onclick = () => dialog.close();
  $('account-sign-out').onclick = () => $('sign-out').click();
  dialog.addEventListener('close', () => { generation++; busy=false; clearPreview(); $('password-form').reset(); $('avatar-form').reset(); $('account-profile').replaceChildren(); });
  return { show, close: () => { if (dialog.open) dialog.close(); } };
}
