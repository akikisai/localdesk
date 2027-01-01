// 文章のファイルをタブで開き、その場で編集して自動で保存する。
import { markdown } from './md.js';
import { T } from './i18n.js';

const EMPTY = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855';
const WAIT = 700;

export function createDocs(c) {
  const { el, svg, icon, api, toast, base, dirOf, ext, $ } = c;
  const docs = [];
  let active = null, restored = false;
  const find = p => c.state().files.find(f => f.path === p && !f.dir);
  const dirty = d => d.loaded && d.text !== d.saved;
  const remember = () => { localStorage.tabs = JSON.stringify(docs.map(d => d.path)); };

  // ---- 読み込みと保存 ----

  function decode(d, buf) {
    const b = new Uint8Array(buf);
    d.readonly = '';
    let t;
    try { t = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(b); } catch {
      // 古い Windows のメモ帳で作られた文章は読めるようにするが、文字の種類を変えてしまうので保存はしない。
      t = new TextDecoder('shift_jis').decode(b);
      d.readonly = 'このファイルは Shift_JIS 形式のため、閲覧のみできます。';
    }
    d.bom = t.startsWith('\ufeff');
    if (d.bom) t = t.slice(1);
    // 入力欄は改行を \n にそろえるので、元が \r\n なら保存するときに戻す。
    d.crlf = t.includes('\r\n');
    return t.replace(/\r\n?/g, '\n');
  }
  async function load(d) {
    const f = find(d.path);
    if (!f || d.busy) return;
    d.busy = true;
    try {
      const r = await fetch(c.fileURL(f), { cache: 'no-store' });
      if (!r.ok) throw new Error();
      const t = decode(d, await r.arrayBuffer());
      const keep = d.area && [d.area.selectionStart, d.area.scrollTop];
      const first = !d.loaded;
      Object.assign(d, { text: t, saved: t, hash: f.hash, loaded: true, conflict: false, error: '' });
      d.past.add(f.hash);
      if (first) d.mode = d.md && t.trim() && !d.fresh ? 'view' : 'edit';
      if (d.area) { d.area.value = t; d.area.setSelectionRange(keep[0], keep[0]); d.area.scrollTop = keep[1]; }
    } catch { d.error = 'ファイルを読み込めませんでした'; }
    d.busy = false;
    draw(d);
  }
  async function save(d) {
    clearTimeout(d.timer);
    if (!dirty(d) || d.saving || d.conflict || d.gone || d.readonly) return;
    const text = d.text;
    d.saving = true;
    status(d);
    try {
      const r = await api('/api/text', { Path: d.path, Base: d.hash, Text: (d.bom ? '\ufeff' : '') + (d.crlf ? text.replace(/\n/g, '\r\n') : text) });
      d.past.add(d.hash).add(r.hash);
      Object.assign(d, { hash: r.hash, saved: text, error: '' });
    } catch (e) {
      if (e.status === 412) d.conflict = true;
      else if (e.status === 404) d.gone = true;
      else { d.error = e.message; d.timer = setTimeout(() => save(d), 4000); }
    }
    d.saving = false;
    draw(d);
    if (dirty(d) && !d.error) later(d);
  }
  function later(d) { clearTimeout(d.timer); d.timer = setTimeout(() => save(d), WAIT); }
  const saveAll = () => docs.forEach(d => save(d));

  async function saveAs(d) {
    const dir = find(d.path) || !dirOf(d.path) || c.state().files.some(f => f.path === dirOf(d.path)) ? dirOf(d.path) : '';
    const e = ext(d.path), stem = base(d.path).slice(0, base(d.path).length - e.length);
    try {
      const r = await api('/api/newfile', { Path: (dir ? dir + '/' : '') + c.freeName(dir, find(d.path) ? T('{0} のコピー', stem) : stem, e) });
      Object.assign(d, { path: r.path, hash: EMPTY, saved: '', conflict: false, gone: false, past: new Set([EMPTY]), pending: true });
      remember();
      await save(d);
      await c.load();
      d.pending = false;
      toast(T('「{0}」として保存しました', base(r.path)));
      drawTabs();
      draw(d);
    } catch (x) { toast(x.message); }
  }

  // ---- 開く、切り替える、閉じる ----

  function open(path, fresh) {
    let d = docs.find(x => x.path === path);
    if (!d) { d = { path, md: ext(path) === '.md', past: new Set(), text: '', saved: '', fresh, mode: 'edit' }; docs.push(d); remember(); }
    show(d);
    return d;
  }
  function show(d) {
    if (active && active !== d) save(active);
    active = d;
    c.changed();
    if (d && !d.loaded) load(d);
    if (d?.area && !c.phone) d.area.focus();
  }
  async function close(d) {
    await save(d);
    if (dirty(d)) {
      c.ask(T('保存せずに閉じる'), T('「{0}」には、保存されていない変更があります。閉じると変更は失われます。', base(d.path)), T('閉じる'), async () => drop(d), true);
      return;
    }
    drop(d);
  }
  function drop(d) {
    clearTimeout(d.timer);
    const i = docs.indexOf(d);
    if (i < 0) return;
    docs.splice(i, 1);
    remember();
    if (active === d) { active = null; show(docs[i] || docs[i - 1] || null); } else drawTabs();
  }

  // ---- 描画 ----

  function drawTabs() {
    const home = el('button', { class: 'tab' + (active ? '' : ' on'), title: T('ファイル一覧'), onclick: () => show(null) }, svg(icon('folder', 17)), el('span', {}, c.place()));
    $('tabs').replaceChildren(home, ...docs.map(d => el('div', { class: 'tab' + (active === d ? ' on' : ''), title: d.path },
      el('button', { class: 'lb', onclick: () => show(d), onauxclick: e => { if (e.button === 1) close(d); } }, svg(icon('doc', 17)), el('span', {}, base(d.path))),
      el('button', { class: 'x' + (dirty(d) ? ' dirty' : ''), ariaLabel: T('{0} を閉じる', base(d.path)), onclick: () => close(d) }, svg(icon('x', 14))))),
    el('button', { class: 'icon plus', title: T('新しいメモ'), ariaLabel: T('新しいメモ'), onclick: c.memo }, svg(icon('plus', 18))));
    if (active) $('tabs').querySelector('.on')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }
  function status(d) {
    if (!d.stat) return;
    d.stat.textContent = d.readonly ? T('閲覧のみ') : d.error ? T('未保存') : d.conflict || d.gone ? T('未保存') : d.saving || dirty(d) ? T('保存中') : d.loaded ? T('保存済み') : T('読み込み中');
    d.stat.className = 'stat' + (d.error || d.conflict || d.gone ? ' err' : '');
    const n = [...d.text].length;
    d.count.textContent = d.loaded ? T('{0} 文字、{1} 行', n.toLocaleString(), d.text ? d.text.split('\n').length : 0) : '';
    const x = [...$('tabs').querySelectorAll('.tab .x')][docs.indexOf(d)];
    x?.classList.toggle('dirty', dirty(d));
  }
  async function copy(d) {
    try { await navigator.clipboard.writeText(d.text); toast(T('全文をコピーしました')); } catch { toast(T('コピーできませんでした')); }
  }
  function build(d) {
    d.stat = el('span', { class: 'stat' });
    d.count = el('span', { class: 'count' });
    d.warn = el('div');
    d.head = el('div', { class: 'dochead' });
    d.body = el('div', { class: 'docbody' });
    d.area = el('textarea', { spellcheck: false, placeholder: T('ここに入力すると、自動で保存され、ほかのデバイスにも届きます'), ariaLabel: T('本文'), oninput: () => { d.text = d.area.value; status(d); later(d); }, onblur: () => save(d) });
    d.area.addEventListener('keydown', e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Tab' && !e.shiftKey) { e.preventDefault(); document.execCommand('insertText', false, '    '); }
    });
    d.view = el('div', { class: 'doc' }, d.head, d.warn, d.body, el('div', { class: 'status' }, d.count, d.stat));
  }
  function draw(d) {
    if (!d.view) build(d);
    const f = find(d.path), narrow = c.phone;
    const mode = (v, label) => el('button', { class: d.mode === v ? 'on' : '', onclick: () => { d.mode = v; draw(d); if (v === 'edit' && !narrow) d.area.focus(); } }, label);
    const btn = (ic, label, act, cls = '') => el('button', { class: 'btn ' + cls, title: label, onclick: act }, svg(icon(ic, 18)), el('span', { class: narrow ? 'hide' : 'lbl' }, label));
    d.head.replaceChildren(...[
      el('div', { class: 'docname' }, el('b', {}, base(d.path)), el('small', {}, dirOf(d.path) || T('ホーム'))),
      d.md ? el('div', { class: 'seg txt' }, mode('edit', T('編集')), mode('view', T('プレビュー'))) : null,
      el('button', { class: 'btn go', onclick: () => copy(d) }, svg(icon('copy', 18)), narrow ? T('コピー') : T('全文をコピー')),
      f ? btn('down', T('ダウンロード'), () => c.download([f])) : null,
      f && c.canOpen(f) ? btn('open', T('アプリで開く'), async () => { await save(d); c.openApp(f); }) : null,
    ].filter(Boolean));
    const note = (text, ...acts) => el('div', { class: 'note warn' }, el('div', { class: 'grow' }, text), ...acts);
    const act = (label, fn) => el('button', { class: 'btn', onclick: fn }, label);
    d.warn.replaceChildren(...[
      d.conflict ? note(T('ほかのデバイスでも編集されています。'), act(T('最新の内容を読み込む'), () => { d.text = d.saved; d.conflict = false; load(d); }), act(T('自分の内容を別名で保存'), () => saveAs(d))) : null,
      d.gone ? note(T('このファイルは移動または削除されました。'), d.loaded ? act(T('別名で保存'), () => saveAs(d)) : act(T('閉じる'), () => drop(d))) : null,
      d.readonly ? note(T(d.readonly)) : null,
      d.error ? note(T(d.error), act(T('再試行'), () => d.loaded ? save(d) : load(d))) : null,
    ].filter(Boolean));
    d.area.readOnly = !!d.readonly || !d.loaded;
    if (d.loaded && d.area.value !== d.text) d.area.value = d.text;
    const want = d.md && d.mode === 'view' && d.loaded ? markdown(d.text) : d.area;
    if (d.body.firstChild !== want) d.body.replaceChildren(want);
    status(d);
  }

  // ---- 一覧の側から呼ぶもの ----

  // sync は、一覧を取り直すたびに、開いている文章がほかのデバイスで変わっていないかを見る。
  function sync() {
    if (!restored) {
      restored = true;
      let list = [];
      try { list = JSON.parse(localStorage.tabs || '[]'); } catch { /* 壊れていたら何も開かない */ }
      for (const p of list) if (find(p)) docs.push({ path: p, md: ext(p) === '.md', past: new Set(), text: '', saved: '', mode: 'edit' });
    }
    for (const d of docs) {
      if (d.pending) continue;
      const f = find(d.path), was = d.gone;
      d.gone = !f;
      if (f && d.loaded && !d.saving && f.hash !== d.hash && !d.past.has(f.hash)) { if (dirty(d)) d.conflict = true; else load(d); }
      if (was && !d.gone && dirty(d)) later(d);
      if (d === active || was !== d.gone) draw(d);
    }
    drawTabs();
    const on = !!active;
    $('browse').hidden = on;
    $('doc').hidden = !on;
    document.body.classList.toggle('editing', on);
    if (on) { if (!active.view) draw(active); if ($('doc').firstChild !== active.view) $('doc').replaceChildren(active.view); }
  }
  function moved(items) {
    for (const d of docs) for (const i of items) {
      if (d.path === i.From) d.path = i.To;
      else if (d.path.startsWith(i.From + '/')) d.path = i.To + d.path.slice(i.From.length);
    }
    remember();
  }
  addEventListener('keydown', e => {
    if (!active || !(c.mac ? e.metaKey : e.ctrlKey)) return;
    if (e.key === 's') { e.preventDefault(); save(active); }
  });
  document.addEventListener('visibilitychange', () => { if (document.hidden) saveAll(); });
  addEventListener('pagehide', saveAll);
  addEventListener('beforeunload', e => { if (docs.some(dirty)) { saveAll(); e.preventDefault(); } });

  // 言語が変わったら、入力欄の中身とカーソルを残したまま、まわりの言葉だけを描き直す。
  function repaint() {
    for (const d of docs) if (d.view) { d.area.placeholder = T('ここに入力すると、自動で保存され、ほかのデバイスにも届きます'); d.area.ariaLabel = T('本文'); draw(d); }
    if (c.state()) drawTabs();
  }
  return { open, show, sync, moved, repaint, active: () => active };
}
