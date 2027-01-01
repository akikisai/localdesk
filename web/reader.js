import { T } from './i18n.js';
// PDF と Office の書類を、PC が作ったページの画像か、動きの無い HTML で見せる。
const DOCS = ['.pdf', '.doc', '.docx', '.xls', '.xlsx', '.ppt', '.pptx', '.rtf', '.pages', '.numbers', '.key'];
export const canRead = ext => DOCS.includes(ext);
const MAX = 5;

export function reader(f, ext, c) {
  const { el, svg, icon, phone, fail } = c;
  const url = (what, more = '') => '/api/preview?hash=' + f.hash + '&ext=' + encodeURIComponent(ext) + '&what=' + what + more;
  const wait = el('div', { class: 'rwait', role: 'status' }, T('読み込み中'));
  const sheet = el('div', { class: 'rsheet' });
  const scroll = el('div', { class: 'scroll', tabIndex: 0 }, sheet);
  const num = el('span', { class: 'num' });
  const btn = (ic, label, act) => el('button', { class: 'icon', title: label, ariaLabel: label, onclick: act }, svg(icon(ic, 19)));
  const less = btn('minus', T('縮小'), () => zoom(z / 1.4)), more = btn('plus', T('拡大'), () => zoom(z * 1.4));
  const tools = el('div', { class: 'rtools', hidden: true }, num, less, more);
  const root = el('div', { class: 'reader' }, scroll, wait, tools);
  let z = 1, lay = () => {}, fit = 0;

  // 見ている場所（画面の中の cx, cy）を保ったまま拡大する。
  function zoom(to, cx = scroll.clientWidth / 2, cy = scroll.clientHeight / 2) {
    to = Math.min(MAX, Math.max(1, to));
    if (to === z) return;
    const x = (scroll.scrollLeft + cx - sheet.offsetLeft) / z, y = (scroll.scrollTop + cy - sheet.offsetTop) / z, was = z;
    z = to;
    lay();
    scroll.scrollLeft += x * (z - was);
    scroll.scrollTop += y * (z - was);
    less.disabled = z <= 1;
    more.disabled = z >= MAX;
  }

  function pages(list) {
    const on = new Set(), boxes = list.map(([w, h], i) => {
      const b = el('div', { class: 'pg' });
      b.style.aspectRatio = w + '/' + h;
      b.i = i;
      return b;
    });
    sheet.replaceChildren(...boxes);
    const draw = b => {
      const w = fit * z * Math.min(devicePixelRatio || 1, 3) > 1900 ? 2600 : 1400;
      if (b.w >= w) return;
      b.w = w;
      const img = el('img', { alt: T('{0} ページ', b.i + 1), draggable: false });
      img.onload = () => { if (b.w === w) b.replaceChildren(img); };
      img.onerror = () => { if (b.w === w) { b.w = 0; if (!b.firstChild?.src) b.replaceChildren(el('button', { class: 'btn', onclick: () => draw(b) }, T('再読み込み'))); } };
      img.src = url('page', '&i=' + b.i + '&w=' + w);
    };
    let t = 0;
    const settle = () => { clearTimeout(t); t = setTimeout(() => on.forEach(draw), 180); };
    const near = new IntersectionObserver(es => { for (const e of es) e.isIntersecting ? on.add(e.target) : on.delete(e.target); settle(); }, { root: scroll, rootMargin: '60% 0px' });
    boxes.forEach(b => near.observe(b));
    const count = () => {
      const mid = scroll.scrollTop + scroll.clientHeight / 2;
      let i = boxes.findIndex(b => b.offsetTop + b.offsetHeight + sheet.offsetTop > mid);
      if (i < 0) i = boxes.length - 1;
      num.textContent = (i + 1) + ' / ' + boxes.length;
    };
    scroll.addEventListener('scroll', count, { passive: true });
    lay = () => {
      fit = Math.min(scroll.clientWidth - (phone ? 0 : 48), 1000);
      sheet.style.width = fit * z + 'px';
      count();
      settle();
    };
  }

  function html(width) {
    const fr = el('iframe', { title: T('書類の中身') });
    fr.setAttribute('sandbox', 'allow-same-origin');
    fr.style.width = (width || 600) + 'px';
    sheet.classList.add('paper');
    sheet.replaceChildren(fr);
    let w = width || 600, h = 800;
    lay = () => {
      const room = scroll.clientWidth - (phone ? 0 : 48);
      const k = Math.max(Math.min(1, room / w), .5) * z;
      fr.style.width = w + 'px';
      fr.style.height = h + 'px';
      fr.style.transform = 'scale(' + k + ')';
      sheet.style.width = w * k + 'px';
      sheet.style.height = h * k + 'px';
    };
    return new Promise((ok, ng) => {
      fr.onload = () => {
        const d = fr.contentDocument?.documentElement;
        if (!d) return ng();
        w = Math.max(w, d.scrollWidth);
        fr.style.width = w + 'px';
        h = Math.max(d.scrollHeight, fr.contentDocument.body?.scrollHeight || 0);
        ok();
      };
      fr.src = url('html');
    });
  }

  let pinch = null;
  const two = e => { const [a, b] = e.touches, r = scroll.getBoundingClientRect(); return [Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY), (a.clientX + b.clientX) / 2 - r.left, (a.clientY + b.clientY) / 2 - r.top]; };
  scroll.addEventListener('touchstart', e => { if (e.touches.length === 2) { e.preventDefault(); pinch = [two(e)[0], z]; } }, { passive: false });
  scroll.addEventListener('touchmove', e => { if (pinch && e.touches.length === 2) { e.preventDefault(); const [d, x, y] = two(e); zoom(pinch[1] * d / pinch[0], x, y); } }, { passive: false });
  scroll.addEventListener('touchend', e => { if (e.touches.length < 2) pinch = null; });
  // Mac のトラックパッドのピンチは、Ctrl を押したホイールとして届く。
  scroll.addEventListener('wheel', e => { if (e.ctrlKey) { e.preventDefault(); const r = scroll.getBoundingClientRect(); zoom(z * Math.exp(-e.deltaY / 120), e.clientX - r.left, e.clientY - r.top); } }, { passive: false });
  for (const t of ['gesturestart', 'gesturechange']) root.addEventListener(t, e => e.preventDefault());

  (async () => {
    try {
      const r = await fetch(url('meta'));
      if (!r.ok) throw new Error();
      const m = await r.json();
      if (!root.isConnected) return;
      if (m.html) await html(m.width); else pages(m.pages);
      wait.remove();
      tools.hidden = false;
      less.disabled = true;
      new ResizeObserver(() => lay()).observe(scroll);
      lay();
      if (!phone) scroll.focus({ preventScroll: true });
    } catch { if (root.isConnected) root.replaceWith(fail()); }
  })();
  return root;
}
