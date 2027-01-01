// The print dialog and the connection to the label printer.
import { $, html, raw, icon, api, toast, note, open, put } from './ui.js';
import { t, tb, num, pct, size } from './i18n.js';
import { S, disk, isEmpty, render, pref, setPref } from './store.js';
import { draw, mono, labelData, starters, templates } from './label.js';
import { go } from './main.js';

export async function printerStatus() { try { S.printer = await api('/api/printer/status'); } catch { S.printer = null; } render(); return S.printer; }

// png returns the finished black and white label as base64.
export async function png(tpl, data, dpi) {
  const c = document.createElement('canvas'), errs = await draw(c, tpl, data, dpi);
  if (errs.length) throw new Error(errs[0]);
  mono(c);
  return c.toDataURL('image/png').split(',')[1];
}
export const dpi = () => S.printer?.info?.dpi || 300;

export async function openPrint(key, tpl) {
  let list = [];
  try { list = await templates(); } catch (e) { toast(e.message, true); }
  const st = starters().slice(0, -1).map((x, i) => ({ ...x, id: 'start-' + i })), all = [...list, ...st];
  if (tpl && !all.some(x => x.id === tpl.id)) all.unshift(tpl = { ...tpl, id: tpl.id || 'current' });
  const disks = (S.snap?.disks || []).filter(d => !isEmpty(d));
  const set = await api('/api/printer/settings').catch(() => ({}));
  const want = tpl?.id || pref('template'), first = all.find(x => x.id === want) || all[0];
  const g = open(html`<form novalidate><div class="dh"><h2>${t('Print label')}</h2></div><div class="db">
    <div class="paper"><canvas id="pv" role="img" aria-label="${t('Label preview')}"></canvas></div>
    <div class="fields"><label class="field">${t('Label')}<select name="tpl">${all.map(x => html`<option value="${x.id}" ${x === first ? raw('selected') : ''}>${x.name || t('Unnamed label')} (${size(x.widthMm, x.heightMm)})</option>`)}</select></label>
      <label class="field">${t('Disk')}<select name="disk">${disks.map(d => html`<option value="${d.key}" ${d.key === key ? raw('selected') : ''}>${d.model || t('Unnamed disk')}, ${d.serial || '–'}</option>`)}${disks.length > 1 ? html`<option value="*">${t('One label for each disk')}</option>` : ''}${!disks.length ? html`<option value="">${t('Example data')}</option>` : ''}</select></label>
      <label class="field" id="noteF">${t('Note')}<input name="note" maxlength="80"></label><label class="field">${t('Copies')}<input name="copies" type="number" min="1" max="50" value="${set.copies || 1}"></label></div>
    <div id="pstate"></div></div>
    <div class="df"><span class="err" role="alert"></span><button class="btn" type="button" data-close>${t('Close')}</button><button class="btn main" type="submit">${icon('printer')}${t('Print')}</button></div></form>`);
  const form = $('form', g), f = form.elements, err = $('.err', g), go1 = $('[type=submit]', g);
  const cur = () => all.find(x => x.id === f.tpl.value) || first;
  const targets = () => f.disk.value === '*' ? disks : [disk(f.disk.value) || null];
  const show = async () => {
    const x = cur(), c = $('#pv', g);
    $('#noteF', g).hidden = !JSON.stringify(x.elements).includes('{note}');
    const e = await draw(c, x, labelData(targets()[0], f.note.value), dpi()); mono(c);
    c.style.width = Math.min(440, x.widthMm * 8) + 'px';
    err.textContent = e[0] || '';
  };
  const state = () => {
    const p = S.printer, name = p?.name || set.name;
    put($('#pstate', g), p?.connected ? html`<div class="good">${note('good', t('{0} is connected.', name || t('Printer')))}</div>` : set.id ? html`<div>${note('unk', html`${t('{0} will be connected when you print.', name || t('Printer'))}`)}</div>` : html`<div class="warn">${note('warn', html`${t('No printer is set up yet.')} <button class="link" type="button" id="setup">${t('Find a printer')}</button>`)}</div>`);
    const b = $('#setup', g); if (b) b.onclick = () => { g.close(); go('printer'); };
    go1.disabled = !p?.connected && !set.id;
  };
  f.tpl.onchange = () => { if (!/^current$/.test(f.tpl.value)) setPref('template', f.tpl.value); show(); };
  f.disk.onchange = f.note.oninput = show;
  const refresh = () => { if (g.open && form.isConnected && !go1.disabled) { state(); show(); } };
  state(); show();
  // Connecting takes a few seconds, so start while the label is being chosen. Printing waits for it and reports errors.
  printerStatus().then(p => { refresh(); if (set.id && p && !p.connected && !p.connecting) api('/api/printer/connect', { id: set.id }).catch(() => {}).then(printerStatus).then(refresh); });
  form.onsubmit = async e => {
    e.preventDefault(); err.textContent = ''; go1.disabled = true;
    const x = cur(), copies = Math.max(1, Math.min(50, +f.copies.value || 1)), list = targets();
    try {
      let n = 0;
      for (const d of list) {
        put($('#pstate', g), html`<p class="soft" role="status">${list.length > 1 ? t('Printing label {0} of {1}…', num(n + 1), num(list.length)) : t('Printing…')}</p>`);
        await printOne(x, d, f.note.value, copies); n++;
      }
      toast(t('Label printed.'));
    } catch (x2) { err.textContent = x2.message; }
    await printerStatus(); if (form.isConnected) state();
    go1.disabled = false;
  };
}
// The connection decides the resolution, so connect before drawing.
export async function printOne(tpl, d, text, copies) {
  if (!S.printer?.connected) { const s = await api('/api/printer/settings'); if (!s.id) throw new Error(t('No printer is set up yet.')); await api('/api/printer/connect', { id: s.id }); await printerStatus(); }
  const s = await api('/api/printer/settings');
  await api('/api/printer/print', { png: await png(tpl, labelData(d, text), dpi()), widthMm: tpl.widthMm, heightMm: tpl.heightMm, copies, density: s.density, labelType: s.labelType });
}
export const printerLine = () => {
  const p = S.printer, i = p?.info;
  if (p?.connected) return [p.name || i?.model || t('Printer'), i?.battery != null ? t('Connected, {0}', pct(i.battery)) : t('Connected'), 'on'];
  if (p?.connecting) return [p.name || t('Printer'), t('Connecting…'), 'busy'];
  return [p?.name || t('Printer'), p?.name ? t('Not connected') : t('Not set up'), ''];
};
