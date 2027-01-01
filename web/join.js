import { kindHere, kindLabel } from './kind.js';
import { T, said, fillPage } from './i18n.js';
fillPage();
const $ = id => document.getElementById(id);
$('name').value = T(kindLabel[kindHere()]);
// 別のブラウザーで登録済みの同じ端末なら、その名前が入る。
fetch('/api/join-hint?kind=' + kindHere()).then(r => r.json()).then(h => {
  if ($('name').value !== T(kindLabel[kindHere()])) return;
  $('name').value = h.name;
  if (h.known) $('hint').textContent = T('登録済みの「{0}」と同じデバイスとして接続します。名前を変えると、別のデバイスとして登録されます。', h.name);
}, () => {});
$('f').addEventListener('submit', async e => {
  e.preventDefault();
  $('err').hidden = true;
  let msg = T('PC に接続できません。同じ Wi-Fi に接続されているか確認してください');
  try {
    const r = await fetch('/api/join', {
      method: 'POST', headers: { 'X-LocalDesk': '1' },
      body: JSON.stringify({ Code: $('code').value.replace(/\D/g, ''), Name: $('name').value, Kind: kindHere() }),
    });
    if (r.ok) { location.replace('/'); return; }
    msg = said((await r.json()).error);
  } catch { /* 下で知らせる */ }
  $('err').textContent = msg;
  $('err').hidden = false;
});
