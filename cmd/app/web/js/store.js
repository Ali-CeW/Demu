// State shared by the screens.
export const S = {
  snap: null, sel: null, plans: {}, jobs: [], power: { on: false, left: -1 }, drives: null, page: 'disks', showHidden: false,
  settings: { language: '', theme: '', mirror: '', company: '', logo: '' },
  printer: null, templates: null, library: null, catalog: null, choices: null,
};
export const isEmpty = d => !d?.sizeBytes; // a card reader or dock bay without a disk
export const disk = k => S.snap?.disks.find(d => d.key === k);
export const job = k => S.jobs.find(j => j.key === k);
export const running = k => job(k)?.state === 'running';
const subs = [];
export const onRender = f => subs.push(f);
export const render = () => subs.forEach(f => f());
// Small remembered choices. They live in the settings file because the address of
// the window changes at every start, which would make localStorage forget them.
export const pref = k => S.settings.prefs?.[k];
export function setPref(k, v) {
  (S.settings.prefs ||= {})[k] = v;
  fetch('/ops/prefs', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key: k, value: v ?? null }) }).catch(() => {});
}
