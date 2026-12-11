import { $, hhmm, now, api, toast } from './util.js';

let scratchVersion = '';
let scratchSaved = '';
let scratchTimer;
let scratchBusy = false;
let scratchDirty = false;

export async function loadScratch() {
  try {
    const note = await api('/api/scratch');
    if ($('scratch').value !== note.text) $('scratch').value = note.text;
    scratchVersion = note.version;
    scratchSaved = note.text;
    $('scratchstate').textContent = '';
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

$('scratch').addEventListener('input', () => {
  clearTimeout(scratchTimer);
  $('scratchstate').textContent = '';
  scratchTimer = setTimeout(saveScratch, 800);
});
$('scratch').addEventListener('blur', saveScratch);
$('scratch').addEventListener('focus', () => {
  if ($('scratch').value === scratchSaved) loadScratch();
});
