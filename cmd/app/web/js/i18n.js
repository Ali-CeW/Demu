// Translation. Source strings are English; lang/<code>.json maps them to the
// chosen language. Messages from the program itself arrive in English and are
// matched against the same table, including templates such as "Disk {0} is locked".
export const LANGS = [['en', 'English'], ['ar', 'العربية'], ['bg', 'Български'], ['cs', 'Čeština'], ['da', 'Dansk'], ['de', 'Deutsch'], ['el', 'Ελληνικά'], ['es', 'Español'], ['fa', 'فارسی'], ['fi', 'Suomi'], ['fr', 'Français'], ['he', 'עברית'], ['hi', 'हिन्दी'], ['hu', 'Magyar'], ['id', 'Bahasa Indonesia'], ['it', 'Italiano'], ['ja', '日本語'], ['ko', '한국어'], ['nb', 'Norsk bokmål'], ['nl', 'Nederlands'], ['pl', 'Polski'], ['pt', 'Português'], ['ro', 'Română'], ['ru', 'Русский'], ['sk', 'Slovenčina'], ['sv', 'Svenska'], ['th', 'ไทย'], ['tr', 'Türkçe'], ['uk', 'Українська'], ['vi', 'Tiếng Việt'], ['zh-CN', '简体中文'], ['zh-TW', '繁體中文']];
const RTL = ['ar', 'fa', 'he'];
export let lang = 'en';
let table = {}, templates = [], cache = new Map();

const fill = (s, a) => s.replace(/\{(\d)\}/g, (_, i) => a[i] ?? '');
export const t = (s, ...a) => fill(table[s] || s, a);
export const K = s => s; // marks a string for translation that is passed to t() later

export function detect() {
  for (const l of navigator.languages || [navigator.language]) {
    const x = l.toLowerCase();
    if (x.startsWith('zh')) return /tw|hk|mo|hant/.test(x) ? 'zh-TW' : 'zh-CN';
    const b = x.split('-')[0], c = b === 'no' || b === 'nn' ? 'nb' : b;
    if (LANGS.some(y => y[0] === c)) return c;
  }
  return 'en';
}

export async function setLang(l) {
  if (!LANGS.some(x => x[0] === l)) l = detect();
  let tab = {};
  if (l !== 'en') { try { tab = await (await fetch(`/ui/lang/${l}.json`)).json(); } catch { l = 'en'; } }
  lang = l; table = tab; cache = new Map(); nums.clear();
  templates = Object.keys(tab).filter(k => /\{\d\}/.test(k) && /[A-Za-z]/.test(k.replace(/\{\d\}/g, '')))
    .sort((a, b) => b.length - a.length)
    .map(k => { const order = []; return { k, order, re: new RegExp('^' + k.split(/(\{\d\})/).map(p => /^\{\d\}$/.test(p) ? (order.push(+p[1]), k.replace(/\{\d\}|[^A-Za-z]/g, '').length > 2 ? '([\\s\\S]*?)' : '([\\d.,]+)') : p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('') + '$') }; });
  document.documentElement.lang = l;
  document.documentElement.dir = RTL.includes(l) ? 'rtl' : 'ltr';
}

export function tb(s) {
  if (!s) return '';
  s = String(s);
  if (lang === 'en') return s;
  if (table[s]) return table[s];
  if (cache.has(s)) return cache.get(s);
  if (s.includes('\n')) return s.split('\n').map(tb).join('\n');
  cache.set(s, s);
  let out = s;
  let m = null; // stays local, because the parts are translated with further calls
  const x = templates.find(x => (m = x.re.exec(s)));
  if (x) { const a = []; x.order.forEach((n, i) => { a[n] = tb(m[i + 1]); }); out = fill(table[x.k], a); }
  else { const i = s.indexOf(': '); if (i > 0) out = tb(s.slice(0, i)) + ': ' + tb(s.slice(i + 2)); }
  cache.set(s, out);
  return out;
}

const nums = new Map();
const nf = (o = {}) => { const k = JSON.stringify(o); if (!nums.has(k)) nums.set(k, new Intl.NumberFormat(lang, o)); return nums.get(k); };
// Sizes stay left to right in Arabic, Persian and Hebrew too.
export const size = (w, h) => `\u2066${num(w)} × ${num(h)} mm\u2069`;
export const num = v => v == null ? null : nf().format(v);
export const pct = v => v == null ? null : nf({ style: 'percent', maximumFractionDigits: 0 }).format(v / 100);
export const unit = (v, u, long) => v == null ? null : nf({ style: 'unit', unit: u, unitDisplay: long ? 'long' : 'short', maximumFractionDigits: 1 }).format(v);
export const speed = n => unit(n / 1e6, 'megabyte-per-second');
export const span = s => s < 60 ? unit(Math.max(0, Math.round(s)), 'second') : s < 3570 ? unit(Math.round(s / 60), 'minute') : unit(Math.floor(s / 3600), 'hour') + ' ' + unit(Math.floor(s % 3600 / 60), 'minute');
export function bytes(n) {
  if (n == null) return null;
  const u = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte', 'petabyte'];
  let i = 0;
  while (n >= 999.5 && i < 5) { n /= 1000; i++; }
  return nf({ style: 'unit', unit: u[i], maximumFractionDigits: i >= 4 ? 2 : i === 3 && n < 100 ? 1 : 0 }).format(n);
}
export const hours = h => h == null ? null : h >= 48 ? unit(Math.floor(h / 24), 'day', true) : unit(h, 'hour', true);
export const temp = c => c == null ? null : unit(c, 'celsius');
export const date = (d, o) => new Date(d).toLocaleString(lang, o || { dateStyle: 'medium', timeStyle: 'short' });
