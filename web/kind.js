export const kindLabel = { iphone: 'iPhone', ipad: 'iPad', android: 'Android', mac: 'Mac', windows: 'Windows', other: 'その他のデバイス' };
export function kindHere() {
  const u = navigator.userAgent;
  if (/iPhone|iPod/.test(u)) return 'iphone';
  // iPad の Safari は Mac と名乗るので、タッチの有無で見分ける。
  if (/iPad/.test(u) || (/Macintosh/.test(u) && navigator.maxTouchPoints > 1)) return 'ipad';
  if (/Android/.test(u)) return 'android';
  if (/Windows/.test(u)) return 'windows';
  if (/Macintosh/.test(u)) return 'mac';
  return 'other';
}
