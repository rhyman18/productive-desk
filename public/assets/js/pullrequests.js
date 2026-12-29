import { $, el, icon, hhmm, action, renderIfChanged } from './util.js';

const ERRORS = {
  not_configured: 'Buat bitbucket.json dulu (lihat README)',
  invalid_settings: 'Isi bitbucket.json salah, cek dengan make doctor',
  rejected: 'Token Bitbucket ditolak, buat token baru (lihat README)',
  unavailable: 'Bitbucket tidak bisa dihubungi',
};

const CLOSED = { MERGED: 'Merged', DECLINED: 'Declined' };

function problems(pr) {
  return [
    pr.review && 'Needs review',
    pr.pipelineFailed && 'Pipeline failed',
    pr.conflict && 'Conflict',
    pr.changesRequested && 'Changes requested',
  ].filter(Boolean);
}

function status(pr) {
  if (CLOSED[pr.state]) return ['led off', CLOSED[pr.state]];
  if (pr.needsYou) return ['led warn', problems(pr)[0]];
  if (pr.draft) return ['led off', 'Draft'];
  if (pr.unchecked) return ['led off', 'Not checked'];
  if (pr.reviewers && pr.approvals === pr.reviewers) return ['led', 'Approved'];
  return ['led off', 'Open'];
}

const initials = (name) => name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => [...w][0].toUpperCase()).join('');

function prRow(pr) {
  const [led, text] = status(pr);
  const meta = [`${pr.repo} #${pr.id}`, pr.review && pr.author, pr.reviewers ? `${pr.approvals}/${pr.reviewers} approval` : 'No reviewers'];
  return el('button', {
    class: pr.needsYou ? 'dev svc need' : 'dev svc',
    title: [pr.title, ...(CLOSED[pr.state] ? [] : problems(pr))].join(' · '),
    onclick: () => action(`/api/open/pr/${encodeURIComponent(pr.repo)}/${pr.id}`),
  },
  el('span', { class: 'chip', 'aria-hidden': 'true' }, (pr.review && initials(pr.author)) || icon('git-pull-request')),
  el('span', { class: 'nm' }, pr.title, el('small', {}, meta.filter(Boolean).join(' · '))),
  el('span', { class: 'conn' }, el('i', { class: led }), text));
}

const notice = (text) => el('div', { class: 'empty' }, icon('circle-alert'), text);

export const updatePullRequests = (view) => renderIfChanged('prs', view, ({ error, missingRepos, pullRequests, updatedAt }) => {
  const rows = pullRequests.map(prRow);
  if (missingRepos?.length) rows.unshift(notice(`Repo tidak ditemukan: ${missingRepos.join(', ')}`));
  if (error) rows.unshift(notice(updatedAt ? `${ERRORS[error]}, ini data ${hhmm(new Date(updatedAt))}` : ERRORS[error]));
  else if (!pullRequests.length) rows.push(el('div', { class: 'empty' }, icon('git-pull-request'), updatedAt ? 'Tidak ada pull request yang terbuka' : 'Memuat…'));

  const waiting = pullRequests.filter((pr) => pr.needsYou).length;
  const open = pullRequests.filter((pr) => !CLOSED[pr.state]).length;
  $('prcount').textContent = open ? `${waiting} ${waiting === 1 ? 'needs' : 'need'} you · ${open} open` : '';
  $('prlist').replaceChildren(...rows);
});
