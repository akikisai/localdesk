const P = {
  home: '<path d="M3.5 10.5 12 4l8.5 6.5V20h-17z"/><path d="M9.5 20v-5.5h5V20"/>',
  photo: '<rect x="3.5" y="5" width="17" height="14" rx="2"/><circle cx="8.5" cy="10" r="1.6"/><path d="m4 17 5-4.5 3.5 3L16 12l4.5 4"/>',
  doc: '<path d="M6 3.5h8l4.5 4.5v12.5H6z"/><path d="M14 3.5V8h4.5M9 12.5h6M9 16h6"/>',
  trash: '<path d="M4.5 6.5h15M9 6.5V4h6v2.5M6.5 6.5l1 13.5h9l1-13.5M10 10.5v6M14 10.5v6"/>',
  minus: '<path d="M5 12h14"/>',
  info: '<circle cx="12" cy="12" r="8.5"/><path d="M12 11v5.5M12 7.6v.3"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  folder: '<path d="M3.5 6h6l2 2.5h9V19h-17z"/>',
  newfolder: '<path d="M3.5 6h6l2 2.5h9V19h-17z"/><path d="M12 11v5M9.5 13.5h5"/>',
  gear: '<circle cx="12" cy="12" r="3"/><path d="M12 3.5v3M12 17.5v3M3.5 12h3M17.5 12h3M6 6l2.1 2.1M15.9 15.9 18 18M18 6l-2.1 2.1M8.1 15.9 6 18"/>',
  up: '<path d="M12 16V5M7.5 9.5 12 5l4.5 4.5M4.5 15v4.5h15V15"/>',
  globe: '<circle cx="12" cy="12" r="8"/><path d="M4 12h16M12 4c2.6 2.3 3.8 5 3.8 8s-1.2 5.7-3.8 8c-2.6-2.3-3.8-5-3.8-8S9.4 6.3 12 4z"/>',
  down: '<path d="M12 4.5v11M7.5 11l4.5 4.5 4.5-4.5M4.5 15v4.5h15V15"/>',
  grid: '<rect x="4" y="4" width="6.5" height="6.5" rx="1"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1"/>',
  list: '<path d="M4 6.5h16M4 12h16M4 17.5h16"/>',
  sort: '<path d="M8 5v14M4.5 15.5 8 19l3.5-3.5M16 19V5M12.5 8.5 16 5l3.5 3.5"/>',
  search: '<circle cx="10.5" cy="10.5" r="6"/><path d="m15 15 5 5"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  help: '<circle cx="12" cy="12" r="8.5"/><path d="M9.6 9.6a2.4 2.4 0 1 1 3.5 2.2c-.8.4-1.1.9-1.1 1.7M12 16.4v.3"/>',
  x: '<path d="m6 6 12 12M18 6 6 18"/>',
  check: '<path d="m5 12.5 4.5 4.5L19 7"/>',
  left: '<path d="M14.5 5.5 8 12l6.5 6.5"/>',
  right: '<path d="M9.5 5.5 16 12l-6.5 6.5"/>',
  undo: '<path d="M8.5 5 4.5 9l4 4M4.5 9H14a5 5 0 0 1 0 10H8"/>',
  pen: '<path d="m5 19 .8-3.6L16 5.2a1.9 1.9 0 0 1 2.8 2.8L8.6 18.2z"/><path d="m14.3 7 2.8 2.8"/>',
  eye: '<path d="M3 12s3.3-6 9-6 9 6 9 6-3.3 6-9 6-9-6-9-6z"/><circle cx="12" cy="12" r="2.6"/>',
  open: '<path d="M13.5 4.5h6v6M19.5 4.5 11 13M17.5 14v5.5h-13v-13H10"/>',
  back: '<path d="M19 12H5M11 5.5 4.5 12l6.5 6.5"/>',
  forward: '<path d="M5 12h14M13 5.5l6.5 6.5-6.5 6.5"/>',
  above: '<path d="M12 19V5M5.5 11.5 12 5l6.5 6.5"/>',
  chevron: '<path d="m6 9.5 6 6 6-6"/>',
  paste: '<rect x="5" y="5" width="14" height="15.5" rx="1.5"/><path d="M9 3.5h6v3.5H9zM8.5 11.5h7M8.5 15.5h5"/>',
  copy: '<rect x="8.5" y="8.5" width="11" height="11.5" rx="1.5"/><path d="M15.5 8.5V4h-11v11.5h4"/>',
  play: '<path d="M7 4.5v15l12-7.5z" fill="currentColor"/>',
};
export const icon = (n, s = 20) => `<svg width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${P[n]}</svg>`;

const INK = '#4a5568';
const draw = (s, body) => `<svg width="${s}" height="${s}" viewBox="0 0 24 24" stroke="${INK}" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">${body}</svg>`;

// 端末の絵は、画面の部分だけを端末ごとの色で塗る。
export function device(kind, c, s = 20) {
  const body = {
    mac: `<path d="M4.5 5.5h15v10.5h-15z" fill="${c}"/><path d="M2 16h20l-1.2 2.8H3.2z" fill="#fff"/>`,
    windows: `<path d="M3 4h18v12.5H3z" fill="${c}"/><path d="M12 4v12.5M3 10.2h18" stroke-width="1"/><path d="M10 16.5h4l.8 3.5H9.2z" fill="#fff"/><path d="M7.5 20h9"/>`,
    iphone: `<rect x="6.5" y="2.5" width="11" height="19" rx="2.6" fill="${c}"/><path d="M10.3 5h3.4"/><path d="M10.5 18.9h3"/>`,
    ipad: `<rect x="4" y="3" width="16" height="18" rx="2.2" fill="${c}"/><path d="M10.5 18.4h3"/>`,
    android: `<rect x="6.5" y="2.5" width="11" height="19" rx="1.8" fill="${c}"/><circle cx="12" cy="5.2" r=".7" fill="${INK}"/>`,
  }[kind] || `<rect x="4" y="5" width="16" height="13" rx="1.5" fill="${c}"/>`;
  return draw(s, body);
}

export function fileIcon(kind, s = 46) {
  const page = '<path d="M5.5 2.8h8.7l4.3 4.3v14.1h-13z" fill="#fff"/><path d="M14.2 2.8v4.3h4.3" fill="#dfe5ee"/>';
  return draw(s, {
    folder: '<path d="M2.8 5.8h6.6l2 2.4h9.8v11.3H2.8z" fill="#a9c0e6"/><path d="M2.8 10.6h18.4v8.9H2.8z" fill="#cbdaf2"/>',
    image: '<rect x="3.2" y="4.8" width="17.6" height="14.4" rx="1.6" fill="#dbe6f7"/><circle cx="8.3" cy="9.4" r="1.7" fill="#e8c36a"/><path d="m3.6 17.6 5-4.8 3.4 3 3.6-3.9 4.9 5" fill="none"/>',
    video: '<rect x="3.2" y="5.4" width="17.6" height="13.2" rx="1.8" fill="#e2dcf3"/><path d="M10 9v6l5-3z" fill="#fff"/>',
    audio: page + '<path d="M10 16.8v-5.6l4.6-1v5.4" fill="none"/><circle cx="8.8" cy="16.8" r="1.3" fill="#7ea2dd"/><circle cx="13.4" cy="15.6" r="1.3" fill="#7ea2dd"/>',
    doc: page + '<path d="M8.5 11h7M8.5 14h7M8.5 17h4.5"/>',
  }[kind]);
}
