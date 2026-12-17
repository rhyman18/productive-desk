import { $, el, icon, api, action, toast, copyText, renderIfChanged, refreshState } from './util.js';

let toolTab = 'android';
let adbState = null;
let svcState = [];
let sshState = [];
const toolDialogs = { android: 'adbdlg', ssh: 'sshdlg' };
const notify = (path, msg) => action(path).then((r) => { if (r !== undefined) toast(msg); });

function deviceName(d) {
  return d.model || d.serial;
}

function adbRows(adb) {
  if (!adb) return [];
  if (adb.error === 'not_installed') return [el('div', { class: 'empty warn' }, icon('circle-alert'), 'adb tidak ditemukan, cek adbPath di config.json')];
  if (adb.error === 'server_down') {
    return [el('div', { class: 'empty warn' }, icon('circle-alert'), 'adb server belum jalan',
      el('button', {
        class: 'iconbtn', title: 'Start adb server (Terminal)', 'aria-label': 'Start adb server',
        onclick: () => notify('/api/adb/start', 'Menjalankan adb server di Terminal'),
      }, icon('play')))];
  }
  if (adb.error) return [el('div', { class: 'empty warn' }, icon('circle-alert'), 'adb tidak merespons')];
  if (!adb.devices.length) return [el('div', { class: 'empty' }, icon('smartphone'), 'Tidak ada device. Colok USB atau connect lewat Wi-Fi.')];
  return adb.devices.map((d) => {
    const name = deviceName(d);
    const where = d.wifi ? `Wi-Fi${d.ip ? ` · ${d.ip}` : ''}` : `USB · ${d.serial}`;
    const ready = d.state === 'device';
    const path = `/api/adb/${encodeURIComponent(d.serial)}`;
    return el('div', { class: ready ? 'dev' : 'dev off' },
      el('span', { class: 'chip' }, icon(d.wifi ? 'wifi' : 'smartphone')),
      el('span', { class: 'nm', title: d.serial }, name, el('small', {}, ready ? where : `${d.state[0].toUpperCase()}${d.state.slice(1)} · ${where}`)),
      el('span', { class: 'acts' },
        adb.canMirror && ready ? el('button', {
          class: 'iconbtn', title: 'Mirror (scrcpy)', 'aria-label': `Mirror ${name}`,
          onclick: () => notify(`${path}/mirror`, `Membuka scrcpy: ${name}`),
        }, icon('cast')) : null,
        ready ? el('button', {
          class: 'iconbtn', title: 'Logcat (Android Studio)', 'aria-label': `Logcat ${name}`,
          onclick: () => notify(`${path}/logcat`, 'Membuka Android Studio'),
        }, icon('terminal')) : null,
        el('button', {
          class: 'iconbtn', title: 'Reconnect', 'aria-label': `Reconnect ${name}`,
          onclick: () => action(`${path}/reconnect`).then(refreshState),
        }, icon('rotate-ccw'))));
  });
}

function serviceRows(services) {
  if (!services.length) return [el('div', { class: 'empty' }, icon('database'), 'Tidak ada container jalan atau service di config.json')];
  return services.map((s) => {
    const ports = s.ports ?? [];
    const chip = el('span', { class: 'chip' }, icon(s.docker ? 'container' : 'database'));
    const state = el('span', { class: 'conn' }, el('i', { class: s.up ? 'led' : 'led off' }), s.up ? 'Running' : 'Stopped');
    if (!ports.length) return el('div', { class: s.up ? 'dev' : 'dev off' }, chip, el('span', { class: 'nm' }, s.name, el('small', {}, 'No published port')), state);
    const addr = `127.0.0.1:${ports[0]}`;
    return el('button', { class: s.up ? 'dev svc' : 'dev svc off', title: `Salin ${addr}`, onclick: () => copyText(addr) },
      chip, el('span', { class: 'nm' }, s.name, el('small', {}, `127.0.0.1:${ports.join(', ')}`)), state);
  });
}

function sshRows(list) {
  if (!list.length) return [el('div', { class: 'empty' }, icon('terminal'), 'Belum ada SSH.')];
  return list.map((h) => {
    const target = `${h.user}@${h.host}`;
    return el('div', { class: 'dev' },
      el('span', { class: 'chip' }, icon('terminal')),
      el('span', { class: 'nm' }, target, el('small', {}, `Port ${h.port}`)),
      el('span', { class: 'acts' },
        el('button', {
          class: 'iconbtn', title: 'Connect (Terminal)', 'aria-label': `SSH ${target}`,
          onclick: () => notify(`/api/ssh/${h.id}/open`, `Membuka SSH: ${target}`),
        }, icon('terminal')),
        el('button', {
          class: 'iconbtn', title: 'Hapus', 'aria-label': `Hapus ${target}`,
          onclick: () => action(`/api/ssh/${h.id}`, undefined, 'DELETE').then((r) => { if (r !== undefined) refreshState(); }),
        }, icon('x'))));
  });
}

function renderTools() {
  for (const b of $('tooltabs').children) {
    const on = b.dataset.tab === toolTab;
    b.classList.toggle('on', on);
    b.setAttribute('aria-pressed', String(on));
  }
  $('toolfoot').hidden = !toolDialogs[toolTab];
  $('apkinstall').hidden = !(toolTab === 'android' && adbState?.canInstall);
  $('tooladdtext').textContent = toolTab === 'ssh' ? 'Connect SSH' : 'Connect device';
  const devices = adbState?.devices ?? [];
  $('adbcount').textContent = devices.length ? ` · ${devices.length}` : '';
  $('svccount').textContent = svcState.length ? ` · ${svcState.filter((s) => s.up).length}/${svcState.length}` : '';
  $('sshcount').textContent = sshState.length ? ` · ${sshState.length}` : '';
  const rows = { android: () => adbRows(adbState), services: () => serviceRows(svcState), ssh: () => sshRows(sshState) };
  $('toolpanel').replaceChildren(...rows[toolTab]());
}

export function updateTools(data) {
  renderIfChanged('tools', data, ({ adb, services, ssh }) => {
    adbState = adb;
    svcState = services ?? [];
    sshState = ssh ?? [];
    renderTools();
  });
}

for (const b of $('tooltabs').children) {
  b.addEventListener('click', () => {
    toolTab = b.dataset.tab;
    renderTools();
  });
}
function openDialog(id) {
  const dlg = $(id);
  dlg.querySelector('.cerr').hidden = true;
  dlg.showModal();
}
$('tooladd').addEventListener('click', () => openDialog(toolDialogs[toolTab]));
for (const b of document.querySelectorAll('.ccancel')) b.addEventListener('click', () => b.closest('dialog').close());
$('apkinstall').addEventListener('click', () => openDialog('apkdlg'));

async function submitDialog(form, path, body, onDone) {
  const err = form.querySelector('.cerr');
  const btn = form.querySelector('[type="submit"]');
  const label = btn.textContent;
  err.hidden = true;
  btn.disabled = true;
  btn.textContent = `${label}ing…`;
  try {
    const r = await api(path, { method: 'POST', body });
    form.closest('dialog').close();
    onDone(r);
    refreshState();
  } catch (e) {
    err.textContent = e.message;
    err.hidden = false;
  } finally {
    btn.disabled = false;
    btn.textContent = label;
  }
}
$('apkform').addEventListener('submit', (e) => {
  e.preventDefault();
  const ip = $('apkip').value.trim();
  const port = Number($('apkport').value) || 5555;
  submitDialog(e.currentTarget, '/api/adb/install', { ip, port }, () => {
    toast(ip ? `Membuka installer APK: ${ip}:${port}` : 'Membuka installer APK di Terminal');
    $('apkip').value = '';
  });
});
$('adbform').addEventListener('submit', (e) => {
  e.preventDefault();
  const ip = $('adbip').value.trim();
  const port = Number($('adbport').value) || 5555;
  submitDialog(e.currentTarget, '/api/adb/connect', { ip, port }, () => {
    toast(`Terhubung: ${ip}:${port}`);
    $('adbip').value = '';
  });
});
$('sshform').addEventListener('submit', (e) => {
  e.preventDefault();
  const body = { user: $('sshuser').value.trim(), host: $('sshhost').value.trim(), port: Number($('sshport').value) || 22 };
  submitDialog(e.currentTarget, '/api/ssh/connect', body, (h) => {
    toast(`Membuka SSH: ${h.user}@${h.host}`);
    $('sshuser').value = '';
    $('sshhost').value = '';
    $('sshport').value = '22';
  });
});
