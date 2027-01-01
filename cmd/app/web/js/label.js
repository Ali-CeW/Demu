// Draws a label template onto a canvas. The same code feeds the designer, the
// preview and the printer, so what you see is what is printed. Lengths are in mm,
// font sizes in points.
import { api } from './ui.js';
import { t, K, num, pct, bytes, temp, unit, hours, date } from './i18n.js';
import { S } from './store.js';
import { verdict, cls } from './disks.js';

const MM_PT = 25.4 / 72;
export const FONTS = { sans: '"Segoe UI","Noto Sans",sans-serif', narrow: '"Bahnschrift SemiCondensed","Arial Narrow","Segoe UI",sans-serif', serif: 'Georgia,"Times New Roman",serif', mono: 'Consolas,"Cascadia Mono",monospace' };
export const SIZES = [[50, 30], [40, 30], [50, 50], [30, 20], [40, 20], [40, 12], [30, 15], [22, 14], [62, 29], [62, 100], [89, 36], [57, 32], [100, 50], [100, 150]];
export const FIELDS = [['model', K('Model')], ['serial', K('Serial number')], ['capacity', K('Capacity')], ['health', K('Health in percent')], ['status', K('Condition')], ['hours', K('Hours powered on')], ['days', K('Days powered on')], ['written', K('Data written')], ['bad_sectors', K('Bad sectors')], ['temperature', K('Temperature')], ['type', K('Type')], ['connection', K('Connection')], ['firmware', K('Firmware')], ['cycles', K('Power cycles')], ['date', K('Date')], ['time', K('Time')], ['company', K('Company')], ['note', K('Note when printing')]];

export function labelData(d, note = '') {
  const now = new Date(), dash = '–';
  const s = d || { model: 'Samsung SSD 870 EVO 1TB', serial: 'S6PTNM0T512345K', sizeBytes: 1000204886016, health: 96, status: 'good', powerOnHours: 11820, bytesWritten: 41e12, reallocatedSectors: 0, temperatureC: 34, mediaType: 'SSD', busType: 'USB', firmware: 'SVT02B6Q', powerCycles: 402 };
  const bad = s.reallocatedSectors == null && !s.nvme ? null : (s.reallocatedSectors || 0) + (s.pendingSectors || 0) + (s.uncorrectableSectors || 0) + (s.nvme?.mediaErrors || 0);
  return { _health: s.health, model: s.model || dash, serial: s.serial || dash, capacity: bytes(s.sizeBytes), health: s.health >= 0 ? pct(s.health) : '?', status: cls(s) === 'unk' ? t('Unknown') : verdict(s), hours: unit(s.powerOnHours, 'hour', true) ?? dash, days: hours(s.powerOnHours) ?? dash, written: bytes(s.bytesWritten) ?? dash, bad_sectors: num(bad) ?? dash, temperature: temp(s.temperatureC) ?? dash, type: s.mediaType || dash, connection: s.busType || dash, firmware: s.firmware || dash, cycles: num(s.powerCycles) ?? dash, date: date(now, { dateStyle: 'short' }), time: date(now, { timeStyle: 'short' }), company: S.settings.company || '', note };
}
export const subst = (s, data) => String(s ?? '').replace(/\{(\w+)\}/g, (m, k) => k in data && k[0] !== '_' ? data[k] : m);

const qrs = new Map(), imgs = new Map();
function qr(text) {
  if (!qrs.has(text)) { if (qrs.size > 200) qrs.clear(); const p = api('/api/qr?text=' + encodeURIComponent(text)); p.catch(() => qrs.delete(text)); qrs.set(text, p); }
  return qrs.get(text);
}
function image(src) {
  if (!imgs.has(src)) { if (imgs.size > 40) imgs.clear(); const i = new Image(); i.src = src; imgs.set(src, i.decode().then(() => i)); }
  return imgs.get(src);
}
export const logo = () => S.settings.logo || '/ui/logo.png';

// Code 128, sets B and C. Returns bar and space widths.
const C128 = '212222222122222221121223121322131222122213122312132212221213221312231212112232122132122231113222123122123221223211221132221231213212223112312131311222321122321221312212322112322211212123212321232121111323131123131321112313132113132311211313231113231311112133112331132131113123113321133121313121211331231131213113213311213131311123311321331121312113312311332111314111221411431111111224111422121124121421141122141221112214112412122114122411142112142211241211221114413111241112134111111242121142121241114212124112124211411212421112421211212141214121412121111143111341131141114113114311411113411311113141114131311141411131211412211214211232';
const pat = i => i === 106 ? '2331112' : C128.slice(i * 6, i * 6 + 6);
export function code128(s) {
  if (!s || /[^\x20-\x7e]/.test(s)) return null;
  const v = []; let set = '', i = 0;
  const digits = k => /^\d*/.exec(s.slice(k))[0].length;
  while (i < s.length) {
    const n = digits(i), c = n >= 2 && n % 2 === 0 && (set === 'C' || n >= 4 || n === s.length);
    if (c || (set === 'C' && n >= 2)) { if (set !== 'C') { v.push(set ? 99 : 105); set = 'C'; } v.push(+s.substr(i, 2)); i += 2; }
    else { if (set !== 'B') { v.push(set ? 100 : 104); set = 'B'; } v.push(s.charCodeAt(i++) - 32); }
  }
  v.push(v.reduce((a, x, k) => a + x * Math.max(1, k), 0) % 103, 106);
  return v.map(pat).join('');
}

const paint = {
  text(c, e, w, h, k, data) {
    const raw = subst(e.text, data), lines0 = raw.split('\n');
    let px = Math.max(3, (e.size || 9) * MM_PT * k), lines;
    const font = () => { c.font = `${e.italic ? 'italic ' : ''}${e.bold ? 700 : 400} ${px}px ${FONTS[e.font] || FONTS.sans}`; };
    const layout = () => {
      font();
      if (!e.wrap) return lines0;
      const out = [];
      for (const l of lines0) {
        let cur = '';
        for (const part of l.split(/(\s+)/)) {
          if (c.measureText(cur + part).width <= w || !cur.trim()) {
            if (c.measureText(cur + part).width <= w) { cur += part; continue; }
            for (const ch of part) { if (cur && c.measureText(cur + ch).width > w) { out.push(cur); cur = ''; } cur += ch; }
          } else { out.push(cur.trimEnd()); cur = part.trimStart(); }
        }
        out.push(cur.trimEnd());
      }
      return out;
    };
    for (let i = 0; i < 60; i++) {
      lines = layout();
      if (e.fit === false || px <= 4) break;
      const wide = Math.max(...lines.map(l => c.measureText(l).width)), tall = lines.length * px * 1.18;
      if (wide <= w * 1.002 && tall <= h * 1.12) break;
      px *= Math.max(.5, Math.min(.97, e.wrap ? .95 : Math.min(w / wide, h * 1.1 / tall)));
    }
    if (e.invert) { c.fillRect(0, 0, w, h); c.fillStyle = '#fff'; }
    c.beginPath(); c.rect(-k * .3, -k * .3, w + k * .6, h + k * .6); c.clip();
    c.textBaseline = 'alphabetic'; c.textAlign = e.align || 'left';
    const lh = px * 1.18, total = lh * lines.length, y0 = e.valign === 'top' ? 0 : e.valign === 'bottom' ? h - total : (h - total) / 2;
    const x = e.align === 'center' ? w / 2 : e.align === 'right' ? w - (e.invert ? k * .6 : 0) : e.invert ? k * .6 : 0;
    lines.forEach((l, i) => { c.direction = /[\u0590-\u08ff]/.test(l) ? 'rtl' : 'ltr'; c.fillText(l, x, y0 + lh * i + px * .93); });
  },
  line(c, e, w, h) { c.fillRect(0, 0, Math.max(1, Math.round(w)), Math.max(1, Math.round(h))); },
  rect(c, e, w, h, k) {
    const b = Math.max(1, (e.thickness ?? .3) * k), r = Math.min((e.radius || 0) * k, w / 2, h / 2);
    c.beginPath();
    if (e.filled) { c.roundRect(0, 0, w, h, r); c.fill(); } else { c.lineWidth = b; c.roundRect(b / 2, b / 2, w - b, h - b, Math.max(0, r - b / 2)); c.stroke(); }
  },
  async qr(c, e, w, h, k, data) {
    const q = await qr(subst(e.text, data) || ' '), side = Math.min(w, h), m = side / q.size >= 1 ? Math.floor(side / q.size) : side / q.size, ox = Math.round((w - m * q.size) / 2), oy = Math.round((h - m * q.size) / 2);
    q.rows.forEach((r, y) => { for (let x = 0; x < r.length; x++) if (r[x] === '1') c.fillRect(ox + x * m, oy + y * m, m, m); });
  },
  barcode(c, e, w, h, k, data) {
    const s = subst(e.text, data), p = code128(s);
    if (!p) { c.font = `${Math.min(h * .4, 3 * k)}px ${FONTS.sans}`; c.textBaseline = 'middle'; c.fillText(t('Only plain letters and digits'), 0, h / 2, w); return; }
    const n = [...p].reduce((a, x) => a + +x, 0), m = w / n >= 1 ? Math.floor(w / n) : w / n, th = e.showText === false ? 0 : Math.min(h * .32, 3.2 * k);
    let x = Math.round((w - m * n) / 2);
    [...p].forEach((d, i) => { if (i % 2 === 0) c.fillRect(x, 0, m * d, h - th); x += m * d; });
    if (th) { c.font = `${th * .86}px ${FONTS.sans}`; c.textAlign = 'center'; c.textBaseline = 'alphabetic'; c.fillText(s, w / 2, h - th * .14, w); }
  },
  async image(c, e, w, h) {
    const im = await image(e.src === '{logo}' ? logo() : e.src), f = Math.min(w / im.width, h / im.height), iw = Math.max(1, Math.round(im.width * f)), ih = Math.max(1, Math.round(im.height * f));
    const o = new OffscreenCanvas(iw, ih), g = o.getContext('2d', { willReadFrequently: true });
    g.fillStyle = '#fff'; g.fillRect(0, 0, iw, ih); g.imageSmoothingQuality = 'high'; g.drawImage(im, 0, 0, iw, ih);
    const px = g.getImageData(0, 0, iw, ih), a = px.data, lim = e.threshold ?? 160, L = new Float32Array(iw * ih);
    for (let i = 0; i < L.length; i++) L[i] = .299 * a[i * 4] + .587 * a[i * 4 + 1] + .114 * a[i * 4 + 2];
    for (let y = 0, i = 0; y < ih; y++) for (let x = 0; x < iw; x++, i++) {
      const v = L[i] < lim ? 0 : 255;
      if (e.dither) { const q = (L[i] - v) / 16; if (x + 1 < iw) L[i + 1] += q * 7; if (y + 1 < ih) { if (x) L[i + iw - 1] += q * 3; L[i + iw] += q * 5; if (x + 1 < iw) L[i + iw + 1] += q; } }
      a[i * 4] = a[i * 4 + 1] = a[i * 4 + 2] = 0; a[i * 4 + 3] = v ? 0 : 255;
    }
    g.putImageData(px, 0, 0);
    c.drawImage(o, Math.round((w - iw) / 2), Math.round((h - ih) / 2));
  },
  gauge(c, e, w, h, k, data) {
    const b = Math.max(1, Math.round(.25 * k)), v = Math.max(0, Math.min(100, data._health ?? 0)) / 100;
    c.lineWidth = b; c.strokeRect(b / 2, b / 2, w - b, h - b);
    c.fillRect(2 * b, 2 * b, Math.max(0, (w - 4 * b) * v), Math.max(0, h - 4 * b));
  },
};

// draw renders into a fresh bitmap and shows it only if no newer draw was started.
const seq = new WeakMap();
export async function draw(canvas, tpl, data, dpi) {
  const n = (seq.get(canvas) || 0) + 1; seq.set(canvas, n);
  const k = dpi / 25.4, W = Math.max(1, Math.round(tpl.widthMm * k)), H = Math.max(1, Math.round(tpl.heightMm * k));
  const o = new OffscreenCanvas(W, H), c = o.getContext('2d', { willReadFrequently: true }), errors = [];
  c.fillStyle = '#fff'; c.fillRect(0, 0, W, H);
  for (const e of tpl.elements || []) {
    const turn = (e.rotation || 0) % 180 !== 0, w = Math.round(e.w * k), h = Math.max(1, Math.round(e.h * k));
    c.save(); c.fillStyle = c.strokeStyle = '#000';
    c.translate(Math.round(e.x * k), Math.round(e.y * k));
    if (e.rotation) { c.translate(w / 2, h / 2); c.rotate(e.rotation * Math.PI / 180); c.translate(-(turn ? h : w) / 2, -(turn ? w : h) / 2); }
    try { await paint[e.type]?.(c, e, turn ? h : w, turn ? w : h, k, data); } catch (x) { errors.push(x.message || String(x)); }
    c.restore();
  }
  if (seq.get(canvas) !== n) return errors;
  canvas.width = W; canvas.height = H;
  canvas.getContext('2d', { willReadFrequently: true }).drawImage(o, 0, 0);
  return errors;
}
// mono turns the picture into the pure black and white the printer gets.
export function mono(canvas) {
  const c = canvas.getContext('2d', { willReadFrequently: true }), p = c.getImageData(0, 0, canvas.width, canvas.height), a = p.data;
  for (let i = 0; i < a.length; i += 4) { const v = .299 * a[i] + .587 * a[i + 1] + .114 * a[i + 2] < 150 ? 0 : 255; a[i] = a[i + 1] = a[i + 2] = v; a[i + 3] = 255; }
  c.putImageData(p, 0, 0);
}

const T = (text, x, y, w, h, size, o = {}) => ({ type: 'text', text, x, y, w, h, size, ...o });
export function starters() {
  const code = '{model}\nS/N {serial}\n{capacity}\n{health} {status}\n{date}';
  return [
    { name: t('Disk health'), widthMm: 50, heightMm: 30, elements: [
      { type: 'image', src: '{logo}', x: 1.4, y: 1.4, w: 11.5, h: 6.6 }, T(t('Disk health'), 14.5, .7, 34, 4.8, 11.5, { bold: true }), T('{date} {time}', 14.5, 5.7, 34, 2.9, 7),
      { type: 'line', x: 1.4, y: 9, w: 47.2, h: .3 }, T('{model}', 1.4, 10, 30.5, 3.4, 8, { bold: true }), T('S/N {serial}', 1.4, 13.4, 30.5, 3.2, 7.5), T('{capacity}, {type}', 1.4, 16.5, 30.5, 3.2, 7.5), T('{hours}', 1.4, 19.6, 30.5, 3.2, 7.5),
      { type: 'qr', text: code, x: 33, y: 10, w: 16, h: 16 }, T('{health}', 1.4, 23.2, 13, 6, 18, { bold: true }), T('{status}', 14.8, 23.4, 17.2, 5.6, 12, { bold: true, align: 'right' })] },
    { name: t('Large condition'), widthMm: 50, heightMm: 30, elements: [T('{status}', 1.5, 1.5, 47, 9, 24, { bold: true, invert: true, align: 'center' }), T('{capacity}', 1.5, 11.5, 27, 8, 20, { bold: true }), T('{health}', 29, 11.5, 19.5, 8, 20, { bold: true, align: 'right' }), { type: 'gauge', x: 1.5, y: 20.2, w: 47, h: 2.2 }, T('{model}', 1.5, 23, 47, 3, 7.5), T('{serial}', 1.5, 25.9, 47, 3, 7.5, { font: 'mono' })] },
    { name: t('Serial number barcode'), widthMm: 50, heightMm: 30, elements: [T('{model}', 1.5, 1.5, 47, 4.5, 10, { bold: true }), T('{capacity}', 1.5, 6, 22, 3.8, 9), T('{health} {status}', 23.5, 6, 25, 3.8, 9, { align: 'right' }), { type: 'barcode', text: '{serial}', x: 1.5, y: 11, w: 47, h: 17.5 }] },
    { name: t('Small cable or tray label'), widthMm: 40, heightMm: 12, elements: [{ type: 'qr', text: '{serial}', x: 1, y: 1, w: 10, h: 10 }, T('{capacity} {health}', 12.5, .8, 26.5, 4.2, 10, { bold: true }), T('{serial}', 12.5, 4.9, 26.5, 3.2, 7.5, { font: 'mono' }), T('{date}', 12.5, 8, 26.5, 3.2, 7)] },
    { name: t('Address label printers'), widthMm: 62, heightMm: 29, elements: [T('{capacity}', 2, 1.6, 27, 8, 20, { bold: true }), T('{status}', 29, 1.6, 31, 8, 15, { bold: true, align: 'right' }), { type: 'line', x: 2, y: 10.4, w: 58, h: .35 }, T('{model}\nS/N {serial}\n{hours}, {health}', 2, 11.6, 38, 12, 9, { valign: 'top' }), T('{company} {date}', 2, 24.4, 38, 3.2, 7), { type: 'qr', text: code, x: 43, y: 11.4, w: 17, h: 17 }] },
    { name: t('Empty label'), widthMm: 50, heightMm: 30, elements: [] },
  ];
}
export async function templates(force) {
  if (!S.templates || force) S.templates = await api('/api/templates') || [];
  return S.templates;
}
