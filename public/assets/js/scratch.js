import { $, hhmm, now, api, toast } from './util.js';

let scratchVersion = '';
let scratchSaved = '';
let scratchTimer;
let scratchBusy = false;
let scratchDirty = false;
let pendingDraft = false;

const DRAFT = 'desk.scratch.draft';

// NOTE: text the server has not confirmed is kept in localStorage with the version it was based on,
// so a save lost to a deskd restart (the PUT failed, or the page reloaded within the 800 ms debounce)
// comes back on the next load instead of being replaced by the server's older text.
function keepDraft() {
  const text = $('scratch').value;
  try {
    if (text === scratchSaved) localStorage.removeItem(DRAFT);
    else localStorage.setItem(DRAFT, JSON.stringify({ text, version: scratchVersion }));
  } catch (err) {
    console.warn('[desk] scratch draft not kept', err);
  }
}

function readDraft() {
  try {
    const draft = JSON.parse(localStorage.getItem(DRAFT));
    return typeof draft?.text === 'string' && typeof draft.version === 'string' ? draft : null;
  } catch {
    return null;
  }
}

export async function loadScratch() {
  try {
    const note = await api('/api/scratch');
    const local = $('scratch').value;
    const restoring = pendingDraft && local !== note.text;
    scratchSaved = note.text;
    if (restoring) {
      if (note.version !== scratchVersion) $('scratch').value = `${note.text.trimEnd()}\n\n${local}`;
    } else if (local !== note.text) {
      $('scratch').value = note.text;
    }
    scratchVersion = note.version;
    $('scratchstate').textContent = '';
    if (pendingDraft) {
      pendingDraft = false;
      keepDraft();
    }
    if (restoring) saveScratch();
  } catch (err) {
    console.error('[desk] scratch load failed', err);
    $('scratchstate').textContent = 'Gagal memuat';
  }
}

// NOTE: on a conflict the file's newer text is loaded and the unsaved local text is appended,
// so neither the dashboard edit nor the outside edit is lost.
async function saveScratch() {
  clearTimeout(scratchTimer);
  if (scratchBusy) {
    scratchDirty = true;
    return;
  }
  const text = $('scratch').value;
  if (text === scratchSaved) return;
  scratchBusy = true;
  $('scratchstate').textContent = 'Menyimpan…';
  try {
    const note = await api('/api/scratch', { method: 'PUT', body: { text, version: scratchVersion } });
    scratchVersion = note.version;
    scratchSaved = text;
    keepDraft();
    $('scratchstate').textContent = `Tersimpan ${hhmm(now())}`;
  } catch (err) {
    console.error('[desk] scratch save failed', err);
    $('scratchstate').textContent = 'Belum tersimpan';
    if (err.status !== 409) {
      toast(`Gagal: ${err.message}`);
    } else {
      toast('Catatan diubah di luar dashboard, teksmu ditambahkan di bawahnya');
      const local = $('scratch').value;
      await loadScratch();
      if (local !== scratchSaved) {
        $('scratch').value = `${scratchSaved.trimEnd()}\n\n${local}`;
        scratchDirty = true;
        keepDraft();
      }
    }
  } finally {
    scratchBusy = false;
    if (scratchDirty) {
      scratchDirty = false;
      saveScratch();
    }
  }
}

const draft = readDraft();
if (draft) {
  $('scratch').value = draft.text;
  scratchVersion = draft.version;
  pendingDraft = true;
}

$('scratch').addEventListener('input', () => {
  keepDraft();
  clearTimeout(scratchTimer);
  $('scratchstate').textContent = '';
  scratchTimer = setTimeout(saveScratch, 800);
});
$('scratch').addEventListener('blur', saveScratch);
$('scratch').addEventListener('focus', () => {
  if ($('scratch').value === scratchSaved) loadScratch();
});
$('notesopen').addEventListener('click', () => $('notesdlg').showModal());
$('ndlgclose').addEventListener('click', () => $('notesdlg').close());
