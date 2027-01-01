import { kindHere, kindLabel } from './kind.js';
const $ = id => document.getElementById(id);
$('name').value = kindLabel[kindHere()];
// 別のブラウザーで登録済みの同じ端末なら、その名前が入る。
fetch('/api/join-hint?kind=' + kindHere()).then(r => r.json()).then(h => {
  if ($('name').value !== kindLabel[kindHere()]) return;
  $('name').value = h.name;
  if (h.known) $('hint').textContent = '登録済みの「' + h.name + '」と同じデバイスとして接続します。名前を変えると、別のデバイスとして登録されます。';
}, () => {});
$('f').addEventListener('submit', async e => {
  e.preventDefault();
  $('err').hidden = true;
  let msg = 'PC に接続できません。同じ Wi-Fi に接続されているか確認してください';
  try {
    const r = await fetch('/api/join', {
      method: 'POST', headers: { 'X-LocalDesk': '1' },
      body: JSON.stringify({ Code: $('code').value.replace(/\D/g, ''), Name: $('name').value, Kind: kindHere() }),
    });
    if (r.ok) { location.replace('/'); return; }
    msg = (await r.json()).error;
  } catch { /* 下で知らせる */ }
  $('err').textContent = msg;
  $('err').hidden = false;
});
