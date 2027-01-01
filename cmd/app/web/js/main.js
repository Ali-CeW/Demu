import { $, html, raw, icon, api, toast, update } from './ui.js';
import { t, tb, num, setLang } from './i18n.js';
import { S, isEmpty, onRender, render } from './store.js';
import * as disks from './disks.js';
import * as systems from './systems.js';
import * as designer from './designer.js';
import * as printers from './printers.js';
import * as settings from './settings.js';
import { printerLine, printerStatus } from './print.js';

const PAGES = { disks, systems, labels: designer, printer: printers, settings };
const rawCur = raw('aria-current="page"');
let timer = 0, beat = 0;

function nav() {
  const real = S.snap?.disks.filter(d => !isEmpty(d)).length, busy = S.jobs.filter(j => j.state === 'running' && j.key !== 'iso').length, dl = Object.values(S.library?.downloads || {}).filter(d => d.running).length + S.jobs.some(j => j.state === 'running' && j.key === 'iso');
  const a = (id, ic, text, count) => html`<a href="#${id}" data-page="${id}" data-id="${id}" title="${text}" ${S.page === id ? rawCur : ''}>${icon(ic)}<span>${text}</span>${count ? html`<em class="count" style="font-style:normal">${count}</em>` : ''}</a>`;
  const [name, state, dot] = printerLine();
  update($('#nav'), html`<div class="brand"><img src="/ui/icon.png" alt=""><div>Disk Sentinel<small>Olfe</small></div></div>
    ${a('disks', 'disk', t('Disks'), busy ? t('{0} running', num(busy)) : real ? num(real) : '')}${a('systems', 'system', t('Systems'), dl ? t('{0} running', num(dl)) : '')}${a('labels', 'label', t('Labels'))}<div class="gap"></div>
    <a class="prn" href="#printer" data-page="printer" data-id="printer" title="${name}, ${state}" ${S.page === 'printer' ? rawCur : ''}>${icon('printer')}<span style="flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis"><bdi>${name}</bdi><small>${state}</small></span><i class="dot ${dot}"></i></a>${a('settings', 'settings', t('Settings'))}`);
}

export function go(page) {
  if (!PAGES[page]) page = 'disks';
  S.page = page; history.replaceState(null, '', '#' + page);
  PAGES[page].mount($('#main')); nav();
}
export function rebuild() { document.title = 'Olfe Disk Sentinel'; $('#nav').dataset.sig = ''; go(S.page); render(); }
$('#nav').onclick = e => { const p = e.target.closest('[data-page]')?.dataset.page; if (p) { e.preventDefault(); go(p); } };
addEventListener('hashchange', () => { const p = location.hash.slice(1); if (p && p !== S.page) go(p); });
onRender(nav); onRender(() => { if (S.page === 'disks') disks.draw(); if (S.page === 'printer') printers.draw(); });

export async function poll() {
  clearTimeout(timer);
  try {
    const old = S.jobs; S.jobs = await api('/ops/jobs') || [];
    const ended = S.jobs.filter(j => j.state !== 'running' && old.find(o => o.key === j.key)?.state === 'running');
    for (const j of ended) { toast(`${tb(j.title)}: ${j.state === 'done' ? t('Finished.') : tb(j.message)}`, j.state !== 'done'); delete S.plans[j.key]; }
    const n = (await api('/ops/drives') || []).join(), changed = S.drives !== null && n !== S.drives; S.drives = n;
    if (beat++ % 3 === 0) S.printer = await api('/api/printer/status').catch(() => S.printer);
    render();
    if (changed) setTimeout(() => disks.load(true), 1500); else if (ended.length) disks.load(true);
  } catch {}
  timer = setTimeout(poll, S.jobs.some(j => j.state === 'running') ? 1000 : 2000);
}

try { S.settings = { ...S.settings, ...await api('/ops/settings') }; } catch {}
await setLang(S.settings.language);
settings.theme();
go(location.hash.slice(1) || 'disks');
disks.load(false).then(poll);
printerStatus();
setInterval(() => disks.load(false), 30000);
