import { $, el, icon, dateKey, startOfDay, now, action, renderIfChanged, refreshState } from './util.js';
import { focusRunning } from './pomodoro.js';

const KINDS = {
  android: { icon: 'smartphone', label: 'Android', cls: 'android' },
  flutter: { icon: 'smartphone', label: 'Flutter', cls: 'android' },
  tizen: { icon: 'tv', label: 'Tizen', cls: 'tizen' },
  go: { icon: 'server', label: 'Go', cls: 'go' },
  laravel: { icon: 'code-xml', label: 'Laravel', cls: 'php' },
  php: { icon: 'code-xml', label: 'PHP', cls: 'php' },
  vue: { icon: 'braces', label: 'Vue', cls: 'js' },
  js: { icon: 'braces', label: 'JS', cls: 'js' },
  gradle: { icon: 'package', label: 'Gradle', cls: '' },
};

function renderApps(apps) {
  $('apps').replaceChildren(...apps.map((a) => {
    const muted = focusRunning && a.muteInFocus;
    const status = !a.installed ? 'Not installed' : muted ? 'Muted' : a.running ? 'Running' : 'Closed';
    const cls = ['tag', a.running && !muted ? 'run' : '', muted ? 'muted' : '', a.installed ? '' : 'missing'].join(' ');
    return el('button', { class: cls, title: `Open ${a.name}`, onclick: () => action(`/api/open/app/${encodeURIComponent(a.id)}`).then(() => setTimeout(refreshState, 1200)) },
      el('span', { class: 'chip' }, icon(a.icon, 'app-window')),
      el('span', { class: 'n' }, a.name),
      el('span', { class: 's' }, el('i'), status));
  }));
}

function renderFolders(folders) {
  $('bins').replaceChildren(...folders.map((f) => el('button', {
    class: f.exists ? 'bin' : 'bin missing',
    title: f.exists ? `Open ${f.name} in Finder` : `${f.name} not found`,
    onclick: () => action(`/api/open/folder/${encodeURIComponent(f.id)}`),
  }, icon(f.icon, 'folder'), el('span', {}, f.name))));
}

function age(iso) {
  const days = Math.round((startOfDay(now()) - startOfDay(new Date(iso))) / 864e5);
  if (days <= 0) return 'today';
  if (days === 1) return 'yesterday';
  if (days < 7) return `${days} days`;
  if (days < 30) return `${Math.floor(days / 7)} wk`;
  return `${Math.floor(days / 30)} mo`;
}

function renderProjects(projects) {
  if (!projects.length) {
    $('recent').replaceChildren(el('li', { class: 'empty' }, 'No projects found in Codebase'));
    return;
  }
  $('recent').replaceChildren(...projects.map((p) => {
    const kind = KINDS[p.kind] || { icon: 'folder', label: '', cls: '' };
    return el('li', {}, el('button', {
      class: 'proj',
      title: `Open ${p.name} in VS Code`,
      onclick: () => action(`/api/open/project/${encodeURIComponent(p.name)}`),
    }, icon(kind.icon, 'folder'), el('span', { class: 'nm' }, p.name, p.branch ? el('small', { class: 'br' }, icon('git-branch'), p.branch) : null), el('span', { class: `ty ${kind.cls}` }, kind.label), el('span', { class: 'ago' }, age(p.modified))));
  }));
}

export const updateApps = (apps) => renderIfChanged('apps', { apps, focusRunning }, ({ apps: a }) => renderApps(a));
export const updateFolders = (folders) => renderIfChanged('folders', folders, renderFolders);
export const updateProjects = (projects) => renderIfChanged('projects', { p: projects, day: dateKey(now()) }, ({ p }) => renderProjects(p));
