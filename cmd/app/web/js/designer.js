// The label designer: a to-scale sheet with parts that can be moved, resized and
// edited. Everything is kept as a plain template object (see label.js).
import { $, $$, html, raw, icon, api, toast, put, open, close } from './ui.js';
import { t, K, num, size } from './i18n.js';
import { S, disk, isEmpty, pref, setPref } from './store.js';
import { draw as paintLabel, labelData, starters, templates, SIZES, FIELDS, FONTS } from './label.js';
import { openPrint, dpi } from './print.js';
import { pickImage } from './settings.js';
import { helpButton } from './help.js';

const ADD = [['text', 'text', K('Text')], ['qr', 'qr', K('QR code')], ['barcode', 'barcode', K('Barcode')], ['image', 'image', K('Picture')], ['line', 'line', K('Line')], ['rect', 'rect', K('Frame')], ['gauge', 'gauge', K('Health bar')]];
const NAMES = Object.fromEntries(ADD.map(a => [a[0], a[2]]));
const FONT_NAMES = { sans: K('Normal'), narrow: K('Narrow'), serif: K('With serifs'), mono: K('Fixed width') };
let tpl = null, cur = -1, undo = [], redo = [], clean = '', scale = 8, root, sample = '', last = 0;
const dirty = () => JSON.stringify(tpl) !== clean;
const r1 = v => Math.round(v * 10) / 10;

export async function mount(el) {
  root = el;
  put(el, html`<div class="design"><aside id="tpls"></aside><section class="desk"><div class="tools" id="bar"></div><div class="stage" id="stage"><div class="sheet" id="sheet"><canvas></canvas><div id="els"></div></div></div><div class="under" id="under"></div></section><aside class="props" id="props"></aside></div>`);
  try { await templates(); } catch (e) { toast(e.message, true); S.templates ||= []; }
  if (!root.isConnected || !$('#sheet')) return;
  if (!tpl) { const d = pref('draft'); if (d?.elements) { tpl = d; clean = ''; } else use(S.templates[0] || starters()[0]); }
  toolbar(); side(); under(); all();
  $('#sheet').addEventListener('pointerdown', down);
  $('#stage').addEventListener('pointerdown', e => { if (e.target.id === 'stage') pickEl(-1); });
  new ResizeObserver(() => { if ($('#stage')) { fitScale(); boxes(); picture(); } }).observe($('#stage'));
}
function use(x) { tpl = structuredClone(x); tpl.elements ||= []; if (!x.id) delete tpl.id; clean = JSON.stringify(tpl); cur = -1; undo = []; redo = []; }

/* ---- history ---- */
function mark() { const s = JSON.stringify(tpl); if (undo.at(-1) !== s) undo.push(s); if (undo.length > 100) undo.shift(); redo = []; }
let saveTimer = 0;
function changed(full) {
  clearTimeout(saveTimer); saveTimer = setTimeout(() => setPref('draft', dirty() ? tpl : null), 800);
  if (full) all(); else { boxes(); picture(); }
  buttons();
}
function step(from, to) { if (!from.length) return; to.push(JSON.stringify(tpl)); tpl = JSON.parse(from.pop()); cur = Math.min(cur, tpl.elements.length - 1); toolbar(); changed(true); }

/* ---- screen parts ---- */
const all = () => { fitScale(); boxes(); props(); picture(); buttons(); };
function side() {
  const mine = S.templates || [];
  const item = (x, i, k) => html`<button class="tpl" data-${raw(k)}="${i}" aria-current="${k === 'mine' && tpl.id === x.id}"><b><bdi>${x.name || t('Unnamed label')}</bdi></b><small class="num">${size(x.widthMm, x.heightMm)}</small></button>`;
  const el = put($('#tpls'), html`<div class="top"><h3>${t('My labels')}</h3>${helpButton('labels')}</div>${mine.length ? mine.map((x, i) => item(x, i, 'mine')) : html`<p class="hint" style="padding:0 8px">${t('Nothing saved yet.')}</p>`}<h3>${t('Start from')}</h3>${starters().map((x, i) => item(x, i, 'start'))}<h3>${t('File')}</h3><button class="tpl" data-io="in"><b>${t('Import')}</b></button><button class="tpl" data-io="out"><b>${t('Export')}</b></button>`);
  el.onclick = e => {
    const b = e.target.closest('.tpl'); if (!b) return;
    if (b.dataset.io) return b.dataset.io === 'in' ? importFile() : exportFile();
    const x = b.dataset.mine ? mine[+b.dataset.mine] : starters()[+b.dataset.start];
    ask(() => { use(x); setPref('draft', null); toolbar(); side(); all(); });
  };
}
// ask lets the user keep unsaved work before another label is opened.
function ask(next) {
  if (!dirty() || (!tpl.elements.length && !tpl.id)) return next();
  const g = open(html`<div class="dh"><h2>${t('Save changes to this label?')}</h2><p><bdi>${tpl.name || t('Unnamed label')}</bdi></p></div><div class="df"><span class="sp"></span><button class="btn" data-close>${t('Cancel')}</button><button class="btn" id="drop">${t('Do not save')}</button><button class="btn main" id="keep">${t('Save')}</button></div>`);
  $('#drop', g).onclick = () => { close(); next(); };
  $('#keep', g).onclick = async () => { close(); if (await save()) next(); };
}
function toolbar() {
  const known = SIZES.some(([w, h]) => w === tpl.widthMm && h === tpl.heightMm);
  const el = put($('#bar'), html`<input class="name" value="${tpl.name || ''}" placeholder="${t('Name of the label')}" aria-label="${t('Name of the label')}" maxlength="80"><select aria-label="${t('Label size')}" id="size">${SIZES.map(([w, h]) => html`<option value="${w}x${h}" ${w === tpl.widthMm && h === tpl.heightMm ? raw('selected') : ''}>${size(w, h)}</option>`)}<option value="" ${known ? '' : raw('selected')}>${t('Own size')}</option></select>
    <span id="own" class="line" style="display:${known ? 'none' : 'flex'};gap:5px;align-items:center"><input class="mm" type="number" id="sw" min="5" max="300" step="0.5" value="${tpl.widthMm}" aria-label="${t('Width in mm')}">×<input class="mm" type="number" id="sh" min="5" max="300" step="0.5" value="${tpl.heightMm}" aria-label="${t('Height in mm')}"></span>
    <span class="sp"></span><button class="btn ghost icon" id="un" title="${t('Undo')} (Ctrl+Z)" aria-label="${t('Undo')}">${icon('undo')}</button><button class="btn ghost icon" id="re" title="${t('Redo')} (Ctrl+Y)" aria-label="${t('Redo')}">${icon('redo')}</button><hr>${tpl.id && html`<button class="btn ghost icon" id="rm" title="${t('Delete this label')}" aria-label="${t('Delete this label')}">${icon('clean')}</button>`}<button class="btn" id="sv">${t('Save')}</button><button class="btn main" id="pr">${icon('printer')}${t('Print')}</button>`);
  $('.name', el).oninput = e => { tpl.name = e.target.value; changed(); };
  $('#size', el).onchange = e => { const v = e.target.value; $('#own').style.display = v ? 'none' : 'flex'; if (v) { mark(); [tpl.widthMm, tpl.heightMm] = v.split('x').map(Number); changed(true); } };
  for (const [id, k] of [['#sw', 'widthMm'], ['#sh', 'heightMm']]) $(id, el).onchange = e => { mark(); tpl[k] = Math.max(5, Math.min(300, +e.target.value || tpl[k])); e.target.value = tpl[k]; changed(true); };
  $('#un', el).onclick = () => step(undo, redo); $('#re', el).onclick = () => step(redo, undo);
  $('#sv', el).onclick = save; $('#pr', el).onclick = () => openPrint(sample || S.sel, structuredClone(dirty() ? { ...tpl, id: '' } : tpl));
  const rm = $('#rm', el); if (rm) rm.onclick = remove;
}
function buttons() { const u = $('#un'); if (!u) return; u.disabled = !undo.length; $('#re').disabled = !redo.length; $('#sv').disabled = !dirty() && !!tpl.id; }
function under() {
  const ds = (S.snap?.disks || []).filter(d => !isEmpty(d));
  if (!ds.some(d => d.key === sample)) sample = '';
  const el = put($('#under'), html`<span>${t('Preview with')}</span><select aria-label="${t('Preview with')}"><option value="">${t('Example data')}</option>${ds.map(d => html`<option value="${d.key}" ${d.key === sample ? raw('selected') : ''}>${d.model || t('Unnamed disk')}</option>`)}</select><span class="sp" style="flex:1"></span><span id="perr" class="err"></span>`);
  $('select', el).onchange = e => { sample = e.target.value; picture(); };
}
function fitScale() { const s = $('#stage'); if (!s) return; scale = Math.max(1.5, Math.min(16, (s.clientWidth - 70) / tpl.widthMm, (s.clientHeight - 70) / tpl.heightMm)); const h = $('#sheet'); h.style.width = tpl.widthMm * scale + 'px'; h.style.height = tpl.heightMm * scale + 'px'; }
async function picture() {
  const c = $('#sheet canvas'); if (!c) return;
  const e = await paintLabel(c, tpl, labelData(disk(sample), t('Note')), Math.max(dpi(), scale * 25.4 * devicePixelRatio));
  const p = $('#perr'); if (p) p.textContent = e[0] || '';
}
function boxes(guides = []) {
  const el = $('#els'); if (!el) return;
  const f = el.contains(document.activeElement);
  put(el, html`${tpl.elements.map((e, i) => html`<div class="el ${i === cur ? 'on' : ''}" data-i="${i}" tabindex="0" role="button" aria-label="${t(NAMES[e.type] || e.type)}" aria-pressed="${i === cur}" style="left:${e.x * scale}px;top:${e.y * scale}px;width:${e.w * scale}px;height:${Math.max(e.h * scale, 3)}px">${i === cur ? (e.type === 'line' ? ['e', 's'] : ['nw', 'ne', 'sw', 'se', 'e', 's']).map(h => html`<b data-h="${h}"></b>`) : ''}</div>`)}${guides.map(([a, v]) => html`<div class="guide" style="${a === 'x' ? `left:${v * scale}px;top:0;bottom:0;width:1px` : `top:${v * scale}px;left:0;right:0;height:1px`}"></div>`)}`);
  if (f && cur >= 0) $(`.el[data-i="${cur}"]`, el)?.focus({ preventScroll: true });
}
function pickEl(i) { cur = i; boxes(); props(); }

/* ---- mouse and keyboard ---- */
function down(e) {
  const box = e.target.closest('.el'); if (!box) { pickEl(-1); return; }
  const i = +box.dataset.i, h = e.target.dataset.h;
  e.preventDefault();
  if (i !== cur) pickEl(i);
  $(`.el[data-i="${i}"]`)?.focus({ preventScroll: true });
  const el = tpl.elements[i], o = { ...el }, x0 = e.clientX, y0 = e.clientY; let moved = false;
  const sx = [0, tpl.widthMm / 2, tpl.widthMm], sy = [0, tpl.heightMm / 2, tpl.heightMm];
  tpl.elements.forEach((q, k) => { if (k !== i) { sx.push(q.x, q.x + q.w / 2, q.x + q.w); sy.push(q.y, q.y + q.h / 2, q.y + q.h); } });
  const snap = (v, list, parts) => { let best = null; for (const p of parts) for (const s of list) { const d = s - (v + p); if (Math.abs(d) < 5 / scale && (!best || Math.abs(d) < Math.abs(best.d))) best = { d, s }; } return best; };
  const move = m => {
    const dx = (m.clientX - x0) / scale, dy = (m.clientY - y0) / scale, g = [];
    if (!moved) { if (Math.hypot(m.clientX - x0, m.clientY - y0) < 3) return; mark(); moved = true; }
    if (!h) {
      el.x = o.x + dx; el.y = o.y + dy;
      if (!m.altKey) { const a = snap(el.x, sx, [0, el.w / 2, el.w]), b = snap(el.y, sy, [0, el.h / 2, el.h]); if (a) { el.x += a.d; g.push(['x', a.s]); } if (b) { el.y += b.d; g.push(['y', b.s]); } }
    } else {
      let l = o.x, r = o.x + o.w, tp = o.y, b = o.y + o.h; const min = o.type === 'line' ? .1 : 1;
      if (/w/.test(h)) l = Math.min(r - min, l + dx); if (/e/.test(h)) r = Math.max(l + min, r + dx);
      if (/n/.test(h)) tp = Math.min(b - min, tp + dy); if (/s/.test(h)) b = Math.max(tp + min, b + dy);
      if (!m.altKey) { if (/[we]/.test(h)) { const a = snap(/w/.test(h) ? l : r, sx, [0]); if (a) { if (/w/.test(h)) l += a.d; else r += a.d; g.push(['x', a.s]); } } if (/^[ns]/.test(h)) { const a = snap(/n/.test(h) ? tp : b, sy, [0]); if (a) { if (/n/.test(h)) tp += a.d; else b += a.d; g.push(['y', a.s]); } } }
      Object.assign(el, { x: l, y: tp, w: Math.max(min, r - l), h: Math.max(min, b - tp) });
    }
    for (const k of ['x', 'y', 'w', 'h']) el[k] = Math.round(el[k] * 20) / 20;
    boxes(g); picture(); numbers();
  };
  const up = () => { removeEventListener('pointermove', move); removeEventListener('pointerup', up); removeEventListener('pointercancel', up); boxes(); if (moved) changed(); };
  addEventListener('pointermove', move); addEventListener('pointerup', up); addEventListener('pointercancel', up);
}
document.addEventListener('keydown', e => {
  if (S.page !== 'labels' || !tpl || $('dialog[open]')) return;
  const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName), c = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
  if (c && k === 's') { e.preventDefault(); save(); return; }
  if (c && k === 'p') { e.preventDefault(); $('#pr').click(); return; }
  if (typing) return;
  const f = e.target.closest?.('.el'); if (f && +f.dataset.i !== cur && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); pickEl(+f.dataset.i); return; }
  if (c && k === 'z') { e.preventDefault(); e.shiftKey ? step(redo, undo) : step(undo, redo); } else if (c && k === 'y') { e.preventDefault(); step(redo, undo); }
  const el = tpl.elements[cur]; if (!el) return;
  const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
  if (d) { e.preventDefault(); if (Date.now() - last > 800) mark(); last = Date.now(); const s = e.shiftKey ? 2 : .25; el.x = Math.round((el.x + d[0] * s) * 20) / 20; el.y = Math.round((el.y + d[1] * s) * 20) / 20; changed(); numbers(); }
  else if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); act('del'); }
  else if (e.key === 'Escape') pickEl(-1);
  else if (c && k === 'd') { e.preventDefault(); act('dup'); }
});

/* ---- properties ---- */
function act(a) {
  const E = tpl.elements, el = E[cur]; if (!el) return;
  mark();
  if (a === 'del') { E.splice(cur, 1); cur = -1; }
  else if (a === 'dup') { E.push({ ...structuredClone(el), x: r1(el.x + 1.5), y: r1(el.y + 1.5) }); cur = E.length - 1; }
  else if (a === 'front') { E.push(...E.splice(cur, 1)); cur = E.length - 1; }
  else if (a === 'back') { E.unshift(...E.splice(cur, 1)); cur = 0; }
  else if (a === 'turn') { el.rotation = ((el.rotation || 0) + 90) % 360; const cx = el.x + el.w / 2, cy = el.y + el.h / 2;[el.w, el.h] = [el.h, el.w]; el.x = r1(cx - el.w / 2); el.y = r1(cy - el.h / 2); }
  changed(true);
}
async function addEl(type) {
  const W = tpl.widthMm, H = tpl.heightMm, q = Math.min(W, H) * .5, n = { type, x: r1(W * .1), y: r1(H * .1) };
  if (type === 'text') Object.assign(n, { text: '{model}', w: r1(W * .8), h: r1(Math.min(5, H * .4)), size: 10 });
  else if (type === 'qr') Object.assign(n, { text: '{model}\nS/N {serial}\n{capacity}\n{health} {status}', w: r1(q), h: r1(q) });
  else if (type === 'barcode') Object.assign(n, { text: '{serial}', w: r1(W * .8), h: r1(Math.min(12, H * .45)) });
  else if (type === 'line') Object.assign(n, { w: r1(W * .8), h: .3 });
  else if (type === 'rect') Object.assign(n, { w: r1(W * .5), h: r1(H * .4), thickness: .3 });
  else if (type === 'gauge') Object.assign(n, { w: r1(W * .8), h: 2.5 });
  else Object.assign(n, { src: '{logo}', w: r1(W * .35), h: r1(H * .3) });
  mark(); tpl.elements.push(n); cur = tpl.elements.length - 1; changed(true);
  const ta = $('#props textarea'); if (ta) { ta.focus(); ta.select(); }
}
function numbers() { const el = tpl.elements[cur]; if (el) for (const k of ['x', 'y', 'w', 'h']) { const i = $(`#props [name=${k}]`); if (i && i !== document.activeElement) i.value = r1(el[k] * 10) / 10; } }
const check = (n, v, l) => html`<label class="check small"><input type="checkbox" name="${n}" ${v ? raw('checked') : ''}><span>${l}</span></label>`;
function props() {
  const p = $('#props'); if (!p) return;
  const el = tpl.elements[cur];
  if (!el) {
    put(p, html`<h3>${t('Add to the label')}</h3><div class="props" style="display:grid;gap:6px">${ADD.map(([a, i, n]) => html`<button class="btn" data-add="${a}" style="justify-content:flex-start;margin:0">${icon(i)}${t(n)}</button>`)}</div><p class="hint">${t('Click a part of the label to change it. Drag to move it, drag the corners to resize it.')}</p>`);
  } else {
    const txt = ['text', 'qr', 'barcode'].includes(el.type);
    put(p, html`<div class="line" style="justify-content:space-between"><h3>${t(NAMES[el.type])}</h3><button class="btn ghost sm" data-act="none">${icon('plus')}${t('Add')}</button></div>
    ${txt && html`<label class="field">${t('Content')}<textarea name="text" rows="${el.type === 'barcode' ? 1 : 3}" spellcheck="false">${el.text || ''}</textarea></label><label class="field"><select name="insert" aria-label="${t('Insert a field')}"><option value="">${t('Insert a field…')}</option>${FIELDS.map(([k, n]) => html`<option value="{${k}}">${t(n)}</option>`)}</select></label>`}
    ${el.type === 'text' && html`<div class="four"><label class="field">${t('Size (pt)')}<input name="size" type="number" min="3" max="200" step="0.5" value="${el.size || 9}"></label><label class="field">${t('Font')}<select name="font">${Object.keys(FONTS).map(k => html`<option value="${k}" ${(el.font || 'sans') === k ? raw('selected') : ''}>${t(FONT_NAMES[k])}</option>`)}</select></label></div>
      <div class="line"><div class="seg">${['left', 'center', 'right'].map(a => html`<button data-align="${a}" aria-pressed="${(el.align || 'left') === a}" aria-label="${{ left: t('Align left'), center: t('Centre'), right: t('Align right') }[a]}">${icon(a)}</button>`)}</div><div class="seg"><button data-flag="bold" aria-pressed="${!!el.bold}" aria-label="${t('Bold')}"><b>B</b></button><button data-flag="italic" aria-pressed="${!!el.italic}" aria-label="${t('Italic')}"><i>I</i></button></div></div>
      <div style="display:grid;gap:8px">${check('fit', el.fit !== false, t('Shrink long text to fit'))}${check('wrap', el.wrap, t('Break into several lines'))}${check('invert', el.invert, t('White on black'))}</div>`}
    ${el.type === 'barcode' && check('showText', el.showText !== false, t('Show the text below'))}
    ${el.type === 'image' && html`<div class="line"><button class="btn sm" data-act="pic">${t('Choose a picture')}</button><button class="btn sm" data-act="logo" ${el.src === '{logo}' ? raw('disabled') : ''}>${t('Use the logo')}</button></div><label class="field">${t('Darkness')}<input type="range" name="threshold" min="20" max="240" value="${el.threshold ?? 160}"></label>${check('dither', el.dither, t('Show shades as dots'))}`}
    ${el.type === 'rect' && html`<div class="four"><label class="field">${t('Thickness (mm)')}<input type="number" name="thickness" min="0.1" max="10" step="0.1" value="${el.thickness ?? .3}"></label><label class="field">${t('Rounding (mm)')}<input type="number" name="radius" min="0" max="50" step="0.5" value="${el.radius || 0}"></label></div>${check('filled', el.filled, t('Filled'))}`}
    <div class="four">${[['x', t('From left (mm)')], ['y', t('From top (mm)')], ['w', t('Width (mm)')], ['h', t('Height (mm)')]].map(([k, l]) => html`<label class="field">${l}<input type="number" name="${k}" step="0.1" value="${r1(el[k] * 10) / 10}"></label>`)}</div>
    <div class="line"><button class="btn ghost icon sm" data-act="dup" title="${t('Duplicate')} (Ctrl+D)" aria-label="${t('Duplicate')}">${icon('copy')}</button><button class="btn ghost icon sm" data-act="turn" title="${t('Turn by 90°')}" aria-label="${t('Turn by 90°')}">${icon('refresh')}</button><button class="btn ghost icon sm" data-act="front" title="${t('Bring to front')}" aria-label="${t('Bring to front')}">${icon('front')}</button><button class="btn ghost icon sm" data-act="back" title="${t('Send to back')}" aria-label="${t('Send to back')}">${icon('back')}</button><button class="btn ghost icon sm" data-act="del" title="${t('Delete')} (Del)" aria-label="${t('Delete')}">${icon('clean')}</button></div>`);
  }
  p.onclick = async e => {
    const b = e.target.closest('button'); if (!b) return; const d = b.dataset;
    if (d.add) addEl(d.add);
    else if (d.align) { mark(); el.align = d.align; changed(true); }
    else if (d.flag) { mark(); el[d.flag] = !el[d.flag]; changed(true); }
    else if (d.act === 'none') pickEl(-1);
    else if (d.act === 'logo') { mark(); el.src = '{logo}'; changed(true); }
    else if (d.act === 'pic') { const u = await pickImage(); if (u) { mark(); el.src = u; changed(true); } }
    else if (d.act) act(d.act);
  };
  p.oninput = e => {
    const { name, type, value, checked } = e.target; if (!name || !el) return;
    if (name === 'insert') { const ta = $('textarea', p); mark(); ta.setRangeText(value, ta.selectionStart, ta.selectionEnd, 'end'); el.text = ta.value; e.target.value = ''; ta.focus(); changed(); return; }
    if (type === 'number' && (value === '' || isNaN(+value))) return;
    if (Date.now() - last > 800) mark(); last = Date.now();
    el[name] = type === 'checkbox' ? checked : type === 'number' || type === 'range' ? (name === 'w' || name === 'h' ? Math.max(.1, +value) : +value) : value;
    changed();
  };
}

/* ---- saving and files ---- */
async function save() {
  if (!tpl.name?.trim()) { toast(t('Give the label a name first.'), true); $('.name')?.focus(); return false; }
  try { const x = await api('/api/templates', { ...tpl, name: tpl.name.trim() }); tpl = x; tpl.elements ||= []; clean = JSON.stringify(tpl); setPref('draft', null); setPref('template', x.id); await templates(true); toolbar(); side(); all(); toast(t('Label saved.')); return true; }
  catch (e) { toast(e.message, true); return false; }
}
function remove() {
  const g = open(html`<div class="dh"><h2>${t('Delete this label?')}</h2><p><bdi>${tpl.name}</bdi></p></div><div class="df"><span class="sp"></span><button class="btn" data-close>${t('Cancel')}</button><button class="btn danger" id="yes">${t('Delete')}</button></div>`);
  $('#yes', g).onclick = async () => { close(); try { await api('/api/templates/delete', { id: tpl.id }); await templates(true); use(S.templates[0] || starters()[0]); setPref('draft', null); toolbar(); side(); all(); toast(t('Label deleted.')); } catch (e) { toast(e.message, true); } };
}
function exportFile() {
  const a = document.createElement('a'), { id, ...x } = tpl;
  a.href = URL.createObjectURL(new Blob([JSON.stringify(x, null, 2)], { type: 'application/json' }));
  a.download = (tpl.name || 'label').replace(/[\\/:*?"<>|]/g, '_') + '.json'; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 5000);
}
function importFile() {
  const i = document.createElement('input'); i.type = 'file'; i.accept = '.json,application/json';
  i.onchange = async () => {
    try {
      const x = JSON.parse(await i.files[0].text());
      if (!(x.widthMm >= 5 && x.heightMm >= 5 && Array.isArray(x.elements)) || x.elements.some(e => !NAMES[e?.type] || ['x', 'y', 'w', 'h'].some(k => typeof e[k] !== 'number') || (e.src && !/^(\{logo\}|data:image\/(png|jpeg);base64,)/.test(e.src)))) throw 0;
      delete x.id; ask(() => { use(x); clean = ''; toolbar(); side(); all(); });
    } catch { toast(t('This file is not a label.'), true); }
  };
  i.click();
}
