// Small DOM helpers shared by every screen. html`` escapes every value unless it
// is itself the result of html`` or raw().
import { t, tb } from './i18n.js';

export const $ = (s, r = document) => r.querySelector(s);
export const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const esc = s => String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
class Raw { constructor(s) { this.s = s; } toString() { return this.s; } }
export const raw = s => new Raw(s);
const one = v => v == null || v === false || v === true ? '' : v instanceof Raw ? v.s : Array.isArray(v) ? v.map(one).join('') : esc(v);
// Inside an attribute, true and false are written out (aria-pressed="false").
export const html = (p, ...v) => new Raw(p.reduce((a, x, i) => a + (typeof v[i - 1] === 'boolean' && p[i - 1].endsWith('="') ? v[i - 1] : one(v[i - 1])) + x));
export const put = (el, h) => { el.innerHTML = String(h); return el; };

const P = {
  disk: '<rect x="3" y="4" width="18" height="16" rx="2.5"/><circle cx="10.5" cy="12" r="4.5"/><circle cx="10.5" cy="12" r="1"/><path d="M18 16.5v.01M18 7.5v3"/>',
  ssd: '<rect x="4" y="3.5" width="16" height="17" rx="2.5"/><path d="M8 7.5h8v5H8zM8 16.5h.01M11 16.5h.01M14 16.5h2"/>',
  nvme: '<path d="M3 8h15.5A2.5 2.5 0 0 1 21 10.5V11a1 1 0 0 0 0 2v.5a2.5 2.5 0 0 1-2.5 2.5H3zM3 11h-.5M3 13h-.5M6.5 10.5h4v3h-4zM13.5 10.5h3v3h-3z"/>',
  slot: '<rect x="3" y="5" width="18" height="14" rx="2.5" stroke-dasharray="3 2.6"/>',
  system: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="2.5"/><path d="M12 3.5a8.5 8.5 0 0 1 6 2.5"/>',
  label: '<path d="M3.5 12.2V5.5a2 2 0 0 1 2-2h6.7a2 2 0 0 1 1.4.6l6.3 6.3a2 2 0 0 1 0 2.8l-6.7 6.7a2 2 0 0 1-2.8 0l-6.3-6.3a2 2 0 0 1-.6-1.4z"/><circle cx="8" cy="8" r="1.2"/>',
  printer: '<path d="M7 8.5V3.5h10v5M7 17H5a2 2 0 0 1-2-2v-4.5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2V15a2 2 0 0 1-2 2h-2"/><path d="M7 14h10v6.5H7zM17 11.5h.01"/>',
  settings: '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>',
  refresh: '<path d="M20 11.5a8 8 0 1 0-2.3 6M20 5v6.5h-6.5"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="m20 20-4.3-4.3"/>',
  copy: '<rect x="8.5" y="8.5" width="11" height="11" rx="2"/><path d="M5.5 15.5a1 1 0 0 1-1-1V6a1.5 1.5 0 0 1 1.5-1.5h8.5a1 1 0 0 1 1 1"/>',
  check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
  warn: '<path d="M12 4 3 19.5h18zM12 10v4.5M12 17v.01"/>',
  install: '<path d="M12 3.5v10.5m-4-4 4 4 4-4M4.5 16v2.5a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V16"/>',
  format: '<rect x="3.5" y="5" width="17" height="14" rx="2"/><path d="M3.5 9.5h17M8 14.3h8M12 9.5"/>',
  zero: '<path d="M7 20.5h13M5.3 15.7l9-9a2 2 0 0 1 2.8 0l3.2 3.2a2 2 0 0 1 0 2.8l-7.7 7.8H9.7l-4.4-4.4a.3.3 0 0 1 0-.4zM9.8 11.2l6 6"/>',
  eject: '<path d="M12 5.2 5 14h14zM5 18.5h14"/>',
  clean: '<path d="M4 7h16M9.5 7V4.5h5V7M6 7l1 12.5a1.5 1.5 0 0 0 1.5 1.3h7a1.5 1.5 0 0 0 1.5-1.3L18 7M10 11v5.5M14 11v5.5"/>',
  lock: '<rect x="5" y="10.5" width="14" height="10" rx="2"/><path d="M8 10.5V8a4 4 0 0 1 8 0v2.5"/>',
  hide: '<path d="M4 4l16 16M9.9 5.4A9.6 9.6 0 0 1 12 5.2c6 0 9 6.8 9 6.8a15 15 0 0 1-2.6 3.5M6.2 7.3A14.6 14.6 0 0 0 3 12s3 6.8 9 6.8a9 9 0 0 0 4-.9M10 10.2a2.7 2.7 0 0 0 3.8 3.8"/>',
  show: '<path d="M3 12s3-6.8 9-6.8S21 12 21 12s-3 6.8-9 6.8S3 12 3 12z"/><circle cx="12" cy="12" r="2.7"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  folder: '<path d="M3.5 18V6.5a1.5 1.5 0 0 1 1.5-1.5h4.5l2 2.5H19a1.5 1.5 0 0 1 1.5 1.5v9a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 18z"/>',
  text: '<path d="M5 7V5h14v2M12 5v14M9.5 19h5"/>',
  qr: '<path d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h2.5v2.5H14zM20 14v.01M17.5 17.5H20V20M14 20v.01"/>',
  barcode: '<path d="M4 5v14M7 5v14M10.5 5v14M13 5v14M17 5v14M20 5v14"/>',
  line: '<path d="M4 12h16"/>',
  rect: '<rect x="4" y="6" width="16" height="12" rx="1.5"/>',
  image: '<rect x="3.5" y="5" width="17" height="14" rx="2"/><circle cx="9" cy="10" r="1.5"/><path d="m4 17 5-4 3.5 2.5L16 12l4.5 4"/>',
  gauge: '<rect x="3.5" y="9" width="17" height="6" rx="1"/><path d="M4 12h9" stroke-width="5"/>',
  undo: '<path d="M8 5 4 9l4 4M4 9h10a5.5 5.5 0 0 1 0 11h-3"/>',
  redo: '<path d="m16 5 4 4-4 4M20 9H10a5.5 5.5 0 0 0 0 11h3"/>',
  front: '<rect x="8" y="8" width="12" height="12" rx="1.5" fill="currentColor"/><path d="M5 16H4V5.5A1.5 1.5 0 0 1 5.5 4H16v1"/>',
  back: '<rect x="4" y="4" width="12" height="12" rx="1.5"/><path d="M19 8h1v10.5a1.5 1.5 0 0 1-1.5 1.5H8v-1" /><path d="M8 8h4v4H8z" fill="currentColor"/>',
  bluetooth: '<path d="m7 7.5 10 9L12 21V3l5 4.5-10 9"/>',
  network: '<path d="M9 4h6v5H9zM4 15h6v5H4zM14 15h6v5h-6zM12 9v3M7 15v-3h10v3"/>',
  help: '<circle cx="12" cy="12" r="8.5"/><path d="M9.6 9.6a2.5 2.5 0 1 1 3.6 2.3c-.8.4-1.2.9-1.2 1.8M12 16.4v.01"/>',
  usb: '<path d="M8 10V4h8v6M6.5 10h11v5a5 5 0 0 1-5 5h-1a5 5 0 0 1-5-5zM10.5 7v.01M13.5 7v.01"/>',
  battery: '<rect x="3" y="8" width="16" height="8.5" rx="2"/><path d="M21.5 11v2.5"/>',
  left: '<path d="M4 6h16M4 11h10M4 16h13"/>', center: '<path d="M4 6h16M7 11h10M5.5 16h13"/>', right: '<path d="M4 6h16M10 11h10M7 16h13"/>',
};
export const icon = (n, cls = '') => raw(`<svg class="ic ${cls}" viewBox="0 0 24 24" aria-hidden="true">${P[n] || ''}</svg>`);

export async function api(url, body) {
  let r;
  try { r = await fetch(url, body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {}); }
  catch { throw new Error(t('The program is not responding. Close it and open it again.')); }
  const j = await r.json().catch(() => null);
  if (!r.ok) throw new Error(tb(j?.error) || t('Something went wrong.'));
  return j;
}

export function toast(text, bad) {
  const e = document.createElement('div');
  e.className = 'toast' + (bad ? ' bad' : '');
  put(e, html`${icon(bad ? 'warn' : 'check')}<span>${text}</span>`);
  $('#toasts').append(e);
  setTimeout(() => e.remove(), bad ? 9000 : 4000);
}

export const bar = p => html`<div class="bar ${p < 0 ? 'busy' : ''}" role="progressbar" aria-valuemin="0" aria-valuemax="100" ${p < 0 ? '' : raw(`aria-valuenow="${Math.round(p)}"`)}><i style="width:${p < 0 ? 30 : Math.min(100, p)}%"></i></div>`;
export const note = (kind, h) => html`<div class="note ${kind}">${icon(kind === 'good' ? 'check' : 'warn')}<div>${h}</div></div>`;

// One dialog element is reused; open() replaces its content.
export function open(h, wide) {
  const d = $('#dlg');
  d.className = wide ? 'wide' : '';
  put(d, h);
  if (!d.open) d.showModal();
  return d;
}
export const close = () => $('#dlg').close();
document.addEventListener('click', e => { if (e.target.closest('[data-close]')) close(); });

// update() only touches the DOM when the markup changed, and keeps scroll, open
// details and focus, so that the two second poll never disturbs the user.
export function update(el, h) {
  const s = String(h);
  if (el.dataset.sig === s.length + ':' + hash(s)) return false;
  el.dataset.sig = s.length + ':' + hash(s);
  const opened = $$('details[open]', el).map(x => x.id), keep = $$('[data-keep]', el).map(x => [x.dataset.keep, x.scrollTop, x.scrollTop + x.clientHeight > x.scrollHeight - 20]);
  const f = el.contains(document.activeElement) ? document.activeElement.dataset.id : null, top = el.scrollTop;
  el.innerHTML = s;
  for (const id of opened) { const x = document.getElementById(id); if (x) x.open = true; }
  for (const x of $$('[data-keep]', el)) { const k = keep.find(v => v[0] === x.dataset.keep); x.scrollTop = !k || k[2] ? (x.dataset.keep === 'log' ? x.scrollHeight : 0) : k[1]; }
  el.scrollTop = top;
  if (f) $$('[data-id]', el).find(x => x.dataset.id === f)?.focus();
  return true;
}
function hash(s) { let h = 0; for (let i = 0; i < s.length; i++) h = Math.imul(h, 31) + s.charCodeAt(i) | 0; return h; }
