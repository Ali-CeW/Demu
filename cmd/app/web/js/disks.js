// The disk list and everything about the selected disk.
import { $, $$, html, raw, icon, api, toast, bar, note, update, open, close } from './ui.js';
import { t, tb, K, num, pct, bytes, hours, temp, date, unit, speed, span } from './i18n.js';
import { S, disk, job, running, isEmpty, render } from './store.js';
import { openAction } from './actions.js';
import { openPrint } from './print.js';
import { helpButton } from './help.js';

const CLS = { good: 'good', warning: 'warn', critical: 'crit' };
export const cls = d => CLS[d.status] || 'unk';
export const VERDICT = {
  good: [K('Healthy'), K('No problems found. Ready to use.')],
  warn: [K('Worn'), K('Works, but shows signs of wear or errors. Do not keep important data on it.')],
  crit: [K('Replace'), K('This disk may be failing. Do not use it.')],
  unk: [K('Health not readable'), K('The disk or its enclosure gives no health information. That does not mean the disk is broken.')],
};
export const verdict = d => t(VERDICT[cls(d)][0]);
const pic = d => isEmpty(d) ? 'slot' : d.mediaType === 'NVMe' || d.busType === 'NVMe' ? 'nvme' : d.mediaType === 'SSD' ? 'ssd' : 'disk';
const name = d => d.model || t('Unnamed disk');

let busy = false;
export async function load(force) {
  if (busy) return;
  busy = true;
  if (force) render();
  try {
    const known = S.snap && new Set(S.snap.disks.map(d => d.key));
    const s = await api(`/api/disks?all=${S.showHidden ? 1 : 0}${force ? '&refresh=1' : ''}`);
    s.disks = (s.disks || []).sort((a, b) => isEmpty(a) - isEmpty(b) || a.hidden - b.hidden || a.index - b.index);
    S.snap = s;
    const fresh = known && s.disks.find(d => !known.has(d.key) && !d.hidden && !isEmpty(d));
    if (fresh && S.page === 'disks' && !$('dialog[open]')) S.sel = fresh.key;
    if (!disk(S.sel) || (isEmpty(disk(S.sel)) && !isEmpty(s.disks[0]))) S.sel = s.disks[0]?.key ?? null;
  } catch (e) { toast(e.message, true); }
  busy = false;
  render();
  if (S.sel && !isEmpty(disk(S.sel)) && (force || !S.plans[S.sel])) loadPlan(S.sel);
}

export async function loadPlan(key) {
  if (running(key)) return S.plans[key];
  let p;
  try { p = await api('/ops/plan?key=' + encodeURIComponent(key)); } catch (e) { p = { error: e.message }; }
  p.at = Date.now();
  S.plans[key] = p;
  if (key === S.sel) render();
  return p;
}

let root, query = '', sure = false;
export function mount(el) {
  root = el;
  el.innerHTML = String(html`<div id="banner"></div><div class="split"><section class="list"><header><h2>${t('Disks')}</h2><button class="btn ghost icon sm" id="reload" title="${t('Read again')}" aria-label="${t('Read again')}">${icon('refresh')}</button>${helpButton('disks')}</header>
    <div class="search" id="dsearch" hidden>${icon('search')}<input type="search" placeholder="${t('Model or serial number')}" aria-label="${t('Search disks')}"></div><nav class="items" id="items" aria-label="${t('Disks')}"></nav>
    <footer><label class="check"><input type="checkbox" id="hid" ${S.showHidden ? raw('checked') : ''}><span>${t('Show hidden disks')}</span></label><button class="link" type="button" data-usb>${t('Disk not listed?')}</button></footer></section><section class="page" id="view"></section></div>`);
  $('#reload', el).onclick = () => load(true);
  $('#hid', el).onchange = e => { S.showHidden = e.target.checked; load(false); };
  $('#dsearch input', el).oninput = e => { query = e.target.value.trim().toLocaleLowerCase(); draw(); };
  $('#items', el).onclick = e => { const k = e.target.closest('[data-id]')?.dataset.id; if (k) { S.sel = k; sure = false; render(); $('#view').scrollTop = 0; if (!isEmpty(disk(k))) loadPlan(k); } };
  $('#items', el).onkeydown = e => { const d = { ArrowDown: 1, ArrowUp: -1 }[e.key]; if (d) { const l = $$('.item', root), i = l.indexOf(document.activeElement); l[i + d]?.focus(); e.preventDefault(); } };
  $('#view', el).onclick = click;
  draw();
}

export function draw() {
  if (!root?.isConnected) return;
  const s = S.snap;
  $('#reload').disabled = busy;
  if (!s) { update($('#view'), html`<div class="in"><p class="soft">${t('Reading disks…')}</p>${bar(-1)}</div>`); return; }
  const errs = s.errors || [];
  update($('#banner'), !s.elevated ? html`<div class="banner" role="alert">${icon('warn')}<span>${t('The program is not running as administrator, so it cannot read disk health or change disks. Close it, right-click it and choose "Run as administrator".')}</span></div>` : errs.length ? html`<div class="banner">${icon('warn')}<span>${errs.map(tb).join(' ')}</span></div>` : '');
  $('#dsearch').hidden = s.disks.length < 7;
  const list = s.disks.filter(d => !query || [d.model, d.serial, d.busType, ...(d.driveLetters || [])].join(' ').toLocaleLowerCase().includes(query));
  update($('#items'), html`${list.map(row)}${!list.length && html`<p class="soft pad">${query ? t('No disk matches the search.') : t('No disks found.')}</p>`}`);
  const d = disk(S.sel);
  update($('#view'), html`<div class="in">${d && !isEmpty(d) ? detail(d) : waiting(d)}</div>`);
}

function row(d) {
  const j = job(d.key), run = j?.state === 'running';
  return html`<button class="item ${isEmpty(d) ? 'unk' : cls(d)}" data-id="${d.key}" aria-current="${d.key === S.sel}"><span class="pic">${icon(pic(d))}</span><b dir="auto">${isEmpty(d) ? d.model || t('Empty slot') : name(d)}</b>
    <span class="h">${isEmpty(d) ? '' : run ? (j.percent >= 0 ? pct(Math.floor(j.percent)) : '…') : d.health >= 0 ? pct(d.health) : ''}</span>
    <small>${isEmpty(d) ? t('No disk inside') : run ? tb(j.title) : d.hidden ? t('Hidden') : d.isSystem ? t('Windows runs from this disk') : verdict(d)}</small><small>${isEmpty(d) ? '' : bytes(d.sizeBytes)}</small>${run && bar(j.percent)}</button>`;
}

function waiting(d) {
  return html`<div class="head"><div><h1>${d ? t('There is no disk in this slot') : t('Connect a disk')}</h1><p>${d ? t('{0} is connected but reports no disk. This is not a fault.', d.model || t('The device')) + ' ' : ''}${t('A disk appears here by itself a few seconds after you plug it in.')}</p></div></div>
  <section class="card pad help"><h2>${t('Plugged in but not listed?')}</h2><ol>
    <li>${t('Switch the dock off, wait 10 seconds and switch it on again. 3.5 inch disks need the power adapter of the dock.')}</li>
    <li>${t('Plug the USB cable of the dock directly into the computer instead of a hub.')}</li>
    <li>${t('Take the disk out, push it in fully and try the other bay if there is one.')}</li>
    <li>${t('Turn on "Show hidden disks". The disk may have been hidden earlier.')}</li></ol>
    <p class="soft">${t('A disk without a drive letter in Windows Explorer is fine. Linux, Proxmox and VMware disks do not show there but do show here.')}</p><p style="margin-top:14px"><button class="btn" type="button" data-usb data-id="usb">${icon('usb')}${t('What Windows sees on USB')}</button></p></section>`;
}

const badSectors = d => d.reallocatedSectors == null && d.pendingSectors == null && !d.nvme ? null : (d.reallocatedSectors || 0) + (d.pendingSectors || 0) + (d.uncorrectableSectors || 0) + (d.nvme?.mediaErrors || 0);
const fact = (k, v, hot) => html`<div><dt>${k}</dt><dd class="${v == null ? 'no' : hot ? 'hot' : ''}">${v ?? t('Not reported')}</dd></div>`;

function detail(d) {
  const c = cls(d), p = S.plans[d.key], j = job(d.key), bad = badSectors(d);
  const probs = [...(d.problems || []), ...(d.smartError ? [d.smartError] : [])];
  return html`<div class="head"><div><h1 class="sel"><bdi>${name(d)}</bdi></h1><div class="meta"><span>${bytes(d.sizeBytes)}</span><span>${d.mediaType || t('Unknown type')}${d.busType && d.busType !== d.mediaType ? `, ${d.busType}` : ''}</span>${d.driveLetters?.length ? html`<span>${d.driveLetters.join(' ')}</span>` : ''}
      <button class="copy" data-do="copy" data-id="copy" title="${t('Copy serial number')}"><bdi>${d.serial || t('No serial number')}</bdi>${d.serial && icon('copy')}</button></div></div>
      <button class="btn" data-do="label" data-id="label">${icon('label')}${t('Print label')}</button>${removable(d) && j?.state !== 'running' ? html`<button class="btn" data-do="eject" data-id="eject">${icon('eject')}${t('Remove safely')}</button>` : ''}<button class="btn ghost" data-do="${d.hidden ? 'unhide' : 'hide'}" data-id="hide">${icon(d.hidden ? 'show' : 'hide')}${d.hidden ? t('Show again') : t('Hide')}</button></div>
  ${j && jobCard(j, sure, d)}
  <section class="card"><div class="pad health ${c}"><div class="big">${d.health >= 0 ? pct(d.health) : icon(pic(d))}</div><div><h2>${verdict(d)}</h2><p>${t(VERDICT[c][1])}</p></div>
    ${d.health >= 0 && html`<div class="scale" aria-hidden="true"><i style="width:${d.health}%"></i></div><div class="ends" aria-hidden="true"><span>${num(0)}</span><span>${num(50)}</span><span>${num(100)}</span></div>`}
    ${probs.length ? html`<ul class="probs">${probs.map(x => html`<li>${icon('warn')}<span>${tb(x)}</span></li>`)}</ul>` : ''}</div>
    <dl class="facts">${fact(t('Powered on'), hours(d.powerOnHours))}${fact(t('Data written'), bytes(d.bytesWritten))}${fact(t('Temperature'), temp(d.temperatureC), d.temperatureC >= (d.mediaType === 'NVMe' ? 70 : 55))}${fact(t('Bad sectors'), bad == null ? null : bad ? num(bad) : t('None'), bad)}</dl></section>
  ${j?.state !== 'running' && html`${contents(p)}${actions(p)}`}${tech(d)}`;
}

function contents(p) {
  const wrap = h => html`<section class="card pad sec"><h2>${t('What is on the disk')}</h2>${h}</section>`;
  if (!p) return wrap(bar(-1));
  if (p.error) return wrap(html`<div class="crit">${note('crit', tb(p.error))}</div>`);
  const D = p.disk;
  if (!D) return '';
  const ps = [...(D.partitions || [])].sort((a, b) => a.offset - b.offset);
  if (!ps.length) return wrap(html`<p class="soft">${t('The disk is empty. It has no partitions.')}</p>`);
  let pos = 0; const strip = [];
  const gap = to => { if (to - pos > D.size * .01) strip.push(html`<i class="free" style="flex:${(to - pos) / D.size}" title="${t('Free space')}, ${bytes(to - pos)}"></i>`); };
  ps.forEach((x, i) => { gap(x.offset); strip.push(html`<i style="--pc:var(--p${i % 5 + 1});flex:${x.size / D.size}" title="${tb(x.type)}, ${bytes(x.size)}"></i>`); pos = Math.max(pos, x.offset + x.size); });
  gap(D.size);
  return wrap(html`<div class="map" aria-hidden="true">${strip}</div><ul class="parts">${ps.map((x, i) => html`<li><i style="--pc:var(--p${i % 5 + 1})"></i><span>${tb(x.type)}</span><span class="num">${bytes(x.size)}</span><span class="soft">${(x.letters || []).join(' ')}</span>${p.protected ? html`<span></span>` : html`<button class="btn ghost icon sm" data-do="delete" data-off="${x.offset}" data-id="p${x.offset}" title="${t('Delete this partition')}" aria-label="${t('Delete partition {0}', tb(x.type))}">${icon('clean')}</button>`}</li>`)}</ul>`);
}

const TILES = [['os', 'install', K('Install a system'), K('Windows, Proxmox or Linux, without any questions on the screen. Then put the disk into the computer and switch it on.')],
  ['format', 'format', K('Format for Windows'), K('Erases the disk and makes one empty drive for Windows.')],
  ['zero', 'zero', K('Erase completely'), K('Writes zeros everywhere and checks the result. Takes hours on large disks.')],
  ['clean', 'clean', K('Delete all partitions'), K('Done in seconds. Special programs can still recover the old data.')]];
function actions(p) {
  if (!p?.disk || p.error) return '';
  const h = html`<h2>${t('What do you want to do?')}</h2>`;
  if (p.protected) return html`<section class="sec">${h}<div class="note">${icon('lock')}<div><b>${t('This disk is locked.')}</b> ${tb(p.protected)}</div></div></section>`;
  return html`<section class="sec">${h}<div class="tiles">${TILES.map(([a, i, x, y]) => html`<button class="tile" data-do="${a}" data-id="${a}">${icon(i)}<b>${t(x)}</b><span>${t(y)}</span></button>`)}</div></section>`;
}

// What the disk is doing right now, in numbers.
const figures = j => html`<dl class="figures">${[
  [t('Write speed'), speed(j.speed)],
  [t('Written'), j.total ? `${bytes(j.done)} / ${bytes(j.total)}` : bytes(j.written)],
  [t('Running for'), span((Date.now() - new Date(j.started)) / 1000)],
  [t('This step ends in'), j.left >= 0 ? span(j.left) : '–'],
].map(([k, v]) => html`<div><dt>${k}</dt><dd>${v}</dd></div>`)}</dl>`;
const steps = j => j.steps?.length > 1 ? html`<ol class="steps">${j.steps.map((s, i) => html`<li class="${i < j.step ? 'past' : i === j.step ? 'here' : ''}" ${i === j.step ? raw('aria-current="step"') : ''}>${i < j.step ? icon('check') : html`<i></i>`}<span>${tb(s)}</span></li>`)}</ol>` : '';

const removable = d => d?.busType === 'USB' && !d.isSystem;
const later = () => html`<label class="check off"><input type="checkbox" data-off ${S.power.on ? raw('checked') : ''}><span>${t('Switch off the computer when everything is finished')}<small class="hint">${t('Only if everything succeeds. You then have one minute to stop it.')}</small></span></label>`;

export function jobCard(j, sure, d) {
  const iso = j.key === 'iso';
  const log = j.log?.length ? html`<details id="d-log"><summary>${t('Detailed log')}</summary><div class="log" data-keep="log">${j.log.join('\n')}</div></details>` : '';
  if (j.state === 'running') return html`<section class="card pad job" role="status"><h2>${tb(j.title)}</h2><div class="now"><span>${tb(j.phase)}</span><b>${j.percent >= 0 ? pct(Math.floor(j.percent)) : ''}</b></div>${bar(j.percent)}${figures(j)}<p class="soft num">${tb(j.detail) || raw('&nbsp;')}</p>${steps(j)}<div class="warn">${note('warn', iso ? t('Leave the program open until this is finished.') : t('Do not unplug the disk or switch off the dock or the computer until this is finished.'))}</div>${later()}${log}
    <p style="margin-top:14px">${sure ? html`<button class="btn danger" data-do="cancel" data-id="cancel">${iso ? t('Yes, stop') : t('Yes, stop and leave the disk unfinished')}</button> <button class="btn" data-do="keep" data-id="keep">${t('Continue')}</button>` : html`<button class="btn" data-do="cancel" data-id="cancel">${t('Stop')}</button>`}</p></section>`;
  const ok = j.state === 'done';
  return html`<section class="card pad job" role="status"><h2>${tb(j.title)}</h2><div class="${ok ? 'good' : 'crit'}" style="margin-top:12px">${note(ok ? 'good' : 'crit', html`<b>${ok ? t('Finished.') : j.state === 'canceled' ? t('Stopped.') : t('Failed.')}</b> ${tb(j.message)}`)}</div>${!ok && log}<p style="margin-top:14px">${removable(d) ? html`<button class="btn main" data-do="eject" data-id="eject2">${icon('eject')}${t('Remove safely')}</button> ` : ''}<button class="btn" data-do="dismiss" data-id="dismiss">${t('OK')}</button></p></section>`;
}

const kv = rows => html`<dl class="kv">${rows.filter(r => r[1] != null && r[1] !== '').map(([k, v]) => html`<div><dt>${k}</dt><dd>${v}</dd></div>`)}</dl>`;
const min = v => v == null ? null : unit(v, 'minute', true);
const hex = v => (v ?? 0).toString(16).padStart(2, '0');
function tech(d) {
  const n = d.nvme, s = d.scsi, yes = t('Yes'), no = t('No');
  const bits = [[1, t('Spare area is low')], [2, t('Temperature out of range')], [4, t('Reliability reduced')], [8, t('Read-only')], [16, t('Cache backup failed')]];
  return html`<section class="card pad tech"><details id="d-tech"><summary>${t('Technical details')}</summary><h3>${t('General')}</h3>${kv([[t('Disk number'), String(d.index)], [t('Connection'), d.busType], [t('Firmware'), d.firmware], [t('Exact size'), unit(d.sizeBytes, 'byte', true)], [t('Sector size'), d.bytesPerSector && unit(d.bytesPerSector, 'byte', true)], [t('Note'), d.hiddenNote], [t('Data source'), tb(d.smartSource)], [t('Read at'), d.collectedAt && date(d.collectedAt)]])}
    <h3>${t('Use and wear')}</h3>${kv([[t('Powered on'), d.powerOnHours == null ? null : unit(d.powerOnHours, 'hour', true)], [t('Power cycles'), num(d.powerCycles)], [t('Data written'), bytes(d.bytesWritten)], [t('Measured by'), tb(d.writtenSource)], [t('Data read'), bytes(d.bytesRead)], [t('Life remaining'), pct(d.lifeRemainingPercent)], [t('Reallocated sectors'), num(d.reallocatedSectors)], [t('Pending sectors'), num(d.pendingSectors)], [t('Uncorrectable sectors'), num(d.uncorrectableSectors)], [t('Cable (CRC) errors'), num(d.crcErrors)]])}
    ${n && html`<h3>NVMe</h3>${kv([[t('Warnings'), n.criticalWarning ? bits.filter(([m]) => n.criticalWarning & m).map(x => x[1]).join(', ') : t('None')], [t('Life used'), pct(n.percentageUsed)], [t('Spare area'), pct(n.availableSpare)], [t('Spare area limit'), pct(n.availableSpareThreshold)], [t('Temperature'), temp(n.temperatureC)], [t('Sensors'), (n.temperatureSensorsC || []).map(temp).join(', ')], [t('Write commands'), num(n.hostWriteCommands)], [t('Read commands'), num(n.hostReadCommands)], [t('Busy time'), min(n.controllerBusyMinutes)], [t('Sudden power losses'), num(n.unsafeShutdowns)], [t('Media errors'), num(n.mediaErrors)], [t('Error log entries'), num(n.errorLogEntries)], [t('Time above warning temperature'), min(n.warningTempMinutes)], [t('Time above critical temperature'), min(n.criticalTempMinutes)]])}`}
    ${s && html`<h3>SAS / SCSI</h3>${kv([[t('Vendor'), s.vendor], [t('Product'), s.product], [t('Revision'), s.revision], [t('Failure predicted'), s.failurePredicted ? `${yes} (ASC ${hex(s.infoExceptionASC)}h/${hex(s.infoExceptionASCQ)}h)` : no], [t('Temperature'), temp(s.temperatureC)], [t('Reference temperature'), temp(s.referenceTemperatureC)], [t('Life used'), pct(s.percentageUsed)], [t('Grown defects'), num(s.grownDefects)], [t('Uncorrected read errors'), num(s.readUncorrectedErrors)], [t('Uncorrected write errors'), num(s.writeUncorrectedErrors)], [t('Uncorrected verify errors'), num(s.verifyUncorrectedErrors)], [t('Blocks written'), num(s.blocksWritten)], [t('Blocks read'), num(s.blocksRead)], [t('Powered on'), min(s.powerOnMinutes)], [t('Start-stop cycles'), num(s.startStopCycles)], [t('Pages read'), (s.pagesRead || []).join(', ')]])}`}
    ${d.attributes?.length ? html`<h3>${t('S.M.A.R.T. attributes')}</h3><div class="scroll"><table><thead><tr><th>ID</th><th>${t('Name')}</th><th class="n">${t('Value')}</th><th class="n">${t('Worst')}</th><th class="n">${t('Limit')}</th><th class="n">${t('Raw')}</th></tr></thead><tbody>${d.attributes.map(a => html`<tr class="${a.threshold > 0 && a.current <= a.threshold ? 'fail' : ''}"><td>${a.id}</td><td>${tb(a.name)}</td><td class="n">${a.current}</td><td class="n">${a.worst}</td><td class="n">${a.threshold}</td><td class="n">${num(a.raw)}</td></tr>`)}</tbody></table></div>` : ''}
    <details id="d-raw"><summary>${t('Raw data (JSON)')}</summary><div class="log" data-keep="raw">${JSON.stringify(d, null, 2)}</div></details></details></section>`;
}

async function click(e) {
  const b = e.target.closest('[data-do]'), a = b?.dataset.do, d = disk(S.sel);
  if (!a || !d) return;
  if (a === 'copy') { if (d.serial) { try { await navigator.clipboard.writeText(d.serial); toast(t('Serial number copied.')); } catch { toast(t('Copying is not possible here.'), true); } } }
  else if (a === 'eject') eject(d, b);
  else if (a === 'label') openPrint(d.key);
  else if (a === 'hide') openHide(d);
  else if (a === 'unhide') setHidden(d, false);
  else if (a === 'dismiss') { await api('/ops/cancel', { key: d.key }).catch(() => {}); S.jobs = S.jobs.filter(j => j.key !== d.key); render(); }
  else if (a === 'keep') { sure = false; render(); }
  else if (a === 'cancel') { if (sure) await api('/ops/cancel', { key: d.key }).catch(x => toast(x.message, true)); sure = !sure; render(); }
  else openAction(a, b.dataset.off ? +b.dataset.off : 0);
}

// A dock leaves with all its disks, so the user is asked when there are more.
async function eject(d, b, all) {
  const say = (title, text, last) => open(html`<div class="dh"><h2>${title}</h2></div><div class="db">${text}</div><div class="df"><span class="sp"></span>${last}</div>`);
  b.disabled = true;
  try {
    const { others } = await api('/ops/eject', { key: d.key, all });
    if (others?.length) {
      const g = say(t('Remove all disks of this device?'), html`<p>${t('These disks are connected through the same device and are removed together:')}</p><ul class="probs">${[d, ...others].map(x => html`<li>${icon('disk')}<bdi>${x.model ? `${name(x)} ${x.serial}` : x}</bdi></li>`)}</ul>`, html`<button class="btn" type="button" data-close>${t('Cancel')}</button><button class="btn main" type="button" id="all">${t('Remove all')}</button>`);
      $('#all', g).onclick = e => eject(d, e.target, true);
    } else {
      say(t('You can take the disk out now'), html`<p>${t('Windows has written everything and released the disk.')}</p><p class="soft">${t('Before you put the next disk into a dock, switch the dock off and on again, or unplug its cable for a moment.')}</p>`, html`<button class="btn main" type="button" data-close>${t('OK')}</button>`);
      load(true);
    }
  } catch (e) { if (all) close(); toast(e.message, true); }
  b.disabled = false;
}

async function setHidden(d, hide, text) {
  try { await api(hide ? '/api/hide' : '/api/unhide', hide ? { key: d.key, note: text } : { key: d.key }); toast(hide ? t('Disk hidden.') : t('The disk is back in the list.')); delete S.plans[d.key]; await load(true); } catch (e) { toast(e.message, true); }
}
function openHide(d) {
  const g = open(html`<form method="dialog"><div class="dh"><h2>${t('Hide this disk')}</h2><p><bdi>${name(d)}</bdi>, <bdi>${d.serial || t('No serial number')}</bdi></p></div><div class="db"><p>${t('The disk disappears from the list. Its data is not touched. Turn on "Show hidden disks" to get it back.')}</p><label class="field">${t('Note (optional)')}<input name="note" maxlength="120"></label></div><div class="df"><span class="sp"></span><button class="btn" type="button" data-close>${t('Cancel')}</button><button class="btn main">${t('Hide')}</button></div></form>`);
  $('form', g).onsubmit = e => { e.preventDefault(); const v = e.target.note.value.trim(); close(); setHidden(d, true, v); };
}
