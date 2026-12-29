import { $, el, icon, hhmm, dateKey, now, renderIfChanged, DAYS, MONTHS } from './util.js';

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

function updatedLabel(iso) {
  if (!iso) return '';
  const at = new Date(iso);
  return isToday(at) ? `updated ${hhmm(at)}` : `updated ${at.getDate()} ${MONTHS[at.getMonth()].slice(0, 3)} ${hhmm(at)}`;
}

export const updateClaude = (view) => renderIfChanged('claude', { view, day: dateKey(now()) }, () => {
  $('claudemeta').replaceChildren(...[view.stale && icon('circle-alert'), updatedLabel(view.limitsAt)].filter(Boolean));
  $('claudemeta').title = view.stale ? 'Data lama, cek scheduled task di app Claude' : '';
  $('limits').replaceChildren(...(view.limits.length
    ? view.limits.map(limitBox)
    : [el('div', { class: 'empty' }, icon('sparkles'), 'Belum ada data dari app Claude (lihat README)')]));
});
