import { kindHere, kindLabel } from './kind.js';
import { icon, device, fileIcon } from './icons.js';
import { createDocs } from './docs.js';
import { canRead, reader } from './reader.js';
import { phrase } from './phrase.js';
import { createTour } from './tour.js';
import { T, said, lang, chosen, useLang, fillPage, monthDay, LANGS } from './i18n.js';

const $ = id => document.getElementById(id);
const phone = ['iphone', 'ipad', 'android'].includes(kindHere());
const PAGE = 400;
document.body.classList.toggle('phone', phone);

let S = null;
const ui = {
  dir: '', kind: 'all', dev: '', q: '', trash: false, shown: PAGE,
  view: localStorage.view || 'grid', sort: localStorage.sort || 'new',
  sel: new Set(), selecting: false, open: null, order: [], editing: '',
};
const mac = /Mac/.test(navigator.platform);

// ---- 道具 ----

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') e.className = v;
    else if (k === 'html') e.innerHTML = v;
    else if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k in e && k !== 'list') e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids.flat().filter(k => k !== null && k !== undefined && k !== false));
  return e;
}
const svg = html => { const t = document.createElement('template'); t.innerHTML = html; return t.content.firstChild; };
const base = p => p.slice(p.lastIndexOf('/') + 1);
const dirOf = p => p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '';
const ext = p => { const b = base(p), i = b.lastIndexOf('.'); return i > 0 ? b.slice(i).toLowerCase() : ''; };
const IMG = ['.jpg', '.jpeg', '.png', '.gif', '.webp', '.heic', '.heif', '.avif', '.bmp'];
const VID = ['.mp4', '.mov', '.m4v', '.webm'];
const TEXT = ['.txt', '.md', '.csv', '.log', '.json'];
const AUD = ['.mp3', '.m4a', '.wav', '.aac'];
const isImg = p => IMG.includes(ext(p)), isVid = p => VID.includes(ext(p)), isMedia = p => isImg(p) || isVid(p);

function size(n) {
  if (n < 1000) return n + ' B';
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { n /= 1000; i++; } while (n >= 1000 && i < 3);
  return (n < 10 ? n.toFixed(1) : Math.round(n)) + ' ' + u[i];
}
function when(ms, full) {
  const d = new Date(ms), now = new Date(), diff = (now - d) / 1000;
  const hm = d.getHours() + ':' + String(d.getMinutes()).padStart(2, '0');
  const md = monthDay(d);
  if (full) return (d.getFullYear() !== now.getFullYear() ? T('{0}年{1}', d.getFullYear(), md) : md) + ' ' + hm;
  if (diff < 60) return T('たった今');
  if (diff < 3600) return T('{0}分前', Math.floor(diff / 60));
  if (d.toDateString() === now.toDateString()) return hm;
  return d.getFullYear() === now.getFullYear() ? md : d.getFullYear() + '/' + (d.getMonth() + 1) + '/' + d.getDate();
}

async function api(path, body, method = 'POST') {
  let r;
  try {
    r = await fetch(path, { method, headers: { 'X-LocalDesk': '1', 'X-Lang': lang }, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new Error(T('PC に接続できません'));
  }
  if (r.status === 401) { location.replace('/join'); throw new Error(said('登録が必要です')); }
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(said(j.error || T('処理を完了できませんでした'))), { status: r.status });
  return j;
}
const attempt = async (f, done) => { try { const r = await f(); if (done) toast(done); return r; } catch (e) { toast(e.message); } };

let toastTimer;
function toast(msg, label, act) {
  $('toast').replaceChildren(el('span', {}, msg), ...(label ? [el('button', { onclick: () => { $('toast').className = ''; act(); } }, label)] : []));
  $('toast').className = 'on';
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $('toast').className = ''; }, label ? 7000 : 3600);
}

// 端末ごとに決まった色を割り当て、一覧で見分けられるようにする。
const COLORS = ['#7ea2dd', '#e9a587', '#e8c36a', '#a79bd6', '#e3a0b5', '#86bdd3', '#c0a98c', '#9aa7bd'];
function colorOf(id) {
  const i = S.devices.findIndex(d => d.id === id);
  if (i >= 0) return COLORS[i % COLORS.length];
  return '#cbd2dc';
}
const devIcon = (o, s = 20) => svg(device(o.kind, colorOf(o.id), s));
const who = (o, s) => el('span', { class: 'who' }, devIcon(o, s), el('span', {}, o.name));

const docs = createDocs({
  el, svg, icon, api, toast, base, dirOf, ext, $, phone, mac, state: () => S, changed: () => render(), load: () => load(), place: () => place(), memo: () => memo(),
  fileURL: f => fileURL(f), freeName: (...a) => freeName(...a), download: l => download(l), ask: (...a) => ask(...a), canOpen: f => canOpen(f), openApp: f => openApp(f),
});

// ---- 状態の取得 ----

// 取得の途中で呼ばれたら、終わったあとにもう一度取り直す。呼んだ側は、その取り直しまで待てる。
let loading = null, again = false;
function load() {
  again = true;
  return loading ||= (async () => {
    while (again) { again = false; await fetchState(); }
    loading = null;
  })();
}
async function fetchState() {
  try {
    S = await api('/api/state', undefined, 'GET');
    setOffline(false);
    if (S.lang !== chosen()) { useLang(S.lang); repaint(); }
    render();
    checkVersion();
  } catch (e) {
    if (S) setOffline(true);
    else $('content').replaceChildren(el('div', { class: 'empty' }, el('b', {}, e.message), el('button', { class: 'btn', onclick: () => location.reload() }, T('再試行'))));
  }
}
let offline = false;
function setOffline(v) { if (v !== offline) { offline = v; if (S) renderNotice(); } }

let es;
function connect() {
  es?.close();
  es = new EventSource('/api/events');
  es.onmessage = load;
  es.onerror = () => {
    setOffline(true);
    if (es.readyState === EventSource.CLOSED) setTimeout(() => { load(); connect(); }, 3000);
  };
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) { load(); if (es.readyState !== EventSource.OPEN) connect(); } });
setInterval(() => { if (!document.hidden && S) { renderTimes(); if (offline) load(); } }, 15000);

// ---- 描画 ----

function render() {
  if (S.local && S.setup) { setupScreen(); return; }
  if (!joining) document.querySelector('body > .page')?.remove();
  document.body.classList.toggle('selecting', ui.selecting || ui.sel.size > (phone ? 0 : 1));
  if (ui.dir && !S.files.some(f => f.path === ui.dir || f.path.startsWith(ui.dir + '/'))) ui.dir = '';
  const alive = new Set((ui.trash ? S.trash : S.files).map(f => f.path));
  for (const p of ui.sel) if (!alive.has(p)) ui.sel.delete(p);
  renderSide(); renderHead(); renderNotice(); renderList(); renderSel();
  if (ui.open && !alive.has(ui.open)) closeViewer();
  docs.sync();
  pairDialogs();
  greet();
  onState.forEach(f => f());
  offerTour();
}
const onState = new Set();

// 戻ると進むのために、見ていた場所を覚えておく。
const past = [], future = [];
const spot = () => ({ dir: ui.dir, kind: ui.kind, dev: ui.dev, trash: ui.trash });
function go(change, keep) {
  const from = spot();
  Object.assign(ui, { dir: '', kind: 'all', dev: '', trash: false, shown: PAGE, selecting: false }, change);
  if (!keep && JSON.stringify(from) !== JSON.stringify(spot())) { past.push(from); future.length = 0; }
  ui.sel.clear();
  document.body.classList.remove('menu');
  docs.show(null);
  $('content').scrollTop = 0;
}
const goBack = () => { if (past.length) { future.push(spot()); go(past.pop(), true); } };
const goForward = () => { if (future.length) { past.push(spot()); go(future.pop(), true); } };

function renderSide() {
  const files = S.files.filter(f => !f.dir);
  $('hostline').textContent = S.local ? S.host.name : T('{0} に接続中', S.host.name);
  const nav = (id, ic, label, n) => {
    const on = !ui.dev && (id === 'trash' ? ui.trash : !ui.trash && ui.kind === id);
    return el('button', { class: on ? 'on' : '', onclick: () => go(id === 'trash' ? { trash: true } : { kind: id }) }, svg(icon(ic)), label, el('span', { class: 'n' }, n || ''));
  };
  $('nav').replaceChildren(
    nav('all', 'home', T('ホーム'), files.length),
    nav('media', 'photo', T('写真と動画'), files.filter(f => isMedia(f.path)).length),
    nav('doc', 'doc', T('書類とその他'), files.filter(f => !isMedia(f.path)).length),
    nav('trash', 'trash', T('ゴミ箱'), S.trash.length));
  $('devices').replaceChildren(...S.devices.map(d => {
    const n = files.filter(f => f.origin.id === d.id).length;
    const mine = d.id === S.me.id;
    const state = mine ? T('このデバイス') : d.online ? T('オンライン') : T('オフライン');
    return el('button', { class: (ui.dev === d.id ? 'on' : '') + (d.online || mine ? '' : ' off'), title: T('{0} から追加したファイルを表示', d.name), onclick: () => go({ dev: d.id }) },
      devIcon(d, 24), el('span', { class: 'nm' }, el('b', {}, d.name), el('small', {}, state)),
      n ? el('span', { class: 'n' }, n) : null, el('i', { class: 'dot' + (d.online || mine ? ' on' : '') }));
  }));
  // まだつないでいない Desk は、つなぎ方が分かるよう一覧の続きに出す。
  const near = S.local ? desks() : [];
  if (sample === 'joined') $('devices').append(el('div', { class: 'sample' }, el('button', {}, nearIcon({ kind: 'windows' }, 24),
    el('span', { class: 'nm' }, el('b', {}, T('別の PC')), el('small', {}, T('オンライン'))), el('span', { class: 'tag' }, T('見本')), el('i', { class: 'dot on' }))));
  $('near').replaceChildren(...(near.length || sample === 'near' ? [el('h2', {}, T('近くの Desk'))] : []), ...near.slice(0, 3).map(d => deskBox(d)),
    near.length > 3 ? el('button', { class: 'rest', onclick: () => addDevice('pc') }, T('すべて表示')) : '', sample === 'near' ? sampleDesk() : '');
  const help = el('button', { class: 'guide', onclick: () => { document.body.classList.remove('menu'); startTour(); } }, svg(icon('help')), T('使い方'));
  $('sidefoot').replaceChildren(...(S.local ? [
    el('button', { class: 'add', onclick: () => addDevice() }, svg(icon('plus')), T('デバイスを追加')),
    el('button', { onclick: () => attempt(() => api('/api/reveal', { Path: '' })) }, svg(icon('folder')), T('フォルダを開く')),
    el('button', { onclick: settings }, svg(icon('gear')), T('設定')), help,
  ] : [help, el('button', { onclick: languageDialog }, svg(icon('globe')), T('言語'))]));
}

const place = () => ui.trash ? T('ゴミ箱') : ui.dev ? S.devices.find(d => d.id === ui.dev)?.name || T('デバイス') : ui.kind !== 'all' ? (ui.kind === 'media' ? T('写真と動画') : T('書類とその他')) : ui.dir ? base(ui.dir) : T('ホーム');
const canUp = () => !!(ui.dir || ui.dev || ui.trash || ui.kind !== 'all');
function goUp() { const d = ui.dir; go({ dir: dirOf(d) }); if (d && !phone) only({ path: d }); }

function renderHead() {
  const crumb = (label, dir, ic) => { const b = el('button', { onclick: () => go({ dir }) }, ic ? svg(icon(ic, 17)) : null, label); dropInto(b, dir); return b; };
  const sep = () => svg(icon('right', 14));
  const here = ui.trash ? 'trash' : ui.dev ? '' : ui.kind === 'media' ? 'photo' : ui.kind === 'doc' ? 'doc' : 'home';
  const c = [];
  if (!ui.dir) c.push(el('span', { class: 'cur' }, here ? svg(icon(here, 17)) : devIcon(S.devices.find(d => d.id === ui.dev) || {}, 19), el('span', {}, place())));
  else {
    const seg = ui.dir.split('/');
    c.push(crumb(phone ? '' : T('ホーム'), '', 'home'));
    seg.forEach((s, i) => { c.push(sep(), i === seg.length - 1 ? el('span', { class: 'cur' }, el('span', {}, s)) : crumb(s, seg.slice(0, i + 1).join('/'))); });
  }
  $('crumb').replaceChildren(...c);
  const nav = (ic, label, off, act) => el('button', { class: 'icon', title: label, ariaLabel: label, disabled: off, onclick: act }, svg(icon(ic, 19)));
  $('move').replaceChildren(nav('back', T('戻る'), !past.length, goBack), nav('forward', T('進む'), !future.length, goForward), nav('above', T('上のフォルダへ'), !canUp(), goUp));
  const seg = (v, ic, label) => el('button', { class: 'icon' + (ui.view === v ? ' on' : ''), title: label, ariaLabel: label, onclick: () => { ui.view = localStorage.view = v; render(); } }, svg(icon(ic)));
  const down = () => svg(icon('chevron', 14));
  if (phone) {
    const busy = ui.selecting || ui.sel.size;
    $('tools').replaceChildren(...[
      el('button', { class: 'btn pickmode', onclick: () => { ui.selecting = !busy; ui.sel.clear(); render(); } }, busy ? T('キャンセル') : T('選択')),
      canMake() && !busy ? el('button', { class: 'icon', ariaLabel: T('新規作成'), onclick: e => dropMenu(e, makeItems()) }, svg(icon('plus'))) : null,
      busy ? null : el('button', { class: 'icon', ariaLabel: T('並べ替え'), onclick: e => dropMenu(e, sortItems()) }, svg(icon('sort'))),
      ui.trash && !busy ? el('button', { class: 'icon', ariaLabel: T('ゴミ箱を空にする'), disabled: !S.trash.length, onclick: emptyTrash }, svg(icon('trash'))) : null,
    ].filter(Boolean));
  } else renderBar(seg, down);
  $('fab').hidden = ui.trash;
}
// コマンドバーは、選んだものに対する操作をいつも同じ場所に置く。
function renderBar(seg, down) {
  const list = picked(), one = list.length === 1, none = !list.length;
  const b = (ic, label, off, act, cls = '') => el('button', { class: 'cmd ' + cls, title: label, disabled: off, onclick: act }, svg(icon(ic, 18)), el('span', { class: 'lbl' }, label));
  $('bar').replaceChildren(...(ui.trash ? [
    b('undo', T('復元'), none, () => restore(list)),
    b('trash', T('ゴミ箱を空にする'), !S.trash.length, emptyTrash, 'bad'),
  ] : [
    el('button', { class: 'btn go up', onclick: () => $('pick').click() }, svg(icon('up', 18)), T('アップロード')),
    el('button', { class: 'btn', disabled: !canMake(), onclick: e => dropMenu(e, makeItems()) }, svg(icon('plus', 18)), T('新規'), down()),
    el('i', { class: 'vr' }),
    S.local ? b('copy', T('コピー'), none, () => copyFiles(list), 'ic') : null,
    S.local ? b('paste', T('貼り付け'), !canMake(), pasteFiles, 'ic') : null,
    b('pen', T('名前を変更'), !one, () => rename(list[0])),
    b('down', T('ダウンロード'), none, () => download(list)),
    b('trash', T('削除'), none, () => remove(list), 'bad'),
  ].filter(Boolean)), el('span', { class: 'gap' }),
  el('button', { class: 'cmd', title: T('並べ替え'), onclick: e => dropMenu(e, sortItems()) }, svg(icon('sort', 18)), el('span', { class: 'lbl' }, SORTS()[ui.sort]), down()),
  el('div', { class: 'seg' }, seg('grid', 'grid', T('グリッド表示')), seg('list', 'list', T('リスト表示'))));
  const all = items(), sum = expand(list).reduce((a, f) => a + (f.size || 0), 0);
  $('status').replaceChildren(el('span', {}, T('{0} 項目', all.length)), list.length ? el('span', {}, sum ? T('{0} 項目を選択（{1}）', list.length, size(sum)) : T('{0} 項目を選択', list.length)) : '', el('span', { class: 'gap' }),
    el('span', {}, offline ? T('オフライン') : S.transfer ? T('同期中') : S.devices.some(d => d.pc && !d.self) ? T('同期済み') : ''));
}

// PC が新しい版に変わったら、画面も読み込み直してそろえる。作業の途中なら、終わるまで待つ。
let shown;
function checkVersion() {
  if (shown === undefined) {
    shown = S.version;
    if (!S.local || !shown) return;
    if (localStorage.version && localStorage.version !== shown) toast(T('LocalDesk {0} に更新しました', shown));
    localStorage.version = shown;
  } else if (shown !== S.version && !ups.length && !docs.active() && !$('dlg').open && !ui.editing) location.reload();
}

const install = () => attempt(async () => {
  if (ups.length) throw new Error(T('アップロードが終わってから、もう一度お試しください'));
  delete localStorage.later;
  await api('/api/update/install', {});
});

function updateNote() {
  const u = S.update;
  if (!u) return null;
  if (u.state === 'restart') return el('div', { class: 'note' }, el('div', { class: 'grow' }, T('LocalDesk を開き直します'), el('small', {}, T('数秒で新しいバージョンの画面に変わります。'))));
  if (u.state === 'download') return el('div', { class: 'note' }, el('div', { class: 'grow' }, T('バージョン {0} をダウンロードしています', u.latest), el('small', {}, T('終わると、LocalDesk が自動で開き直します。'))),
    el('div', { class: 'bar', style: 'width:130px' }, el('i', { style: 'width:' + (u.total > 0 ? Math.min(100, u.done / u.total * 100) : 0) + '%' })));
  if (u.error) return el('div', { class: 'note warn' }, el('div', { class: 'grow' }, T('更新できませんでした'), el('small', {}, said(u.error))), el('button', { class: 'btn', onclick: install }, T('再試行')));
  if (!u.latest || localStorage.later === u.latest) return null;
  return el('div', { class: 'note' }, el('div', { class: 'grow' }, T('新しいバージョン {0} があります', u.latest), el('small', {}, T('更新すると、LocalDesk が一度閉じて開き直します。ファイルと接続はそのまま残ります。'))),
    el('button', { class: 'btn', onclick: () => { localStorage.later = u.latest; renderNotice(); } }, T('あとで')), el('button', { class: 'btn go', onclick: install }, T('更新')));
}

function renderNotice() {
  const out = [];
  const up = updateNote();
  if (up) out.push(up);
  if (offline && S.update?.state === 'restart') {
    // 開き直す間はつながらない。
  } else if (offline) {
    out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, T('PC に接続できません'), el('small', {}, T('PC が起動していて、同じ Wi-Fi に接続されているか確認してください。接続が戻ると自動で更新されます。')))));
  } else if (S.problem === 'missing') {
    out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, T('共有フォルダが見つかりません'), el('small', {}, S.local ? T('{0} を元の場所に戻すと再開します。ほかの PC のファイルは削除されません。', S.workspace) : T('PC の画面で確認してください。'))),
      S.local ? el('button', { class: 'btn', onclick: () => attempt(() => api('/api/rebuild-folder', {}), T('フォルダを再作成しました')) }, T('フォルダを再作成')) : null,
      S.local ? el('button', { class: 'btn', onclick: settings }, T('保存先を変更')) : null));
  } else if (S.lanError) {
    out.push(el('div', { class: 'note warn' }, said(S.lanError)));
  }
  if (S.transfer) {
    const t = S.transfer, pc = t.total ? Math.min(100, t.done / t.total * 100) : 0;
    out.push(el('div', { class: 'note' }, el('div', { class: 'grow' }, T('{0} から同期中', t.from), el('small', {}, t.left > 1 ? T('{0} ほか {1} 件', base(t.path), t.left - 1) : base(t.path))),
      el('div', { class: 'bar', style: 'width:130px' }, el('i', { style: 'width:' + pc + '%' }))));
  }
  if (S.full) out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, T('{0} の空き容量が足りないため、{1} 件を保存できていません', S.host.name, S.full), el('small', {}, T('空きを作ると、自動で再開します。')))));
  const odd = S.files.filter(f => f.fix);
  if (odd.length) {
    out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, T('{0} 件は、Windows で使えない文字が名前にあるため、Windows の PC に届いていません', odd.length), el('small', {}, odd.length > 1 ? T('{0} ほか', base(odd[0].path)) : base(odd[0].path))),
      el('button', { class: 'btn', onclick: () => attempt(async () => { await move(odd.map(f => ({ From: f.path, To: join(dirOf(f.path), f.fix), On: 'both' })).sort((a, b) => b.From.length - a.From.length)); await load(); }, T('名前を直しました')) }, T('名前を直す'))));
  }
  $('notice').replaceChildren(...out);
}

function items() {
  const q = ui.q.trim().normalize('NFC').toLowerCase();
  let list = ui.trash ? S.trash : S.files;
  const flat = ui.trash || ui.dev || ui.kind !== 'all' || q;
  if (flat) {
    list = list.filter(f => (ui.trash || !f.dir || q) && (!ui.dev || f.origin.id === ui.dev) &&
      (ui.kind === 'all' || (ui.kind === 'media') === isMedia(f.path)) && (!q || base(f.path).normalize('NFC').toLowerCase().includes(q)));
  } else {
    list = list.filter(f => dirOf(f.path) === ui.dir);
  }
  const t = f => ui.trash ? f.deletedAt : f.addedAt;
  const by = {
    new: (a, b) => t(b) - t(a),
    name: (a, b) => base(a.path).localeCompare(base(b.path), 'ja', { numeric: true }),
    size: (a, b) => b.size - a.size,
    from: (a, b) => a.origin.name.localeCompare(b.origin.name, 'ja') || t(b) - t(a),
  }[ui.sort];
  return [...list].sort((a, b) => (b.dir ? 1 : 0) - (a.dir ? 1 : 0) || by(a, b) || a.path.localeCompare(b.path));
}

const thumbURL = (f, large) => '/api/thumb?hash=' + f.hash + '&ext=' + encodeURIComponent(ext(f.path)) + (large ? '&s=l' : '');
const fileURL = (f, dl) => '/api/file?path=' + encodeURIComponent(f.path) + '&v=' + f.hash.slice(0, 12) + (dl ? '&dl=1' : '');

function picture(f, s) {
  const e = ext(f.path);
  const back = f.dir ? svg(fileIcon('folder', s)) : el('div', { class: 'file' }, svg(fileIcon(isImg(f.path) ? 'image' : isVid(f.path) ? 'video' : AUD.includes(e) ? 'audio' : 'doc', s)), s > 30 ? el('span', { class: 'ext' }, e.slice(1).toUpperCase() || T('ファイル')) : null);
  const kids = [back];
  if (!f.dir && (isMedia(f.path) || e === '.pdf')) {
    const img = el('img', { loading: 'lazy', alt: '', draggable: false, src: thumbURL(f) });
    img.onerror = () => img.remove();
    kids.push(img);
  }
  if (isVid(f.path) && s > 30) kids.push(el('span', { class: 'play' }, svg(icon('play', 14))));
  return kids;
}

const cache = new Map();
function keep(f, mode, build) {
  const dev = S.devices.findIndex(d => d.id === f.origin.id);
  const n = f.dir ? S.files.filter(x => !x.dir && x.path.startsWith(f.path + '/')).length : 0;
  const sig = [mode, f.hash, f.size, f.addedAt, f.deletedAt, f.origin.name, dev, f.on.join(), f.ready, n].join('|');
  const c = cache.get(mode + f.path);
  if (c && c.sig === sig) return c.e;
  const e = build(n);
  cache.set(mode + f.path, { sig, e });
  return e;
}

function renderList() {
  // 名前の入力中に一覧を作り直すと、入力欄が消えてしまう。
  if (ui.editing) return;
  const all = items(), list = all.slice(0, ui.shown);
  ui.order = all.filter(f => !f.dir).map(f => f.path);
  if (!all.length) { $('content').replaceChildren(emptyView()); return; }
  const mode = ui.view === 'list' && !phone ? 'list' : 'grid';
  const els = list.map(f => {
    const e = keep(f, (ui.trash ? 't' : '') + mode, n => mode === 'grid' ? card(f, n) : row(f, n));
    e.classList.toggle('sel', ui.sel.has(f.path));
    e.path = f.path;
    return e;
  });
  let box = $('content').firstElementChild;
  if (mode === 'grid') {
    if (!box?.classList.contains('grid')) box = el('div', { class: 'grid' });
    sync(box, els);
  } else {
    if (!box?.classList.contains('list')) {
      const th = (t, c = '', k) => el('th', { class: c }, k ? el('button', { title: SORTS()[k], onclick: () => { ui.sort = localStorage.sort = k; render(); } }, t) : t);
      box = el('table', { class: 'list' }, el('thead', {}, el('tr', {}, th(''), th(T('名前'), '', 'name'), th(T('追加元'), '', 'from'), th(T('日時'), 'c-date', 'new'), th(T('サイズ'), 'c-size', 'size'), th(T('保存済みの PC'), 'c-pcs'))), el('tbody'));
    }
    sync(box.tBodies[0], els);
  }
  const more = all.length > list.length ? el('button', { class: 'btn more', onclick: () => { ui.shown += PAGE; renderList(); } }, T('さらに表示（残り {0} 件）', all.length - list.length)) : null;
  const want = [box, more].filter(Boolean);
  if ($('content').children.length !== want.length || $('content').firstElementChild !== box || more) $('content').replaceChildren(...want);
}
function sync(box, els) {
  if (box.children.length === els.length && els.every((e, i) => box.children[i] === e)) return;
  box.replaceChildren(...els);
}
function renderTimes() {
  for (const t of document.querySelectorAll('time[data-t]')) t.textContent = when(+t.dataset.t);
}

const time = ms => { const t = el('time', { title: when(ms, true) }, when(ms)); t.dataset.t = ms; return t; };
const check = f => el('button', { class: 'chk', ariaLabel: T('{0} を選択', base(f.path)), onclick: e => { e.stopPropagation(); pick(f, e.shiftKey); } }, svg(icon('check', 14)));

function hook(e, f) {
  let hold;
  e.tabIndex = 0;
  e.addEventListener('click', ev => {
    if (e.held) { e.held = false; return; }
    if (phone) { if (ui.selecting || ui.sel.size || ui.trash) pick(f); else openItem(f); }
    else if (ev.metaKey || ev.ctrlKey || ev.shiftKey) pick(f, ev.shiftKey);
    else only(f);
  });
  if (!phone) {
    e.addEventListener('dblclick', ev => { if (!ev.target.closest('button, input') && !ui.trash) openItem(f); });
    e.addEventListener('contextmenu', ev => { if (ev.target.closest('input')) return; ev.preventDefault(); ev.stopPropagation(); if (!ui.sel.has(f.path)) only(f); itemMenu(f, ev); });
    if (!ui.trash) dragging(e, f);
  }
  e.addEventListener('touchstart', () => { hold = setTimeout(() => { e.held = true; pick(f); navigator.vibrate?.(10); }, 450); }, { passive: true });
  for (const t of ['touchend', 'touchmove', 'touchcancel']) e.addEventListener(t, () => clearTimeout(hold), { passive: true });
  e.addEventListener('contextmenu', ev => { if (phone) ev.preventDefault(); });
  return e;
}

const isText = f => !f.dir && TEXT.includes(ext(f.path)) && f.size < 1e6;
function openItem(f) { if (f.dir) go({ dir: f.path }); else if (isText(f)) docs.open(f.path); else openViewer(f.path); }
function only(f) { ui.sel.clear(); ui.sel.add(f.path); lastPick = f.path; render(); }

function card(f, n) {
  const t = f.deletedAt || f.addedAt, o = f.deletedBy || f.origin;
  return hook(el('div', { class: 'card' + (f.dir ? ' dir' : '') + (f.ready || f.dir ? '' : ' wait'), title: f.path + (f.ready || f.dir ? '' : '\n' + T('このファイルがある PC はオフラインです')) },
    check(f), el('div', { class: 'thumb' }, picture(f, f.dir ? 62 : 46)),
    el('div', { class: 'meta' }, el('div', { class: 'name' }, base(f.path)),
      el('div', { class: 'from' }, devIcon(o, 17), el('span', {}, f.dir ? T('{0} 件', n) : f.deletedAt ? T('{0} が削除', o.name) : o.name), time(t)))), f);
}
function row(f, n) {
  const o = f.origin;
  const pcs = S.devices.filter(d => d.pc && !f.dir && f.on.includes(d.id));
  return hook(el('tr', { class: f.ready || f.dir ? '' : 'wait', title: f.path },
    el('td', { style: 'width:44px' }, check(f)),
    el('td', {}, el('div', { class: 'nmcell' }, el('div', { class: 'mini' }, picture(f, 24)), el('div', { class: 'name' }, base(f.path)))),
    el('td', { class: 'nw' }, who(o, 19)),
    el('td', { class: 'nw c-date' }, f.deletedBy ? el('span', {}, T('{0} が削除', f.deletedBy.name) + ' ') : null, time(f.deletedAt || f.addedAt)),
    el('td', { class: 'num c-size' }, f.dir ? T('{0} 件', n) : size(f.size)),
    el('td', { class: 'c-pcs' }, el('div', { class: 'pcs' }, pcs.map(d => el('span', { title: d.name }, devIcon(d, 19)))))), f);
}

function emptyView() {
  const box = (ic, t, s, ...k) => el('div', { class: 'empty' }, svg(fileIcon(ic, 76)), el('b', {}, t), el('span', {}, s), ...k);
  if (ui.q) return box('doc', T('一致するファイルがありません'), T('「{0}」を含む名前は見つかりませんでした。', ui.q));
  if (ui.trash) return box('doc', T('ゴミ箱は空です'), T('削除したファイルは、7 日間ここに保管されます。'));
  if (ui.dev) return box('folder', T('ファイルはまだありません'), T('このデバイスから追加したファイルがここに表示されます。'));
  return box('folder', ui.dir ? T('このフォルダは空です') : T('ファイルはまだありません'), phone ? T('「アップロード」から、写真やファイルを追加できます。') : T('ここにファイルをドラッグすると、すべてのデバイスで共有されます。'),
    S.local && S.devices.length === 1 && !ui.dir ? el('button', { class: 'btn go', onclick: () => addDevice() }, T('デバイスを追加')) : null);
}

// ---- 選択 ----

let lastPick = null;
function pick(f, range) {
  if (range && lastPick) {
    const all = items().map(x => x.path), a = all.indexOf(lastPick), b = all.indexOf(f.path);
    if (a >= 0 && b >= 0) all.slice(Math.min(a, b), Math.max(a, b) + 1).forEach(p => ui.sel.add(p));
  } else if (ui.sel.has(f.path)) ui.sel.delete(f.path);
  else ui.sel.add(f.path);
  lastPick = f.path;
  render();
}
const picked = () => (ui.trash ? S.trash : S.files).filter(f => ui.sel.has(f.path));
// フォルダを選んだときは、中のファイルまで広げる。
const expand = list => { const m = new Map(); for (const f of list) for (const x of f.dir ? S.files.filter(y => !y.dir && y.path.startsWith(f.path + '/')) : [f]) m.set(x.path, x); return [...m.values()]; };

function renderSel() {
  const on = ui.selecting || ui.sel.size > 0;
  if (!phone) renderHead();
  $('selbar').hidden = !on || !phone;
  if (!on || !phone) return;
  const b = (ic, label, f, cls) => el('button', { class: cls || '', onclick: f, disabled: !ui.sel.size }, svg(icon(ic)), label);
  const clear = () => { ui.sel.clear(); ui.selecting = false; render(); };
  const all = () => { items().forEach(f => ui.sel.add(f.path)); render(); };
  const allBtn = el('button', { onclick: all }, svg(icon('check')), phone ? T('全選択') : T('すべて選択'));
  const list = picked();
  const kids = [el('b', {}, T('{0} 件', ui.sel.size))];
  if (ui.trash) kids.push(allBtn, b('undo', T('復元'), () => restore(list), 'main'));
  else {
    kids.push(allBtn);
    if (phone && list.length === 1 && list[0].dir) kids.push(b('pen', T('名前を変更'), () => renameDialog(list[0]), 'main'));
    else if (phone) kids.push(b('photo', T('写真に保存'), () => savePhotos(expand(list)), 'main'));
    kids.push(b('down', phone ? T('ファイルに保存') : T('ダウンロード'), () => download(list), phone ? '' : 'main'), b('trash', T('削除'), () => remove(list)));
  }
  kids.push(el('button', { onclick: clear, ariaLabel: T('選択を解除') }, svg(icon('x')), phone ? T('解除') : ''));
  $('selbar').replaceChildren(...kids);
}

// ---- 保存と削除 ----

function saveURL(url) {
  const a = el('a', { href: url, download: '' });
  document.body.append(a);
  a.click();
  a.remove();
}
async function download(list) {
  if (list.length === 1 && !list[0].dir) saveURL(fileURL(list[0], true));
  else {
    const r = await attempt(() => api('/api/zip', { Paths: list.map(f => f.path) }));
    if (!r) return;
    saveURL(r.url);
  }
  toast(phone ? T('「ファイル」アプリの「ダウンロード」に保存されます') : T('ダウンロードを開始しました'));
}

function remove(list) {
  const n = expand(list).length || list.length;
  ask(T('削除'), list.some(f => f.dir) ? T('{0}を、すべてのデバイスから削除します。フォルダ内のファイルを含め、{1} 件が対象です。7 日以内であれば、ゴミ箱から復元できます。', what(list.map(f => f.path)), n) : T('{0}を、すべてのデバイスから削除します。7 日以内であれば、ゴミ箱から復元できます。', what(list.map(f => f.path))), T('削除'), async () => {
    const files = expand(list).map(f => f.path);
    await api('/api/delete', { Paths: list.map(f => f.path) });
    ui.sel.clear(); ui.selecting = false;
    closeViewer();
    toast(T('削除しました'), files.length ? T('元に戻す') : '', () => attempt(() => api('/api/restore', { Paths: files }), T('復元しました')));
  }, true);
}
function emptyTrash() {
  ask(T('ゴミ箱を空にする'), T('{0} 件を、すべての PC から完全に削除します。この操作は取り消せません。', S.trash.length), T('完全に削除'), async () => { await api('/api/purge', {}); toast(T('ゴミ箱を空にしました')); }, true);
}

// ---- 新規作成、名前の変更、移動 ----

const canMake = () => !ui.trash && !ui.dev && ui.kind === 'all' && !ui.q.trim();
const what = paths => paths.length === 1 ? T('「{0}」', base(paths[0])) : T('{0} 件', paths.length);
const join = (dir, name) => (dir ? dir + '/' : '') + name;
function freeName(dir, stem, suffix = '') {
  const used = new Set(S.files.filter(f => dirOf(f.path) === dir).map(f => base(f.path).normalize('NFC').toLowerCase()));
  for (let i = 1; ; i++) {
    const n = stem + (i > 1 ? ' ' + i : '') + suffix;
    if (!used.has(n.toLowerCase())) return n;
  }
}
function goHome() { ui.q = $('q').value = ''; go({}); }
// 先に仮の名前で作り、そのまま名前を入力してもらう。
async function make(kind) {
  if (!canMake()) goHome();
  const dir = ui.dir, p = join(dir, kind === 'dir' ? freeName(dir, T('名称未設定フォルダ')) : freeName(dir, T('名称未設定'), kind));
  const r = await attempt(() => api(kind === 'dir' ? '/api/mkdir' : '/api/newfile', { Path: p }));
  if (!r) return;
  await reveal([p]);
  const f = S.files.find(x => x.path === p);
  if (!f) return;
  if (kind !== 'dir') { if (phone) docs.open(p, true); else rename(f, q => docs.open(q, true)); } else if (phone) renameDialog(f); else rename(f);
}
// 書いてすぐ送れるように、名前を聞かずに開く。
async function memo() {
  // 作ったものが出ない一覧を見ていたときは、戻ったときに見つかるよう、ホームに切り替える。
  if (ui.trash || ui.kind === 'media' || ui.q.trim() || ui.dev && ui.dev !== S.me.id) goHome();
  const dir = canMake() ? ui.dir : '', p = join(dir, freeName(dir, T('メモ'), '.md'));
  if (!await attempt(() => api('/api/newfile', { Path: p }))) return;
  await load();
  docs.open(p, true);
}
// reveal は、一覧を取り直してから、指定したものを選んで見える位置に出す。
async function reveal(paths) {
  S = await api('/api/state', undefined, 'GET');
  ui.sel = new Set(paths);
  lastPick = paths[0];
  render();
  elementOf(paths[0])?.scrollIntoView({ block: 'nearest' });
}
const elementOf = p => { const f = (ui.trash ? S.trash : S.files).find(x => x.path === p); return f && cache.get((ui.trash ? 't' : '') + (ui.view === 'list' && !phone ? 'list' : 'grid') + p)?.e; };
const move = async items => { const r = await api('/api/move', { Items: items }); docs.moved(r.done); return r; };

function renameDialog(f) {
  const inp = el('input', { class: 'text', value: base(f.path), maxLength: 120 });
  form(T('名前を変更'), [inp], T('変更'), async () => { const to = join(dirOf(f.path), inp.value.trim()); await move([{ From: f.path, To: to }]); await reveal([to]); });
  inp.focus();
  selectStem(inp, f);
}
function selectStem(inp, f) { const i = inp.value.lastIndexOf('.'); inp.setSelectionRange(0, !f.dir && i > 0 ? i : inp.value.length); }

function rename(f, then) {
  const box = elementOf(f.path)?.querySelector('.name');
  if (!box || ui.editing || ui.trash) return;
  const old = base(f.path), inp = el('input', { class: 'rename', value: old, maxLength: 120, spellcheck: false, ariaLabel: T('名前') });
  ui.editing = f.path;
  box.replaceChildren(inp);
  box.classList.add('edit');
  inp.focus();
  selectStem(inp, f);
  let done = false;
  const end = async save => {
    if (done) return;
    done = true;
    const name = inp.value.trim(), to = join(dirOf(f.path), name);
    ui.editing = '';
    box.classList.remove('edit');
    box.replaceChildren(old);
    if (!save || !name || name === old) { render(); then?.(f.path); return; }
    box.replaceChildren(name);
    try { await move([{ From: f.path, To: to }]); await reveal([to]); then?.(to); } catch (e) { box.replaceChildren(old); toast(e.message); render(); }
  };
  inp.addEventListener('blur', () => end(true));
  inp.addEventListener('keydown', e => {
    e.stopPropagation();
    // 日本語の変換を確定する Enter では、名前を決めない。
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === 'Enter') { e.preventDefault(); end(true); }
    if (e.key === 'Escape') { e.preventDefault(); end(false); }
  });
  for (const t of ['click', 'dblclick', 'mousedown', 'pointerdown']) inp.addEventListener(t, e => e.stopPropagation());
}

// 選んだものを引っ張って、フォルダへ移動する。ほかのアプリやデスクトップへはコピーする。
let drag = null;
const native = window.webkit?.messageHandlers?.drag;
async function dragOut(paths) {
  const r = await attempt(() => api('/api/paths', { Paths: paths }));
  if (r) native.postMessage(r); else drag = null;
}
addEventListener('dragdone', () => { drag = null; dropEnd(); });
function dragging(e, f) {
  const grip = e.tagName === 'TR' ? e.querySelector('.nmcell') : e;
  grip.draggable = true;
  grip.addEventListener('dragstart', ev => {
    if (ui.editing) { ev.preventDefault(); return; }
    if (!ui.sel.has(f.path)) only(f);
    // 選んだフォルダの中のものも一緒に選ばれていたら、フォルダだけを運ぶ。
    drag = [...ui.sel].filter(p => ![...ui.sel].some(q => p.startsWith(q + '/')));
    if (native) { ev.preventDefault(); dragOut(drag); return; }
    // Windows のブラウザーは、この形で渡すとデスクトップやエクスプローラーに保存する。渡せるのは 1 件なので、複数なら zip にまとめる。
    ev.dataTransfer.effectAllowed = 'copyMove';
    const one = drag.length === 1 && !f.dir;
    ev.dataTransfer.setData('DownloadURL', ['application/octet-stream', one ? base(f.path) : (drag.length === 1 ? base(f.path) : 'LocalDesk') + '.zip', location.origin + (one ? fileURL(f, true) : '/api/zip?' + new URLSearchParams(drag.map(p => ['p', p])))].join(':'));
    ev.dataTransfer.setData('application/x-localdesk', '1');
    if (drag.length > 1) {
      const g = el('div', { class: 'ghost' }, T('{0} 件', drag.length));
      document.body.append(g);
      ev.dataTransfer.setDragImage(g, 12, 12);
      setTimeout(() => g.remove());
    }
  });
  grip.addEventListener('dragend', () => { drag = null; });
  if (f.dir) dropInto(e, f.path);
}
function dropInto(e, dir) {
  e.dropDir = dir;
  const ok = () => drag && !drag.some(p => p === dir || dir.startsWith(p + '/')) && drag.some(p => dirOf(p) !== dir);
  e.addEventListener('dragover', ev => { if (ok()) { ev.preventDefault(); ev.dataTransfer.dropEffect = 'move'; e.classList.add('into'); } });
  e.addEventListener('dragleave', ev => { if (!e.contains(ev.relatedTarget)) e.classList.remove('into'); });
  e.addEventListener('drop', ev => {
    e.classList.remove('into');
    if (!ok()) return;
    ev.preventDefault();
    const items = drag.filter(p => dirOf(p) !== dir).map(p => ({ From: p, To: join(dir, base(p)) }));
    drag = null;
    moveAll(items);
  });
}
async function moveAll(items) {
  ui.sel.clear();
  const todo = await attempt(() => settleMove(items));
  if (!todo?.length) { load(); return; }
  const r = await attempt(() => move(todo));
  await load();
  if (!r) return;
  const failed = r.failed.length ? T('{0} 件を移動できませんでした。{1}', r.failed.length, said(r.error)) : '';
  // 置き換えたときは、元の位置に戻しても前の状態にならないので、取り消しを出さない。
  const undo = todo.some(i => i.On === 'replace') ? '' : '元に戻す';
  toast([T('{0} 件を移動しました', r.done.length), failed].filter(Boolean).join(stop()), undo && T(undo), () => attempt(() => move(r.done.map(i => ({ From: i.To, To: i.From })).reverse()), T('元に戻しました')));
}
const stop = () => lang === 'en' ? '. ' : '。';
// 移動先に同じ名前があるものは、扱いを選んでもらう。
async function settleMove(items) {
  const dir = dirOf(items[0].To), { items: hit } = await api('/api/clash', { Dir: dir, Names: items.map(i => base(i.To)) });
  const of = p => S.files.find(f => f.path === p) || {}, asked = items.filter((_, n) => hit[n]);
  const how = await chooseAll(asked.map(i => ({ name: base(i.To), dir, old: hit[items.indexOf(i)], neu: of(i.From), move: true })));
  if (!how) return [];
  asked.forEach((i, n) => { i.On = how[n]; });
  // 集めた中に同じ名前があっても、両方残す。
  return items.filter(i => i.On !== 'skip').map(i => ({ On: 'both', ...i }));
}
async function gather(list) {
  const p = join(ui.dir, freeName(ui.dir, T('名称未設定フォルダ')));
  if (!await attempt(async () => { await api('/api/mkdir', { Path: p }); return move(list.map(f => ({ From: f.path, To: join(p, base(f.path)), On: 'both' }))); })) { load(); return; }
  await reveal([p]);
  const f = S.files.find(x => x.path === p);
  if (f) rename(f);
}

// ---- コピーと貼り付け ----

async function copyFiles(list) {
  if (await attempt(() => api('/api/copy', { Paths: list.map(f => f.path) }))) toast(T('{0}をコピーしました', what(list.map(f => f.path))));
}
let pasting = false;
async function pasteFiles() {
  if (pasting) return;
  pasting = true;
  const wait = setTimeout(() => toast(T('貼り付けています')), 600);
  const dir = canMake() ? ui.dir : '';
  let r = await attempt(() => api('/api/paste', { Dir: dir }));
  clearTimeout(wait);
  if (r?.clash) {
    const names = Object.keys(r.clash);
    const how = await chooseAll(names.map(n => ({ name: n, dir, old: r.clash[n].old, neu: r.clash[n].new })));
    r = how && await attempt(() => api('/api/paste', { Dir: dir, On: Object.fromEntries(names.map((n, i) => [n, how[i]])) }));
  }
  pasting = false;
  if (!r?.paths?.length) { load(); return; }
  await reveal(r.paths);
  toast(T('{0}を貼り付けました', what(r.paths)));
}

// ---- 右クリックのメニュー ----

function menuAt(x, y, items) {
  closeMenu();
  const m = el('div', { id: 'ctx', role: 'menu' }, items.filter(Boolean).map(i => i === '-' ? el('hr') :
    el('button', { role: 'menuitem', class: i.bad ? 'bad' : '', disabled: i.off, onclick: () => { closeMenu(); i.act(); } }, i.on === undefined ? svg(icon(i.icon, 17)) : el('span', { class: 'tick' }, i.on ? svg(icon('check', 15)) : ''), el('span', {}, i.label), i.key ? el('kbd', {}, i.key) : null)));
  document.body.append(m);
  const r = m.getBoundingClientRect();
  m.style.left = Math.max(8, Math.min(x, innerWidth - r.width - 8)) + 'px';
  m.style.top = Math.max(8, Math.min(y, innerHeight - r.height - 8)) + 'px';
}
function closeMenu() { $('ctx')?.remove(); }
addEventListener('pointerdown', e => { if (!e.target.closest('#ctx')) closeMenu(); }, true);
addEventListener('blur', closeMenu);
addEventListener('resize', closeMenu);
$('content').addEventListener('scroll', closeMenu);

const SORTS = () => ({ new: ui.trash ? T('削除日が新しい順') : T('追加日が新しい順'), name: T('名前順'), from: T('追加元ごと'), size: T('サイズが大きい順') });
const sortItems = () => Object.entries(SORTS()).map(([k, v]) => ({ label: v, on: ui.sort === k, act: () => { ui.sort = localStorage.sort = k; render(); } }));
const OPENABLE = ['.txt', '.md', '.csv', '.log', '.json', '.pdf', ...IMG, ...VID, ...AUD, '.docx', '.xlsx', '.pptx', '.pages', '.numbers', '.key'];
const canOpen = f => S.local && !f.dir && f.on.includes(S.host.id) && OPENABLE.includes(ext(f.path));
const openApp = f => attempt(() => api('/api/open', { Path: f.path }));

const makeItems = () => [
  { icon: 'newfolder', label: T('新しいフォルダ'), key: phone ? '' : mac ? '⇧⌘N' : 'Ctrl+Shift+N', act: () => make('dir') },
  { icon: 'doc', label: T('新しいテキストファイル（.txt）'), act: () => make('.txt') },
  { icon: 'doc', label: T('新しい Markdown ファイル（.md）'), act: () => make('.md') },
];
function blankMenu(ev) {
  const local = S.local && !ui.trash;
  menuAt(ev.clientX, ev.clientY, [
    ...(canMake() ? [...makeItems(), '-'] : []),
    S.local && canMake() ? { icon: 'paste', label: T('貼り付け'), key: mac ? '⌘V' : 'Ctrl+V', act: pasteFiles } : null,
    ui.trash ? null : { icon: 'up', label: T('アップロード'), act: () => $('pick').click() },
    local ? { icon: 'folder', label: T('フォルダを開く'), act: () => attempt(() => api('/api/reveal', { Path: ui.dir })) } : null,
    ui.trash ? { icon: 'trash', label: T('ゴミ箱を空にする'), bad: true, off: !S.trash.length, act: emptyTrash } : null,
    '-', ...sortItems(),
  ]);
}
function itemMenu(f, ev) {
  const list = picked(), one = list.length === 1;
  if (ui.trash) {
    menuAt(ev.clientX, ev.clientY, [{ icon: 'undo', label: T('復元'), act: () => restore(list) }]);
    return;
  }
  menuAt(ev.clientX, ev.clientY, [
    one && (f.dir || isText(f)) ? { icon: f.dir ? 'folder' : 'doc', label: f.dir ? T('開く') : T('タブで開く'), act: () => openItem(f) } : null,
    one && !f.dir ? { icon: 'eye', label: T('プレビュー'), key: 'Space', act: () => openViewer(f.path) } : null,
    one && canOpen(f) ? { icon: 'open', label: T('アプリで開く'), act: () => openApp(f) } : null,
    one && S.local && (f.dir || f.on.includes(S.host.id)) ? { icon: 'folder', label: mac ? T('Finder で表示') : T('エクスプローラーで表示'), act: () => attempt(() => api('/api/reveal', { Path: f.path })) } : null,
    one ? '-' : null,
    one ? { icon: 'pen', label: T('名前を変更'), key: mac ? 'return' : 'F2', act: () => rename(f) } : null,
    canMake() ? { icon: 'newfolder', label: T('選択項目から新しいフォルダ'), act: () => gather(list) } : null,
    S.local ? { icon: 'copy', label: T('コピー'), key: mac ? '⌘C' : 'Ctrl+C', act: () => copyFiles(list) } : null,
    { icon: 'down', label: T('ダウンロード'), act: () => download(list) },
    '-',
    { icon: 'trash', label: T('削除'), key: mac ? '⌘⌫' : 'Delete', bad: true, act: () => remove(list) },
  ]);
}
const restore = list => attempt(async () => { await api('/api/restore', { Paths: list.map(f => f.path) }); ui.sel.clear(); ui.selecting = false; render(); }, T('復元しました'));

$('content').addEventListener('contextmenu', ev => {
  if (phone || !S || S.setup) return;
  ev.preventDefault();
  if (ui.sel.size) { ui.sel.clear(); render(); }
  blankMenu(ev);
});

// ---- 余白からのドラッグで範囲選択 ----

$('content').addEventListener('pointerdown', ev => {
  if (phone || ev.pointerType === 'touch' || ev.button !== 0 || !S || S.setup) return;
  const t = ev.target;
  if (t.closest('.card, button, input, a, th, .nmcell')) return;
  const box = $('content');
  if (ev.clientX > box.getBoundingClientRect().left + box.clientWidth) return; // スクロールバー
  const add = ev.metaKey || ev.ctrlKey || ev.shiftKey, onRow = t.closest('tbody tr');
  const before = new Set(add ? ui.sel : []), rect0 = box.getBoundingClientRect();
  const x0 = ev.clientX - rect0.left, y0 = ev.clientY - rect0.top + box.scrollTop;
  let px = ev.clientX, py = ev.clientY, band = null, raf = 0;
  document.activeElement?.blur?.();
  const step = () => {
    raf = 0;
    if (!band) return;
    const r = box.getBoundingClientRect();
    const over = py < r.top + 24 ? py - r.top - 24 : py > r.bottom - 24 ? py - r.bottom + 24 : 0;
    if (over) box.scrollTop += Math.max(-18, Math.min(18, over / 2));
    const x1 = Math.max(0, Math.min(px - r.left, box.clientWidth)), y1 = Math.max(0, Math.min(py - r.top + box.scrollTop, box.scrollHeight));
    const a = { l: Math.min(x0, x1), t: Math.min(y0, y1), r: Math.max(x0, x1), b: Math.max(y0, y1) };
    Object.assign(band.style, { left: r.left + a.l + 'px', top: r.top + a.t - box.scrollTop + 'px', width: a.r - a.l + 'px', height: a.b - a.t + 'px', clipPath: `inset(${Math.max(0, box.scrollTop - a.t)}px 0 ${Math.max(0, a.b - box.scrollTop - r.height)}px 0)` });
    ui.sel = new Set(before);
    for (const e of box.querySelectorAll('.card, tbody tr')) {
      const q = e.getBoundingClientRect(), l = q.left - r.left, top = q.top - r.top + box.scrollTop;
      const hit = l < a.r && l + q.width > a.l && top < a.b && top + q.height > a.t;
      if (hit) before.has(e.path) ? ui.sel.delete(e.path) : ui.sel.add(e.path);
      e.classList.toggle('sel', ui.sel.has(e.path));
    }
    renderSel();
    if (over) raf = requestAnimationFrame(step);
  };
  const mv = e => {
    px = e.clientX; py = e.clientY;
    if (!band) {
      if (Math.hypot(px - ev.clientX, py - ev.clientY) < 5) return;
      band = el('div', { id: 'band' });
      document.body.append(band);
      document.body.classList.add('banding');
    }
    raf ||= requestAnimationFrame(step);
  };
  const up = () => {
    removeEventListener('pointermove', mv);
    removeEventListener('pointerup', up);
    removeEventListener('pointercancel', up);
    cancelAnimationFrame(raf);
    document.body.classList.remove('banding');
    if (band) {
      band.remove();
      band = null;
      // 放した場所の行が、続けて届く click で選び直されるのを防ぐ。
      const eat = e => { e.stopPropagation(); e.preventDefault(); };
      addEventListener('click', eat, { capture: true, once: true });
      setTimeout(() => removeEventListener('click', eat, true));
      render();
    } else if (!onRow && !add && ui.sel.size) { ui.sel.clear(); render(); }
  };
  addEventListener('pointermove', mv);
  addEventListener('pointerup', up);
  addEventListener('pointercancel', up);
});

// ---- キーボード ----

function arrows(key, extend) {
  const list = items().slice(0, ui.shown), i = list.findIndex(f => f.path === lastPick);
  let to = 0;
  if (i >= 0) {
    const grid = ui.view !== 'list', box = $('content').querySelector('.grid');
    const cols = grid && box ? getComputedStyle(box).gridTemplateColumns.split(' ').length : 1;
    to = i + { ArrowLeft: grid ? -1 : 0, ArrowRight: grid ? 1 : 0, ArrowUp: -cols, ArrowDown: cols }[key];
    if (to < 0 || to >= list.length) return;
  }
  if (!list[to]) return;
  if (!extend) ui.sel.clear();
  ui.sel.add(list[to].path);
  lastPick = list[to].path;
  render();
  elementOf(lastPick)?.scrollIntoView({ block: 'nearest' });
}

// iPhone の共有メニューに複数のファイルを渡すと、「○枚の画像を保存」で一度に写真へ入る。
// ボタンを押した直後しか開けない決まりなので、先に全部を読み込み、もう一度押してもらう。
async function savePhotos(list) {
  const media = list.filter(f => isMedia(f.path)), skip = list.length - media.length;
  if (!media.length) { toast(T('写真または動画を選択してください')); return; }
  const probe = new File([new Uint8Array(1)], 'a.jpg', { type: 'image/jpeg' });
  if (!navigator.canShare?.({ files: [probe] })) {
    dialog(T('まとめて保存できません'), [el('p', {}, T('証明書の設定が完了していないため、このブラウザーではまとめて保存できません。PC の「デバイスを追加」から手順を確認してください。')), el('p', { class: 'sub' }, T('1 枚ずつ保存する場合は、写真を開いて長押しし、「写真に保存」を選択します。'))]);
    return;
  }
  const groups = [[]];
  let sum = 0;
  for (const f of media) {
    const g = groups.at(-1);
    if (g.length && (g.length >= 30 || sum + f.size > 300e6)) { groups.push([]); sum = 0; }
    groups.at(-1).push(f);
    sum += f.size;
  }
  let stop = false;
  const ctl = new AbortController();
  const bar = el('i'), msg = el('p'), btn = el('button', { class: 'btn go', disabled: true }, T('準備中'));
  const body = [msg, el('div', { class: 'bar' }, bar), el('div', { class: 'box' }, T('次に表示されるメニューで、「画像を保存」または「○項目を保存」を選択してください。')), skip ? el('p', { class: 'sub' }, T('写真と動画以外の {0} 件は対象外です。', skip)) : null, el('div', { class: 'foot' }, btn)];
  dialog(T('写真に保存'), body, () => { stop = true; ctl.abort(); });
  let saved = 0;
  for (const [i, g] of groups.entries()) {
    const files = [], total = g.reduce((s, f) => s + f.size, 0) || 1;
    let got = 0;
    btn.disabled = true;
    btn.textContent = T('準備中');
    try {
      for (const f of g) {
        msg.textContent = T('準備しています（{0} / {1}）', saved + files.length + 1, media.length);
        const r = await fetch(fileURL(f), { signal: ctl.signal });
        if (!r.ok) throw new Error(T('{0} を読み込めませんでした', base(f.path)));
        const parts = [], rd = r.body.getReader();
        for (let c; !(c = await rd.read()).done;) { parts.push(c.value); got += c.value.length; bar.style.width = got / total * 100 + '%'; }
        files.push(new File(parts, base(f.path), { type: r.headers.get('Content-Type'), lastModified: f.mtime }));
      }
    } catch (e) {
      if (!stop) { msg.textContent = e.message; msg.className = 'err'; btn.textContent = T('閉じる'); btn.disabled = false; btn.onclick = () => $('dlg').close(); }
      return;
    }
    if (stop) return;
    msg.textContent = groups.length > 1 ? T('準備が完了しました。{0} 回に分けて保存します（{1} 回目）。', groups.length, i + 1) : T('準備が完了しました。');
    btn.textContent = T('{0} 件を写真に保存', files.length);
    btn.disabled = false;
    const ok = await new Promise(res => {
      btn.onclick = async () => {
        try { await navigator.share({ files }); res(true); } catch (e) { if (e.name !== 'AbortError') { msg.textContent = T('メニューを開けませんでした。もう一度お試しください。'); } }
      };
      $('dlg').addEventListener('close', () => res(false), { once: true });
    });
    if (!ok) return;
    saved += files.length;
  }
  ui.sel.clear(); ui.selecting = false;
  $('dlg').close();
  render();
  toast(T('{0} 件を共有メニューに渡しました', saved));
}

// ---- アップロード ----

const ups = [];
let running = 0, lock = null, tally = null;
const HIDDEN = /^(\.|~\$|Icon\r$)|^(thumbs\.db|desktop\.ini)$|\.(crdownload|part|download)$/i;
const place0 = () => ui.trash || ui.dev || ui.kind !== 'all' ? '' : ui.dir;

// upload は、list のファイルと folders のフォルダを into に送る。sub は、into から見たフォルダ。
async function upload(list, folders = [], into = place0()) {
  const shown = list.filter(x => !HIDDEN.test(x.file.name) && !(x.sub || '').split('/').some(s => HIDDEN.test(s)));
  const count = tally || { ok: 0, same: 0, skip: 0, hidden: 0, stop: false };
  count.hidden += list.length - shown.length;
  folders = folders.filter(p => !p.split('/').some(s => HIDDEN.test(s)));
  const plan = { files: [], folders: [], skip: 0, same: 0 };
  if (!await attempt(() => settle(into, shown.map(x => ({ file: x.file, sub: x.sub || '' })), folders, plan, {}))) return;
  if (plan.folders.length && !await attempt(() => api('/api/folders', { Paths: plan.folders }))) return;
  count.skip += plan.skip;
  count.same += plan.same;
  tally = count;
  for (const f of plan.files) ups.push({ ...f, name: f.file.name, done: 0, state: 'wait' });
  if (!plan.files.length && !running) finish(plan.folders.length > 0);
  pump();
}
// settle は、同じ名前があるものの扱いを決めて、送るものを plan に並べる。フォルダをまとめるときは、その中も同じように調べる。
async function settle(dir, files, folders, plan, rule) {
  const top = p => p.split('/')[0], rest = p => p.split('/').slice(1).join('/');
  const tops = new Map();
  const at = (name, isDir) => { const k = (isDir ? 'd:' : 'f:') + name; if (!tops.has(k)) tops.set(k, { name, isDir, files: [], folders: [] }); return tops.get(k); };
  for (const f of files) at(f.sub ? top(f.sub) : f.file.name, !!f.sub).files.push(f);
  for (const p of folders) at(top(p), true).folders.push(p);
  const list = [...tops.values()];
  if (!list.length) return true;
  const r = await api('/api/clash', { Dir: dir, Names: list.map(x => x.name) });
  const total = files.reduce((n, f) => n + f.file.size, 0);
  if (r.free >= 0 && total > r.free) throw new Error(said('PC の空き容量が足りません'));
  const hit = [];
  for (const [i, x] of list.entries()) {
    x.old = r.items[i];
    if (!x.old) continue;
    // 中身まで同じなら、聞かずに済ませる。
    if (!x.isDir && !x.old.dir && x.files.length === 1 && x.files[0].file.size === x.old.size && await digest(x.files[0].file) === x.old.hash) x.how = 'same';
    else hit.push(x);
  }
  const how = await chooseAll(hit.map(x => ({ name: x.name, dir, old: x.old, neu: x.isDir ? { dir: true } : { size: x.files[0].file.size, mtime: x.files[0].file.lastModified } })), rule);
  if (!how) return false;
  hit.forEach((x, i) => { x.how = how[i]; });
  for (const x of list) {
    if (x.how === 'same') { plan.same++; continue; }
    if (x.how === 'skip') { plan.skip += x.files.length || 1; continue; }
    if (!x.isDir) { for (const f of x.files) plan.files.push({ file: f.file, dir, over: x.how === 'replace' ? x.old.hash : '' }); continue; }
    if (x.how === 'merge') {
      if (!await settle(x.old.path, x.files.map(f => ({ file: f.file, sub: rest(f.sub) })), x.folders.map(rest).filter(Boolean), plan, rule)) return false;
      continue;
    }
    const to = join(dir, x.old ? x.old.free : x.name), sub = p => join(to, rest(p)).replace(/\/$/, '');
    for (const p of x.folders) plan.folders.push(sub(p));
    for (const f of x.files) plan.files.push({ file: f.file, dir: sub(f.sub), over: '' });
  }
  return true;
}
// 大きいファイルは、読み切るとメモリを使いすぎるので調べない。その場合は画面で聞く。
async function digest(file) {
  if (!crypto.subtle || file.size > 200e6) return '';
  try { return [...new Uint8Array(await crypto.subtle.digest('SHA-256', await file.arrayBuffer()))].map(b => b.toString(16).padStart(2, '0')).join(''); } catch { return ''; }
}
function finish(folder) {
  const c = tally;
  tally = null;
  if (!c) return;
  const out = [];
  if (c.ok) out.push(T('{0} 件を追加しました', c.ok)); else if (folder) out.push(T('フォルダを追加しました'));
  if (c.same) out.push(T('同じ内容の {0} 件は追加済みです', c.same));
  if (c.skip) out.push(T('{0} 件をスキップしました', c.skip));
  if (c.hidden) out.push(T('隠しファイルなど {0} 件は対象外です', c.hidden));
  if (c.stop) out.push(T('残りを中止しました'));
  if (out.length) toast(out.join(stop()));
}
async function pump() {
  drawUps();
  if (ups.some(u => u.state === 'wait') && !lock && navigator.wakeLock) {
    // 画面が自動で消えると iPhone は送信を止めるので、送っている間は点けておく。
    lock = navigator.wakeLock.request('screen').catch(() => null);
  }
  while (running < 2) {
    const u = ups.find(x => x.state === 'wait');
    if (!u) break;
    running++;
    u.state = 'run';
    tally ||= { ok: 0, same: 0, skip: 0, hidden: 0, stop: false };
    send(u).then(same => { u.state = 'ok'; if (same) tally.same++; else tally.ok++; }, e => { if (u.state === 'run') { u.state = 'bad'; u.msg = e.message; } }).finally(() => { running--; pump(); });
  }
  if (!running && lock) { const l = lock; lock = null; (await l)?.release(); }
  if (!running && ups.length && ups.every(u => u.state === 'ok')) {
    setTimeout(() => { if (ups.every(u => u.state === 'ok')) { ups.length = 0; drawUps(); } }, 1500);
    finish();
  }
}
// 送りかけのものは PC 側に残らない。
function stopUploads() {
  if (tally) tally.stop = true;
  for (let i = ups.length - 1; i >= 0; i--) {
    const u = ups[i];
    if (u.state === 'ok' || u.state === 'bad') continue;
    ups.splice(i, 1);
    if (u.state === 'run') { u.state = 'stop'; u.x?.abort(); }
  }
  if (!ups.length) finish();
  drawUps();
}
function send(u) {
  return new Promise((res, rej) => {
    const x = u.x = new XMLHttpRequest();
    x.open('PUT', '/api/upload?' + new URLSearchParams({ name: u.name, dir: u.dir, over: u.over, mtime: u.file.lastModified || 0 }));
    x.setRequestHeader('X-LocalDesk', '1');
    x.upload.onprogress = e => { u.done = e.loaded; drawUps(); };
    x.onload = () => {
      let j = {};
      try { j = JSON.parse(x.responseText); } catch { /* 既定の文を使う */ }
      if (x.status === 200) res(j.same); else rej(new Error(said(j.error || T('処理を完了できませんでした'))));
    };
    x.onerror = x.onabort = () => rej(new Error(said('接続が切れました')));
    x.send(u.file);
  });
}
let drawing = false;
function drawUps() {
  if (drawing) return;
  drawing = true;
  requestAnimationFrame(() => {
    drawing = false;
    const box = $('uploads');
    box.hidden = !ups.length;
    if (!ups.length) return;
    const left = ups.filter(u => u.state === 'wait' || u.state === 'run').length, bad = ups.filter(u => u.state === 'bad').length;
    const show = [...ups.filter(u => u.state === 'bad'), ...ups.filter(u => u.state === 'run'), ...ups.filter(u => u.state === 'wait')].slice(0, 8);
    box.replaceChildren(el('div', { class: 'hd' }, left ? T('アップロード中（残り {0} 件）', left) : bad ? T('{0} 件をアップロードできませんでした', bad) : T('アップロードが完了しました'),
      left ? el('button', { class: 'btn stop', onclick: stopUploads }, T('中止')) : el('button', { class: 'icon', ariaLabel: T('閉じる'), onclick: () => { ups.length = 0; tally = null; drawUps(); } }, svg(icon('x')))),
    el('ul', {}, show.map(u => el('li', {}, el('div', { class: 'row' }, el('span', {}, u.name), u.state === 'bad' ? el('button', { class: 'err', onclick: () => { u.state = 'wait'; u.done = 0; pump(); } }, T('再試行')) : el('span', {}, size(u.file.size))),
      u.state === 'bad' ? el('div', { class: 'err' }, u.msg) : el('div', { class: 'bar' }, el('i', { style: 'width:' + (u.file.size ? u.done / u.file.size * 100 : 0) + '%' }))))));
  });
}
addEventListener('beforeunload', e => { if (running) e.preventDefault(); });
$('pick').addEventListener('change', e => { upload([...e.target.files].map(file => ({ file }))); e.target.value = ''; });
$('fab').addEventListener('click', () => $('pick').click());

// 読めないファイルがあっても、ほかは送る。
async function walk(entry, sub, out) {
  try {
    if (entry.isFile) { out.files.push({ file: await new Promise((a, b) => entry.file(a, b)), sub }); return; }
    const here = join(sub, entry.name), rd = entry.createReader();
    out.folders.push(here);
    for (let list; (list = await new Promise((a, b) => rd.readEntries(a, b))).length;) for (const e of list) await walk(e, here, out);
  } catch { out.bad = true; }
}
let depth = 0, over = null;
const hasFiles = e => !drag && [...(e.dataTransfer?.types || [])].includes('Files');
// フォルダの上で離したら、そのフォルダに入れる。
function aim(e) {
  const t = e?.composedPath().find(x => x.dropDir !== undefined) || null;
  if (t !== over) { over?.classList.remove('into'); t?.classList.add('into'); over = t; }
  const dir = t ? t.dropDir : place0();
  $('dropdir').textContent = T('「{0}」に追加します', dir ? base(dir) : T('ホーム'));
  return dir;
}
function dropEnd() { depth = 0; over?.classList.remove('into'); over = null; $('drop').hidden = true; }
addEventListener('dragenter', e => { if (hasFiles(e) && S && !S.setup && !joining && !tour.on) { depth++; $('drop').hidden = false; aim(e); } });
addEventListener('dragleave', e => { if (hasFiles(e) && --depth <= 0) dropEnd(); });
addEventListener('dragover', e => { if (hasFiles(e)) { e.preventDefault(); if (S && !S.setup) aim(e); } });
addEventListener('selectstart', e => { if (!e.target.closest?.('input, textarea, pre, dialog, #viewer, #doc')) e.preventDefault(); });
addEventListener('drop', async e => {
  if (drag) e.preventDefault();
  if (!hasFiles(e)) return;
  e.preventDefault();
  if (!S || S.setup || joining || tour.on) return;
  const dir = aim(e);
  dropEnd();
  const entries = [...e.dataTransfer.items].filter(i => i.kind === 'file').map(i => i.webkitGetAsEntry?.() || i.getAsFile());
  const out = { files: [], folders: [], bad: false };
  for (const x of entries) { if (x instanceof File) out.files.push({ file: x }); else if (x) await walk(x, '', out); }
  if (out.bad) toast(T('読み込めないファイルがありました'));
  if (out.files.length || out.folders.length) upload(out.files, out.folders, dir);
});
addEventListener('paste', e => {
  if (e.target.closest?.('input, textarea') || docs.active() || tour.on || joining) return;
  const f = [...(e.clipboardData?.files || [])];
  const text = f.length ? '' : e.clipboardData?.getData('text/plain') || '';
  // 文章だけなら、メモとして入れる。
  if (text.trim() && canMake()) { e.preventDefault(); upload([{ file: new File([text], freeName(ui.dir, T('メモ'), '.md'), { type: 'text/markdown', lastModified: Date.now() }) }]); return; }
  if (f.length) upload(f.map(file => ({ file: file.name === 'image.png' ? new File([file], T('貼り付け {0}', new Date().toLocaleString('ja').replace(/[/:]/g, '-')) + '.png', { type: file.type }) : file })));
});

// ---- 1 件を大きく見る ----

function openViewer(p) {
  const f = S.files.find(x => x.path === p);
  if (!f) return;
  ui.open = p;
  const i = ui.order.indexOf(p), mv = d => ui.order[i + d] && openViewer(ui.order[i + d]);
  let view;
  const fallback = () => el('div', { class: 'big' }, svg(fileIcon('doc', 76)), el('b', {}, base(p)), el('span', { class: 'sub' }, size(f.size)));
  if (isImg(p)) {
    view = el('img', { src: fileURL(f), alt: base(p) });
    // Windows のブラウザーは HEIC を表示できないので、Mac が作った縮小版に切り替える。
    view.onerror = () => { view.onerror = () => view.replaceWith(fallback()); view.src = thumbURL(f, true); };
  } else if (isVid(p)) view = el('video', { src: fileURL(f), controls: true, playsInline: true, poster: thumbURL(f, true) });
  else if (AUD.includes(ext(p))) view = el('audio', { src: fileURL(f), controls: true });
  else if (canRead(ext(p))) view = reader(f, ext(p), { el, svg, icon, phone, fail: () => { const b = fallback(); b.append(el('span', { class: 'sub' }, T('プレビューを表示できません'))); return b; } });
  else if (TEXT.includes(ext(p)) && f.size < 1e6) {
    view = el('pre', { class: 'doc' });
    fetch(fileURL(f)).then(r => r.ok ? r.text() : Promise.reject()).then(t => { view.textContent = t; if (!t) view.replaceChildren(el('span', { class: 'sub' }, T('このファイルは空です'))); }, () => view.replaceWith(fallback()));
  } else view = fallback();
  const pcs = S.devices.filter(d => d.pc && f.on.includes(d.id));
  const here = f.on.includes(S.host.id);
  $('viewer').className = canRead(ext(p)) ? 'reading' : '';
  $('viewer').replaceChildren(
    el('div', { class: 'stage', onclick: e => { if (e.target === e.currentTarget) closeViewer(); } }, view,
      i > 0 ? el('button', { class: 'mv prev', ariaLabel: T('前のファイル'), onclick: () => mv(-1) }, svg(icon('left', 22))) : null,
      i >= 0 && i < ui.order.length - 1 ? el('button', { class: 'mv next', ariaLabel: T('次のファイル'), onclick: () => mv(1) }, svg(icon('right', 22))) : null),
    el('div', { class: 'info' },
      el('div', { class: 'top' }, el('button', { class: 'icon', ariaLabel: T('閉じる'), onclick: closeViewer }, svg(icon('x')))),
      el('h3', {}, el('span', {}, base(p)), phone && canRead(ext(p)) ? el('button', { class: 'icon', ariaLabel: T('詳細を表示'), onclick: () => $('viewer').classList.toggle('more') }, svg(icon('info', 20))) : null),
      el('dl', {}, el('dt', {}, T('追加元')), el('dd', {}, who(f.origin, 20)), el('dt', {}, T('追加日時')), el('dd', {}, when(f.addedAt, true)), el('dt', {}, T('サイズ')), el('dd', {}, size(f.size)),
        dirOf(p) ? el('dt', { class: 'opt' }, T('フォルダ')) : null, dirOf(p) ? el('dd', { class: 'opt' }, dirOf(p)) : null,
        el('dt', { class: 'opt' }, T('保存済みの PC')), el('dd', { class: 'opt stack' }, pcs.length ? pcs.map(d => who(d, 20)) : T('同期待ち'))),
      el('div', { class: 'acts' },
        phone && isMedia(p) ? el('button', { class: 'btn go', onclick: () => savePhotos([f]) }, svg(icon('photo')), T('写真に保存')) : null,
        isText(f) ? el('button', { class: 'btn go', onclick: () => { closeViewer(); docs.open(p); } }, svg(icon('doc')), T('タブで開く')) : null,
        canOpen(f) ? el('button', { class: 'btn' + (isText(f) ? '' : ' go'), onclick: () => openApp(f) }, svg(icon('open')), T('アプリで開く')) : null,
        S.local && here ? el('button', { class: 'btn', onclick: () => attempt(() => api('/api/reveal', { Path: p })) }, svg(icon('folder')), mac ? T('Finder で表示') : T('エクスプローラーで表示')) : null,
        el('button', { class: 'btn', onclick: () => download([f]) }, svg(icon('down')), phone ? T('ファイルに保存') : T('ダウンロード')),
        el('button', { class: 'btn bad', onclick: () => remove([f]) }, svg(icon('trash')), T('削除')))));
  $('viewer').hidden = false;
}
function closeViewer() { ui.open = null; $('viewer').hidden = true; $('viewer').replaceChildren(); }
addEventListener('keydown', e => {
  if ($('dlg').open || tour.on || joining) return;
  if (ui.open) {
    const i = ui.order.indexOf(ui.open);
    if (e.key === 'Escape' || (e.key === ' ' && !e.target.closest('button, video, audio'))) { e.preventDefault(); closeViewer(); return; }
    if (S.local && e.key === 'c' && (mac ? e.metaKey : e.ctrlKey) && !String(getSelection())) { e.preventDefault(); copyFiles([S.files.find(f => f.path === ui.open)]); }
    if (e.key === 'ArrowLeft' && i > 0) openViewer(ui.order[i - 1]);
    if (e.key === 'ArrowRight' && i < ui.order.length - 1) openViewer(ui.order[i + 1]);
  } else if (!e.target.closest('input, textarea') && S && !S.setup && !phone && !docs.active()) {
    const cmd = mac ? e.metaKey : e.ctrlKey, list = picked(), f = list.length === 1 ? list[0] : null, on = e.target.closest('button');
    const act = fn => { e.preventDefault(); fn(); };
    if ($('ctx')) { if (e.key === 'Escape') act(closeMenu); return; }
    if (e.key.startsWith('Arrow') && !cmd && !e.altKey) act(() => arrows(e.key, e.shiftKey));
    if (mac && cmd && e.key === 'ArrowUp' && canUp()) act(goUp);
    if (mac ? cmd && e.key === '[' : e.altKey && e.key === 'ArrowLeft') return act(goBack);
    if (mac ? cmd && e.key === ']' : e.altKey && e.key === 'ArrowRight') return act(goForward);
    if (!mac && e.key === 'Backspace' && canUp()) act(goUp);
    if (e.key.toLowerCase() === 'n' && cmd && e.shiftKey && canMake()) act(() => make('dir'));
    if (!ui.trash && list.length && (mac ? cmd && e.key === 'Backspace' : e.key === 'Delete')) act(() => remove(list));
    if (f && !ui.trash && !on) {
      if (mac ? e.key === 'Enter' && !cmd : e.key === 'F2') act(() => rename(f));
      else if (mac ? cmd && (e.key === 'ArrowDown' || e.key === 'o') : e.key === 'Enter') act(() => openItem(f));
      else if (e.key === ' ' && !f.dir) act(() => openViewer(f.path));
    }
    if (S.local && cmd && !e.shiftKey && !e.altKey && !ui.trash) {
      if (e.key === 'c' && list.length) act(() => copyFiles(list));
      if (e.key === 'v' && canMake()) act(pasteFiles);
    }
    if (e.key === 'Escape' && (ui.sel.size || ui.selecting)) { ui.sel.clear(); ui.selecting = false; render(); }
    if (e.key === 'a' && (e.metaKey || e.ctrlKey) && S) { e.preventDefault(); items().forEach(f => ui.sel.add(f.path)); render(); }
  }
});

// ---- ダイアログ ----

addEventListener('mouseup', e => { if (e.button === 3 || e.button === 4) { e.preventDefault(); if (!docs.active()) (e.button === 3 ? goBack : goForward)(); } });

let onClose = null;
function dialog(title, body, closed) {
  const d = $('dlg'), before = onClose;
  onClose = null;
  if (d.open) d.close();
  before?.();
  d.replaceChildren(el('div', { class: 'in' }, el('h3', {}, title, el('button', { class: 'icon', type: 'button', ariaLabel: T('閉じる'), onclick: () => d.close() }, svg(icon('x')))), ...body.filter(Boolean)));
  phrase(d);
  d.showModal();
  onClose = closed || null;
}
// 閉じた知らせは遅れて届く。続けて次の窓を開いていたら、前の窓の分なので使わない。
$('dlg').addEventListener('close', () => { if ($('dlg').open) return; const f = onClose; onClose = null; f?.(); });

function form(title, body, label, act, danger) {
  const err = el('p', { class: 'err', hidden: true });
  const btn = el('button', { class: 'btn ' + (danger ? 'badfill' : 'go') }, label);
  const f = el('form', { style: 'display:grid;gap:14px', onsubmit: async e => {
    e.preventDefault();
    btn.disabled = true;
    try { await act(); $('dlg').close(); } catch (x) { err.textContent = x.message; err.hidden = false; }
    btn.disabled = false;
  } }, ...body, err, el('div', { class: 'foot' }, el('button', { class: 'btn', type: 'button', onclick: () => $('dlg').close() }, T('キャンセル')), btn));
  dialog(title, [f]);
  btn.focus();
}

// ---- 同じ名前があるとき ----

// chooseAll は、ぶつかったものを 1 件ずつ見せて扱いを選んでもらう。取り消したら null を返す。
// rule には「残りにも同じ扱い」で選んだものが入る。フォルダの中を続けて調べるときに引き継ぐ。
async function chooseAll(list, rule = {}) {
  const out = [];
  for (const [i, c] of list.entries()) {
    const can = ['both', !c.old.dir && !c.neu.dir ? 'replace' : '', c.old.dir && c.neu.dir && !c.move ? 'merge' : '', 'skip'].filter(Boolean);
    let v = can.find(k => rule[k]);
    if (!v) {
      const r = await chooseOne(c, can, list.length - i - 1);
      if (!r) return null;
      v = r.how;
      if (r.rest) { rule[v] = true; if (v === 'replace' || v === 'merge') rule[v === 'replace' ? 'merge' : 'replace'] = false; }
    }
    out.push(v);
  }
  return out;
}
function chooseOne(c, can, rest) {
  return new Promise(res => {
    let how = null;
    const all = el('input', { type: 'checkbox' });
    const row = (label, f) => el('div', {}, svg(fileIcon(f.dir ? 'folder' : isImg(c.name) ? 'image' : isVid(c.name) ? 'video' : 'doc', 30)),
      el('span', { class: 'grow' }, T(label), el('small', {}, [f.dir ? T('フォルダ') : size(f.size || 0), !f.dir && f.mtime ? when(f.mtime, true) : ''].filter(Boolean).join(lang === 'en' ? ', ' : '、'))));
    const label = { both: '両方残す', replace: '置き換える', merge: '結合', skip: 'スキップ' };
    const note = can.includes('replace') ? '置き換えた元のファイルは、7 日以内であればゴミ箱から復元できます。' : can.includes('merge') ? '結合すると、フォルダの中身を 1 つにします。中に同じ名前のファイルがあっても、消えません。' : '';
    dialog(T('同じ名前の項目があります'), [
      el('p', {}, T('「{0}」は、{1}にすでにあります。', c.name, c.dir ? T('「{0}」', base(c.dir)) : T('ホーム'))),
      el('div', { class: 'rowlist' }, row(T('いまある項目'), c.old), row(T('追加する項目'), c.neu)),
      note ? el('p', { class: 'sub' }, T(note)) : null,
      rest ? el('label', { class: 'sw' }, all, el('span', {}, T('残りの {0} 件にも同じ扱いをする', rest))) : null,
      el('div', { class: 'foot' }, [...can].reverse().map(k => el('button', { class: 'btn' + (k === 'both' ? ' go' : ''), onclick: () => { how = k; $('dlg').close(); } }, T(label[k])))),
    ], () => res(how && { how, rest: all.checked }));
    $('dlg').querySelector('.foot .go').focus();
  });
}

const ask = (title, text, label, act, danger) => form(title, [el('p', {}, text)], label, act, danger);

function dropMenu(ev, items) { const r = ev.currentTarget.getBoundingClientRect(); menuAt(r.left, r.bottom + 6, items); }

// ---- 端末の追加 ----

function addDevice(first) {
  const body = el('div', { style: 'display:grid;gap:14px' });
  const tabs = el('div', { class: 'tabs' });
  const show = async t => {
    tabs.replaceChildren(...[['pc', T('PC を追加')], ['phone', T('iPhone を追加')]].map(([k, v]) => el('button', { class: k === t ? 'on' : '', onclick: () => show(k) }, v)));
    onState.delete(live);
    live = () => {};
    if (t === 'pc') return pcTab(body);
    body.replaceChildren(el('p', {}, T('準備中です。')));
    try {
      const r = await api('/api/invite', {});
      const code = el('div', { class: 'code' }, r.code.slice(0, 3) + ' ' + r.code.slice(3));
      const n = S.devices.length;
      body.replaceChildren(el('div', { class: 'invite' }, el('div', { class: 'qr', html: r.qr }),
        el('ol', { class: 'steps' }, el('li', {}, T('iPhone を、この PC と同じ Wi-Fi に接続します。')), el('li', {}, T('カメラで QR コードを読み取り、Safari で開きます。')), el('li', {}, T('画面の案内に沿って、証明書をインストールします。')), el('li', {}, T('下の確認コードを入力します。')), el('li', {}, T('開いたページを、ブックマークまたはホーム画面に追加します。')))),
      el('div', { class: 'box' }, code, el('p', { class: 'sub', style: 'text-align:center' }, T('10 分間有効です。1 回だけ使用できます。'))),
      el('p', { class: 'sub' }, T('読み取れない場合: {0}', r.url)),
      el('p', { class: 'sub' }, T('次回からのアドレス: {0}', r.name)), troubles());
      live = () => {
        if (S.devices.length > n) { onState.delete(live); $('dlg').close(); toast(T('「{0}」を追加しました', S.devices.at(-1).name)); }
        else if (!S.inviteActive) { onState.delete(live); body.replaceChildren(el('p', {}, T('この確認コードは使用済みか、期限切れです。')), el('button', { class: 'btn', onclick: () => show('phone') }, T('新しい確認コードを発行'))); }
      };
      await load();
      onState.add(live);
    } catch (e) { body.replaceChildren(el('p', { class: 'err' }, e.message)); }
  };
  let live = () => {};
  dialog(T('デバイスを追加'), [tabs, body], () => { onState.delete(live); onState.delete(pcLive); });
  show(first || (S.found.length ? 'pc' : 'phone'));
}

// つながらないときに、上から順に確かめてもらうこと。
const troubles = () => el('details', { class: 'help' }, el('summary', {}, T('つながらないとき')), el('ul', {},
  el('li', {}, T('両方を同じ Wi-Fi に接続します。ゲスト用の Wi-Fi は、デバイスどうしの通信を止めていることがあります。')),
  el('li', {}, T('VPN を使っている場合は、一時的にオフにします。')),
  el('li', {}, T('Windows では、Wi-Fi のプロパティでネットワークの種類を「プライベート」にします。')),
  el('li', {}, T('Mac では、「システム設定」→「プライバシーとセキュリティ」→「ローカルネットワーク」で LocalDesk をオンにします。'))));
let pcLive = () => {};
async function pcTab(body) {
  const addrs = await api('/api/address', undefined, 'GET').catch(() => []);
  const list = el('div'), err = el('p', { class: 'err', hidden: true });
  // 知らせが届かない Wi-Fi のために、アドレスを 1 つずつ尋ねる探し方も用意する。
  const deep = el('button', { class: 'btn', onclick: async () => {
    deep.disabled = true;
    deep.textContent = T('探しています');
    await attempt(() => api('/api/pair/search', {}));
    deep.disabled = false;
    deep.textContent = T('範囲を広げて検索');
    if (!S.found.length) toast(T('見つかりませんでした'));
  } }, T('範囲を広げて検索'));
  const inp = el('input', { class: 'text', placeholder: T('例: 192.168.1.10') });
  onState.delete(pcLive);
  pcLive = () => { list.replaceChildren(S.found.length ? nearList() : el('div', { class: 'box' }, T('近くの PC を探しています。'))); };
  pcLive();
  onState.add(pcLive);
  body.replaceChildren(
    el('p', {}, T('もう 1 台の PC で LocalDesk を起動すると、ここに表示されます。どちらの PC から操作しても、同じ Desk になります。')),
    list, el('div', {}, deep),
    el('form', { class: 'field', onsubmit: async e => {
      e.preventDefault();
      err.hidden = e.submitter.disabled = true;
      try { await api('/api/pair/start', { Addr: inp.value }); } catch (x) { err.textContent = x.message; err.hidden = false; }
      e.submitter.disabled = false;
    } }, el('b', {}, T('表示されない場合は、相手のアドレスを入力してください')), el('div', { class: 'row' }, inp, el('button', { class: 'btn' }, joinWord())), err,
    el('span', { class: 'sub' }, T('この PC のアドレス: {0}', addrs.join(', ') || T('Wi-Fi に接続されていません')))),
    troubles());
}

// ---- Desk への参加と招待 ----

// 仲間がいる Desk に相手を迎えるか、相手の Desk に入るか。中の決まり（pairGive）と合わせる。
const joinWord = () => S.linked ? T('招待') : T('参加');
const nearIcon = (f, s) => svg(device(f.kind, '#9aa7bd', s));
const names = d => d.pcs.map(f => f.name).join(lang === 'en' ? ', ' : '、');
// desks は、見つけた PC を、入っている Desk ごとにまとめる。
function desks() {
  const m = new Map();
  for (const f of S.found) {
    const k = f.desk || f.id;
    if (!m.has(k)) m.set(k, { pcs: [] });
    m.get(k).pcs.push(f);
  }
  return [...m.values()];
}
// deskBox は、1 つの Desk を枠で囲み、その中に入っている PC を並べる。ボタンは Desk に 1 つだけ置く。
function deskBox(d, { addr = false, mark = '' } = {}) {
  // どちらの Desk にも仲間がいると 1 つにできないので、押す前に直し方を伝える。
  const stuck = S.linked && d.pcs.length > 1;
  return el('div', { class: 'deskbox' + (mark ? ' sample' : ''), role: 'group', ariaLabel: T('{0} の Desk', names(d)) },
    el('div', { class: 'top' }, svg(fileIcon('folder', 24)), el('b', {}, 'Desk'), el('small', {}, mark || T('{0} 台', d.pcs.length)),
      stuck ? null : el('button', { class: 'go', type: 'button', onclick: () => joinDialog(d) }, joinWord())),
    el('ul', {}, d.pcs.map(f => el('li', { title: f.name }, nearIcon(f, 22), el('span', {}, f.name, addr && f.addr ? el('small', {}, f.addr.replace(/:443$/, '')) : null)))),
    stuck ? el('p', {}, T('1 つにするには、どちらかの Desk の PC で「設定」の「Desk から退出」を選択してください。')) : null);
}
const sampleDesk = () => deskBox({ pcs: [{ name: T('別の PC'), kind: 'windows' }] }, { mark: T('見本') });
const nearList = () => el('div', { class: 'desks' }, desks().map(d => deskBox(d, { addr: true })));
const merged = () => T('両方の共有フォルダが 1 つになり、どちらの PC にも同じファイルが入ります。');

function joinDialog(d) {
  const n = S.files.filter(x => !x.dir).length, all = names(d);
  const side = (ic, name) => el('div', {}, ic, el('span', { title: name }, name));
  const pick = el('select', { class: 'text' }, d.pcs.map((f, i) => el('option', { value: i }, f.name)));
  form(S.linked ? T('「{0}」を、この Desk に招待しますか？', all) : T('「{0}」の Desk に参加しますか？', all), [
    el('div', { class: 'pair' }, side(devIcon({ ...S.host, id: S.host.id }, 46), S.host.name), el('i'), side(svg(fileIcon('folder', 52)), 'Desk'), el('i'),
      side(el('span', { class: 'icons' }, d.pcs.slice(0, 3).map(f => nearIcon(f, d.pcs.length > 1 ? 32 : 46))), all)),
    el('p', {}, d.pcs.length > 1 ? T('共有フォルダが 1 つになり、この Desk のすべての PC に同じファイルが入ります。') : merged()),
    n ? el('p', { class: 'box' }, T('この PC にある {0} 件のファイルも、「{1}」に入ります。', n, all)) : null,
    d.pcs.length > 1 ? el('label', { class: 'field' }, el('b', {}, T('番号を確かめる PC')), pick, el('span', { class: 'sub' }, T('すぐに画面を見られる PC を選びます。1 台で確かめると、Desk のすべての PC とつながります。'))) : null,
    el('p', { class: 'sub' }, T('次に、両方の画面に同じ番号が出ることを確かめます。')),
  ].filter(Boolean), joinWord(), () => api('/api/pair/start', { Addr: d.pcs[pick.value || 0].addr }));
}

let pairShown = '';
function pairDialogs() {
  const i = S.pairIn, o = S.pairOut;
  const sig = i ? 'in' + i.code : o ? 'out' + o.code + o.state + o.ok : '';
  if (sig === pairShown) return;
  const before = pairShown;
  pairShown = sig;
  const num = c => el('div', { class: 'box' }, el('div', { class: 'code' }, c.slice(0, 3) + ' ' + c.slice(3)));
  const send = (Side, OK) => attempt(() => api('/api/pair/answer', { Side, OK }));
  const buttons = side => el('div', { class: 'foot' }, el('button', { class: 'btn', onclick: () => { send(side, false); $('dlg').close(); } }, T('キャンセル')), el('button', { class: 'btn go', onclick: () => { send(side, true); if (side === 'in') $('dlg').close(); } }, T('番号は同じです')));
  const check = name => el('p', {}, T('「{0}」の画面にも、この番号が出ていますか？', name));
  const both = () => el('p', { class: 'sub' }, T('両方の画面で「番号は同じです」を押すと、つながります。'));
  if (i) dialog(i.give ? T('「{0}」の Desk に招待されています', i.name) : T('「{0}」が、この Desk に参加しようとしています', i.name), [check(i.name), num(i.code), el('p', {}, merged()), both(), buttons('in')]);
  else if (o?.state === 'failed') dialog(T('接続できませんでした'), [el('p', {}, said(o.msg))], () => send('out', false));
  else if (o?.state === 'done') { if ($('dlg').open) $('dlg').close(); }
  else if (o && !o.ok) dialog(T('番号の確認'), [check(o.name), num(o.code), both(), buttons('out')]);
  else if (o) dialog(T('あとは相手の画面だけです'), [el('p', {}, T('「{0}」の画面で「番号は同じです」を押してください。', o.name)), num(o.code)]);
  else if (before.startsWith('in') && $('dlg').open) $('dlg').close();
}

// つながった知らせは、頼んだ側と頼まれた側の両方に出す。
let mates = null;
function greet() {
  const now = S.devices.filter(d => d.pc && !d.self);
  if (!mates) { mates = new Set(now.map(d => d.id)); return; }
  for (const d of now) if (d.online && !mates.has(d.id)) { mates.add(d.id); toast(T('「{0}」と同じ Desk になりました', d.name)); }
  for (const id of mates) if (!now.some(d => d.id === id)) mates.delete(id);
}

// ---- 使い方の案内 ----

// 見本の PC。まだ 1 台しか無くても、追加の流れが目で分かるよう、説明の間だけ置く。
let sample = '';
const calm = matchMedia('(prefers-reduced-motion:reduce)');
const sampleBox = () => [...document.querySelectorAll('.sample')].find(e => e.getBoundingClientRect().height > 0);
const fold = h => [{ height: '0', opacity: 0 }, { height: h + 'px', opacity: 1 }];
// 窓が隠れると動きは止まるので、終わらなくても先へ進む。
const played = a => Promise.race([a.finished.catch(() => {}), new Promise(r => setTimeout(r, 700))]);
async function stage(to) {
  if (to === sample) return;
  const from = sample, old = sampleBox(), top = old?.getBoundingClientRect().bottom;
  sample = to;
  const moves = from === 'near' && to === 'joined';
  if (old && !moves && !calm.matches) await played(old.animate(fold(old.offsetHeight).reverse(), { duration: 320, easing: 'ease', fill: 'forwards' }));
  if (sample !== to) return;
  renderSide();
  onState.forEach(f => f());
  const e = sampleBox();
  if (!e || calm.matches) return;
  // 参加すると、近くの Desk からこの Desk の一覧へ移る。照らす場所も一緒に動くよう、待たずに戻る。
  if (moves && old) played(e.animate([{ transform: `translateY(${top - e.getBoundingClientRect().bottom}px)` }, { transform: 'none' }], { duration: 520, easing: 'cubic-bezier(.3,.7,.2,1)' }));
  else await played(e.animate(fold(e.offsetHeight), { duration: 320, easing: 'ease' }));
}
const tour = createTour({ el, stage });
const nearStep = () => ({ at: '#near', side: true, title: T('近くに別の Desk があります'), text: S.linked ? T('「招待」を押すと、この Desk を一緒に使えます。相手の画面から操作しても同じです。') : T('「参加」を押すと、同じ Desk を一緒に使えます。相手の画面から操作しても同じです。') });
const guide = () => S.local ? [
  { title: T('LocalDesk の使い方'), text: T('Desk は、つないだデバイスで一緒に使う共有フォルダです。使い方を順に案内します。'), label: T('始める') },
  { at: '#content', pad: -4, title: T('ここが Desk の中身です'), text: T('ファイルをドラッグして入れると、つないだすべての PC に届きます。iPhone からも開けます。') },
  { at: '#bar .up, #fab', title: T('ボタンからも追加できます'), text: T('ファイルを選んで追加します。コピーしたファイルや文章は、そのまま貼り付けられます。') },
  { at: '#devices', side: true, title: T('この Desk を使っているデバイスです'), text: S.devices.length > 1 ? T('名前を押すと、そのデバイスから追加したファイルだけを表示します。') : T('今は、この PC だけです。PC や iPhone を追加すると、ここに並びます。') },
  S.found.length ? nearStep() : { at: '#near', side: true, demo: 'near', title: T('ほかの PC は、ここに出ます'), text: T('同じ Wi-Fi の PC で LocalDesk を起動すると、見本のように出ます。「{0}」を押して、両方の画面の番号を確かめると、つながります。', joinWord()) },
  { at: '#devices', side: true, demo: 'joined', title: T('つながると、上の一覧に移ります'), text: T('両方の PC に同じファイルが入ります。親になる PC は無いので、片方を閉じても使い続けられます。') },
  { at: '.sidefoot .add', side: true, title: T('PC と iPhone は、ここから追加します'), text: T('PC は一覧から選び、iPhone は QR コードを読み取ります。この Desk のどの PC からでも追加できます。') },
  { at: '#nav button:last-child', side: true, title: T('削除しても、7 日間は戻せます'), text: T('削除したファイルは、どのデバイスからでもゴミ箱で復元できます。') },
  { at: '.sidefoot .guide', side: true, title: T('この案内は、いつでも見られます'), text: T('迷ったときは、ここを押してください。') },
] : [
  { title: T('LocalDesk の使い方'), text: T('PC と同じ Desk を、このデバイスからも使えます。使い方を順に案内します。'), label: T('始める') },
  { at: '#bar .up, #fab', title: T('写真やファイルを送る'), text: T('ここから選ぶと、Desk に入り、PC でも開けます。') },
  { at: '#tools .pickmode', title: T('まとめて保存する'), text: T('「選択」を押してから写真やファイルを選ぶと、このデバイスにまとめて保存できます。') },
  { at: '#devices', side: true, title: T('この Desk を使っているデバイスです'), text: T('名前を押すと、そのデバイスから追加したファイルだけを表示します。デバイスの追加は、PC の画面から行います。') },
  { at: '#menu', title: T('メニュー'), text: T('デバイスごとの表示、ゴミ箱、言語は、ここから開きます。この案内もここから見られます。') },
];
function startTour() {
  go({});
  if (S.found?.length) localStorage.near = '1';
  tour.run(guide(), () => api('/api/toured', {}).catch(() => {}));
}
// 初回は自分から始める。そのあとで近くの Desk が見つかったら、つなぎ方だけを 1 回知らせる。
let greeted = false;
function offerTour() {
  if (tour.on) return tour.place();
  if (joining || $('dlg').open || ui.open || docs.active() || ui.editing || ups.length || document.hidden) return;
  if (S.tour) { if (!greeted) { greeted = true; startTour(); } return; }
  if (S.local && S.found.length && !S.devices.some(d => d.pc && !d.self) && !localStorage.near) {
    localStorage.near = '1';
    const d = desks()[0];
    tour.run([{ ...nearStep(), label: joinWord(), act: () => joinDialog(d) }]);
  }
}

// ---- 設定 ----

function folderField(value, hint) {
  const inp = el('input', { class: 'text', value, spellcheck: false, autocomplete: 'off' });
  const info = el('span', { class: 'sub' }, hint);
  const box = el('div', { class: 'field' }, el('b', {}, T('保存先フォルダ')), el('div', { class: 'row' }, inp, el('button', { class: 'btn', type: 'button', onclick: async () => {
    const r = await api('/api/pick-folder', {}).catch(() => null);
    if (r) { inp.value = r.path; look(); }
  } }, T('変更'))), info);
  const look = async () => {
    try {
      const r = await api('/api/check-folder', { Path: inp.value });
      info.className = 'sub';
      info.textContent = r.same ? hint : r.used ? T('以前に共有していたフォルダです。') : r.files ? T('このフォルダには {0} 件のファイルがあります。すべて共有され、ほかのデバイスからも表示されます。', r.files) : T('この場所に保存します。');
      if (r.files && !r.same) info.className = 'err';
    } catch (e) { info.className = 'err'; info.textContent = e.message; }
    phrase(info);
  };
  inp.addEventListener('change', look);
  return { box, inp };
}

// 設定の「バージョン」。確認した結果を、その場に出す。
function versionField() {
  const info = el('span', { class: 'sub' }), act = el('div', { class: 'ver' });
  const draw = note => {
    const v = S.update.latest;
    info.textContent = note || (v ? T('新しいバージョン {0} があります', v) : S.version ? '' : T('開発版のため、更新を確認しません。'));
    act.replaceChildren(el('span', { class: 'grow' }, 'LocalDesk ' + (S.version || T('開発版'))), ...(!S.version ? [] : [v
      ? el('button', { class: 'btn go', type: 'button', onclick: () => { $('dlg').close(); install(); } }, T('更新'))
      : el('button', { class: 'btn', type: 'button', onclick: async e => {
        e.target.disabled = true;
        try { S.update = await api('/api/update/check', {}); draw(S.update.latest ? '' : T('最新のバージョンです。')); renderNotice(); } catch (x) { draw(x.message); }
      } }, T('更新を確認'))]));
  };
  draw();
  const auto = el('input', { type: 'checkbox', checked: S.autoUpdate });
  return { auto, box: el('div', { class: 'field' }, el('b', {}, T('バージョン')), act, info,
    S.version ? el('label', { class: 'sw' }, auto, el('span', {}, T('新しいバージョンを自動で確認'), el('small', {}, T('配布元の GitHub に最新のバージョンを問い合わせます。ファイルやデバイスの情報は送りません。')))) : null) };
}

function settings() {
  const name = el('input', { class: 'text', value: S.host.name, maxLength: 40 });
  const f = folderField(S.workspace, T('変更すると、現在のファイルは新しい場所にコピーされます。元のフォルダは残ります。'));
  const l = languageField();
  const me = S.devices.find(d => d.self);
  const auto = el('input', { type: 'checkbox', checked: me.autoCopy });
  const others = S.devices.filter(d => !d.self);
  const v = versionField();
  form(T('設定'), [
    el('label', { class: 'field' }, el('b', {}, T('この PC の名前')), name), f.box, l.box,
    el('label', { class: 'sw' }, auto, el('span', {}, T('ほかのデバイスのファイルを、この PC にも保存'), el('small', {}, T('オフにすると一覧だけを表示し、開くときに取得します。')))),
    others.length ? el('div', { class: 'field' }, el('b', {}, T('登録済みのデバイス')), el('div', { class: 'rowlist' }, others.map(d => el('div', {}, devIcon(d, 24), el('span', { class: 'grow' }, d.name, el('small', {}, d.online ? T('{0}、オンライン', T(kindLabel[d.kind])) : T('{0}、オフライン', T(kindLabel[d.kind])))),
      d.pc ? null : el('button', { class: 'btn', type: 'button', onclick: () => renameDevice(d) }, T('名前を変更')),
      d.pc && d.online ? null : el('button', { class: 'btn bad', type: 'button', onclick: () => ask(T('登録を解除'), d.pc ? T('「{0}」の登録を解除し、この Desk のすべてのデバイスの一覧から消します。この PC が次に起動すると、再び一覧に表示されます。完全に解除するには、その PC の設定で「Desk から退出」を選択してください。', d.name) : T('「{0}」の登録を解除します。このデバイスからはアクセスできなくなります。追加したファイルは残ります。', d.name), T('登録解除'), () => api('/api/devices/remove', { ID: d.id }), true) }, T('登録解除')))))) : null,
    el('div', { class: 'field' }, el('b', {}, T('使い方の案内')), el('div', {}, el('button', { class: 'btn', type: 'button', onclick: () => { $('dlg').close(); startTour(); } }, T('案内をもう一度見る'))), el('span', { class: 'sub' }, T('画面の各部分を、吹き出しで順に説明します。'))),
    v.box,
    S.linked ? el('div', {}, el('button', { class: 'btn bad', type: 'button', onclick: () => ask(T('Desk から退出'), T('この PC は Desk から退出し、ほかの PC と iPhone から切り離されます。ファイルはこの PC に残ります。iPhone を再び接続するには、証明書の再インストールが必要です。'), T('退出'), async () => { await api('/api/group/leave', {}); toast(T('Desk から退出しました')); }, true) }, T('Desk から退出'))) : null,
  ].filter(Boolean), T('保存'), async () => {
    await api('/api/settings', { Name: name.value, Workspace: f.inp.value === S.workspace ? '' : f.inp.value, AutoCopy: auto.checked });
    if (v.auto.checked !== S.autoUpdate) await api('/api/update/auto', { On: v.auto.checked });
    await saveLanguage(l.sel.value);
    toast(T('設定を保存しました'));
  });
}

function languageField() {
  const sel = el('select', { class: 'text' }, el('option', { value: '' }, T('デバイスの言語に合わせる')), Object.entries(LANGS).map(([k, v]) => el('option', { value: k, lang: k === 'zh' ? 'zh-Hans' : k }, v)));
  sel.value = chosen();
  return { sel, box: el('label', { class: 'field' }, el('b', {}, T('言語')), sel, el('span', { class: 'sub' }, T('このデバイスの表示だけが変わります。'))) };
}
async function saveLanguage(v) {
  if (v === chosen()) return;
  await api('/api/lang', { Lang: v });
  await load();
}
function languageDialog() {
  const l = languageField();
  form(T('言語'), [l.box], T('保存'), () => saveLanguage(l.sel.value));
}
// 言語が変わったら、作り置きのカードも捨てて、すべて描き直す。
function repaint() {
  cache.clear();
  fillPage();
  $('fab').replaceChildren(svg(icon('up')), T('アップロード'));
  docs.repaint();
}
addEventListener('langchange', () => { repaint(); if (S && !S.setup) render(); });

function renameDevice(d) {
  const inp = el('input', { class: 'text', value: d.name, maxLength: 30 });
  form(T('名前を変更'), [inp], T('変更'), () => api('/api/devices/rename', { ID: d.id, Name: inp.value }));
  inp.select();
}

// 初回は、名前と保存先を決めてから、新しい Desk を作るか、すでにある Desk に参加するかを選ぶ。
let settingUp = false, joining = false;
async function setupScreen() {
  if (settingUp) return;
  settingUp = true;
  const d = await api('/api/defaults', undefined, 'GET');
  const name = el('input', { class: 'text', value: d.name, maxLength: 40 });
  const f = folderField(d.workspace, T('このフォルダの内容が、ほかのデバイスと共有されます。あとから変更できます。'));
  const err = el('p', { class: 'err', hidden: true }), btn = el('button', { class: 'btn go' }, T('次へ'));
  const page = el('div', { class: 'page over' }, el('form', { class: 'sheet', onsubmit: async e => {
    e.preventDefault();
    btn.disabled = joining = true;
    try {
      await api('/api/settings', { Name: name.value, Workspace: f.inp.value, AutoCopy: true });
      await load();
      deskScreen(page);
    } catch (x) { joining = false; err.textContent = x.message; err.hidden = false; btn.disabled = false; }
  } }, el('h1', {}, el('img', { src: '/web/icon.png', width: 40, height: 40, alt: '' }), T('LocalDesk へようこそ')),
  el('p', {}, T('同じ Wi-Fi に接続した Mac、Windows、iPhone の間で、ファイルを共有できます。')),
  el('label', { class: 'field' }, el('b', {}, T('この PC の名前')), name, el('span', { class: 'sub' }, T('ファイルの追加元として表示されます。'))), f.box, err, btn));
  phrase(page);
  document.body.append(page);
}

function deskScreen(page) {
  const rest = [$('side'), document.querySelector('main')];
  rest.forEach(e => { e.inert = true; });
  const finish = () => {
    onState.delete(live);
    tour.close();
    rest.forEach(e => { e.inert = false; });
    page.remove();
    joining = settingUp = false;
    render();
  };
  const list = el('div', { class: 'spot' });
  const live = () => {
    if (S.pairOut?.state === 'done' || S.devices.some(d => d.pc && !d.self && d.online)) return finish();
    list.replaceChildren(S.found.length ? nearList() : sample === 'pick' ? sampleDesk() : el('div', { class: 'box' }, T('使っている PC で LocalDesk を起動すると、ここに表示されます。')));
    phrase(list);
  };
  const card = (art, title, text, ...kids) => el('section', {}, el('div', { class: 'art' }, art), el('h2', {}, title), el('p', {}, text), ...kids);
  const me = () => devIcon(S.host, 44), desk = () => svg(fileIcon('folder', 50));
  page.replaceChildren(el('div', { class: 'sheet wide' }, el('h1', {}, T('どの Desk を使いますか？')),
    el('p', {}, T('Desk は、つないだデバイスで一緒に使う共有フォルダです。')),
    el('div', { class: 'choose' },
      card([me(), desk()], T('新しい Desk を作る'), T('LocalDesk を使うのが、この PC で初めての場合に選びます。'), el('button', { class: 'btn go', onclick: finish }, T('Desk を作る'))),
      card([me(), desk(), nearIcon({ kind: 'mac' }, 44)], T('すでにある Desk に参加する'), T('ほかの PC で LocalDesk を使っている場合に選びます。'), list, el('button', { class: 'link', onclick: () => addDevice('pc') }, T('表示されないとき')))),
    el('p', { class: 'sub' }, T('どちらを選んでも、PC や iPhone はあとから追加できます。'))));
  phrase(page);
  onState.add(live);
  live();
  if (S.tour) tour.run([
    { at: '.choose section:first-child', title: T('1 台目の PC は、こちら'), text: T('この PC に、新しい共有フォルダを用意します。ほかの PC や iPhone は、あとから追加できます。') },
    { at: '.choose section:last-child', demo: S.found.length ? '' : 'pick', title: T('2 台目からは、こちら'), text: S.found.length ? T('枠の 1 つが 1 つの Desk です。「参加」を押すと、中の PC と同じ Desk を使えます。') : T('先に使っている PC の Desk が、見本のようにここへ出ます。「参加」を押すと、同じ Desk を使えます。'), label: T('選ぶ') },
  ]);
}

// ---- 起動 ----

$('menu').append(svg(icon('menu')));
$('searchicon').append(svg(icon('search', 16)));
repaint();
$('menu').onclick = () => document.body.classList.add('menu');
$('shade').onclick = () => document.body.classList.remove('menu');
$('q').addEventListener('input', e => { ui.q = e.target.value; ui.shown = PAGE; if (S) renderList(); });
connect();
load();
