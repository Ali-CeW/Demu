// Installation images: what is on this computer and what can be downloaded.
import { $, $$, html, raw, icon, api, toast, bar, update, open, close, put } from './ui.js';
import { t, tb, K, bytes, pct, speed, span } from './i18n.js';
import { S, pref, setPref } from './store.js';
import { jobCard } from './disks.js';
import { poll } from './main.js';
import { sorted, describe, match, newFilter, filterBar, bindFilter, groupName } from './images.js';
import { helpButton, levels, levelButton } from './help.js';

export async function refreshLibrary() { S.library = await api('/ops/iso'); return S.library; }
export async function addIso() { const im = await api('/ops/iso/add', {}); return im?.path ? im : null; }
export async function choices() { return S.choices ||= await api('/ops/choices'); }

const filter = newFilter();
let root, timer = 0, error = '', sure = false;
export function mount(el) {
  root = el;
  el.innerHTML = '<div class="page"><div class="in"><div id="sys"></div><div id="sysf"></div><div id="sysl"></div></div></div>';
  $('#sys').onclick = $('#sysl').onclick = click;
  put($('#sysf'), filterBar(filter)); bindFilter($('#sysf'), filter, draw);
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
  const L = S.library, C = S.catalog, j = S.jobs.find(x => x.key === 'iso');
  const have = L && sorted(L.list), mine = have?.filter(i => match(filter, i)), offer = C && sorted(C).filter(i => match(filter, i)), on = filter.q || filter.type || filter.clean;
  const grouped = (list, row) => { let g = ''; return html`<ul class="rows">${list.map(i => html`${i.type !== g && html`<li class="grp">${groupName(g = i.type)}</li>`}${row(i)}`)}</ul>`; };
  const none = filter.clean === 'debloat' ? t('No debloated image here. Make one from a Windows image with "Make a clean ISO". Any normal image can also be debloated while it is installed.') : t('No system matches the search.');
  update(el, html`<div class="head"><div><h1>${t('Systems')}</h1><p>${t('Installation images that can be put on a disk without any questions on the screen: Windows, Proxmox, Debian, Ubuntu and the Red Hat family.')}</p></div><button class="btn" data-do="add" data-id="add">${icon('plus')}${t('Add ISO file')}</button>${helpButton('systems')}</div>
  ${j && jobCard(j, sure)}`);
  update($('#sysl'), html`
  <section class="sec"><h2>${t('On this computer')}</h2><div class="card">${!L ? html`<div class="pad">${bar(-1)}</div>` : mine.length ? grouped(mine, i => html`<li>${icon('system')}<div class="grow"><b>${i.title}</b><small><bdi>${i.path}</bdi></small></div><span class="soft num">${bytes(i.size)}</span>${i.kind === 'windows' && !i.clean ? html`<button class="btn sm" data-do="clean" data-id="${i.path}" ${j?.state === 'running' ? raw('disabled') : ''}>${icon('clean')}${t('Make a clean ISO')}</button>` : ''}</li>`) : on && L.list.length ? html`<div class="blank">${icon('search')}${none}</div>` : html`<div class="blank">${icon('system')}${t('No images yet. Download one below or add your own ISO file.')}</div>`}</div></section>
  <section class="sec"><h2>${t('Download')}</h2><div class="card">${L && html`<div class="row">${icon('folder')}<div class="grow"><b>${t('Download folder')}</b><small><bdi>${L.dir}</bdi></small></div><button class="btn sm" data-do="dir" data-id="dir">${t('Change')}</button></div>`}
    ${error ? html`<div class="blank">${icon('warn')}${error}<br><button class="btn" data-do="again" data-id="again">${t('Try again')}</button></div>` : !C ? html`<div class="pad">${bar(-1)}</div>` : !offer.length ? html`<div class="blank">${icon('search')}${t('No system matches the search.')}</div>` : grouped(offer, c => {
      const d = L?.downloads[c.id], got = L?.list.some(i => i.path.endsWith('\\' + fileOf(c)) || i.path.endsWith('\\' + c.file));
      return html`<li><div class="grow"><b>${c.title}</b>${d?.running && !d.waiting ? [bar(d.total ? (d.done < d.total ? d.done : d.checked) * 100 / d.total : -1), numbers(d)] : ''}${d?.error && html`<small class="err">${tb(d.error)}</small>`}</div><span class="soft num">${d?.running ? d.waiting ? t('Waiting its turn') : d.total && d.done >= d.total ? `${t('Checking the file…')} ${pct(Math.min(99, Math.floor(d.checked * 100 / d.total)))}` : d.total ? pct(Math.floor(d.done * 100 / d.total)) : '' : c.size ? bytes(c.size) : ''}</span>${d?.running ? html`<button class="btn sm" data-do="stop" data-id="${c.id}">${t('Stop')}</button>` : got ? html`<span class="good" style="color:var(--c);display:flex;gap:6px">${icon('check')}${t('Downloaded')}</span>` : html`<button class="btn sm" data-do="get" data-id="${c.id}" aria-label="${t('Download {0}', c.title)}">${t('Download')}</button>`}</li>`;
    })}</div></section>`);
}

async function click(e) {
  const b = e.target.closest('[data-do]'), a = b?.dataset.do; if (!a) return;
  b.disabled = true;
  try {
    if (a === 'add') { const im = await addIso(); if (im) toast(t('{0} added.', describe(im).title)); }
    else if (a === 'dir') await api('/ops/iso/dir', {});
    else if (a === 'clean') cleanISO(b.dataset.id);
    else if (a === 'dismiss') { await api('/ops/cancel', { key: 'iso' }); S.jobs = S.jobs.filter(j => j.key !== 'iso'); }
    else if (a === 'keep') sure = false;
    else if (a === 'cancel') { if (sure) await api('/ops/cancel', { key: 'iso' }); sure = !sure; }
    else if (a === 'again') await fetchCatalog();
    else await api(a === 'get' ? '/ops/iso/download' : '/ops/iso/stop', { id: b.dataset.id });
  } catch (x) { toast(x.message, true); }
  b.disabled = false; draw(); tick();
}

// Makes ISO files with less in them. The original ISO stays as it is.
async function cleanISO(path) {
  const had = pref('clean-iso') || [1, 2, 3, 4];
  const dlg = open(html`<form><div class="dh"><h2>${t('Make a clean ISO')}</h2><p>${t('New ISO files are made from this one. Windows Setup asks for the disk, the user name and the password; no disk is erased by itself.')}</p></div><div class="db">
    <label class="field"><span>${t('Edition')}</span><select name="edition" required><option value="">${t('Reading the image…')}</option></select></label>
    <fieldset style="margin-top:20px"><legend>${t('What should be removed?')}</legend><div class="pick all" id="lvs"></div></fieldset>
    <label class="check" style="margin-top:16px"><input type="checkbox" name="rdp" checked><span>${t('Turn on Remote Desktop')} <bdi>(RDP)</bdi></span></label>
    <p class="hint" style="margin-top:12px">${t('One ISO file is made for every level. This takes 10 to 30 minutes per file.')}</p></div>
    <div class="df"><span class="err" role="alert"></span><button class="btn" type="button" data-close>${t('Cancel')}</button><button class="btn main" disabled>${t('Make ISO files')}</button></div></form>`, true);
  const form = $('form', dlg), ed = form.elements.edition, go = $('.main', form), fail = x => { $('.df .err', dlg).textContent = x; };
  const draw = (system, on) => put($('#lvs', form), html`${levels(system).map(([n, name, text]) => html`<label><input type="checkbox" name="level" value="${n}" ${on.includes(n) ? raw('checked') : ''}><span><b>${t(name)}</b><small>${t(text)}</small></span>${n ? levelButton(system, n) : ''}</label>`)}`);
  const picked = () => $$('[name=level]:checked', form).map(x => +x.value);
  draw('windows', had);
  form.onsubmit = async e => {
    e.preventDefault();
    const list = picked();
    if (!list.length) return fail(t('Choose at least one.'));
    go.disabled = true; setPref('clean-iso', list);
    // Only plain letters, because some boot menus show nothing else.
    const names = Object.fromEntries(levels('windows').map(([n, name]) => [n, t(name).normalize('NFD').replace(/[\u0300-\u036f]/g, '').replaceAll('ı', 'i')]));
    try { await api('/ops/iso/build', { iso: path, edition: +ed.value, levels: list, names, rdp: form.elements.rdp.checked }); close(); sure = false; await poll(); draw(); } catch (x) { fail(x.message); go.disabled = false; }
  };
  try {
    const l = await api('/ops/editions?path=' + encodeURIComponent(path));
    if (!ed.isConnected) return;
    put(ed, html`${l.map(e => html`<option value="${e.index}">${e.name}${e.core ? ` (${t('no desktop, command line only')})` : ''}</option>`)}`);
    ed.value = (l.find(e => e.edition === 'Professional') || l.find(e => e.server && !e.core) || l[0])?.index; go.disabled = false;
    (ed.onchange = () => draw(l.find(e => e.index === +ed.value)?.server ? 'server' : 'windows', picked()))();
  } catch (x) { fail(x.message); }
}
