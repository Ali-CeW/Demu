import { $, html, raw, icon, api, toast, update } from './ui.js';
import { t, LANGS, setLang, lang } from './i18n.js';
import { S } from './store.js';
import { logo } from './label.js';
import { rebuild } from './main.js';
import { helpButton } from './help.js';

export const theme = () => { const v = S.settings.theme; document.documentElement.dataset.theme = v === 'dark' || (v !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches) ? 'dark' : 'light'; };
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', theme);

export function mount(el) {
  el.innerHTML = '<div class="page"><div class="in" id="set"></div></div>';
  $('#set').onchange = change; $('#set').onclick = click;
  draw();
}
const row = (a, b, c) => html`<div class="row"><div class="grow"><b>${a}</b>${b && html`<small>${b}</small>`}</div><div class="ctl">${c}</div></div>`;
export function draw() {
  const el = $('#set'), s = S.settings; if (!el) return;
  update(el, html`<div class="head"><div><h1>${t('Settings')}</h1></div>${helpButton('settings')}</div>
  <section class="card">${row(t('Language'), lang === 'en' ? '' : 'Language', html`<select name="language" data-id="lang" aria-label="${t('Language')}"><option value="">${t('Same as Windows')}</option>${LANGS.map(([c, n]) => html`<option value="${c}" ${s.language === c ? raw('selected') : ''}>${n}</option>`)}</select>`)}
    ${row(t('Appearance'), '', html`<div class="seg" role="group" aria-label="${t('Appearance')}">${[['', t('Same as Windows')], ['light', t('Light')], ['dark', t('Dark')]].map(([v, n]) => html`<button data-theme-v="${v}" data-id="t${v}" aria-pressed="${(s.theme || '') === v}">${n}</button>`)}</div>`)}</section>
  <section class="sec"><h2>${t('Labels')}</h2><div class="card">${row(t('Company name'), t('Used by labels that contain the company field.'), html`<input name="company" data-id="co" maxlength="60" value="${s.company}" aria-label="${t('Company name')}">`)}
    ${row(t('Logo'), t('PNG or JPEG. Labels show it in black and white.'), html`<img src="${logo()}" alt="" style="height:34px;max-width:110px;object-fit:contain"><button class="btn sm" data-do="logo" data-id="logo">${t('Change')}</button>${s.logo && html`<button class="btn ghost sm" data-do="nologo" data-id="nologo">${t('Reset')}</button>`}`)}</div></section>
  <section class="sec"><h2>${t('Downloads')}</h2><div class="card">${row(t('Mirror address'), t('The server that installation images are downloaded from. Leave empty for mirror.olfe.tr.'), html`<input name="mirror" data-id="mi" placeholder="https://mirror.olfe.tr" value="${s.mirror}" aria-label="${t('Mirror address')}" spellcheck="false">`)}</div></section>
  <section class="sec"><h2>${t('About')}</h2><div class="card"><div class="row"><img src="/ui/icon.png" alt="" style="width:40px;border-radius:9px"><div class="grow"><b>Olfe Disk Sentinel ${s.version || ''}</b><small>${t('Free and open source under the MIT licence. Installing systems uses QEMU, which is licensed under the GPL.')}</small></div><button class="btn sm" data-do="licences" data-id="lic">${t('Licences')}</button></div></div></section>`);
}
async function save(o) {
  const old = S.settings;
  S.settings = { ...old, ...o };
  try { S.settings = await api('/ops/settings', S.settings); } catch (e) { S.settings = old; toast(e.message, true); draw(); return false; }
  return true;
}
async function change(e) {
  const n = e.target.name; if (!n) return;
  if (!await save({ [n]: e.target.value.trim() })) return;
  if (n === 'language') { await setLang(S.settings.language); rebuild(); }
  if (n === 'mirror') S.catalog = null;
  toast(t('Saved.'));
}
async function click(e) {
  const v = e.target.closest('[data-theme-v]'); if (v) { if (await save({ theme: v.dataset.themeV })) { theme(); draw(); } return; }
  const a = e.target.closest('[data-do]')?.dataset.do;
  if (a === 'nologo') { if (await save({ logo: '' })) draw(); }
  else if (a === 'logo') { const u = await pickImage(); if (u && await save({ logo: u })) draw(); }
  else if (a === 'licences') { const { open } = await import('./ui.js'); const x = await (await fetch('/ui/licences.txt')).text(); open(html`<div class="dh"><h2>${t('Licences')}</h2></div><div class="db"><div class="log" style="max-height:55vh">${x}</div></div><div class="df"><span class="sp"></span><button class="btn main" data-close>${t('Close')}</button></div>`, true); }
}
// pickImage returns a picture as a data URL, scaled down to what a label can show.
export function pickImage() {
  return new Promise(done => {
    const i = document.createElement('input'); i.type = 'file'; i.accept = 'image/png,image/jpeg';
    i.oncancel = () => done(null);
    i.onchange = async () => {
      const f = i.files[0]; if (!f) return done(null);
      try {
        const b = await createImageBitmap(f), k = Math.min(1, 900 / Math.max(b.width, b.height)), c = document.createElement('canvas');
        c.width = Math.max(1, Math.round(b.width * k)); c.height = Math.max(1, Math.round(b.height * k));
        const g = c.getContext('2d'); g.imageSmoothingQuality = 'high'; g.drawImage(b, 0, 0, c.width, c.height);
        let u = c.toDataURL('image/png');
        if (u.length > 680000) { g.globalCompositeOperation = 'destination-over'; g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); u = c.toDataURL('image/jpeg', .85); }
        done(u);
      } catch { toast(t('This file is not a picture that can be used.'), true); done(null); }
    };
    i.click();
  });
}
