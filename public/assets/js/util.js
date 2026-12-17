const token = document.querySelector('meta[name="desk-token"]').content;
export const $ = (id) => document.getElementById(id);
const SVG_NS = 'http://www.w3.org/2000/svg';

export const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
export const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

export const pad = (n) => String(n).padStart(2, '0');
export const hhmm = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
export const dateKey = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
export const startOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate());

let clockOffset = 0;
export const now = () => new Date(Date.now() + clockOffset);
export const setClockOffset = (ms) => { clockOffset = ms; };

export function icon(name, fallback = 'circle-dot') {
  const id = name && document.getElementById(`i-${name}`) ? name : fallback;
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('class', 'ic');
  svg.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS(SVG_NS, 'use');
  use.setAttribute('href', `#i-${id}`);
  svg.append(use);
  return svg;
}

export function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value == null || value === false) continue;
    if (key === 'class') node.className = value;
    else if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
    else node.setAttribute(key, value === true ? '' : value);
  }
  for (const child of children.flat()) {
    if (child != null && child !== false) node.append(child);
  }
  return node;
}

export function pickIcon(rules, text, fallback) {
  for (const [re, name] of rules) if (re.test(text)) return name;
  return fallback;
}

export async function api(path, { method = 'GET', body } = {}) {
  const headers = { 'X-Desk-Token': token };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(data.error || `HTTP ${res.status}`), { status: res.status });
  return data;
}

let toastTimer;
export function toast(message) {
  const t = $('toast');
  t.textContent = message;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 3500);
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = el('textarea', { readonly: true, 'aria-hidden': 'true' });
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.append(ta);
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    if (!ok) {
      toast('Gagal menyalin');
      return;
    }
  }
  toast(`Disalin: ${text}`);
}

export async function action(path, body, method = 'POST') {
  try {
    return await api(path, { method, body });
  } catch (err) {
    console.error(`[desk] ${path} failed`, err);
    toast(`Gagal: ${err.message}`);
    return undefined;
  }
}

export const rendered = new Map();
export function renderIfChanged(key, data, fn) {
  const sig = JSON.stringify(data);
  if (rendered.get(key) === sig) return;
  rendered.set(key, sig);
  fn(data);
}

// NOTE: app.js installs the real poller at startup; cards call this live binding so a card never
// has to import the entry module.
export let refreshState = () => {};
export const setRefreshState = (fn) => { refreshState = fn; };
