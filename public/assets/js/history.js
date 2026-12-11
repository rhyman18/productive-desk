import { $, el, icon, pickIcon, action, now, dateKey, DAYS, MONTHS } from './util.js';
import { TASK_ICONS, inlineInput } from './today.js';

const filters = { q: '', day: '', page: 1 };
let lastPage = null;
let loadSeq = 0;
let searchTimer;

function dayLabel(key) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (!m) return key;
  const date = new Date(+m[1], +m[2] - 1, +m[3]);
  const year = date.getFullYear() === now().getFullYear() ? '' : ` ${date.getFullYear()}`;
  return `${DAYS[date.getDay()]}, ${date.getDate()} ${MONTHS[date.getMonth()]}${year}`;
}

function removeDone(task) {
  return action(`/api/done/${task.id}`, undefined, 'DELETE').then(load);
}

function editDone(span, task) {
  const input = inlineInput(task.text, 'Kosongkan untuk menghapus', (text) => {
    if (text === task.text) return render(lastPage);
    if (!text) return removeDone(task);
    return action(`/api/done/${task.id}`, { text }, 'PUT').then(load);
  }, () => render(lastPage));
  span.replaceWith(input);
  input.focus();
  input.setSelectionRange(input.value.length, input.value.length);
}

function taskRow(task) {
  const text = el('span', { class: 'tx', tabindex: '0', title: 'Klik untuk edit' }, task.text);
  text.addEventListener('click', () => editDone(text, task));
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); editDone(text, task); } });
  return el('div', { class: 'todo done' },
    el('span', { class: 'box', 'aria-hidden': 'true' }),
    icon(pickIcon(TASK_ICONS, task.text, 'circle-dot')),
    text,
    el('button', { class: 'del', 'aria-label': `Hapus: ${task.text}`, title: 'Hapus', onclick: () => removeDone(task) }, icon('x')));
}

function render(page) {
  lastPage = page;
  filters.page = page.page;
  const rows = page.days.flatMap((d) => [el('h3', { class: 'hday' }, dayLabel(d.day)), ...d.tasks.map(taskRow)]);
  const empty = filters.q || filters.day ? 'Tidak ada task yang cocok' : 'Belum ada task yang selesai';
  $('hdlglist').replaceChildren(...(rows.length ? rows : [el('div', { class: 'todo ph' }, empty)]));
  $('hdlgcount').textContent = page.taskCount ? `${page.taskCount} done · ${page.dayCount} ${page.dayCount === 1 ? 'day' : 'days'}` : '';
  $('hdlgpager').hidden = page.pages <= 1;
  $('hdlgpage').textContent = `${page.page} / ${page.pages}`;
  $('hdlgnewer').disabled = page.page <= 1;
  $('hdlgolder').disabled = page.page >= page.pages;
  $('hdlgdayclear').hidden = !filters.day;
}

// NOTE: searching fires a request per pause in typing, so only the newest response may render.
async function load() {
  const seq = ++loadSeq;
  const params = new URLSearchParams({ page: String(filters.page) });
  if (filters.q) params.set('q', filters.q);
  if (filters.day) params.set('day', filters.day);
  const page = await action(`/api/done?${params}`, undefined, 'GET');
  if (seq !== loadSeq || !Array.isArray(page?.days)) return false;
  render(page);
  return true;
}

async function show(changes) {
  Object.assign(filters, changes);
  if (await load()) $('hdlglist').scrollTop = 0;
}

async function openHistory() {
  $('hdlgq').value = '';
  $('hdlgday').value = '';
  $('hdlgday').max = dateKey(now());
  Object.assign(filters, { q: '', day: '', page: 1 });
  if (!(await load())) return;
  if (!$('histdlg').open) $('histdlg').showModal();
  $('hdlglist').scrollTop = 0;
}

$('todayhist').addEventListener('click', openHistory);
$('hdlgclose').addEventListener('click', () => $('histdlg').close());
$('hdlgq').addEventListener('input', () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => show({ q: $('hdlgq').value.trim(), page: 1 }), 250);
});
$('hdlgday').addEventListener('change', () => show({ day: $('hdlgday').value, page: 1 }));
$('hdlgdayclear').addEventListener('click', () => {
  $('hdlgday').value = '';
  show({ day: '', page: 1 });
});
$('hdlgnewer').addEventListener('click', () => show({ page: (lastPage?.page ?? 1) - 1 }));
$('hdlgolder').addEventListener('click', () => show({ page: (lastPage?.page ?? 1) + 1 }));
