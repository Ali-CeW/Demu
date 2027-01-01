// Finding, connecting and adjusting a label printer.
import { $, html, raw, icon, api, toast, bar, note, update, open, close } from './ui.js';
import { t, tb, K, num, pct, size } from './i18n.js';
import { S } from './store.js';
import { printerStatus, printOne } from './print.js';
import { starters } from './label.js';
import { helpButton } from './help.js';

const KIND = { ble: [K('Bluetooth'), 'bluetooth'], serial: [K('Paired Bluetooth or serial port'), 'bluetooth'], system: [K('Installed in Windows'), 'printer'], network: [K('Network'), 'network'], raw: [K('Printer language'), 'printer'] };
let root, found = null, warnings = [], scanning = false, busyId = '', set = null, error = '';

export async function mount(el) {
  root = el;
  el.innerHTML = '<div class="page"><div class="in" id="prn"></div></div>';
  $('#prn').onclick = click;
  $('#prn').onchange = change;
  draw();
  try { set = await api('/api/printer/settings'); } catch (e) { error = e.message; }
  await printerStatus(); draw();
  if (!S.printer?.connected && !found) scan();
}
async function scan() {
  if (scanning) return;
  scanning = true; error = ''; draw();
  try { const r = await api('/api/printer/scan?seconds=6'); found = r.devices || []; warnings = r.warnings || []; } catch (e) { error = e.message; }
  scanning = false; draw();
}

export function draw() {
  const el = $('#prn'); if (!el || !root.isConnected) return;
  const p = S.printer, i = p?.info || {}, on = p?.connected;
  const list = [...(found || [])].sort((a, b) => (b.likely || 0) - (a.likely || 0) || (b.rssi || -999) - (a.rssi || -999));
  const likely = list.filter(x => x.likely), other = list.filter(x => !x.likely);
  const dev = d => html`<li>${icon(KIND[d.kind]?.[1] || 'printer')}<div class="grow"><b><bdi>${d.name}</bdi></b><small>${[d.model && d.model !== d.name ? d.model : '', t(KIND[d.kind]?.[0] || 'Printer')].filter(Boolean).join(', ')}</small></div>${(set?.manual || []).some(x => x.id === d.id) && html`<button class="btn ghost icon sm" data-do="remove" data-id="${d.id}" title="${t('Remove')}" aria-label="${t('Remove {0}', d.name)}">${icon('clean')}</button>`}${on && p.id === d.id ? html`<span class="good" style="color:var(--c);display:flex;gap:6px">${icon('check')}${t('Connected')}</span>` : html`<button class="btn sm" data-do="connect" data-id="${d.id}" ${busyId ? raw('disabled') : ''}>${busyId === d.id ? t('Connecting…') : t('Connect')}</button>`}</li>`;
  const facts = [[t('Battery'), pct(i.battery)], [t('Resolution'), i.dpi && `${i.dpi} dpi`], [t('Serial number'), i.serial], [t('Firmware'), i.firmware], [t('Label in the printer'), i.labelWidthMm && size(i.labelWidthMm, i.labelHeightMm)]].filter(x => x[1]);
  update(el, html`<div class="head"><div><h1>${t('Printer')}</h1><p>${t('Prints labels on NIIMBOT printers over Bluetooth, on every printer installed in Windows and on network label printers from Zebra, TSC and others.')}</p></div><button class="btn" data-do="scan" data-id="scan" ${scanning ? raw('disabled') : ''}>${icon('refresh')}${scanning ? t('Searching…') : t('Search for printers')}</button>${helpButton('printer')}</div>
  ${error && html`<div class="crit">${note('crit', error)}</div>`}
  ${on && html`<section class="card"><div class="row">${icon('printer')}<div class="grow"><b><bdi>${p.name || i.model}</bdi></b><small>${i.model && i.model !== p.name ? i.model : t('Connected')}</small></div><button class="btn sm" data-do="test" data-id="test" ${busyId ? raw('disabled') : ''}>${t('Print a test label')}</button><button class="btn sm" data-do="disconnect" data-id="disconnect">${t('Disconnect')}</button></div>
    ${i.lidClosed === false || i.paperInserted === false ? html`<div class="pad warn" style="padding-top:0">${note('warn', i.lidClosed === false ? t('The lid of the printer is open.') : t('There are no labels in the printer.'))}</div>` : ''}${facts.length ? html`<dl class="facts">${facts.map(([k, v]) => html`<div><dt>${k}</dt><dd>${v}</dd></div>`)}</dl>` : ''}</section>`}
  <section class="sec"><h2>${t('Printers nearby and installed')}</h2><div class="card">${scanning ? html`<div class="pad">${bar(-1)}</div>` : ''}${likely.length ? html`<ul class="rows">${likely.map(dev)}</ul>` : !scanning && found ? html`<div class="blank">${icon('bluetooth')}${t('No label printer found. Switch the printer on, close the app on your phone that uses it, and search again.')}</div>` : ''}
    ${other.length ? html`<details id="more-prn" class="pad" style="padding-block:8px;border-top:1px solid var(--line)"><summary>${t('Other printers')} (${num(other.length)})</summary><ul class="rows" style="margin:0 -22px">${other.map(dev)}</ul></details>` : ''}
    <div class="row" style="border-top:1px solid var(--line)">${icon('network')}<div class="grow"><b>${t('Not in the list?')}</b><small>${t('Add a label printer by its network address or port.')}</small></div><button class="btn sm" data-do="add" data-id="add">${t('Add printer')}</button></div></div>
    ${warnings.length ? html`<p class="hint" style="margin-top:8px">${warnings.map(tb).join(' ')}</p>` : ''}</section>
  ${set && html`<section class="sec"><h2>${t('Print settings')}</h2><div class="card">
    ${srow(t('Darkness'), t('Higher is darker and slower.'), html`<div class="seg" role="group" aria-label="${t('Darkness')}">${[1, 2, 3, 4, 5].map(n => html`<button data-set="density" data-v="${n}" data-id="d${n}" aria-pressed="${set.density === n}">${num(n)}</button>`)}</div>`)}
    ${srow(t('Label material'), t('How the printer finds the start of the next label.'), html`<select name="labelType" data-id="lt" aria-label="${t('Label material')}">${[[1, t('Labels with gaps')], [2, t('Black marks')], [3, t('Continuous roll')], [5, t('Transparent labels')]].map(([v, n]) => html`<option value="${v}" ${set.labelType === v ? raw('selected') : ''}>${n}</option>`)}</select>`)}
    ${srow(t('Copies'), '', html`<input type="number" name="copies" data-id="cp" min="1" max="50" value="${set.copies || 1}" aria-label="${t('Copies')}" style="width:90px">`)}
    ${srow(t('Move the print'), t('In millimetres, to the right and down. Use it when labels are printed off centre.'), html`<input type="number" name="offsetXMm" data-id="ox" step="0.5" min="-20" max="20" value="${set.offsetXMm || 0}" aria-label="${t('To the right')}" style="width:90px"><input type="number" name="offsetYMm" data-id="oy" step="0.5" min="-20" max="20" value="${set.offsetYMm || 0}" aria-label="${t('Down')}" style="width:90px">`)}
    ${srow(t('Turn the label'), '', html`<select name="rotate" data-id="rt" aria-label="${t('Turn the label')}">${[0, 90, 180, 270].map(v => html`<option value="${v}" ${(set.rotate || 0) === v ? raw('selected') : ''}>${v ? `${num(v)}°` : t('No')}</option>`)}</select>`)}</div></section>`}`);
}
const srow = (a, b, c) => html`<div class="row"><div class="grow"><b>${a}</b>${b && html`<small>${b}</small>`}</div><div class="ctl">${c}</div></div>`;
async function save(o) { set = { ...set, ...o }; draw(); try { set = await api('/api/printer/settings', set) || set; } catch (e) { toast(e.message, true); } draw(); }
function change(e) { const n = e.target.name; if (n) save({ [n]: +e.target.value }); }

async function click(e) {
  const s = e.target.closest('[data-set]'); if (s) return save({ [s.dataset.set]: +s.dataset.v });
  const b = e.target.closest('[data-do]'), a = b?.dataset.do, id = b?.dataset.id; if (!a) return;
  error = '';
  if (a === 'scan') return scan();
  if (a === 'add') return add();
  busyId = a === 'connect' ? id : a; draw();
  try {
    if (a === 'connect') { await api('/api/printer/connect', { id }); set = await api('/api/printer/settings'); toast(t('Printer connected.')); }
    else if (a === 'disconnect') await api('/api/printer/disconnect', {});
    else if (a === 'remove') { await api('/api/printer/remove', { id }); set = await api('/api/printer/settings'); found = (found || []).filter(x => x.id !== id); }
    else if (a === 'test') { const i = S.printer?.info || {}, x = starters()[0]; await printOne(i.labelWidthMm && i.labelWidthMm < 45 ? starters()[3] : x, null, '', 1); toast(t('Label printed.')); }
  } catch (x) { error = x.message; }
  busyId = ''; await printerStatus(); draw();
}
function add() {
  const g = open(html`<form novalidate><div class="dh"><h2>${t('Add printer')}</h2><p>${t('For label printers on the network or on a serial port. Printers installed in Windows are found by themselves.')}</p></div><div class="db"><label class="field">${t('Address')}<input name="address" placeholder="192.168.1.60" autocomplete="off" spellcheck="false"><span class="hint">${t('An IP address or host name, with :port if it is not 9100, or a port such as COM5.')}</span></label>
    <div class="fields"><label class="field">${t('Printer language')}<select name="language"><option value="auto">${t('Find out automatically')}</option><option value="zpl">ZPL (Zebra)</option><option value="tspl">TSPL (TSC, Xprinter, Gprinter)</option><option value="epl">EPL (Eltron, Zebra)</option><option value="cpcl">CPCL (Zebra, Honeywell)</option><option value="escpos">ESC/POS (${t('receipt printers')})</option></select></label>
    <label class="field">${t('Resolution')}<select name="dpi"><option value="">${t('Find out automatically')}</option><option value="203">203 dpi</option><option value="300">300 dpi</option><option value="600">600 dpi</option></select></label></div></div><div class="df"><span class="err" role="alert"></span><button class="btn" type="button" data-close>${t('Cancel')}</button><button class="btn main">${t('Add printer')}</button></div></form>`);
  $('form', g).onsubmit = async e => {
    e.preventDefault(); const f = e.target.elements;
    try { const d = await api('/api/printer/add', { address: f.address.value.trim(), language: f.language.value + (f.dpi.value && '@' + f.dpi.value) }); set = await api('/api/printer/settings'); found = [...(found || []).filter(x => x.id !== d.id), { ...d, likely: true }]; close(); draw(); } catch (x) { $('.err', g).textContent = x.message; }
  };
}
