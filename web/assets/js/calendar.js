import { $, el, icon, pickIcon, pad, hhmm, dateKey, startOfDay, now, api, toast } from './util.js';

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

const EVENT_ICONS = [
  [/stand-?up|daily|sync/i, 'users'],
  [/review|\bpr\b|pull request/i, 'git-pull-request'],
  [/1:1|1-1|one.on.one/i, 'messages-square'],
  [/deep work|focus/i, 'headphones'],
  [/deploy|release|rilis/i, 'rocket'],
  [/lunch|makan|coffee|break/i, 'coffee'],
];

function isoWeek(d) {
  const t = new Date(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()));
  t.setUTCDate(t.getUTCDate() + 4 - (t.getUTCDay() || 7));
  return Math.ceil(((t - new Date(Date.UTC(t.getUTCFullYear(), 0, 1))) / 864e5 + 1) / 7);
}

let lastDay = '';
export function renderClock() {
  const d = now();
  if ($('clock').textContent === hhmm(d)) return;
  $('clock').textContent = hhmm(d);
  $('dayname').textContent = DAYS[d.getDay()];
  $('daymonth').textContent = `${d.getDate()} ${MONTHS[d.getMonth()]}`;
  $('week').textContent = `Week ${isoWeek(d)}`;
  const day = dateKey(d);
  if (lastDay && day !== lastDay) refreshCalendar();
  lastDay = day;
}

let monthOffset = 0;
let cal = null;
let selectedKey = null;
let calFormOpen = false;

const monthKeyOf = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}`;

function parseKey(key) {
  const [y, m, d] = key.split('-').map(Number);
  return new Date(y, m - 1, d);
}

function viewedMonth() {
  const d = now();
  return new Date(d.getFullYear(), d.getMonth() + monthOffset, 1);
}

export async function refreshCalendar() {
  const key = monthKeyOf(viewedMonth());
  try {
    cal = await api(`/api/calendar?month=${key}`);
  } catch (err) {
    console.error('[desk] calendar refresh failed', err);
    cal = { status: 'sync_failed', month: key, eventDays: [], events: [], holidays: [], upcoming: cal?.upcoming ?? [] };
  }
  renderCalendar();
}

function holidaysOn(key) {
  return (cal?.holidays ?? []).filter((h) => h.date === key);
}

function eventsOn(key) {
  const d0 = parseKey(key);
  const d1 = new Date(d0.getFullYear(), d0.getMonth(), d0.getDate() + 1);
  return (cal?.events ?? [])
    .filter((e) => new Date(e.start) < d1 && new Date(e.end) > d0)
    .sort((a, b) => (b.allDay - a.allDay) || (new Date(a.start) - new Date(b.start)));
}

function selectDate(d) {
  const key = dateKey(d);
  selectedKey = key === dateKey(now()) ? null : key;
  const t = now();
  const offset = (d.getFullYear() - t.getFullYear()) * 12 + d.getMonth() - t.getMonth();
  if (offset !== monthOffset) {
    monthOffset = offset;
    renderGrid();
    renderAgenda();
    refreshCalendar();
    return;
  }
  renderCalendar();
}

export function renderGrid() {
  const m = viewedMonth();
  const y = m.getFullYear();
  const mon = m.getMonth();
  $('mtitle').textContent = `${MONTHS[mon]} ${y}`;
  const data = cal && cal.month === monthKeyOf(m) ? cal : null;
  const events = new Set(data?.eventDays ?? []);
  const holidays = new Map();
  for (const h of data?.holidays ?? []) holidays.set(h.date, [...(holidays.get(h.date) ?? []), h]);
  const todayKey = dateKey(now());
  const activeKey = selectedKey ?? todayKey;
  const lead = (m.getDay() + 6) % 7;
  const cells = Math.ceil((lead + new Date(y, mon + 1, 0).getDate()) / 7) * 7;
  const nodes = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'].map((w) => el('div', { class: 'wd' }, w));
  for (let i = 0; i < cells; i++) {
    const d = new Date(y, mon, 1 - lead + i);
    const key = dateKey(d);
    const hs = holidays.get(key) ?? [];
    const dow = (d.getDay() + 6) % 7;
    const cls = ['d'];
    if (d.getMonth() !== mon) cls.push('out');
    if (dow === 5) cls.push('sat');
    if (dow === 6) cls.push('sun');
    if (hs.some((h) => h.dayOff)) cls.push('off');
    else if (hs.length) cls.push('obs');
    if (events.has(key)) cls.push('ev');
    if (key === todayKey) cls.push('today');
    if (key === selectedKey) cls.push('sel');
    const names = hs.map((h) => h.name).join(' · ');
    nodes.push(el('button', {
      class: cls.join(' '),
      title: names || null,
      'aria-label': `${DAYS[d.getDay()]} ${d.getDate()} ${MONTHS[d.getMonth()]}${names ? `, ${names}` : ''}`,
      'aria-pressed': String(key === activeKey),
      onclick: () => selectDate(d),
    }, el('span', {}, String(d.getDate()))));
  }
  $('grid').replaceChildren(...nodes);
}

function durationLabel(ms) {
  const mins = Math.round(ms / 60000);
  if (mins < 60) return `${mins} min`;
  const h = Math.floor(mins / 60);
  const rest = mins % 60;
  return rest ? `${h} h ${rest}` : `${h} h`;
}

function untilLabel(ms) {
  const mins = Math.max(1, Math.round(ms / 60000));
  if (mins < 60) return `in ${mins} min`;
  const h = Math.floor(mins / 60);
  const rest = mins % 60;
  return rest ? `in ${h}h ${rest}m` : `in ${h}h`;
}

function eventRow(ev, kind, t) {
  const start = new Date(ev.start);
  const end = new Date(ev.end);
  let meta = ev.allDay ? 'All day' : durationLabel(end - start);
  if (kind === 'done') meta = 'Done';
  else if (kind === 'current') meta = `until ${hhmm(end)}`;
  else if (kind === 'next') meta = start - t < 3 * 3600e3 ? untilLabel(start - t) : durationLabel(end - start);
  else if (kind === 'tomorrow') meta = 'Tomorrow';
  const cls = kind === 'done' || kind === 'past' ? 'done' : kind === 'current' || kind === 'next' ? 'next' : '';
  const li = el('li', { class: [cls, ev.allDay ? 'allday' : '', ev.editable ? 'editable' : ''].filter(Boolean).join(' ') },
    ev.allDay ? null : el('time', {}, hhmm(start)),
    icon(ev.meet && !pickIcon(EVENT_ICONS, ev.title, '') ? 'video' : pickIcon(EVENT_ICONS, ev.title, 'calendar')),
    el('span', { class: 't', title: ev.editable ? `${ev.title} · klik untuk edit` : ev.title }, ev.title),
    el('span', { class: 'meta' }, meta));
  if (ev.editable) {
    li.tabIndex = 0;
    li.addEventListener('click', () => openEventForm(ev));
    li.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); openEventForm(ev); } });
  }
  return li;
}

function holidayRow(h) {
  return el('li', { class: h.dayOff ? 'holi off' : 'holi' },
    icon(h.dayOff ? 'flag' : 'party-popper'),
    el('span', { class: 't', title: h.name }, h.name),
    el('span', { class: 'meta' }, h.dayOff ? 'Libur nasional' : 'Perayaan'));
}

function setupRow(status) {
  if (status !== 'not_configured' && status !== 'not_connected') return null;
  return el('li', { class: 'emptyli warn' }, icon('circle-alert'),
    el('span', {}, status === 'not_configured' ? 'Setup Google OAuth client dulu (lihat README)' : 'Jalankan make auth di ~/Work/desk'));
}

function renderUpcoming(status) {
  const t = now();
  const today0 = startOfDay(t);
  const tomorrow0 = new Date(today0.getTime() + 864e5);
  const events = (cal?.upcoming ?? []).filter((e) => !e.allDay || new Date(e.start) >= today0);
  const todays = events.filter((e) => new Date(e.start) < tomorrow0);
  const done = todays.filter((e) => !e.allDay && new Date(e.end) <= t);
  const current = todays.filter((e) => !e.allDay && new Date(e.start) <= t && new Date(e.end) > t);
  const future = todays.filter((e) => !e.allDay && new Date(e.start) > t);
  const tomorrow = events.filter((e) => new Date(e.start) >= tomorrow0);

  const rows = holidaysOn(dateKey(t)).map(holidayRow);
  if (done.length) rows.push(eventRow(done[done.length - 1], 'done', t));
  rows.push(el('li', { class: 'nowline' }, `Now ${hhmm(t)}`));
  const slots = 3;
  current.slice(0, slots).forEach((e) => rows.push(eventRow(e, 'current', t)));
  future.slice(0, slots - Math.min(current.length, slots)).forEach((e, i) => rows.push(eventRow(e, i === 0 && !current.length ? 'next' : 'later', t)));
  const setup = setupRow(status);
  if (setup) rows.push(setup);
  else if (!current.length && !future.length) {
    rows.push(el('li', { class: 'emptyli' }, icon('calendar-check'), el('span', {}, 'Tidak ada event lagi hari ini')));
    if (tomorrow.length) rows.push(eventRow(tomorrow[0], 'tomorrow', t));
  }
  $('upnext').replaceChildren(...rows);
}

function renderDay(key, status) {
  const t = now();
  const holidays = holidaysOn(key);
  const events = eventsOn(key);
  const maxRows = 4;
  const rows = holidays.map(holidayRow).slice(0, maxRows);
  for (const e of events) {
    if (rows.length >= maxRows) break;
    rows.push(eventRow(e, new Date(e.end) <= t ? 'past' : 'later', t));
  }
  const hidden = holidays.length + events.length - rows.length;
  if (hidden > 0) rows.push(el('li', { class: 'emptyli' }, icon('calendar'), el('span', {}, `+${hidden} acara lainnya`)));
  const setup = setupRow(status);
  if (setup) rows.push(setup);
  else if (!rows.length) rows.push(el('li', { class: 'emptyli' }, icon('calendar-check'), el('span', {}, 'Tidak ada acara')));
  $('upnext').replaceChildren(...rows);
}

export function renderAgenda() {
  if (calFormOpen) return;
  const status = cal?.status;
  const statusText = {
    ok: cal?.syncedAt ? `Google Calendar · synced ${hhmm(new Date(cal.syncedAt))}` : 'Google Calendar',
    not_configured: 'Google Calendar belum di-setup',
    not_connected: 'Belum login Google',
    sync_failed: 'Sync gagal, coba lagi nanti',
  };
  if (selectedKey && selectedKey === dateKey(now())) selectedKey = null;
  if (selectedKey) {
    const d = parseKey(selectedKey);
    $('agendahead').replaceChildren(
      el('span', {}, `${DAYS[d.getDay()]}, ${d.getDate()} ${MONTHS[d.getMonth()]}`),
      el('button', { class: 'linkbtn', onclick: () => selectDate(now()) }, icon('undo-2'), 'Today'));
    renderDay(selectedKey, status);
    return;
  }
  $('agendahead').replaceChildren(el('span', {}, 'Up next'), el('span', { class: 'sub' }, statusText[status] ?? 'Loading…'));
  renderUpcoming(status);
}

const DURATIONS = [[30, '30m'], [60, '1j'], [90, '1,5j'], [120, '2j']];

function durLabel(mins) {
  if (mins % 60 === 0) return `${mins / 60}j`;
  return mins > 60 ? `${Math.floor(mins / 60)}j ${mins % 60}m` : `${mins}m`;
}

function canEditCalendar() {
  if (cal?.status === 'not_configured' || cal?.status === 'not_connected') {
    toast('Google Calendar belum terhubung');
    return false;
  }
  if (!cal?.canWrite) {
    toast('Izin tulis belum ada. Jalankan make auth di ~/Work/desk');
    return false;
  }
  return true;
}

function defaultStart(key) {
  const t = now();
  if (key !== dateKey(t)) return '09:00';
  const next = new Date(Math.ceil((t.getTime() + 1) / 18e5) * 18e5);
  return next.getDate() === t.getDate() ? hhmm(next) : '23:30';
}

function closeEventForm() {
  calFormOpen = false;
  $('calform').hidden = true;
  $('calform').replaceChildren();
  $('agendahead').hidden = false;
  $('upnext').hidden = false;
  renderAgenda();
}

function openEventForm(ev) {
  if (calFormOpen || !canEditCalendar()) return;
  const editing = Boolean(ev);
  const start = editing ? new Date(ev.start) : null;
  const state = {
    minutes: editing && !ev.allDay ? Math.max(5, Math.round((new Date(ev.end) - start) / 6e4)) : 60,
    allDay: editing ? ev.allDay : false,
  };

  const title = el('input', { class: 'evtitle', type: 'text', maxlength: '200', placeholder: 'Judul acara', 'aria-label': 'Judul acara', value: editing ? ev.title : '' });
  const date = el('input', { type: 'date', required: true, value: editing ? dateKey(start) : (selectedKey ?? dateKey(now())) });
  const time = el('input', { type: 'time', step: '300', required: true, value: editing && !ev.allDay ? hhmm(start) : defaultStart(date.value) });
  const timeField = el('label', { class: 'evtime' }, 'Jam', time);
  const meet = el('input', { type: 'checkbox' });
  const err = el('div', { class: 'everr', role: 'alert' });
  const dur = el('div', { class: 'evdur', role: 'group', 'aria-label': 'Durasi' });

  const presets = [...DURATIONS];
  if (editing && !ev.allDay && !presets.some(([m]) => m === state.minutes)) presets.push([state.minutes, durLabel(state.minutes)]);
  const renderDur = () => {
    dur.replaceChildren(
      ...presets.map(([m, label]) => el('button', { type: 'button', class: !state.allDay && state.minutes === m ? 'on' : '', 'aria-pressed': String(!state.allDay && state.minutes === m), onclick: () => { state.minutes = m; state.allDay = false; renderDur(); } }, label)),
      el('button', { type: 'button', class: state.allDay ? 'on' : '', 'aria-pressed': String(state.allDay), onclick: () => { state.allDay = !state.allDay; renderDur(); } }, 'Seharian'));
    timeField.hidden = state.allDay;
  };
  renderDur();

  const save = el('button', { type: 'submit', class: 'evbtn primary' }, editing ? 'Simpan' : 'Tambah');
  const cancel = el('button', { type: 'button', class: 'evbtn ghost', onclick: closeEventForm }, 'Batal');
  const busy = (on, label) => {
    [save, cancel, ...(remove ? [remove] : [])].forEach((b) => { b.disabled = on; });
    if (label) save.textContent = label;
  };

  let armed = null;
  const remove = editing ? el('button', { type: 'button', class: 'evbtn danger' }, icon('trash-2'), el('span', {}, 'Hapus')) : null;
  remove?.addEventListener('click', async () => {
    if (!armed) {
      remove.classList.add('armed');
      remove.querySelector('span').textContent = 'Yakin hapus?';
      armed = setTimeout(() => { armed = null; remove.classList.remove('armed'); remove.querySelector('span').textContent = 'Hapus'; }, 4000);
      return;
    }
    clearTimeout(armed);
    busy(true);
    try {
      await api(`/api/calendar/events/${encodeURIComponent(ev.id)}`, { method: 'DELETE' });
      closeEventForm();
      toast('Jadwal dihapus');
      refreshCalendar();
    } catch (e) {
      console.error('[desk] delete event failed', e);
      err.textContent = `Gagal menghapus: ${e.message}`;
      busy(false);
    }
  });

  const form = el('form', { class: 'evform', novalidate: true },
    el('div', { class: 'evhead' }, el('b', {}, editing ? 'Edit jadwal' : 'Jadwal baru'), el('span', { class: 'sub' }, 'Google Calendar')),
    title,
    el('div', { class: 'evrow' }, el('label', {}, 'Tanggal', date), timeField),
    el('div', { class: 'evopts' }, dur, editing && ev.meet
      ? el('div', { class: 'evmeet has', title: 'Google Meet sudah terpasang' }, icon('video'), 'Meet ✓')
      : el('label', { class: 'evmeet', title: 'Tambah link Google Meet' }, meet, icon('video'), 'Meet')),
    err,
    el('div', { class: 'evactions' }, remove, el('span', { class: 'sp' }), cancel, save));

  form.addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.preventDefault(); closeEventForm(); } });
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    err.textContent = '';
    if (!title.value.trim()) { err.textContent = 'Judul belum diisi'; title.focus(); return; }
    if (!date.value || (!state.allDay && !time.value)) { err.textContent = 'Tanggal dan jam belum lengkap'; return; }
    const body = { title: title.value, date: date.value, time: state.allDay ? '' : time.value, minutes: state.allDay ? 0 : state.minutes, allDay: state.allDay, meet: !(editing && ev.meet) && meet.checked };
    busy(true, 'Menyimpan…');
    try {
      await api(editing ? `/api/calendar/events/${encodeURIComponent(ev.id)}` : '/api/calendar/events', { method: editing ? 'PUT' : 'POST', body });
      closeEventForm();
      toast(editing ? 'Jadwal diperbarui' : 'Jadwal ditambahkan');
      selectDate(parseKey(body.date));
      refreshCalendar();
    } catch (e2) {
      console.error('[desk] save event failed', e2);
      err.textContent = `Gagal menyimpan: ${e2.message}`;
      busy(false, editing ? 'Simpan' : 'Tambah');
    }
  });

  calFormOpen = true;
  $('agendahead').hidden = true;
  $('upnext').hidden = true;
  $('calform').replaceChildren(form);
  $('calform').hidden = false;
  title.focus();
}

function renderCalendar() {
  renderGrid();
  renderAgenda();
}

function navMonth(step) {
  selectedKey = null;
  monthOffset = step === 0 ? 0 : monthOffset + step;
  renderGrid();
  renderAgenda();
  refreshCalendar();
}

$('mprev').addEventListener('click', () => navMonth(-1));
$('mnext').addEventListener('click', () => navMonth(1));
$('mtoday').addEventListener('click', () => navMonth(0));
$('caladd').addEventListener('click', () => openEventForm(null));
