// 文節で折り返せないブラウザー（Mac の窓と iPhone）で、日本語の説明文が語の途中で折れないようにする。
// 助詞や句読点のあとから次の語が始まる所にだけ、目に見えない切れ目を置く。
import { lang } from './i18n.js';

const native = CSS.supports('word-break', 'auto-phrase');
const split = text => text
  .replace(/(?<=[A-Za-z0-9]) (?=[ぁ-んァ-ヶー一-龠])/g, '\u00a0')
  .replace(/(?<=この|その|どの) /g, '\u00a0')
  .replace(/(?<=[、。」])(?![、。」\s]|$)/g, '\u200b')
  .replace(/(?<=[ぁ-ん])(?<!読み|取り|受け|書き)(?<![\sァ-ヶ一-龠、。「][おご])(?=[一-龠ァ-ヶ「])/g, '\u200b');

export function phrase(...roots) {
  if (native || lang !== 'ja') return;
  for (const root of roots) for (const e of [root, ...root.querySelectorAll('p,b,h1,h2,h3,small,.sub,.box')]) {
    if (!e.matches('p,b,h1,h2,h3,small,.sub,.box') || e.closest('.nm,.rowlist,.name')) continue;
    for (const t of e.childNodes) if (t.nodeType === 3 && !t.data.includes('\u200b')) { const s = split(t.data); if (s !== t.data) { t.data = s; e.classList.add('ph'); } }
  }
}
