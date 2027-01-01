// Explanations that open on top of everything: how a page is used, what the
// clean-up levels remove and which USB devices Windows sees.
import { $, $$, html, raw, icon, api, put, bar, note, update } from './ui.js';
import { t, tb, K, date, num } from './i18n.js';
import { S } from './store.js';

function popup(title, text, body) {
  const d = put($('#pop'), html`<div class="dh"><h2>${title}</h2>${text ? html`<p>${text}</p>` : ''}</div><div class="db">${body}</div><div class="df"><span class="sp"></span><button class="btn main" type="button">${t('OK')}</button></div>`);
  $('.df .btn', d).onclick = () => d.close();
  if (!d.open) d.showModal();
  $('.db', d).scrollTop = 0;
  return d;
}

/* ---- how to use a page ---- */
const HELP = {
  disks: [K('Disks'), [
    [K('Check a disk'), K('Connect the disk and wait a few seconds. Click it in the list: the big number shows its health, and the text next to it says whether you can still use it.')],
    [K('Print a label'), K('Click "Print label" at the top right. Model, serial number and health are filled in by themselves.')],
    [K('Empty a disk'), K('"Delete all partitions" takes seconds. "Erase completely" overwrites everything and is the right choice before a disk leaves your hands.')],
    [K('Install a system'), K('Choose Windows, Proxmox or Linux, a name and a password. The program installs everything by itself. Then put the disk into the computer and switch it on.')],
    [K('Take the disk out'), K('When the work is done, click "Remove safely" and wait for the message. While something is running, you can also tick "Switch off the computer when everything is finished".')],
    [K('Protection'), K('Before anything is erased you type the last characters of the serial number. The disk that Windows runs from is always locked.')]]],
  systems: [K('Systems'), [
    [K('Find a system'), K('Type a part of the name, or show one kind only. "Debloat" shows the images from which the unneeded things are already removed.')],
    [K('Get an image'), K('Download a system from the list or add your own ISO file. Every download is checked before you can use it.')],
    [K('Make a clean ISO'), K('Choose a Windows image, the edition and one or more levels. You get one ISO file per level, without the apps you do not need.')],
    [K('Use the clean ISO'), K('Install it on a disk with this program, or copy it to a USB drive with Ventoy and start any computer from it.')]]],
  labels: [K('Labels'), [
    [K('Choose a template'), K('The templates are on the left. Start with one of them or make an empty one, and set the size of your label.')],
    [K('Add and move things'), K('Add text, QR codes, barcodes, lines and pictures with the buttons next to the label. Drag them with the mouse, or click one to change its size and font.')],
    [K('Use the data of the disk'), K('Insert fields such as model, serial number or health. When you print, they are replaced by the values of the disk.')],
    [K('Print'), K('Choose a disk below the label to see it with real data. Print one label first and compare it, then print the rest.')]]],
  printer: [K('Printer'), [
    [K('Connect the printer'), K('Switch the printer on and click "Search for printers". Connect it with a USB cable if you can: that is the fastest and most reliable way.')],
    [K('Bluetooth'), K('The printer must not be connected to a phone at the same time. If it is not found, switch it off and on and search again.')],
    [K('Set the label'), K('Choose the size of the label in the printer and how dark it prints. Print a test label to check the position.')]]],
  settings: [K('Settings'), [
    [K('Language and appearance'), K('The program speaks 32 languages and follows the light or dark mode of Windows, unless you choose one here.')],
    [K('Where files are kept'), K('The folder for downloads is set on the page "Systems". Choose a drive with enough space, because images are several gigabytes in size.')]]],
};
export const helpButton = page => html`<button class="btn ghost icon" type="button" data-help="${page}" title="${t('How does this work?')}" aria-label="${t('How does this work?')}">${icon('help')}</button>`;
function help(page) {
  const [title, list] = HELP[page];
  popup(t(title), t('How does this work?'), html`<dl class="how">${list.map(([a, b]) => html`<div><dt>${t(a)}</dt><dd>${t(b)}</dd></div>`)}</dl>`);
}

/* ---- clean-up levels ---- */
const ORIGINAL = K('The system exactly as its makers deliver it.');
const UNIX = [ORIGINAL, K('No reports to the makers and no advertising. Everything else stays.'), K('Also without Snap, Bluetooth, modem, printing and web administration, as far as the system brings them.'), K('Also without services and tools that a server rarely needs.'), K('Only the operating system. Manuals, Wi-Fi tools and all extras are gone. Updates, network and remote access work.')];
const TEXT = {
  windows: [K('Windows exactly as Microsoft delivers it.'), K('Advertising, suggestions, games, news, Copilot and trial apps are gone. Everything else stays.'), K('Also without OneDrive and the apps that hardly anyone needs. Store, Photos, Calculator, Paint and the media player stay.'), K('Only Store, Edge and a few basic tools stay. Old Windows parts, usage data and background services are off.'), K('Only the operating system. Store, Edge and all apps are gone. Updates, Defender, firewall, network and remote access work.')],
  server: [K('Windows exactly as Microsoft delivers it.'), K('No suggestions, and Server Manager does not open by itself. Everything else stays.'), K('Also without Azure Arc and OneDrive.'), K('Also without old Windows parts, usage data and services that a server does not need.'), K('Only the operating system. Edge and all extra apps are gone. Updates, Defender, firewall, network and remote access work.')],
  debian: UNIX, ubuntu: UNIX, rhel: UNIX,
  pve: [ORIGINAL, K('Updates work without a subscription.'), K('Also without the services for high availability. A single server does not need them, a cluster does.')],
};
const NAMES = [K('Original'), K('Basic'), K('Standard'), K('Aggressive'), K('Max')];
export const levels = system => TEXT[system].map((text, n) => [n, NAMES[n], text]);

export async function explainLevel(system, level) {
  const d = popup(t('What is removed?'), '', bar(-1));
  let info;
  try { info = (S.clean ||= await api('/ops/clean'))[system]; } catch (e) { put($('.db', d), note('crit', e.message)); return; }
  const list = levels(system);
  (function draw(n) {
    const gone = new Map();
    for (const l of info.levels) if (l.level <= n) for (const g of l.groups) gone.set(g.title, [...gone.get(g.title) || [], ...g.items.map(x => [x, l.level === n])]);
    put($('.db', d), html`<div class="seg" role="group" aria-label="${t('What should be removed?')}">${list.slice(1).map(([i, name]) => html`<button type="button" data-n="${i}" aria-pressed="${i === n}">${t(name)}</button>`)}</div>
      <p class="lead">${t(list[n][2])}</p>
      ${[...gone].map(([title, items]) => html`<section class="gone"><h3>${tb(title)} <span>${num(items.length)}</span></h3><ul>${items.map(([x, fresh]) => html`<li class="${fresh && n > 1 ? 'new' : ''} ${title === 'Settings' ? 'set' : ''}">${icon(title === 'Settings' ? 'settings' : 'close')}<span dir="auto">${tb(x)}</span></li>`)}</ul></section>`)}
      ${n > 1 && html`<p class="hint legend">${t('Bold entries are new in this level. The levels before it already remove the rest.')}</p>`}
      <section class="gone stays"><h3>${t('This always stays')}</h3><ul>${info.stays.map(x => html`<li>${icon('check')}<span dir="auto">${tb(x)}</span></li>`)}</ul></section>`);
    for (const b of $$('.seg button', d)) b.onclick = () => { draw(+b.dataset.n); $(`.seg [data-n="${b.dataset.n}"]`, d).focus(); };
  })(Math.max(1, level));
}
export const levelButton = (system, level) => html`<button class="link more" type="button" data-level="${level}" data-system="${system}">${icon('help')}${t('What is removed?')}</button>`;

/* ---- why is my disk not there ---- */
const STATE = { ok: ['good', K('Connected')], silent: ['crit', K('Does not answer')], gone: ['', K('Not connected')] };
async function usb() {
  const d = popup(t('What Windows sees on USB'), t('Switch the device off and on while this window is open. If nothing changes here, no signal from it reaches the computer, and no program can show its disks.'), html`<div id="usb">${bar(-1)}</div>
    <section class="card pad help"><h3>${t('Nothing changes?')}</h3><ol>
      <li>${t('Check that the lamp of the device is on. 3.5 inch disks need its power adapter.')}</li>
      <li>${t('Copy stations have a mode for copying without a computer. In that mode they do not show up. Switch it to PC mode or switch the device off and on without pressing the copy button.')}</li>
      <li>${t('Use another USB cable and a port directly on the computer, not a hub.')}</li></ol></section>`);
  const since = new Map();
  for (let first = true; d.open && $('#usb', d); first = false) {
    try {
      const l = await api('/ops/usb') || [], box = $('#usb', d);
      if (!box) return;
      const id = x => x.name + x.port + x.state;
      for (const k of since.keys()) if (!l.some(x => id(x) === k)) since.delete(k);
      for (const x of l) if (!since.has(id(x))) since.set(id(x), first ? 0 : Date.now());
      const where = x => x.state === 'gone' ? x.left && !x.left.startsWith('0001') ? t('Last seen: {0}', date(x.left)) : '' : x.state === 'silent' ? t('Something is plugged in, but it does not answer. Check the power adapter, the cable and the port.')
        + (x.arrived.startsWith('0001') ? '' : ' ' + t('Plugged in since {0}. If you connected your device later, this is a different one.', date(x.arrived))) : x.hub ? t('Connected through a USB hub') : t('Connected directly to the computer');
      update(box, html`<ul class="rows card">${l.map(x => html`<li class="${Date.now() - since.get(id(x)) < 9000 ? 'fresh' : ''}">${icon('usb')}<div class="grow"><b dir="auto">${x.name || t('Unknown USB device')}</b><small>${where(x)}</small></div><span class="state ${STATE[x.state][0]}"><i class="dot"></i>${t(STATE[x.state][1])}</span></li>`)}${!l.length && html`<li>${t('Windows sees no USB storage device.')}</li>`}</ul>`);
    } catch (e) { const box = $('#usb', d); if (box) put(box, note('crit', e.message)); }
    await wait(2000);
  }
}
const wait = ms => new Promise(r => setTimeout(r, ms));

document.addEventListener('click', e => {
  const b = e.target.closest('[data-help],[data-level],[data-usb]');
  if (!b) return;
  e.preventDefault();
  if (b.dataset.help) help(b.dataset.help); else if (b.dataset.level) explainLevel(b.dataset.system, +b.dataset.level); else usb();
});
