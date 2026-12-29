import { $, el, icon, hhmm, dateKey, now, action, renderIfChanged, DAYS, MONTHS } from './util.js';

const STATES = {
  blocked: ['led warn', 'Needs answer'],
  review_ready: ['led warn', 'Review'],
  failed: ['led warn', 'Failed'],
  stopped: ['led warn', 'Stopped'],
  working: ['led', 'Working'],
  done: ['led off', 'Done'],
};

const isToday = (d) => dateKey(d) === dateKey(now());

function limitBox(limit) {
  const resets = new Date(limit.resetsAt);
  const at = isToday(resets) ? hhmm(resets) : `${DAYS[resets.getDay()].slice(0, 3)} ${hhmm(resets)}`;
  const bar = el('div', { class: !limit.expired && limit.used >= 80 ? 'bar hot' : 'bar' }, el('i'));
  bar.style.setProperty('--used', limit.expired ? 0 : Math.min(limit.used, 100) / 100);
  return el('div', {},
    el('p', {}, limit.name, el('b', { class: 'tnum' }, limit.expired ? 'New period' : `${limit.used}% used`)),
    bar,
    el('small', { class: 'tnum' }, limit.expired ? `Reset ${at}` : `Resets ${at}`));
}

function taskRow(task, linked) {
  const [led, text] = STATES[task.state];
  const cls = ['dev', linked ? 'svc' : '', task.needsYou ? 'need' : ''].filter(Boolean).join(' ');
  return el(linked ? 'button' : 'div', {
    class: cls,
    title: task.title,
    onclick: linked && (() => action(`/api/open/thread/${encodeURIComponent(task.id)}`)),
  },
  el('span', { class: 'chip tnum' }, task.steps ? `${task.stepsDone}/${task.steps}` : icon('sparkles')),
  el('span', { class: 'nm' }, task.title, el('small', {}, task.step || task.where)),
  el('span', { class: 'conn' }, el('i', { class: led }), text));
}

function updatedLabel(view) {
  const oldest = [view.limitsAt, view.tasksAt].filter(Boolean).map((iso) => new Date(iso)).sort((a, b) => a - b)[0];
  if (!oldest) return '';
  return isToday(oldest) ? `updated ${hhmm(oldest)}` : `updated ${oldest.getDate()} ${MONTHS[oldest.getMonth()].slice(0, 3)} ${hhmm(oldest)}`;
}

export const updateClaude = (view) => renderIfChanged('claude', { view, day: dateKey(now()) }, () => {
  const waiting = view.tasks.filter((t) => t.needsYou).length;
  const meta = [waiting && `${waiting} ${waiting === 1 ? 'needs' : 'need'} you`, updatedLabel(view)].filter(Boolean).join(' · ');
  $('claudemeta').replaceChildren(...[view.stale && icon('circle-alert'), meta].filter(Boolean));
  $('claudemeta').title = view.stale ? 'Data lama, cek scheduled task di app Claude' : '';
  $('limits').hidden = !view.limits.length;
  $('limits').replaceChildren(...view.limits.map(limitBox));
  $('claudelist').replaceChildren(...(view.tasks.length
    ? view.tasks.map((t) => taskRow(t, view.linked))
    : [el('div', { class: 'empty' }, icon('sparkles'), view.tasksAt ? 'Tidak ada task' : 'Belum ada data dari app Claude (lihat README)')]));
});
