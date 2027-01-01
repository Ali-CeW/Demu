// Sorting, naming and filtering of installation images. Used by the Systems page
// and by the window that installs a system.
import { $, $$, html, icon } from './ui.js';
import { t, tb, K } from './i18n.js';
import { levels } from './help.js';

const GROUPS = [['windows', 'Windows'], ['server', 'Windows Server'], ['linux', 'Linux'], ['pve', K('Virtualization')]];
export const groupName = g => tb(GROUPS.find(x => x[0] === g)[1]);

// A debloated image says so in its file name: Windows_10_Pro_22H2_TR_Debloat_4_Max.iso
const CLEAN = /^(.*?)[\s_-]+Debloat(?:ed)?(?:[\s_-]+(\d))?(?:[\s_-]+(.+))?$/i;

// describe adds title, type (the group) and clean to an image of this computer or of the mirror.
export function describe(x) {
  const file = (x.path || x.file).split(/[\\/]/).pop().replace(/\.iso$/i, ''), m = CLEAN.exec(file);
  const windows = x.kind === 'windows' || /^Windows/.test(x.group || ''), known = m?.[2] && levels('windows')[+m[2]];
  const word = s => s.replace(/[\s_]+/g, ' ').replace(/^Windows(?=[\dS])/, 'Windows ').trim();
  let title = windows && !(x.group || '').includes('Server') ? word((m ? m[1] : file).replace(/[\s_-]+Normal$/i, '')) : x.name;
  if (m) title = `${title} - Debloat ${known ? t(known[1]) : word(m[3] || '')}`.trim();
  const type = windows ? /server/i.test(file + x.name) ? 'server' : 'windows' : x.kind === 'pve' || x.group === 'Virtualization' ? 'pve' : 'linux';
  return { ...x, title, type, clean: !!m, order: GROUPS.findIndex(g => g[0] === type) + (m ? '1' : '0') + (m ? m[1] + (m[2] || '') : title).toLowerCase() };
}
export const sorted = l => l.map(describe).sort((a, b) => a.order.localeCompare(b.order, undefined, { numeric: true }));

export const newFilter = () => ({ q: '', type: '', clean: '' });
const plain = s => s.toLowerCase().replaceAll('ı', 'i').normalize('NFD').replace(/[\u0300-\u036f]/g, '');
export const match = (f, i) => (!f.type || f.type === i.type) && (!f.clean || (f.clean === 'debloat') === i.clean)
  && plain(f.q).split(/\s+/).every(w => plain(`${i.title} ${i.path || i.file} ${groupName(i.type)} ${i.clean ? 'debloat' : 'normal ' + t('Normal')}`).includes(w));

const seg = (name, label, list, on) => html`<div class="seg" role="group" aria-label="${label}">${list.map(([v, n]) => html`<button type="button" data-f="${name}" data-v="${v}" aria-pressed="${v === on}">${n}</button>`)}</div>`;
export const filterBar = f => html`<div class="filter"><div class="search">${icon('search')}<input type="search" placeholder="${t('Search systems')}" aria-label="${t('Search systems')}" value="${f.q}"></div>
  ${seg('type', t('Systems'), [['', t('All')], ...GROUPS.map(([v, n]) => [v, tb(n)])], f.type)}${seg('clean', 'Normal / Debloat', [['', t('All')], ['normal', t('Normal')], ['debloat', 'Debloat']], f.clean)}</div>`;
export function bindFilter(el, f, changed) {
  $('.filter input', el).oninput = e => { f.q = e.target.value.trim(); changed(); };
  for (const b of $$('[data-f]', el)) b.onclick = () => {
    f[b.dataset.f] = b.dataset.v;
    for (const x of $$(`[data-f=${b.dataset.f}]`, el)) x.setAttribute('aria-pressed', x === b);
    changed();
  };
}
