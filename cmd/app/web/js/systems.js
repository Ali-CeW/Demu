// Installation images: what is on this computer and what can be downloaded.
import { $, html, icon, api, toast, bar, update } from './ui.js';
import { t, tb, bytes, pct, speed, span } from './i18n.js';
import { S } from './store.js';

export async function refreshLibrary() { S.library = await api('/ops/iso'); return S.library; }
export async function addIso() { const im = await api('/ops/iso/add', {}); return im?.path ? im : null; }
export async function choices() { return S.choices ||= await api('/ops/choices'); }

let root, timer = 0, error = '';
export function mount(el) {
  root = el;
  el.innerHTML = '<div class="page"><div class="in" id="sys"></div></div>';
  $('#sys').onclick = click;
  draw(); tick();
  if (!S.catalog) fetchCatalog();
}
async function fetchCatalog() {
  error = '';
  try { S.catalog = await api('/ops/catalog'); } catch (e) { error = e.message; }
  draw();
}
async function tick() {
  clearTimeout(timer);
  if (!root?.isConnected || S.page !== 'systems') return;
  try { await refreshLibrary(); draw(); } catch {}
  timer = setTimeout(tick, Object.values(S.library?.downloads || {}).some(d => d.running) ? 1000 : 4000);
}
const numbers = d => html`<small class="stats"><span>${bytes(d.done < d.total ? d.done : d.checked)} / ${bytes(d.total)}</span>${d.done < d.total ? html`<span>${t('Download speed')}: ${speed(d.speed)}</span>` : ''}<span>${t('Write speed')}: ${speed(d.write)}</span>${d.left >= 0 ? html`<span>${t('{0} left', span(d.left))}</span>` : ''}</small>`;
const fileOf = c => c.id.includes('/windows-server/') ? c.name.replaceAll(' ', '_') + '_EVAL.iso' : c.file;

export function draw() {
  const el = $('#sys'); if (!el) return;
  const L = S.library, C = S.catalog;
  let group = '';
  update(el, html`<div class="head"><div><h1>${t('Systems')}</h1><p>${t('Installation images that can be put on a disk without any questions on the screen: Windows, Proxmox, Debian, Ubuntu and the Red Hat family.')}</p></div><button class="btn" data-do="add" data-id="add">${icon('plus')}${t('Add ISO file')}</button></div>
  <section class="sec"><h2>${t('On this computer')}</h2><div class="card">${!L ? html`<div class="pad">${bar(-1)}</div>` : L.list.length ? html`<ul class="rows">${L.list.map(i => html`<li>${icon('system')}<div class="grow"><b>${i.kind === 'windows' ? i.path.split(/[\\/]/).pop().replace(/\.iso$/i, '').replaceAll('_', ' ') : i.name}</b><small><bdi>${i.path}</bdi></small></div><span class="soft num">${bytes(i.size)}</span></li>`)}</ul>` : html`<div class="blank">${icon('system')}${t('No images yet. Download one below or add your own ISO file.')}</div>`}</div></section>
  <section class="sec"><h2>${t('Download')}</h2><div class="card">${L && html`<div class="row">${icon('folder')}<div class="grow"><b>${t('Download folder')}</b><small><bdi>${L.dir}</bdi></small></div><button class="btn sm" data-do="dir" data-id="dir">${t('Change')}</button></div>`}
    ${error ? html`<div class="blank">${icon('warn')}${error}<br><button class="btn" data-do="again" data-id="again">${t('Try again')}</button></div>` : !C ? html`<div class="pad">${bar(-1)}</div>` : html`<ul class="rows">${C.map(c => {
      const d = L?.downloads[c.id], have = L?.list.some(i => i.path.endsWith('\\' + fileOf(c)) || i.path.endsWith('\\' + c.file)), head = c.group !== group && (group = c.group);
      return html`${head && html`<li class="grp">${tb(head)}</li>`}<li><div class="grow"><b>${c.name}</b>${d?.running && !d.waiting ? [bar(d.total ? (d.done < d.total ? d.done : d.checked) * 100 / d.total : -1), numbers(d)] : ''}${d?.error && html`<small class="err">${tb(d.error)}</small>`}</div><span class="soft num">${d?.running ? d.waiting ? t('Waiting its turn') : d.total && d.done >= d.total ? `${t('Checking the file…')} ${pct(Math.min(99, Math.floor(d.checked * 100 / d.total)))}` : d.total ? pct(Math.floor(d.done * 100 / d.total)) : '' : c.size ? bytes(c.size) : ''}</span>${d?.running ? html`<button class="btn sm" data-do="stop" data-id="${c.id}">${t('Stop')}</button>` : have ? html`<span class="good" style="color:var(--c);display:flex;gap:6px">${icon('check')}${t('Downloaded')}</span>` : html`<button class="btn sm" data-do="get" data-id="${c.id}" aria-label="${t('Download {0}', c.name)}">${t('Download')}</button>`}</li>`;
    })}</ul>`}</div></section>`);
}

async function click(e) {
  const b = e.target.closest('[data-do]'), a = b?.dataset.do; if (!a) return;
  b.disabled = true;
  try {
    if (a === 'add') { const im = await addIso(); if (im) toast(t('{0} added.', im.name)); }
    else if (a === 'dir') await api('/ops/iso/dir', {});
    else if (a === 'again') await fetchCatalog();
    else await api(a === 'get' ? '/ops/iso/download' : '/ops/iso/stop', { id: b.dataset.id });
  } catch (x) { toast(x.message, true); }
  b.disabled = false; tick();
}
