import { $, el, icon, pad, hhmm, now, action, renderIfChanged, refreshState } from './util.js';

let pomo = null;
let pomoTimer;
export let focusRunning = false;

function pomoRemaining() {
  if (!pomo) return 0;
  if (pomo.status === 'running' && pomo.endsAt) return Math.max(0, Date.parse(pomo.endsAt) - now().getTime());
  return pomo.remainingMs;
}

function renderPomodoro() {
  if (!pomo) return;
  const rem = pomoRemaining();
  const sec = Math.ceil(rem / 1000);
  $('ptime').textContent = `${pad(Math.floor(sec / 60))}:${pad(sec % 60)}`;
  $('dial').style.setProperty('--r', pomo.totalMs ? Math.min(1, rem / pomo.totalMs) : 0);

  const focus = pomo.mode === 'focus';
  $('dial').classList.toggle('brk', !focus);
  const label = focus ? 'Focus' : pomo.mode === 'long_break' ? 'Long break' : 'Break';
  renderIfChanged('pmode', label, () => $('pmode').replaceChildren(icon(focus ? 'code-xml' : 'coffee'), label));
  $('ptotal').textContent = `of ${Math.round(pomo.totalMs / 60000)} min`;
  [...$('pdots').children].forEach((dot, i) => dot.classList.toggle('f', i < pomo.cyclePos));

  const running = pomo.status === 'running';
  const toggle = $('ptoggle');
  toggle.querySelector('use').setAttribute('href', running ? '#i-pause' : '#i-play');
  toggle.querySelector('span').textContent = running ? 'Pause' : pomo.status === 'paused' ? 'Resume' : 'Start';

  renderIfChanged('presets', { labels: pomo.presets, on: pomo.preset }, ({ labels, on }) => {
    $('presets').replaceChildren(...labels.map((l, i) => el('button', {
      class: i === on ? 'on' : '',
      'aria-pressed': String(i === on),
      onclick: () => pomodoroAction('preset', { preset: i }),
    }, l.replace('/', ' / '))));
  });

  focusRunning = focus && running;
  const until = pomo.endsAt ? hhmm(new Date(pomo.endsAt)) : '';
  renderIfChanged('focus', { focusRunning, until }, () => {
    $('focustext').textContent = focusRunning ? `Chat apps muted until ${until}` : 'Starts with a focus session';
    $('focusstate').textContent = focusRunning ? 'On' : 'Off';
    $('focusled').className = focusRunning ? 'led' : 'led off';
    const note = $('mutenote');
    note.hidden = !focusRunning;
    if (focusRunning) note.querySelector('span').textContent = `Chat apps muted until ${until}`;
  });

  clearTimeout(pomoTimer);
  if (running && rem > 0) pomoTimer = setTimeout(renderPomodoro, (rem % 1000) + 20);
  else if (running) setTimeout(refreshState, 1500);
}

async function pomodoroAction(name, body) {
  const view = await action(`/api/pomodoro/${name}`, body);
  if (view) {
    pomo = view;
    renderPomodoro();
    refreshState();
  }
}

export function updatePomodoro(view) {
  pomo = view;
  renderIfChanged('pomo', pomo, renderPomodoro);
}

$('ptoggle').addEventListener('click', () => pomodoroAction('toggle'));
$('pextend').addEventListener('click', () => pomodoroAction('extend', { minutes: 10 }));
$('pskip').addEventListener('click', () => pomodoroAction('skip'));
$('preset').addEventListener('click', () => pomodoroAction('reset'));
