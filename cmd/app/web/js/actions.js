// Dialogs for everything that erases a disk. Nothing starts before the user has typed
// the code printed on the disk itself.
import { $, $$, html, raw, icon, api, toast, bar, note, open, close, put } from './ui.js';
import { t, tb, K, bytes, pct, lang } from './i18n.js';
import { S, disk, pref, setPref } from './store.js';
import { loadPlan } from './disks.js';
import { refreshLibrary, addIso, choices } from './systems.js';
import { sorted, match, newFilter, filterBar, bindFilter } from './images.js';
import { levels, levelButton } from './help.js';
import { poll, go } from './main.js';

const TITLE = { os: K('Install a system'), format: K('Format for Windows'), zero: K('Erase completely'), clean: K('Delete all partitions'), delete: K('Delete partition') };
const GO = { os: K('Erase and install'), format: K('Erase and format'), zero: K('Erase completely'), clean: K('Delete all partitions'), delete: K('Delete partition') };

export async function openAction(action, offset) {
  const key = S.sel;
  let p = S.plans[key], dlg;
  if (!p || Date.now() - p.at > 15000) {
    dlg = open(html`<div class="dh"><h2>${t(TITLE[action])}</h2><p>${t('Checking the disk…')}</p></div><div class="db">${bar(-1)}</div>`, action === 'os');
    p = await loadPlan(key);
    if (!dlg.open) return;
  }
  const part = action === 'delete' ? p?.disk?.partitions?.find(x => x.offset === offset) : null;
  if (!p?.disk || p.protected || p.error || (action === 'delete' && !part)) { if (dlg) close(); toast(tb(p?.error || p?.protected) || t('The contents of the disk have changed. Please look again.'), true); return; }
  const d = p.smart, media = disk(key)?.mediaType, letters = [...new Set((part ? [part] : p.disk.partitions || []).flatMap(x => x.letters || []))].join(' ');
  const body = {
    os: html`<div class="pane" id="step1"><div id="isos"></div><div id="osForm"></div></div>`,
    format: html`<div class="fields"><label class="field">${t('File system')}<select name="fs"><option value="NTFS">NTFS (Windows)</option><option value="exFAT">${t('exFAT (Windows, Mac and Linux)')}</option></select></label><label class="field">${t('Drive name')}<input name="label" maxlength="11" value="DISK"></label></div>`,
    zero: html`<label class="check"><input type="checkbox" name="verifyFull"><span>${t('Read the whole disk afterwards and check it')}<span class="hint">${t('Takes about twice as long. Otherwise 400 places are checked.')}</span></span></label>${media !== 'HDD' && html`<p class="hint">${t('The spare area of an SSD cannot be reached this way. That is fine for reuse. Before you sell an SSD that held secrets, also use the erase tool of its manufacturer.')}</p>`}`,
  }[action] || '';
  const code = p.confirm, generic = !d.serial || !d.serial.toUpperCase().endsWith(code.toUpperCase());
  dlg = open(html`<form novalidate><div class="dh"><h2>${t(TITLE[action])}</h2><p><bdi>${d.model || t('Unnamed disk')}</bdi>, ${bytes(d.sizeBytes)}, <bdi>${d.serial || t('No serial number')}</bdi></p></div><div class="db">${body}
    <div class="pane" id="last" ${action === 'os' ? raw('hidden') : ''}><dl class="sum" id="sum"></dl>
      ${['os', 'format'].includes(action) && d.health >= 0 && d.health < 50 ? html`<div class="warn">${note('warn', t('The health of this disk is low ({0}). Putting a system or data on it is not recommended.', pct(d.health)))}</div>` : ''}
      <div class="crit">${note('crit', html`<b>${t('This cannot be undone.')}</b> ${part ? t('The partition {0} ({1}) will be deleted.', tb(part.type), bytes(part.size)) : t('Everything on this disk will be deleted.')}${letters ? ' ' + t('Close any open files on {0} first.', letters) : ''}`)}</div>
      ${p.internal && html`<label class="check"><input type="checkbox" name="internalOk"><span>${t('This disk is inside the computer, not connected by USB. I am sure it is the right one.')}</span></label>`}
      <div class="confirm"><label for="word">${t('Type {0} to confirm.', code)}${!generic && html`<span class="hint" style="display:block">${t('These are the last characters of the serial number. Compare them with the sticker on the disk.')}</span>`}</label><input id="word" autocomplete="off" spellcheck="false" maxlength="12"></div></div></div>
    <div class="df"><span class="err" role="alert"></span><button class="btn" type="button" data-close>${t('Cancel')}</button><button class="btn" type="button" id="backBtn" hidden>${t('Back')}</button>${action === 'os' ? html`<button class="btn main" type="submit" id="next">${t('Continue')}</button>` : ''}<button class="btn danger" type="submit" id="goBtn" ${action === 'os' ? raw('hidden') : ''}>${t(GO[action])}</button></div></form>`, action === 'os');
  const form = $('form', dlg), err = $('.err', dlg), f = n => form.elements[n];
  const fail = (text, el) => { err.textContent = text; el?.focus(); return false; };
  let step = action === 'os' ? 1 : 2, os;
  if (action === 'os') { os = installer(form); form.addEventListener('input', () => { err.textContent = ''; }); }
  const show = n => {
    step = n; err.textContent = '';
    $('#step1', form).hidden = n === 2; $('#last', form).hidden = n === 1; $('#next', form).hidden = n === 2; $('#goBtn', form).hidden = n === 1; $('#backBtn', form).hidden = n === 1;
    if (n === 2) { put($('#sum', form), os.summary()); $('#word', form).focus(); }
  };
  $('#backBtn', form).onclick = () => show(1);
  form.onsubmit = async e => {
    e.preventDefault(); err.textContent = '';
    if (step === 1) { if (os.check(fail)) show(2); return; }
    const r = { key, fingerprint: p.disk.fingerprint, confirm: $('#word', form).value.trim(), internalOk: !!f('internalOk')?.checked, action, offset: offset || 0 };
    if (action === 'format') { r.fs = f('fs').value; r.label = f('label').value; }
    if (action === 'zero') r.verifyFull = f('verifyFull').checked;
    if (os) Object.assign(r, os.request());
    if (f('internalOk') && !r.internalOk) return fail(t('Tick the box that confirms this is the right disk.'), f('internalOk'));
    if (r.confirm.toUpperCase() !== code.toUpperCase()) return fail(t('Type {0} to confirm.', code), $('#word', form));
    const b = $('#goBtn', form); b.disabled = true;
    try { await api('/ops/start', r); os?.remember(); close(); delete S.plans[key]; $('#view').scrollTop = 0; poll(); }
    catch (x) { fail(x.message); b.disabled = false; if (S.plans[key]) S.plans[key].at = 0; }
  };
}

/* ---- installing a system: choose the image, fill in the few fields it needs ---- */
const saved = k => pref('form-' + k) || {};
const input = (label, name, o = {}) => html`<label class="field ${o.cls || ''}" ${o.id ? raw(`id="${o.id}"`) : ''}><span>${label}</span><input name="${name}" type="${o.type || 'text'}" value="${o.value || ''}" placeholder="${o.ph || ''}" maxlength="${o.max || 120}" autocomplete="${o.type === 'password' ? 'new-password' : 'off'}" spellcheck="false" ${o.opt ? '' : raw('required')}>${o.hint && html`<span class="hint">${o.hint}</span>`}</label>`;
const select = (label, name, list, v, cls = '') => html`<label class="field ${cls}"><span>${label}</span><select name="${name}">${list.map(([i, n]) => html`<option value="${i}" ${i === v ? raw('selected') : ''}>${n}</option>`)}</select></label>`;
const section = (title, h) => html`<fieldset><legend>${title}</legend>${h}</fieldset>`;
const REMOTE = K('You can then connect from another computer over the network.'), HOME = K('Windows Home does not support this.');
const KBD = { en: 'us', uk: 'ua', ja: 'jp', ko: 'kr', cs: 'cz', da: 'dk', el: 'gr', sv: 'se', nb: 'no', ar: 'ara', he: 'il', 'zh-CN': 'us', 'zh-TW': 'us' };

function installer(form) {
  let shown = null, list = [], editions = [];
  const isos = $('#isos', form), box = $('#osForm', form), f = n => form.elements[n];
  const cur = () => list.find(x => x.path === form.querySelector('[name=iso]:checked')?.value);
  const win = im => im.kind === 'windows';
  const filter = newFilter();
  // The chosen system always stays in sight, so that nobody installs one that the search hides.
  function show() {
    let n = 0;
    for (const r of $$('[name=iso]', isos)) { const on = match(filter, list.find(x => x.path === r.value)); n += on; r.closest('label').hidden = !on && !r.checked; }
    if ($('#nohit', isos)) $('#nohit', isos).hidden = n > 0;
  }
  async function refresh(pick) {
    put(isos, bar(-1));
    try { list = sorted((await refreshLibrary()).list); await choices(); } catch (e) { put(isos, note('crit', e.message)); return; }
    if (!form.isConnected) return;
    const last = pick || pref('iso') || '';
    put(isos, html`<fieldset><legend>${t('Which system?')}</legend>${list.length > 5 && filterBar(filter)}${list.length ? html`<div class="pick">${list.map(i => html`<label><input type="radio" name="iso" value="${i.path}" ${i.path === last || list.length === 1 ? raw('checked') : ''}><span><b>${i.title}</b><small><bdi>${i.path}</bdi></small></span></label>`)}</div><p class="soft" id="nohit" hidden>${t('No system matches the search.')}</p>` : html`<p class="soft">${t('There is no installation image on this computer yet.')}</p>`}
      <p style="margin-top:10px"><button class="btn sm" type="button" id="dl">${icon('install')}${t('Download a system')}</button> <button class="btn sm" type="button" id="add">${icon('plus')}${t('Add ISO file')}</button></p></fieldset>`);
    $('#dl', isos).onclick = () => { close(); go('systems'); };
    $('#add', isos).onclick = async e => { e.target.disabled = true; try { const im = await addIso(); if (im) await refresh(im.path); } catch (x) { toast(x.message, true); } e.target.disabled = false; };
    if (list.length > 5) bindFilter(isos, filter, show);
    for (const r of $$('[name=iso]', isos)) r.onchange = fields;
    show(); $('[name=iso]:checked', isos)?.closest('label').scrollIntoView({ block: 'nearest' });
    shown = null; fields();
  }
  function fields() {
    const im = cur(), id = im ? im.kind + (win(im) ? im.path : '') : '';
    if (id === shown) return;
    shown = id;
    if (!im) { put(box, ''); return; }
    const o = { ...saved(im.kind) }, c = S.choices || { keyboards: [], timezones: [], locales: [] };
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const keys = c.keyboards.filter(x => im.kind !== 'pve' || x.proxmox !== false);
    const kb = select(t('Keyboard'), 'keyboard', keys.map(x => [x.id, tb(x.name)]), o.keyboard || KBD[lang] || (keys.some(x => x.id === lang) ? lang : 'us'));
    const tz = select(t('Time zone'), 'timezone', c.timezones.map(x => [x, x.replaceAll('_', ' ')]), o.timezone || (c.timezones.includes(zone) ? zone : 'UTC'));
    // The country comes from Windows when it has the same language, else from the chosen language.
    const same = navigator.language.split('-')[0] === lang.split('-')[0], full = new Intl.Locale(same ? navigator.language : lang).maximize(), guess = `${full.language}_${full.region}`;
    const loc = c.locales.length ? select(t('Region'), 'locale', c.locales.map(x => [x.id, x.name]), o.locale || (c.locales.find(x => x.id === guess) || c.locales.find(x => x.id.startsWith(full.language + '_')) || c.locales.find(x => x.id === 'en_US') || c.locales[0]).id) : '';
    const pw = who => html`${input(who, 'password', { type: 'password' })}${input(t('Repeat password'), 'password2', { type: 'password' })}`;
    const ip = html`${input(t('IP address'), 'cidr', { ph: '192.168.1.50/24', value: o.cidr })}${input(t('Gateway (router)'), 'gateway', { ph: '192.168.1.1', value: o.gateway })}${input('DNS', 'dns', { value: o.dns || '1.1.1.1' })}`;
    const net = section(t('Network'), html`${select(t('How does it get its address?'), 'net', [['dhcp', t('Automatically (DHCP)')], ['static', t('I enter a fixed address')]], o.net || 'dhcp')}<div class="fields three" id="ip" style="margin-top:14px">${ip}</div>`);
    const remote = label => section(t('Remote access'), html`<label class="check"><input type="checkbox" name="remote" ${o.remote === false ? '' : raw('checked')}><span>${label}<span class="hint" id="rhint">${t(REMOTE)}</span></span></label>`);
    const more = h => html`<details><summary>${t('More settings')}</summary><div class="fields">${h}</div></details>`;
    if (im.kind === 'pve') put(box, html`${section(t('Server'), html`<div class="fields">${input(t('Server name'), 'fqdn', { ph: 'pve1.example.com', value: o.fqdn })}${input(t('Email for notifications'), 'email', { type: 'email', value: o.email })}${pw(t('Password for root'))}</div><div id="clean" style="margin-top:14px"></div>`)}${section(t('Network of the place where the server will run'), html`<div class="fields three">${ip}</div>`)}${more(html`${select(t('File system'), 'pfs', [['ext4', 'ext4'], ['xfs', 'xfs']], o.pfs || 'ext4')}${kb}${tz}${loc}`)}`);
    else if (win(im)) put(box, html`${section('Windows', html`<label class="field"><span>${t('Edition')}</span><select name="edition" required><option value="">${t('Reading the image…')}</option></select></label><div id="clean" style="margin-top:14px"></div>`)}
      ${section(t('Computer'), html`<div class="fields">${input(t('Computer name'), 'hostname', { max: 15, value: o.hostname || 'PC-01' })}${input(t('User name'), 'user', { max: 20, value: o.user, id: 'wuser' })}${pw(t('Password'))}${input(t('Product key (optional)'), 'productKey', { ph: 'XXXXX-XXXXX-XXXXX-XXXXX-XXXXX', opt: true, cls: 'full' })}</div>`)}${net}${remote(html`${t('Turn on Remote Desktop')} <bdi>(RDP)</bdi>`)}
      ${more(html`${select(t('How the computer starts'), 'fw', [['uefi', t('UEFI (computers since about 2012)')], ['bios', t('Old BIOS')]], o.fw || 'uefi')}${kb}${tz}${loc}`)}`);
    else put(box, html`${section(t('Computer'), html`<div class="fields">${input(t('Computer name'), 'hostname', { ph: 'server1', value: o.hostname })}${input(t('User name'), 'user', { value: o.user || 'admin1' })}${pw(t('Password'))}</div><p class="hint" style="margin-top:8px">${t('This user can run administrator commands with sudo.')}${im.kind === 'debian' ? ' ' + t('The installation needs an internet connection.') : ''}</p><div id="clean" style="margin-top:14px"></div>`)}${net}${remote(t('Turn on SSH'))}${more(html`${kb}${tz}${loc}`)}`);
    const n = f('net');
    if (n) (n.onchange = () => { $('#ip', box).hidden = n.value !== 'static'; })();
    cleaner(im.kind, im.clean ? '0' : o.clean || (win(im) ? '2' : '1'));
    if (win(im)) loadEditions(im);
  }
  function cleaner(system, value) {
    const list = levels(system), el = $('#clean', box);
    if (!el) return;
    put(el, html`${select(t('What should be removed?'), 'clean', list.map(([n, x]) => [String(n), t(x)]), value)}<p class="hint level"><span id="chint"></span> <span id="cmore"></span></p>`);
    const s = f('clean');
    (s.onchange = () => { const n = +s.value; s.title = $('#chint', el).textContent = t(list[n][2]); put($('#cmore', el), levelButton(system, Math.max(1, n))); })();
  }
  async function loadEditions(im) {
    const ed = f('edition');
    try { editions = await api('/ops/editions?path=' + encodeURIComponent(im.path)); } catch (e) { if (ed.isConnected) put(ed, html`<option value="">${e.message}</option>`); return; }
    if (!ed.isConnected) return;
    put(ed, html`${editions.map(e => html`<option value="${e.index}">${e.name}${e.core ? ` (${t('no desktop, command line only')})` : ''}</option>`)}`);
    ed.value = (editions.find(e => /Pro(fessional)?$/.test(e.edition)) || editions.find(e => e.server && !e.core) || editions[0])?.index;
    (ed.onchange = () => { const e = editions.find(x => x.index === +ed.value); $('#wuser', box).hidden = !!e?.server; cleaner(e?.server ? 'server' : 'windows', f('clean').value); $('[name=password]', box).closest('label').firstElementChild.textContent = e?.server ? t('Password for Administrator') : t('Password'); home(/^Core/.test(e?.edition || '')); })();
  }
  function home(on) { // Windows Home cannot be reached by Remote Desktop
    const r = f('remote');
    if (r.disabled === on) return;
    if (on) r.dataset.was = r.checked;
    r.checked = !on && r.dataset.was === 'true'; r.disabled = on;
    put($('#rhint', box), t(on ? HOME : REMOTE));
  }
  const v = k => f(k) ? f(k).type === 'checkbox' ? f(k).checked : f(k).value.trim() : '';
  refresh();
  return {
    check(fail) {
      if (!cur()) return fail(t('Choose a system first. If the list is empty, download one or add an ISO file.'));
      const miss = $$('[required]', box).find(x => !x.value.trim() && !x.closest('[hidden]'));
      if (miss) { miss.closest('details')?.setAttribute('open', ''); return fail(t('Please fill in: {0}', miss.closest('label').firstElementChild.textContent), miss); }
      if (f('password').value !== f('password2').value) return fail(t('The passwords are not the same.'), f('password2'));
      return true;
    },
    summary() {
      const im = cur(), ed = editions.find(e => e.index === +v('edition')), fixed = im.kind === 'pve' || v('net') === 'static';
      const rows = [[t('System'), win(im) && ed ? ed.name : im.name], [t('Computer name'), v('fqdn') || v('hostname')], [t('User name'), im.kind === 'pve' ? 'root' : ed?.server && win(im) ? 'Administrator' : v('user')], [t('Address'), fixed ? v('cidr') : t('Automatically (DHCP)')], [t('Remote access'), im.kind === 'pve' ? 'SSH' : !v('remote') ? t('Off') : win(im) ? 'RDP' : 'SSH']];
      return html`${rows.map(([a, b]) => html`<div><dt>${a}</dt><dd><bdi>${b}</bdi></dd></div>`)}`;
    },
    request() {
      const im = cur(), pass = f('password').value;
      if (im.kind === 'pve') { const pve = { fs: v('pfs'), password: pass, clean: +v('clean') || 0 }; for (const k of ['fqdn', 'email', 'cidr', 'gateway', 'dns', 'timezone', 'keyboard', 'locale']) pve[k] = v(k); return { action: 'pve', iso: im.path, pve }; }
      const os = { password: pass, static: v('net') === 'static', edition: +v('edition') || 0, bios: v('fw') === 'bios', clean: +v('clean') || 0, rdp: win(im) && v('remote'), ssh: !win(im) && v('remote') };
      for (const k of ['hostname', 'user', 'cidr', 'gateway', 'dns', 'keyboard', 'timezone', 'locale', 'productKey']) os[k] = v(k);
      if (win(im) && editions.find(e => e.index === os.edition)?.server) os.user = 'Administrator';
      return { iso: im.path, os };
    },
    remember() { // never passwords or product keys
      const im = cur(), o = {};
      for (const e of $$('[name]', box)) if (!e.disabled && !/^(password2?|productKey|edition)$/.test(e.name)) o[e.name] = e.type === 'checkbox' ? e.checked : e.value;
      setPref('form-' + im.kind, o); setPref('iso', im.path);
    },
  };
}
