import { $, now, api, setClockOffset, setRefreshState } from './js/util.js';
import { renderClock, renderGrid, renderAgenda, refreshCalendar } from './js/calendar.js';
import { updatePomodoro } from './js/pomodoro.js';
import { updateApps, updateFolders, updateProjects } from './js/launch.js';
import { updateToday } from './js/today.js';
import './js/history.js';
import { updateBluetooth, updateNetwork } from './js/connections.js';
import { updateServices } from './js/tools.js';
import { updatePullRequests } from './js/pullrequests.js';
import { updateClaude } from './js/claude.js';
import { loadScratch } from './js/scratch.js';

async function refreshState() {
  try {
    const s = await api('/api/state');
    setClockOffset(Date.parse(s.now) - Date.now());
    updatePomodoro(s.pomodoro);
    renderClock();
    updateApps(s.apps);
    updateFolders(s.folders);
    updateProjects(s.projects);
    updateToday(s.today);
    updateBluetooth(s.bluetooth);
    updateNetwork(s.network);
    updateServices(s.services);
    updatePullRequests(s.pullRequests);
    updateClaude(s.claude);
    $('stage').classList.remove('offline');
  } catch (err) {
    console.error('[desk] state refresh failed', err);
    $('stage').classList.add('offline');
  }
}
setRefreshState(refreshState);

if (!('closedBy' in HTMLDialogElement.prototype)) {
  for (const d of document.querySelectorAll('dialog')) {
    d.addEventListener('click', (e) => {
      const dlg = e.currentTarget;
      if (e.target !== dlg) return;
      const r = dlg.getBoundingClientRect();
      if (e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom) return;
      dlg.close();
    });
  }
}

function fit() {
  const stage = $('stage');
  const s = Math.min(innerWidth / 1920, innerHeight / 1080);
  stage.style.transform = `scale(${s})`;
  stage.style.left = `${(innerWidth - 1920 * s) / 2}px`;
  stage.style.top = `${(innerHeight - 1080 * s) / 2}px`;
}

const msToNextMinute = () => 60050 - (now().getTime() % 60000);
function minuteTick() {
  renderClock();
  renderAgenda();
  setTimeout(minuteTick, msToNextMinute());
}

addEventListener('resize', fit);
fit();
renderClock();
renderGrid();
refreshState();
refreshCalendar();
loadScratch();
setTimeout(minuteTick, msToNextMinute());
setInterval(refreshState, 10000);
setInterval(refreshCalendar, 5 * 60000);
