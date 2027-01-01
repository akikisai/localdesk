// 構成プロファイルを受け取れるのは Safari だけで、ほかのブラウザーではただのファイルとして保存される。
import { T, fillPage } from './i18n.js';
fillPage();
const ua = navigator.userAgent;
if (/iPhone|iPad|iPod/.test(ua) && (/CriOS|FxiOS|EdgiOS|OPiOS|GSA|Line\//.test(ua) || !/Version\/.*Safari\//.test(ua))) {
  document.getElementById('here').textContent = location.href;
  document.getElementById('safari').hidden = false;
}
const info = await (await fetch('/setup/info')).json();
document.getElementById('open').href = info.name + '/join';
const alt = document.getElementById('alt');
const a = document.createElement('a');
a.href = info.ip + '/join';
a.textContent = T('開けない場合は、別のアドレスをお試しください。');
alt.append(a);
