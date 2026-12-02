import { $, el, icon, copyText, renderIfChanged } from './util.js';

const DEVICE_ICONS = { keyboard: 'keyboard', mouse: 'mouse', trackpad: 'mouse', headphones: 'headphones', headset: 'headphones', speaker: 'speaker', gamepad: 'gamepad-2', phone: 'smartphone' };

function renderBluetooth(bt) {
  const list = $('btlist');
  if (bt.error) {
    list.replaceChildren(el('div', { class: 'empty' }, 'Bluetooth info unavailable'));
    return;
  }
  if (!bt.devices.length) {
    list.replaceChildren(el('div', { class: 'empty' }, bt.updatedAt ? 'No Bluetooth devices connected' : 'Checking…'));
    return;
  }
  list.replaceChildren(...bt.devices.slice(0, 3).map((d) => {
    const low = d.connected && d.battery != null && d.battery < 20;
    const kind = d.kind ? d.kind[0].toUpperCase() + d.kind.slice(1) : 'Device';
    const sub = !d.connected ? `${kind} · disconnected` : low ? 'Low battery · charge soon' : kind;
    let right;
    if (d.connected && d.battery != null) {
      const cell = el('span', { class: 'cell' }, el('i'));
      cell.style.setProperty('--lv', d.battery / 100);
      right = el('span', { class: 'batt tnum' }, cell, `${d.battery}%`);
    } else {
      right = el('span', { class: 'conn' }, el('i', { class: d.connected ? 'led' : 'led off' }), d.connected ? 'Connected' : 'Offline');
    }
    return el('div', { class: ['dev', low ? 'low' : '', d.connected ? '' : 'off'].join(' ') },
      el('span', { class: 'chip' }, icon(DEVICE_ICONS[d.kind], 'circle-dot')),
      el('span', { class: 'nm' }, d.name, el('small', {}, sub)),
      right);
  }));
}

const NETWORK = {
  ethernet: { icon: 'ethernet-port', name: 'Ethernet' },
  wifi: { icon: 'wifi', name: 'Wi-Fi' },
  other: { icon: 'network', name: '' },
  none: { icon: 'wifi-off', name: 'Offline' },
};

function renderNetwork(net) {
  const kind = NETWORK[net.kind] ?? NETWORK.none;
  $('netchip').replaceChildren(icon(kind.icon, 'network'));
  $('netname').textContent = kind.name || net.port || 'Network';
  const up = net.kind !== 'none';
  $('nettext').replaceChildren(net.ip
    ? el('button', { class: 'copy', title: 'Salin IP', onclick: () => copyText(net.ip) }, net.ip, icon('copy'))
    : up ? '' : 'Tidak ada koneksi');
  $('netstate').textContent = !up ? 'Offline' : net.online ? 'Online' : 'Tanpa internet';
  $('netled').className = up && net.online ? 'led' : 'led warn';
}

export const updateBluetooth = (bt) => renderIfChanged('bt', { ...bt, updatedAt: Boolean(bt.updatedAt) }, renderBluetooth);
export const updateNetwork = (net) => renderIfChanged('net', net, renderNetwork);
