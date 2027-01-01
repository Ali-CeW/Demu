// The label at the top: shows the values of the chosen disk, or the variables behind them.
const data = JSON.parse(document.getElementById('disks').textContent), label = document.querySelector('.label'), buttons = [...document.querySelectorAll('.pick button')], sw = document.querySelector('.sw input');
let now = 0;
function show(animate) {
  const d = data[sw.checked ? 3 : now];
  label.classList.toggle('vars', sw.checked);
  for (const k of ['t2', 'm', 's', 'c', 'h', 'p', 'st']) label.querySelector('.' + k).textContent = d[k];
  const svg = label.querySelector('svg'); svg.setAttribute('viewBox', `0 0 ${d.q[0]} ${d.q[0]}`); svg.firstElementChild.setAttribute('d', d.q[1]);
  buttons.forEach((b, i) => b.setAttribute('aria-pressed', String(i === now)));
  if (animate) { label.classList.remove('new'); void label.offsetWidth; label.classList.add('new'); }
}
buttons.forEach((b, i) => b.addEventListener('click', () => { now = i; sw.checked = false; show(true); }));
sw.addEventListener('change', () => show(false));
show(false);
