import { kindHere, kindLabel } from './kind.js';
import { icon, device, fileIcon } from './icons.js';
import { createDocs } from './docs.js';
import { canRead, reader } from './reader.js';

const $ = id => document.getElementById(id);
const phone = ['iphone', 'ipad', 'android'].includes(kindHere());
const PAGE = 400;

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
  const md = (d.getMonth() + 1) + '月' + d.getDate() + '日';
  if (full) return (d.getFullYear() !== now.getFullYear() ? d.getFullYear() + '年' : '') + md + ' ' + hm;
  if (diff < 60) return 'たった今';
  if (diff < 3600) return Math.floor(diff / 60) + '分前';
  if (d.toDateString() === now.toDateString()) return hm;
  return d.getFullYear() === now.getFullYear() ? md : d.getFullYear() + '/' + (d.getMonth() + 1) + '/' + d.getDate();
}

async function api(path, body, method = 'POST') {
  let r;
  try {
    r = await fetch(path, { method, headers: { 'X-LocalDesk': '1' }, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new Error('PC に接続できません');
  }
  if (r.status === 401) { location.replace('/join'); throw new Error('登録が必要です'); }
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(j.error || '処理を完了できませんでした'), { status: r.status });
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

let loading = false, again = false;
async function load() {
  if (loading) { again = true; return; }
  loading = true;
  try {
    S = await api('/api/state', undefined, 'GET');
    setOffline(false);
    render();
  } catch (e) {
    if (S) setOffline(true);
    else $('content').replaceChildren(el('div', { class: 'empty' }, el('b', {}, e.message), el('button', { class: 'btn', onclick: () => location.reload() }, '再試行')));
  }
  loading = false;
  if (again) { again = false; load(); }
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
  document.querySelector('body > .page')?.remove();
  document.body.classList.toggle('selecting', ui.selecting || ui.sel.size > (phone ? 0 : 1));
  if (ui.dir && !S.files.some(f => f.path === ui.dir || f.path.startsWith(ui.dir + '/'))) ui.dir = '';
  const alive = new Set((ui.trash ? S.trash : S.files).map(f => f.path));
  for (const p of ui.sel) if (!alive.has(p)) ui.sel.delete(p);
  renderSide(); renderHead(); renderNotice(); renderList(); renderSel();
  if (ui.open && !alive.has(ui.open)) closeViewer();
  docs.sync();
  pairDialogs();
  onState.forEach(f => f());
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
  $('hostline').textContent = S.local ? S.host.name : S.host.name + ' に接続中';
  const nav = (id, ic, label, n) => {
    const on = !ui.dev && (id === 'trash' ? ui.trash : !ui.trash && ui.kind === id);
    return el('button', { class: on ? 'on' : '', onclick: () => go(id === 'trash' ? { trash: true } : { kind: id }) }, svg(icon(ic)), label, el('span', { class: 'n' }, n || ''));
  };
  $('nav').replaceChildren(
    nav('all', 'home', 'ホーム', files.length),
    nav('media', 'photo', '写真と動画', files.filter(f => isMedia(f.path)).length),
    nav('doc', 'doc', '書類とその他', files.filter(f => !isMedia(f.path)).length),
    nav('trash', 'trash', 'ゴミ箱', S.trash.length));
  $('devices').replaceChildren(...S.devices.map(d => {
    const n = files.filter(f => f.origin.id === d.id).length;
    const mine = d.id === S.me.id;
    const state = mine ? 'このデバイス' : d.online ? 'オンライン' : 'オフライン';
    return el('button', { class: (ui.dev === d.id ? 'on' : '') + (d.online || mine ? '' : ' off'), title: d.name + ' から追加したファイルを表示', onclick: () => go({ dev: d.id }) },
      devIcon(d, 24), el('span', { class: 'nm' }, el('b', {}, d.name), el('small', {}, state)),
      n ? el('span', { class: 'n' }, n) : null, el('i', { class: 'dot' + (d.online || mine ? ' on' : '') }));
  }));
  $('sidefoot').replaceChildren(...(S.local ? [
    el('button', { class: 'add', onclick: addDevice }, svg(icon('plus')), 'デバイスを追加'),
    el('button', { onclick: () => attempt(() => api('/api/reveal', { Path: '' })) }, svg(icon('folder')), 'フォルダを開く'),
    el('button', { onclick: settings }, svg(icon('gear')), '設定'),
  ] : []));
}

const place = () => ui.trash ? 'ゴミ箱' : ui.dev ? S.devices.find(d => d.id === ui.dev)?.name || 'デバイス' : ui.kind !== 'all' ? (ui.kind === 'media' ? '写真と動画' : '書類とその他') : ui.dir ? base(ui.dir) : 'ホーム';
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
    c.push(crumb(phone ? '' : 'ホーム', '', 'home'));
    seg.forEach((s, i) => { c.push(sep(), i === seg.length - 1 ? el('span', { class: 'cur' }, el('span', {}, s)) : crumb(s, seg.slice(0, i + 1).join('/'))); });
  }
  $('crumb').replaceChildren(...c);
  const nav = (ic, label, off, act) => el('button', { class: 'icon', title: label, ariaLabel: label, disabled: off, onclick: act }, svg(icon(ic, 19)));
  $('move').replaceChildren(nav('back', '戻る', !past.length, goBack), nav('forward', '進む', !future.length, goForward), nav('above', '上のフォルダへ', !canUp(), goUp));
  const seg = (v, ic, label) => el('button', { class: 'icon' + (ui.view === v ? ' on' : ''), title: label, ariaLabel: label, onclick: () => { ui.view = localStorage.view = v; render(); } }, svg(icon(ic)));
  const down = () => svg(icon('chevron', 14));
  if (phone) {
    const busy = ui.selecting || ui.sel.size;
    $('tools').replaceChildren(...[
      el('button', { class: 'btn', onclick: () => { ui.selecting = !busy; ui.sel.clear(); render(); } }, busy ? 'キャンセル' : '選択'),
      canMake() && !busy ? el('button', { class: 'icon', ariaLabel: '新規作成', onclick: e => dropMenu(e, makeItems()) }, svg(icon('plus'))) : null,
      busy ? null : el('button', { class: 'icon', ariaLabel: '並べ替え', onclick: e => dropMenu(e, sortItems()) }, svg(icon('sort'))),
      ui.trash && !busy ? el('button', { class: 'icon', ariaLabel: 'ゴミ箱を空にする', disabled: !S.trash.length, onclick: emptyTrash }, svg(icon('trash'))) : null,
    ].filter(Boolean));
  } else renderBar(seg, down);
  $('fab').hidden = ui.trash;
}
// コマンドバーは、選んだものに対する操作をいつも同じ場所に置く。
function renderBar(seg, down) {
  const list = picked(), one = list.length === 1, none = !list.length;
  const b = (ic, label, off, act, cls = '') => el('button', { class: 'cmd ' + cls, title: label, disabled: off, onclick: act }, svg(icon(ic, 18)), el('span', { class: 'lbl' }, label));
  $('bar').replaceChildren(...(ui.trash ? [
    b('undo', '復元', none, () => restore(list)),
    b('trash', 'ゴミ箱を空にする', !S.trash.length, emptyTrash, 'bad'),
  ] : [
    el('button', { class: 'btn go up', onclick: () => $('pick').click() }, svg(icon('up', 18)), 'アップロード'),
    el('button', { class: 'btn', disabled: !canMake(), onclick: e => dropMenu(e, makeItems()) }, svg(icon('plus', 18)), '新規', down()),
    el('i', { class: 'vr' }),
    S.local ? b('copy', 'コピー', none, () => copyFiles(list), 'ic') : null,
    S.local ? b('paste', 'ペースト', !canMake(), pasteFiles, 'ic') : null,
    b('pen', '名前を変更', !one, () => rename(list[0])),
    b('down', 'ダウンロード', none, () => download(list)),
    b('trash', '削除', none, () => remove(list), 'bad'),
  ].filter(Boolean)), el('span', { class: 'gap' }),
  el('button', { class: 'cmd', title: '並べ替え', onclick: e => dropMenu(e, sortItems()) }, svg(icon('sort', 18)), el('span', { class: 'lbl' }, SORTS()[ui.sort]), down()),
  el('div', { class: 'seg' }, seg('grid', 'grid', 'グリッド表示'), seg('list', 'list', 'リスト表示')));
  const all = items(), sum = expand(list).reduce((a, f) => a + (f.size || 0), 0);
  $('status').replaceChildren(el('span', {}, all.length + ' 項目'), list.length ? el('span', {}, list.length + ' 項目を選択' + (sum ? '（' + size(sum) + '）' : '')) : '', el('span', { class: 'gap' }),
    el('span', {}, offline ? 'オフライン' : S.transfer ? '同期中' : S.devices.some(d => d.pc && !d.self) ? '同期済み' : ''));
}

function renderNotice() {
  const out = [];
  if (offline) {
    out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, 'PC に接続できません', el('small', {}, 'PC が起動していて、同じ Wi-Fi に接続されているか確認してください。接続が戻ると自動で更新されます。'))));
  } else if (S.problem === 'missing') {
    out.push(el('div', { class: 'note warn' }, el('div', { class: 'grow' }, '共有フォルダが見つかりません', el('small', {}, S.local ? S.workspace + ' を元の場所に戻すと再開します。ほかの PC のファイルは削除されません。' : 'PC の画面で確認してください。')),
      S.local ? el('button', { class: 'btn', onclick: () => attempt(() => api('/api/rebuild-folder', {}), 'フォルダを再作成しました') }, 'フォルダを再作成') : null,
      S.local ? el('button', { class: 'btn', onclick: settings }, '保存先を変更') : null));
  } else if (S.lanError) {
    out.push(el('div', { class: 'note warn' }, S.lanError));
  }
  if (S.transfer) {
    const t = S.transfer, pc = t.total ? Math.min(100, t.done / t.total * 100) : 0;
    out.push(el('div', { class: 'note' }, el('div', { class: 'grow' }, t.from + ' から同期中', el('small', {}, base(t.path) + (t.left > 1 ? ' ほか ' + (t.left - 1) + ' 件' : ''))),
      el('div', { class: 'bar', style: 'width:130px' }, el('i', { style: 'width:' + pc + '%' }))));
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
  const back = f.dir ? svg(fileIcon('folder', s)) : el('div', { class: 'file' }, svg(fileIcon(isImg(f.path) ? 'image' : isVid(f.path) ? 'video' : AUD.includes(e) ? 'audio' : 'doc', s)), s > 30 ? el('span', { class: 'ext' }, e.slice(1).toUpperCase() || 'ファイル') : null);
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
      box = el('table', { class: 'list' }, el('thead', {}, el('tr', {}, th(''), th('名前', '', 'name'), th('追加元', '', 'from'), th('日時', 'c-date', 'new'), th('サイズ', 'c-size', 'size'), th('保存済みの PC', 'c-pcs'))), el('tbody'));
    }
    sync(box.tBodies[0], els);
  }
  const more = all.length > list.length ? el('button', { class: 'btn more', onclick: () => { ui.shown += PAGE; renderList(); } }, 'さらに表示（残り ' + (all.length - list.length) + ' 件）') : null;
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
const check = f => el('button', { class: 'chk', ariaLabel: base(f.path) + ' を選択', onclick: e => { e.stopPropagation(); pick(f, e.shiftKey); } }, svg(icon('check', 14)));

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
  return hook(el('div', { class: 'card' + (f.dir ? ' dir' : '') + (f.ready || f.dir ? '' : ' wait'), title: f.path + (f.ready || f.dir ? '' : '\nこのファイルがある PC はオフラインです') },
    check(f), el('div', { class: 'thumb' }, picture(f, f.dir ? 62 : 46)),
    el('div', { class: 'meta' }, el('div', { class: 'name' }, base(f.path)),
      el('div', { class: 'from' }, devIcon(o, 17), el('span', {}, f.dir ? n + ' 件' : f.deletedAt ? o.name + ' が削除' : o.name), time(t)))), f);
}
function row(f, n) {
  const o = f.origin;
  const pcs = S.devices.filter(d => d.pc && !f.dir && f.on.includes(d.id));
  return hook(el('tr', { class: f.ready || f.dir ? '' : 'wait', title: f.path },
    el('td', { style: 'width:44px' }, check(f)),
    el('td', {}, el('div', { class: 'nmcell' }, el('div', { class: 'mini' }, picture(f, 24)), el('div', { class: 'name' }, base(f.path)))),
    el('td', { class: 'nw' }, who(o, 19)),
    el('td', { class: 'nw c-date' }, f.deletedBy ? el('span', {}, f.deletedBy.name + ' が削除 ') : null, time(f.deletedAt || f.addedAt)),
    el('td', { class: 'num c-size' }, f.dir ? n + ' 件' : size(f.size)),
    el('td', { class: 'c-pcs' }, el('div', { class: 'pcs' }, pcs.map(d => el('span', { title: d.name }, devIcon(d, 19)))))), f);
}

function emptyView() {
  const box = (ic, t, s, ...k) => el('div', { class: 'empty' }, svg(fileIcon(ic, 76)), el('b', {}, t), el('span', {}, s), ...k);
  if (ui.q) return box('doc', '一致するファイルがありません', '「' + ui.q + '」を含む名前は見つかりませんでした。');
  if (ui.trash) return box('doc', 'ゴミ箱は空です', '削除したファイルは、7 日間ここに保管されます。');
  if (ui.dev) return box('folder', 'ファイルはまだありません', 'このデバイスから追加したファイルがここに表示されます。');
  return box('folder', ui.dir ? 'このフォルダは空です' : 'ファイルはまだありません', phone ? '「アップロード」から、写真やファイルを追加できます。' : 'ここにファイルをドラッグすると、すべてのデバイスで共有されます。',
    S.local && S.devices.length === 1 && !ui.dir ? el('button', { class: 'btn go', onclick: addDevice }, 'デバイスを追加') : null);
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
  const allBtn = el('button', { onclick: all }, svg(icon('check')), phone ? '全選択' : 'すべて選択');
  const list = picked();
  const kids = [el('b', {}, ui.sel.size + ' 件')];
  if (ui.trash) kids.push(allBtn, b('undo', '復元', () => restore(list), 'main'));
  else {
    kids.push(allBtn);
    if (phone && list.length === 1 && list[0].dir) kids.push(b('pen', '名前を変更', () => renameDialog(list[0]), 'main'));
    else if (phone) kids.push(b('photo', '写真に保存', () => savePhotos(expand(list)), 'main'));
    kids.push(b('down', phone ? 'ファイルに保存' : 'ダウンロード', () => download(list), phone ? '' : 'main'), b('trash', '削除', () => remove(list)));
  }
  kids.push(el('button', { onclick: clear, ariaLabel: '選択を解除' }, svg(icon('x')), phone ? '解除' : ''));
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
  toast(phone ? '「ファイル」アプリの「ダウンロード」に保存されます' : 'ダウンロードを開始しました');
}

function remove(list) {
  const n = expand(list).length || list.length;
  const what = list.length === 1 ? '「' + base(list[0].path) + '」' : list.length + ' 件';
  ask('削除', what + 'を、すべてのデバイスから削除します。' + (list.some(f => f.dir) ? 'フォルダ内のファイルを含め、' + n + ' 件が対象です。' : '') + '7 日以内であれば、ゴミ箱から復元できます。', '削除', async () => {
    const files = expand(list).map(f => f.path);
    await api('/api/delete', { Paths: list.map(f => f.path) });
    ui.sel.clear(); ui.selecting = false;
    closeViewer();
    toast('削除しました', files.length ? '元に戻す' : '', () => attempt(() => api('/api/restore', { Paths: files }), '復元しました'));
  }, true);
}
function emptyTrash() {
  ask('ゴミ箱を空にする', S.trash.length + ' 件を、すべての PC から完全に削除します。この操作は取り消せません。', '完全に削除', async () => { await api('/api/purge', {}); toast('ゴミ箱を空にしました'); }, true);
}

// ---- 新規作成、名前の変更、移動 ----

const canMake = () => !ui.trash && !ui.dev && ui.kind === 'all' && !ui.q.trim();
const join = (dir, name) => (dir ? dir + '/' : '') + name;
function freeName(dir, stem, suffix = '') {
  const used = new Set(S.files.filter(f => dirOf(f.path) === dir).map(f => base(f.path).normalize('NFC').toLowerCase()));
  for (let i = 1; ; i++) {
    const n = stem + (i > 1 ? ' ' + i : '') + suffix;
    if (!used.has(n.toLowerCase())) return n;
  }
}
// 先に仮の名前で作り、そのまま名前を入力してもらう。
async function make(kind) {
  if (!canMake()) go({});
  const dir = ui.dir, p = join(dir, kind === 'dir' ? freeName(dir, '名称未設定フォルダ') : freeName(dir, '名称未設定', kind));
  const r = await attempt(() => api(kind === 'dir' ? '/api/mkdir' : '/api/newfile', { Path: p }));
  if (!r) return;
  await reveal([p]);
  const f = S.files.find(x => x.path === p);
  if (!f) return;
  if (kind !== 'dir') { if (phone) docs.open(p, true); else rename(f, q => docs.open(q, true)); } else if (phone) renameDialog(f); else rename(f);
}
// 書いてすぐ送れるように、名前を聞かずに開く。
async function memo() {
  const dir = canMake() ? ui.dir : '', p = join(dir, freeName(dir, 'メモ', '.md'));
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
const move = async items => { const r = await api('/api/move', { Items: items }); docs.moved(items); return r; };

function renameDialog(f) {
  const inp = el('input', { class: 'text', value: base(f.path), maxLength: 120 });
  form('名前を変更', [inp], '変更', async () => { const to = join(dirOf(f.path), inp.value.trim()); await move([{ From: f.path, To: to }]); await reveal([to]); });
  inp.focus();
  selectStem(inp, f);
}
function selectStem(inp, f) { const i = inp.value.lastIndexOf('.'); inp.setSelectionRange(0, !f.dir && i > 0 ? i : inp.value.length); }

function rename(f, then) {
  const box = elementOf(f.path)?.querySelector('.name');
  if (!box || ui.editing || ui.trash) return;
  const old = base(f.path), inp = el('input', { class: 'rename', value: old, maxLength: 120, spellcheck: false, ariaLabel: '名前' });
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
addEventListener('dragdone', () => { drag = null; depth = 0; $('drop').hidden = true; });
function dragging(e, f) {
  const grip = e.tagName === 'TR' ? e.querySelector('.nmcell') : e;
  grip.draggable = true;
  grip.addEventListener('dragstart', ev => {
    if (ui.editing) { ev.preventDefault(); return; }
    if (!ui.sel.has(f.path)) only(f);
    drag = [...ui.sel];
    if (native) { ev.preventDefault(); dragOut(drag); return; }
    // Windows のブラウザーは、この形で渡すとデスクトップやエクスプローラーに保存する。渡せるのは 1 件なので、複数なら zip にまとめる。
    ev.dataTransfer.effectAllowed = 'copyMove';
    const one = drag.length === 1 && !f.dir;
    ev.dataTransfer.setData('DownloadURL', ['application/octet-stream', one ? base(f.path) : (drag.length === 1 ? base(f.path) : 'LocalDesk') + '.zip', location.origin + (one ? fileURL(f, true) : '/api/zip?' + new URLSearchParams(drag.map(p => ['p', p])))].join(':'));
    ev.dataTransfer.setData('application/x-localdesk', '1');
    if (drag.length > 1) {
      const g = el('div', { class: 'ghost' }, drag.length + ' 件');
      document.body.append(g);
      ev.dataTransfer.setDragImage(g, 12, 12);
      setTimeout(() => g.remove());
    }
  });
  grip.addEventListener('dragend', () => { drag = null; });
  if (f.dir) dropInto(e, f.path);
}
function dropInto(e, dir) {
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
  const r = await attempt(() => move(items));
  await load();
  if (r) toast(items.length + ' 件を移動しました', '元に戻す', () => attempt(() => move(items.map(i => ({ From: i.To, To: i.From })).reverse()), '元に戻しました'));
}
async function gather(list) {
  const p = join(ui.dir, freeName(ui.dir, '名称未設定フォルダ'));
  if (!await attempt(async () => { await api('/api/mkdir', { Path: p }); return move(list.map(f => ({ From: f.path, To: join(p, base(f.path)) }))); })) { load(); return; }
  await reveal([p]);
  const f = S.files.find(x => x.path === p);
  if (f) rename(f);
}

// ---- コピーと貼り付け ----

async function copyFiles(list) {
  if (await attempt(() => api('/api/copy', { Paths: list.map(f => f.path) }))) toast((list.length === 1 ? '「' + base(list[0].path) + '」' : list.length + ' 件') + 'をコピーしました');
}
let pasting = false;
async function pasteFiles() {
  if (pasting) return;
  pasting = true;
  const wait = setTimeout(() => toast('貼り付けています'), 600);
  const r = await attempt(() => api('/api/paste', { Dir: canMake() ? ui.dir : '' }));
  clearTimeout(wait);
  pasting = false;
  if (!r) { load(); return; }
  await reveal(r.paths);
  toast((r.paths.length === 1 ? '「' + base(r.paths[0]) + '」' : r.paths.length + ' 件') + 'を貼り付けました');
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

const SORTS = () => ({ new: ui.trash ? '削除日が新しい順' : '追加日が新しい順', name: '名前順', from: '追加元ごと', size: 'サイズが大きい順' });
const sortItems = () => Object.entries(SORTS()).map(([k, v]) => ({ label: v, on: ui.sort === k, act: () => { ui.sort = localStorage.sort = k; render(); } }));
const OPENABLE = ['.txt', '.md', '.csv', '.log', '.json', '.pdf', ...IMG, ...VID, ...AUD, '.docx', '.xlsx', '.pptx', '.pages', '.numbers', '.key'];
const canOpen = f => S.local && !f.dir && f.on.includes(S.host.id) && OPENABLE.includes(ext(f.path));
const openApp = f => attempt(() => api('/api/open', { Path: f.path }));

const makeItems = () => [
  { icon: 'newfolder', label: '新しいフォルダ', key: phone ? '' : mac ? '⇧⌘N' : 'Ctrl+Shift+N', act: () => make('dir') },
  { icon: 'doc', label: '新しいテキストファイル（.txt）', act: () => make('.txt') },
  { icon: 'doc', label: '新しい Markdown ファイル（.md）', act: () => make('.md') },
];
function blankMenu(ev) {
  const local = S.local && !ui.trash;
  menuAt(ev.clientX, ev.clientY, [
    ...(canMake() ? [...makeItems(), '-'] : []),
    S.local && canMake() ? { icon: 'paste', label: 'ペースト', key: mac ? '⌘V' : 'Ctrl+V', act: pasteFiles } : null,
    ui.trash ? null : { icon: 'up', label: 'アップロード', act: () => $('pick').click() },
    local ? { icon: 'folder', label: 'フォルダを開く', act: () => attempt(() => api('/api/reveal', { Path: ui.dir })) } : null,
    ui.trash ? { icon: 'trash', label: 'ゴミ箱を空にする', bad: true, off: !S.trash.length, act: emptyTrash } : null,
    '-', ...sortItems(),
  ]);
}
function itemMenu(f, ev) {
  const list = picked(), one = list.length === 1;
  if (ui.trash) {
    menuAt(ev.clientX, ev.clientY, [{ icon: 'undo', label: '復元', act: () => restore(list) }]);
    return;
  }
  menuAt(ev.clientX, ev.clientY, [
    one && (f.dir || isText(f)) ? { icon: f.dir ? 'folder' : 'doc', label: f.dir ? '開く' : 'タブで開く', act: () => openItem(f) } : null,
    one && !f.dir ? { icon: 'eye', label: 'プレビュー', key: 'Space', act: () => openViewer(f.path) } : null,
    one && canOpen(f) ? { icon: 'open', label: 'アプリで開く', act: () => openApp(f) } : null,
    one && S.local && (f.dir || f.on.includes(S.host.id)) ? { icon: 'folder', label: mac ? 'Finder で表示' : 'エクスプローラーで表示', act: () => attempt(() => api('/api/reveal', { Path: f.path })) } : null,
    one ? '-' : null,
    one ? { icon: 'pen', label: '名前を変更', key: mac ? 'return' : 'F2', act: () => rename(f) } : null,
    canMake() ? { icon: 'newfolder', label: '選択項目から新しいフォルダ', act: () => gather(list) } : null,
    S.local ? { icon: 'copy', label: 'コピー', key: mac ? '⌘C' : 'Ctrl+C', act: () => copyFiles(list) } : null,
    { icon: 'down', label: 'ダウンロード', act: () => download(list) },
    '-',
    { icon: 'trash', label: '削除', key: mac ? '⌘⌫' : 'Delete', bad: true, act: () => remove(list) },
  ]);
}
const restore = list => attempt(async () => { await api('/api/restore', { Paths: list.map(f => f.path) }); ui.sel.clear(); ui.selecting = false; render(); }, '復元しました');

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
  if (!media.length) { toast('写真または動画を選択してください'); return; }
  const probe = new File([new Uint8Array(1)], 'a.jpg', { type: 'image/jpeg' });
  if (!navigator.canShare?.({ files: [probe] })) {
    dialog('まとめて保存できません', [el('p', {}, '証明書の設定が完了していないため、このブラウザーではまとめて保存できません。PC の「デバイスを追加」から手順を確認してください。'), el('p', { class: 'sub' }, '1 枚ずつ保存する場合は、写真を開いて長押しし、「写真に保存」を選択します。')]);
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
  const bar = el('i'), msg = el('p'), btn = el('button', { class: 'btn go', disabled: true }, '準備中');
  const body = [msg, el('div', { class: 'bar' }, bar), el('div', { class: 'box' }, '次に表示されるメニューで、「画像を保存」または「○項目を保存」を選択してください。'), skip ? el('p', { class: 'sub' }, '写真と動画以外の ' + skip + ' 件は対象外です。') : null, el('div', { class: 'foot' }, btn)];
  dialog('写真に保存', body, () => { stop = true; ctl.abort(); });
  let saved = 0;
  for (const [i, g] of groups.entries()) {
    const files = [], total = g.reduce((s, f) => s + f.size, 0) || 1;
    let got = 0;
    btn.disabled = true;
    btn.textContent = '準備中';
    try {
      for (const f of g) {
        msg.textContent = '準備しています（' + (saved + files.length + 1) + ' / ' + media.length + '）';
        const r = await fetch(fileURL(f), { signal: ctl.signal });
        if (!r.ok) throw new Error(base(f.path) + ' を読み込めませんでした');
        const parts = [], rd = r.body.getReader();
        for (let c; !(c = await rd.read()).done;) { parts.push(c.value); got += c.value.length; bar.style.width = got / total * 100 + '%'; }
        files.push(new File(parts, base(f.path), { type: r.headers.get('Content-Type'), lastModified: f.mtime }));
      }
    } catch (e) {
      if (!stop) { msg.textContent = e.message; msg.className = 'err'; btn.textContent = '閉じる'; btn.disabled = false; btn.onclick = () => $('dlg').close(); }
      return;
    }
    if (stop) return;
    msg.textContent = groups.length > 1 ? '準備が完了しました。' + groups.length + ' 回に分けて保存します（' + (i + 1) + ' 回目）。' : '準備が完了しました。';
    btn.textContent = files.length + ' 件を写真に保存';
    btn.disabled = false;
    const ok = await new Promise(res => {
      btn.onclick = async () => {
        try { await navigator.share({ files }); res(true); } catch (e) { if (e.name !== 'AbortError') { msg.textContent = 'メニューを開けませんでした。もう一度お試しください。'; } }
      };
      $('dlg').addEventListener('close', () => res(false), { once: true });
    });
    if (!ok) return;
    saved += files.length;
  }
  ui.sel.clear(); ui.selecting = false;
  $('dlg').close();
  render();
  toast(saved + ' 件を共有メニューに渡しました');
}

// ---- アップロード ----

const ups = [];
let running = 0, lock = null;
function upload(list) {
  const dir = ui.trash || ui.dev || ui.kind !== 'all' ? '' : ui.dir;
  for (const { file, sub } of list) ups.push({ file, dir: [dir, sub].filter(Boolean).join('/'), name: file.name, done: 0, state: 'wait' });
  pump();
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
    send(u).then(() => { u.state = 'ok'; }, e => { u.state = 'bad'; u.msg = e.message; }).finally(() => { running--; pump(); });
  }
  if (!running && lock) { (await lock)?.release(); lock = null; }
  if (!running && ups.length && ups.every(u => u.state === 'ok')) {
    const n = ups.length;
    setTimeout(() => { if (ups.every(u => u.state === 'ok')) { ups.length = 0; drawUps(); } }, 1500);
    toast(n + ' 件を追加しました');
  }
}
function send(u) {
  return new Promise((res, rej) => {
    const x = new XMLHttpRequest();
    x.open('PUT', '/api/upload?' + new URLSearchParams({ name: u.name, dir: u.dir, mtime: u.file.lastModified || 0 }));
    x.setRequestHeader('X-LocalDesk', '1');
    x.upload.onprogress = e => { u.done = e.loaded; drawUps(); };
    x.onload = () => {
      if (x.status === 200) return res();
      let m = '処理を完了できませんでした';
      try { m = JSON.parse(x.responseText).error; } catch { /* 既定の文を使う */ }
      rej(new Error(m));
    };
    x.onerror = () => rej(new Error('接続が切れました'));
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
    box.replaceChildren(el('div', { class: 'hd' }, left ? 'アップロード中（残り ' + left + ' 件）' : bad ? bad + ' 件をアップロードできませんでした' : 'アップロードが完了しました',
      left ? null : el('button', { class: 'icon', ariaLabel: '閉じる', onclick: () => { ups.length = 0; drawUps(); } }, svg(icon('x')))),
    el('ul', {}, show.map(u => el('li', {}, el('div', { class: 'row' }, el('span', {}, u.name), u.state === 'bad' ? el('button', { class: 'err', onclick: () => { u.state = 'wait'; u.done = 0; pump(); } }, '再試行') : el('span', {}, size(u.file.size))),
      u.state === 'bad' ? el('div', { class: 'err' }, u.msg) : el('div', { class: 'bar' }, el('i', { style: 'width:' + (u.file.size ? u.done / u.file.size * 100 : 0) + '%' }))))));
  });
}
addEventListener('beforeunload', e => { if (running) e.preventDefault(); });
$('pick').addEventListener('change', e => { upload([...e.target.files].map(file => ({ file }))); e.target.value = ''; });
$('fab').addEventListener('click', () => $('pick').click());

async function walk(entry, sub, out) {
  if (entry.isFile) out.push({ file: await new Promise((a, b) => entry.file(a, b)), sub });
  else {
    const rd = entry.createReader();
    for (let list; (list = await new Promise((a, b) => rd.readEntries(a, b))).length;) for (const e of list) await walk(e, (sub ? sub + '/' : '') + entry.name, out);
  }
}
let depth = 0;
const hasFiles = e => !drag && [...(e.dataTransfer?.types || [])].includes('Files');
addEventListener('dragenter', e => { if (hasFiles(e) && S && !S.setup) { depth++; $('drop').hidden = false; $('dropdir').textContent = ui.dir ? '「' + ui.dir + '」に追加します' : ''; } });
addEventListener('dragleave', e => { if (hasFiles(e) && --depth <= 0) { depth = 0; $('drop').hidden = true; } });
addEventListener('dragover', e => { if (hasFiles(e)) e.preventDefault(); });
addEventListener('selectstart', e => { if (!e.target.closest?.('input, textarea, pre, dialog, #viewer, #doc')) e.preventDefault(); });
addEventListener('drop', async e => {
  if (drag) e.preventDefault();
  if (!hasFiles(e)) return;
  e.preventDefault();
  depth = 0;
  $('drop').hidden = true;
  const entries = [...e.dataTransfer.items].filter(i => i.kind === 'file').map(i => i.webkitGetAsEntry?.() || i.getAsFile());
  const out = [];
  for (const x of entries) { if (x instanceof File) out.push({ file: x }); else if (x) await walk(x, '', out).catch(() => toast('読み込めないファイルがありました')); }
  if (out.length) upload(out);
});
addEventListener('paste', e => {
  if (e.target.closest?.('input, textarea') || docs.active()) return;
  const f = [...(e.clipboardData?.files || [])];
  if (f.length) upload(f.map(file => ({ file: file.name === 'image.png' ? new File([file], '貼り付け ' + new Date().toLocaleString('ja').replace(/[/:]/g, '-') + '.png', { type: file.type }) : file })));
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
  else if (canRead(ext(p))) view = reader(f, ext(p), { el, svg, icon, phone, fail: () => { const b = fallback(); b.append(el('span', { class: 'sub' }, 'プレビューを表示できません')); return b; } });
  else if (TEXT.includes(ext(p)) && f.size < 1e6) {
    view = el('pre', { class: 'doc' });
    fetch(fileURL(f)).then(r => r.ok ? r.text() : Promise.reject()).then(t => { view.textContent = t; if (!t) view.replaceChildren(el('span', { class: 'sub' }, 'このファイルは空です')); }, () => view.replaceWith(fallback()));
  } else view = fallback();
  const pcs = S.devices.filter(d => d.pc && f.on.includes(d.id));
  const here = f.on.includes(S.host.id);
  $('viewer').className = canRead(ext(p)) ? 'reading' : '';
  $('viewer').replaceChildren(
    el('div', { class: 'stage', onclick: e => { if (e.target === e.currentTarget) closeViewer(); } }, view,
      i > 0 ? el('button', { class: 'mv prev', ariaLabel: '前へ', onclick: () => mv(-1) }, svg(icon('left', 22))) : null,
      i >= 0 && i < ui.order.length - 1 ? el('button', { class: 'mv next', ariaLabel: '次へ', onclick: () => mv(1) }, svg(icon('right', 22))) : null),
    el('div', { class: 'info' },
      el('div', { class: 'top' }, el('button', { class: 'icon', ariaLabel: '閉じる', onclick: closeViewer }, svg(icon('x')))),
      el('h3', {}, el('span', {}, base(p)), phone && canRead(ext(p)) ? el('button', { class: 'icon', ariaLabel: '詳細を表示', onclick: () => $('viewer').classList.toggle('more') }, svg(icon('info', 20))) : null),
      el('dl', {}, el('dt', {}, '追加元'), el('dd', {}, who(f.origin, 20)), el('dt', {}, '追加日時'), el('dd', {}, when(f.addedAt, true)), el('dt', {}, 'サイズ'), el('dd', {}, size(f.size)),
        dirOf(p) ? el('dt', { class: 'opt' }, 'フォルダ') : null, dirOf(p) ? el('dd', { class: 'opt' }, dirOf(p)) : null,
        el('dt', { class: 'opt' }, '保存済みの PC'), el('dd', { class: 'opt stack' }, pcs.length ? pcs.map(d => who(d, 20)) : '同期待ち')),
      el('div', { class: 'acts' },
        phone && isMedia(p) ? el('button', { class: 'btn go', onclick: () => savePhotos([f]) }, svg(icon('photo')), '写真に保存') : null,
        isText(f) ? el('button', { class: 'btn go', onclick: () => { closeViewer(); docs.open(p); } }, svg(icon('doc')), 'タブで開く') : null,
        canOpen(f) ? el('button', { class: 'btn' + (isText(f) ? '' : ' go'), onclick: () => openApp(f) }, svg(icon('open')), 'アプリで開く') : null,
        S.local && here ? el('button', { class: 'btn', onclick: () => attempt(() => api('/api/reveal', { Path: p })) }, svg(icon('folder')), mac ? 'Finder で表示' : 'エクスプローラーで表示') : null,
        el('button', { class: 'btn', onclick: () => download([f]) }, svg(icon('down')), phone ? 'ファイルに保存' : 'ダウンロード'),
        el('button', { class: 'btn bad', onclick: () => remove([f]) }, svg(icon('trash')), '削除'))));
  $('viewer').hidden = false;
}
function closeViewer() { ui.open = null; $('viewer').hidden = true; $('viewer').replaceChildren(); }
addEventListener('keydown', e => {
  if ($('dlg').open) return;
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
  const d = $('dlg');
  if (d.open) d.close();
  d.replaceChildren(el('div', { class: 'in' }, el('h3', {}, title, el('button', { class: 'icon', type: 'button', ariaLabel: '閉じる', onclick: () => d.close() }, svg(icon('x')))), ...body.filter(Boolean)));
  d.showModal();
  onClose = closed || null;
}
$('dlg').addEventListener('close', () => { const f = onClose; onClose = null; f?.(); });

function form(title, body, label, act, danger) {
  const err = el('p', { class: 'err', hidden: true });
  const btn = el('button', { class: 'btn ' + (danger ? 'badfill' : 'go') }, label);
  const f = el('form', { style: 'display:grid;gap:14px', onsubmit: async e => {
    e.preventDefault();
    btn.disabled = true;
    try { await act(); $('dlg').close(); } catch (x) { err.textContent = x.message; err.hidden = false; }
    btn.disabled = false;
  } }, ...body, err, el('div', { class: 'foot' }, el('button', { class: 'btn', type: 'button', onclick: () => $('dlg').close() }, 'キャンセル'), btn));
  dialog(title, [f]);
  btn.focus();
}
const ask = (title, text, label, act, danger) => form(title, [el('p', {}, text)], label, act, danger);

function dropMenu(ev, items) { const r = ev.currentTarget.getBoundingClientRect(); menuAt(r.left, r.bottom + 6, items); }

// ---- 端末の追加 ----

function addDevice() {
  const body = el('div', { style: 'display:grid;gap:14px' });
  const tabs = el('div', { class: 'tabs' });
  const show = async t => {
    tabs.replaceChildren(...[['phone', 'iPhone'], ['pc', 'PC']].map(([k, v]) => el('button', { class: k === t ? 'on' : '', onclick: () => show(k) }, v)));
    onState.delete(live);
    live = () => {};
    if (t === 'pc') return pcTab(body);
    body.replaceChildren(el('p', {}, '準備中です。'));
    try {
      const r = await api('/api/invite', {});
      const code = el('div', { class: 'code' }, r.code.slice(0, 3) + ' ' + r.code.slice(3));
      const n = S.devices.length;
      body.replaceChildren(el('div', { class: 'invite' }, el('div', { class: 'qr', html: r.qr }),
        el('ol', { class: 'steps' }, el('li', {}, 'iPhone を、この PC と同じ Wi-Fi に接続します。'), el('li', {}, 'カメラで QR コードを読み取り、Safari で開きます。'), el('li', {}, '画面の案内に沿って、証明書をインストールします。'), el('li', {}, '下の番号を入力します。'), el('li', {}, '開いたページを、ブックマークまたはホーム画面に追加します。'))),
      el('div', { class: 'box' }, code, el('p', { class: 'sub', style: 'text-align:center' }, '10 分間有効です。1 回だけ使用できます。')),
      el('p', { class: 'sub' }, '読み取れない場合: ' + r.url),
      el('p', { class: 'sub' }, '次回からのアドレス: ' + r.name));
      live = () => {
        if (S.devices.length > n) { onState.delete(live); $('dlg').close(); toast('「' + S.devices.at(-1).name + '」を追加しました'); }
        else if (!S.inviteActive) { onState.delete(live); body.replaceChildren(el('p', {}, 'この番号は使用済みか、期限切れです。'), el('button', { class: 'btn', onclick: () => show('phone') }, '新しい番号を発行')); }
      };
      await load();
      onState.add(live);
    } catch (e) { body.replaceChildren(el('p', { class: 'err' }, e.message)); }
  };
  let live = () => {};
  dialog('デバイスを追加', [tabs, body], () => { onState.delete(live); onState.delete(pcLive); });
  show('phone');
}

let pcLive = () => {};
async function pcTab(body) {
  const addrs = await api('/api/address', undefined, 'GET').catch(() => []);
  const list = el('div'), err = el('p', { class: 'err', hidden: true });
  const start = async (a, b) => {
    b.disabled = true;
    err.hidden = true;
    try { await api('/api/pair/start', { Addr: a }); } catch (e) { err.textContent = e.message; err.hidden = false; }
    b.disabled = false;
  };
  const inp = el('input', { class: 'text', placeholder: '例: 192.168.1.10' });
  onState.delete(pcLive);
  pcLive = () => {
    list.replaceChildren(S.found.length ? el('div', { class: 'rowlist' }, S.found.map(f => el('div', {}, svg(device(f.kind, '#9aa7bd', 24)), el('span', { class: 'grow' }, f.name, el('small', {}, f.addr.replace(/:443$/, ''))), el('button', { class: 'btn go', onclick: e => start(f.addr, e.currentTarget) }, '接続')))) : el('div', { class: 'box' }, '近くの PC を探しています。追加する PC でも LocalDesk を起動してください。'));
  };
  pcLive();
  onState.add(pcLive);
  body.replaceChildren(list, err, el('form', { class: 'field', onsubmit: e => { e.preventDefault(); start(inp.value, e.submitter); } }, el('b', {}, '表示されない場合は、相手のアドレスを入力してください'), el('div', { class: 'row' }, inp, el('button', { class: 'btn' }, '接続')), el('span', { class: 'sub' }, 'この PC のアドレス: ' + (addrs.join('、') || 'Wi-Fi に接続されていません'))),
    el('p', { class: 'sub' }, '接続すると、両方の共有フォルダの内容が統合されます。'));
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
  const buttons = (side, yes) => el('div', { class: 'foot' }, el('button', { class: 'btn', onclick: () => { send(side, false); $('dlg').close(); } }, 'キャンセル'), el('button', { class: 'btn go', onclick: () => { send(side, true); if (side === 'in') $('dlg').close(); } }, yes));
  if (i) dialog('接続の確認', [el('p', {}, '「' + i.name + '」が接続を求めています。相手の画面と番号が一致していることを確認してください。'), num(i.code), buttons('in', '一致を確認して許可')]);
  else if (o?.state === 'failed') dialog('接続できませんでした', [el('p', {}, o.msg)], () => send('out', false));
  else if (o?.state === 'done') { if ($('dlg').open) $('dlg').close(); if (before) toast('「' + o.name + '」と接続しました'); }
  else if (o && !o.ok) dialog('番号の確認', [el('p', {}, '「' + o.name + '」の画面に表示されている番号と、一致していることを確認してください。'), num(o.code), buttons('out', '一致を確認')]);
  else if (o) dialog('相手の許可を待っています', [el('p', {}, '「' + o.name + '」の画面で、「一致を確認して許可」を押してください。'), num(o.code)]);
  else if (before.startsWith('in') && $('dlg').open) $('dlg').close();
}

// ---- 設定 ----

function folderField(value, hint) {
  const inp = el('input', { class: 'text', value, spellcheck: false, autocomplete: 'off' });
  const info = el('span', { class: 'sub' }, hint);
  const box = el('div', { class: 'field' }, el('b', {}, '保存先フォルダ'), el('div', { class: 'row' }, inp, el('button', { class: 'btn', type: 'button', onclick: async () => {
    const r = await api('/api/pick-folder', {}).catch(() => null);
    if (r) { inp.value = r.path; look(); }
  } }, '変更')), info);
  const look = async () => {
    try {
      const r = await api('/api/check-folder', { Path: inp.value });
      info.className = 'sub';
      info.textContent = r.same ? hint : r.used ? '以前に共有していたフォルダです。' : r.files ? 'このフォルダには ' + r.files + ' 件のファイルがあります。すべて共有され、ほかのデバイスからも表示されます。' : 'この場所に保存します。';
      if (r.files && !r.same) info.className = 'err';
    } catch (e) { info.className = 'err'; info.textContent = e.message; }
  };
  inp.addEventListener('change', look);
  return { box, inp };
}

function settings() {
  const name = el('input', { class: 'text', value: S.host.name, maxLength: 40 });
  const f = folderField(S.workspace, '変更すると、現在のファイルは新しい場所にコピーされます。元のフォルダは残ります。');
  const me = S.devices.find(d => d.self);
  const auto = el('input', { type: 'checkbox', checked: me.autoCopy });
  const others = S.devices.filter(d => !d.self);
  form('設定', [
    el('label', { class: 'field' }, el('b', {}, 'この PC の名前'), name), f.box,
    el('label', { class: 'sw' }, auto, el('span', {}, 'ほかのデバイスのファイルを、この PC にも保存', el('small', {}, 'オフにすると一覧だけを表示し、開くときに取得します。'))),
    others.length ? el('div', { class: 'field' }, el('b', {}, '登録済みのデバイス'), el('div', { class: 'rowlist' }, others.map(d => el('div', {}, devIcon(d, 24), el('span', { class: 'grow' }, d.name, el('small', {}, kindLabel[d.kind] + (d.online ? '、オンライン' : '、オフライン'))),
      d.pc ? null : el('button', { class: 'btn', type: 'button', onclick: () => renameDevice(d) }, '名前を変更'),
      d.pc && d.online ? null : el('button', { class: 'btn bad', type: 'button', onclick: () => ask('登録を解除', '「' + d.name + '」の登録を解除します。' + (d.pc ? 'この PC が次に起動すると、再び一覧に表示されます。完全に解除するには、その PC の設定で「接続をリセット」を選択してください。' : 'このデバイスからはアクセスできなくなります。追加したファイルは残ります。'), '解除', () => api('/api/devices/remove', { ID: d.id }), true) }, '解除'))))) : null,
    S.linked ? el('div', {}, el('button', { class: 'btn bad', type: 'button', onclick: () => ask('接続をリセット', 'この PC を、ほかの PC と iPhone から切り離します。ファイルはこの PC に残ります。iPhone を再び接続するには、証明書の再インストールが必要です。', 'リセット', async () => { await api('/api/group/leave', {}); toast('接続をリセットしました'); }, true) }, '接続をリセット')) : null,
  ].filter(Boolean), '保存', async () => {
    await api('/api/settings', { Name: name.value, Workspace: f.inp.value === S.workspace ? '' : f.inp.value, AutoCopy: auto.checked });
    toast('設定を保存しました');
  });
}

function renameDevice(d) {
  const inp = el('input', { class: 'text', value: d.name, maxLength: 30 });
  form('名前を変更', [inp], '変更', () => api('/api/devices/rename', { ID: d.id, Name: inp.value }));
  inp.select();
}

let settingUp = false;
async function setupScreen() {
  if (settingUp) return;
  settingUp = true;
  const d = await api('/api/defaults', undefined, 'GET');
  const name = el('input', { class: 'text', value: d.name, maxLength: 40 });
  const f = folderField(d.workspace, 'このフォルダの内容が、ほかのデバイスと共有されます。あとから変更できます。');
  const err = el('p', { class: 'err', hidden: true }), btn = el('button', { class: 'btn go' }, '始める');
  const page = el('div', { class: 'page' }, el('form', { class: 'sheet', onsubmit: async e => {
    e.preventDefault();
    btn.disabled = true;
    try {
      await api('/api/settings', { Name: name.value, Workspace: f.inp.value, AutoCopy: true });
      page.remove();
      settingUp = false;
      await load();
    } catch (x) { err.textContent = x.message; err.hidden = false; btn.disabled = false; }
  } }, el('h1', {}, el('img', { src: '/web/icon.png', width: 40, height: 40, alt: '' }), 'LocalDesk へようこそ'),
  el('p', {}, '同じ Wi-Fi に接続した Mac、Windows、iPhone の間で、ファイルを共有できます。'),
  el('label', { class: 'field' }, el('b', {}, 'この PC の名前'), name, el('span', { class: 'sub' }, 'ファイルの追加元として表示されます。')), f.box, err, btn));
  page.style.cssText = 'position:fixed;inset:0;background:var(--bg);z-index:5';
  document.body.append(page);
}

// ---- 起動 ----

$('menu').append(svg(icon('menu')));
$('searchicon').append(svg(icon('search', 16)));
$('fab').append(svg(icon('up')), 'アップロード');
$('menu').onclick = () => document.body.classList.add('menu');
$('shade').onclick = () => document.body.classList.remove('menu');
$('q').addEventListener('input', e => { ui.q = e.target.value; ui.shown = PAGE; if (S) renderList(); });
connect();
load();
