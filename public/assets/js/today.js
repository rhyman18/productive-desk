import { $, el, icon, pickIcon, action, rendered, renderIfChanged, refreshState, now, DAYS, MONTHS } from './util.js';

const TASK_ICONS = [
  [/fix|bug|error|hotfix/i, 'bug'],
  [/review|\bpr\b|pull request/i, 'git-pull-request'],
  [/\bbuild\b|\bapk\b/i, 'hammer'],
  [/deploy|release|rilis|update/i, 'rocket'],
  [/\btest|\btes\b/i, 'flask-conical'],
  [/meet|call|rapat|koordinasi/i, 'users'],
  [/doc|readme|dokumentasi|tulis|riset|research/i, 'file-text'],
  [/refactor|cleanup/i, 'wrench'],
  [/handle|fitur|feature|request|conflict/i, 'code-xml'],
];

let todayData = null;
let todayEditing = false;
const TASK_ROW_PX = 38;
let taskSlots = 5;

function cancelEdit() {
  todayEditing = false;
  rendered.delete('today');
  renderIfChanged('today', todayData, renderToday);
}

async function todayOp(op, body) {
  const updated = await action(`/api/today/${op}`, body);
  todayEditing = false;
  if (updated) todayData = updated;
  rendered.delete('today');
  if (updated) renderIfChanged('today', todayData, renderToday);
  else refreshState();
}

function inlineInput(value, placeholder, onCommit) {
  const input = el('input', { class: 'edit-input', type: 'text', value, placeholder, maxlength: '200', 'aria-label': placeholder });
  let settled = false;
  const finish = (save) => {
    if (settled) return;
    settled = true;
    if (save) onCommit(input.value.trim());
    else cancelEdit();
  };
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); finish(true); }
    if (e.key === 'Escape') { e.preventDefault(); finish(false); }
  });
  input.addEventListener('blur', () => finish(true));
  return input;
}

function beginEdit(target, input) {
  todayEditing = true;
  target.replaceWith(input);
  input.focus();
  input.setSelectionRange(input.value.length, input.value.length);
}

function editTask(span, task) {
  beginEdit(span, inlineInput(task.text, 'Kosongkan untuk menghapus', (text) => {
    if (text === task.text) return cancelEdit();
    if (!text) return todayOp('delete', { index: task.index, text: task.text });
    return todayOp('edit', { index: task.index, text: task.text, newText: text });
  }));
}

function addTask(list) {
  if (todayEditing) return;
  list.querySelector('.addrow')?.remove();
  const row = el('div', { class: 'todo addrow' }, el('span', { class: 'box ghost' }), icon('plus'));
  list.insertBefore(row, list.querySelector('.todo.done'));
  const slot = el('span');
  row.append(slot);
  if (list === $('tdlglist')) row.scrollIntoView({ block: 'nearest' });
  beginEdit(slot, inlineInput('', 'Task baru, tekan Enter', async (text) => {
    if (!text) return cancelEdit();
    await todayOp('add', { newText: text });
    const again = list === $('tdlglist') ? $('todaydlg').open : (todayData?.tasks.length ?? 0) < taskSlots;
    if (again) addTask(list);
  }));
}

function openTodayDialog() {
  if (!todayData) return;
  $('todaydlg').showModal();
  rendered.delete('today');
  renderToday(todayData);
}

function addTaskFromCard() {
  if ((todayData?.tasks.length ?? 0) < taskSlots) return addTask($('todolist'));
  openTodayDialog();
  addTask($('tdlglist'));
}

function editNext(span) {
  beginEdit(span, inlineInput(todayData?.next ?? '', 'Langkah berikutnya', (text) => {
    if (text === (todayData?.next ?? '')) return cancelEdit();
    return todayOp('next', { newText: text });
  }));
}

function taskRow(t) {
  const text = el('span', { class: 'tx', tabindex: '0', title: 'Klik untuk edit' }, t.text);
  text.addEventListener('click', () => editTask(text, t));
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); editTask(text, t); } });
  return el('div', { class: t.done ? 'todo done' : 'todo' },
    el('button', {
      class: 'box',
      role: 'checkbox',
      'aria-checked': String(t.done),
      'aria-label': `Tandai selesai: ${t.text}`,
      onclick: () => todayOp('toggle', { index: t.index, text: t.text }),
    }),
    icon(pickIcon(TASK_ICONS, t.text, 'circle-dot')),
    text,
    el('button', { class: 'del', 'aria-label': `Hapus: ${t.text}`, title: 'Hapus', onclick: () => todayOp('delete', { index: t.index, text: t.text }) }, icon('x')));
}

function renderToday(today) {
  todayData = today;
  const dlg = $('todaydlg');
  if (!today) {
    $('todolist').replaceChildren(el('div', { class: 'empty' }, 'today.md tidak bisa dibaca'));
    $('todaycount').textContent = '';
    $('todaymore').hidden = true;
    $('todaynext').replaceChildren();
    if (dlg.open) dlg.close();
    return;
  }
  const tasks = [...today.tasks].sort((a, b) => (a.done - b.done) || (a.index - b.index));
  const count = tasks.length ? `${tasks.filter((t) => t.done).length} of ${tasks.length} done` : '';
  const extra = tasks.length - taskSlots;
  $('todaycount').textContent = count;
  $('tdlgcount').textContent = count;
  $('todaymore').hidden = extra <= 0;
  $('todaymoren').textContent = `+${extra}`;
  $('todaymore').setAttribute('aria-label', `Lihat semua ${tasks.length} task`);

  const rows = tasks.slice(0, taskSlots).map(taskRow);
  if (!tasks.length) {
    rows.push(el('button', { class: 'todo addrow', onclick: () => addTask($('todolist')) }, el('span', { class: 'box ghost' }), icon('plus'), el('span', { class: 'tx ph' }, 'Tulis prioritas pertama hari ini')));
  }
  $('todolist').replaceChildren(...rows);
  if (dlg.open) $('tdlglist').replaceChildren(...tasks.map(taskRow));

  const next = el('span', { class: today.next ? 'nx' : 'nx ph', tabindex: '0', title: 'Klik untuk edit' }, today.next || 'tulis langkah berikutnya…');
  next.addEventListener('click', () => editNext(next));
  next.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); editNext(next); } });
  const promote = el('button', {
    class: 'edit',
    title: 'Pindahkan ke daftar task hari ini',
    'aria-label': 'Jadikan Next sebagai task hari ini',
    onclick: () => todayOp('promote', {}),
  }, icon('list-plus'));
  $('todaynext').replaceChildren(...[el('b', {}, 'Next'), next, today.next ? promote : null].filter(Boolean));
}

function dayLabel(key) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (!m) return key;
  const date = new Date(+m[1], +m[2] - 1, +m[3]);
  const year = date.getFullYear() === now().getFullYear() ? '' : ` ${date.getFullYear()}`;
  return `${DAYS[date.getDay()]}, ${date.getDate()} ${MONTHS[date.getMonth()]}${year}`;
}

function historyDay(day) {
  return [
    el('h3', { class: 'hday' }, dayLabel(day.day)),
    ...day.tasks.map((text) => el('div', { class: 'todo done' },
      el('span', { class: 'box', 'aria-hidden': 'true' }),
      icon(pickIcon(TASK_ICONS, text, 'circle-dot')),
      el('span', { class: 'tx', title: text }, text))),
  ];
}

async function openHistory() {
  const days = (await action('/api/done', undefined, 'GET'))?.days;
  if (!Array.isArray(days)) return;
  const total = days.reduce((n, d) => n + d.tasks.length, 0);
  $('hdlgcount').textContent = total ? `${total} done · ${days.length} days` : '';
  $('hdlglist').replaceChildren(...(days.length ? days.flatMap(historyDay) : [el('div', { class: 'todo ph' }, 'Belum ada task yang selesai')]));
  if (!$('histdlg').open) $('histdlg').showModal();
  $('hdlglist').scrollTop = 0;
}

// NOTE: the Today card fills its column, so the number of task rows follows the card's height
// (fewer on days the calendar agenda is long) instead of a fixed five.
new ResizeObserver(() => {
  const slots = Math.max(1, Math.floor($('todolist').clientHeight / TASK_ROW_PX));
  if (slots === taskSlots) return;
  taskSlots = slots;
  if (todayData && !todayEditing) {
    rendered.delete('today');
    renderToday(todayData);
  }
}).observe($('todolist'));

export function updateToday(today) {
  if (!todayEditing) renderIfChanged('today', today, renderToday);
}

$('todayhist').addEventListener('click', openHistory);
$('hdlgclose').addEventListener('click', () => $('histdlg').close());
$('todayadd').addEventListener('click', addTaskFromCard);
$('todaymore').addEventListener('click', openTodayDialog);
$('tdlgadd').addEventListener('click', () => addTask($('tdlglist')));
$('tdlgclose').addEventListener('click', () => $('todaydlg').close());
