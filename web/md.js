// Markdown を画面の部品に変える。HTML の文字列は作らないので、文章に何が書かれていても命令として動かない。
const mk = (tag, ...kids) => { const e = document.createElement(tag); e.append(...kids); return e; };
const INLINE = /`([^`]+)`|\*\*(.+?)\*\*|~~(.+?)~~|(?<![\w*])\*([^*\s](?:[^*]*[^*\s])?)\*(?!\w)|\[([^\]]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+)\)|(https?:\/\/[^\s<>"'）」、。]+)/g;

function inline(text) {
  const out = [];
  let at = 0;
  for (const m of text.matchAll(INLINE)) {
    if (m.index > at) out.push(text.slice(at, m.index));
    at = m.index + m[0].length;
    if (m[1]) out.push(mk('code', m[1]));
    else if (m[2]) out.push(mk('strong', ...inline(m[2])));
    else if (m[3]) out.push(mk('del', ...inline(m[3])));
    else if (m[4]) out.push(mk('em', ...inline(m[4])));
    else {
      const a = mk('a', m[5] || m[7]);
      a.href = m[6] || m[7];
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      out.push(a);
    }
  }
  if (at < text.length) out.push(text.slice(at));
  return out;
}
const lines = list => list.flatMap((l, i) => i ? [mk('br'), ...inline(l)] : inline(l));
const ITEM = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;
const cells = l => l.trim().replace(/^\||\|$/g, '').split('|').map(c => c.trim());

export function markdown(text) {
  const src = text.replace(/\r\n?/g, '\n').split('\n'), root = mk('div');
  root.className = 'md';
  for (let i = 0; i < src.length;) {
    const l = src[i];
    let m;
    if (!l.trim()) { i++; continue; }
    if ((m = l.match(/^\s*(```|~~~)/))) {
      const body = [];
      for (i++; i < src.length && !src[i].trim().startsWith(m[1]); i++) body.push(src[i]);
      i++;
      root.append(mk('pre', mk('code', body.join('\n'))));
    } else if ((m = l.match(/^(#{1,6})\s+(.*?)\s*#*$/))) { root.append(mk('h' + m[1].length, ...inline(m[2]))); i++; }
    else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(l)) { root.append(mk('hr')); i++; }
    else if (/^\s*>/.test(l)) {
      const body = [];
      for (; i < src.length && /^\s*>/.test(src[i]); i++) body.push(src[i].replace(/^\s*>\s?/, ''));
      const q = markdown(body.join('\n'));
      root.append(mk('blockquote', ...q.childNodes));
    } else if (ITEM.test(l)) {
      const stack = [];
      for (; i < src.length; i++) {
        const t = src[i].match(ITEM);
        if (!t) {
          if (src[i].trim() && /^\s/.test(src[i]) && stack.length) { stack.at(-1).list.lastChild.append(mk('br'), ...inline(src[i].trim())); continue; }
          break;
        }
        const depth = t[1].replace(/\t/g, '    ').length, tag = /\d/.test(t[2]) ? 'ol' : 'ul';
        while (stack.length > 1 && depth < stack.at(-1).depth) stack.pop();
        if (!stack.length || depth > stack.at(-1).depth + 1) {
          const list = mk(tag);
          if (tag === 'ol') list.start = parseInt(t[2], 10);
          (stack.length ? stack.at(-1).list.lastChild : root).append(list);
          stack.push({ depth, list });
        }
        const box = t[3].match(/^\[([ xX])\]\s+(.*)$/), li = mk('li');
        if (box) {
          const c = mk('input');
          c.type = 'checkbox'; c.disabled = true; c.checked = box[1] !== ' ';
          li.className = 'task';
          li.append(c, ...inline(box[2]));
        } else li.append(...inline(t[3]));
        stack.at(-1).list.append(li);
      }
    } else if (l.includes('|') && /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)+\|?\s*$/.test(src[i + 1] || '')) {
      const head = mk('tr', ...cells(l).map(c => mk('th', ...inline(c)))), body = mk('tbody');
      for (i += 2; i < src.length && src[i].includes('|'); i++) body.append(mk('tr', ...cells(src[i]).map(c => mk('td', ...inline(c)))));
      root.append(mk('table', mk('thead', head), body));
    } else {
      const body = [l];
      for (i++; i < src.length && src[i].trim() && !/^(#{1,6}\s|\s*(```|~~~|>))/.test(src[i]) && !ITEM.test(src[i]); i++) body.push(src[i]);
      root.append(mk('p', ...lines(body)));
    }
  }
  return root;
}
