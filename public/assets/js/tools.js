import { $, el, icon, copyText, renderIfChanged } from './util.js';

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

export const updateServices = (services) => renderIfChanged('services', services ?? [], (list) => {
  $('svccount').textContent = list.length ? `${list.filter((s) => s.up).length}/${list.length}` : '';
  $('toolpanel').replaceChildren(...serviceRows(list));
});
