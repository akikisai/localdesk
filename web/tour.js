// 使い方の案内。画面を暗くして説明する場所だけを明るく残し、そばに吹き出しを出す。
import { T } from './i18n.js';
import { phrase } from './phrase.js';

// stage は、説明のために置く見本を出し入れする。見本の動きが終わってから、次の場所を照らす。
export function createTour({ el, stage }) {
  const box = document.getElementById('tour');
  const hole = el('div', { class: 'hole' }), tip = el('div', { class: 'tip', role: 'document' });
  box.append(hole, tip);
  let steps = [], at = -1, ended = null, turn = 0;

  const shown = e => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).display !== 'none'; };
  const find = s => s.at ? [...document.querySelectorAll(s.at)].find(shown) : null;
  // 左の一覧が引き出しになる幅では、説明する間だけ開いておく。
  const drawer = s => {
    const need = !!s.side && shown(document.getElementById('menu')), was = document.body.classList.contains('menu');
    document.body.classList.toggle('menu', need);
    return need !== was;
  };

  function place() {
    if (!box.open) return;
    const W = innerWidth, H = innerHeight, e = find(steps[at]), b = tip.getBoundingClientRect(), gap = 14, edge = 12;
    const put = (x, y, side, r) => {
      const left = Math.max(edge, Math.min(x, W - b.width - edge)), top = Math.max(edge, Math.min(y, H - b.height - edge));
      tip.style.cssText = `left:${left}px;top:${top}px`;
      tip.dataset.side = side;
      if (r) {
        tip.style.setProperty('--ax', Math.max(18, Math.min((r.left + r.right) / 2 - left, b.width - 18)) + 'px');
        tip.style.setProperty('--ay', Math.max(18, Math.min((r.top + r.bottom) / 2 - top, b.height - 18)) + 'px');
      }
    };
    if (!e) {
      hole.style.cssText = `left:${W / 2}px;top:${H / 2}px;width:0;height:0`;
      return put((W - b.width) / 2, (H - b.height) / 2, '');
    }
    const q = e.getBoundingClientRect(), pad = steps[at].pad ?? 6;
    const r = { left: Math.max(4, q.left - pad), top: Math.max(4, q.top - pad), right: Math.min(W - 4, q.right + pad), bottom: Math.min(H - 4, q.bottom + pad) };
    hole.style.cssText = `left:${r.left}px;top:${r.top}px;width:${r.right - r.left}px;height:${r.bottom - r.top}px`;
    const midY = (r.top + r.bottom - b.height) / 2, midX = (r.left + r.right - b.width) / 2;
    if (W - r.right >= b.width + gap + edge) put(r.right + gap, midY, 'right', r);
    else if (H - r.bottom >= b.height + gap + edge) put(midX, r.bottom + gap, 'below', r);
    else if (r.top >= b.height + gap + edge) put(midX, r.top - gap - b.height, 'above', r);
    else if (r.left >= b.width + gap + edge) put(r.left - gap - b.width, midY, 'left', r);
    // 周りに置けないほど広い場所は、中身に重ならないよう内側の下寄りに出す。
    else put(midX, r.bottom - b.height - Math.min(48, (r.bottom - r.top) * .1), '');
  }

  async function show(i, dir) {
    const mine = ++turn;
    for (; ; i += dir) {
      if (i < 0) return;
      if (i >= steps.length) return box.close();
      if (drawer(steps[i])) await new Promise(r => setTimeout(r, 240));
      if (mine !== turn || !box.open) return;
      await stage(steps[i].demo || '');
      if (mine !== turn || !box.open) return;
      if (!steps[i].at || find(steps[i])) break;
    }
    at = i;
    const s = steps[i], e = find(s), last = i === steps.length - 1, one = steps.length === 1;
    e?.scrollIntoView({ block: 'nearest' });
    const next = el('button', { class: 'btn go', onclick: () => (s.act ? (box.close(), s.act()) : show(i + 1, 1)) }, s.label || (last ? T('完了') : T('次へ')));
    tip.replaceChildren(el('b', {}, s.title), el('p', {}, s.text), el('div', { class: 'foot' },
      one ? null : el('span', { class: 'sub' }, (i + 1) + ' / ' + steps.length), el('span', { class: 'gap' }),
      last && !one ? null : el('button', { class: 'btn', onclick: () => box.close() }, one ? T('あとで') : T('スキップ')),
      i > 0 ? el('button', { class: 'btn', onclick: () => show(i - 1, -1) }, T('前へ')) : null, next));
    phrase(tip);
    place();
    next.focus({ preventScroll: true });
  }

  const finish = () => { turn++; document.body.classList.remove('menu'); stage(''); const f = ended; ended = null; f?.(); };
  // 閉じてすぐ次の案内を始めたときに、前の分の合図で止めてしまわないようにする。
  box.addEventListener('close', () => { if (!box.open) finish(); });
  box.addEventListener('keydown', e => {
    e.stopPropagation();
    if (steps.length < 2 || (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft')) return;
    e.preventDefault();
    if (e.key === 'ArrowLeft') show(at - 1, -1); else if (at < steps.length - 1) show(at + 1, 1);
  });
  addEventListener('resize', () => { if (box.open) { drawer(steps[at]); place(); setTimeout(place, 240); } });

  return {
    get on() { return box.open; },
    place,
    close() { if (box.open) { box.close(); finish(); } },
    // 画面に無いものの説明は数に入れない。引き出しの中のものは、開けば出るので残す。
    run(list, done) {
      steps = list.filter(s => !s.at || s.side || s.demo || find(s));
      if (!steps.length || box.open) return false;
      ended = done || null;
      at = 0;
      box.showModal();
      show(0, 1);
      return true;
    },
  };
}
