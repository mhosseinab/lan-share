'use strict';

const $ = id => document.getElementById(id);
const requestHeaders = { 'X-LAN-Share': '1' };
let busy = false;

// Native dialog handles keyboard focus and Escape without a UI library.
const shareDialog = $('share-dialog');
$('share').addEventListener('click', () => shareDialog.showModal());
$('close-share').addEventListener('click', () => shareDialog.close());
shareDialog.addEventListener('click', event => {
  if (event.target !== shareDialog) return;
  const rect = shareDialog.getBoundingClientRect();
  if (event.clientX < rect.left || event.clientX > rect.right ||
      event.clientY < rect.top || event.clientY > rect.bottom) shareDialog.close();
});

async function copyLink(button) {
  const input = button.previousElementSibling;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(input.value);
    } else {
      // Clipboard API is normally unavailable over LAN HTTP.
      input.focus();
      input.select();
      if (!document.execCommand('copy')) throw new Error('Copy unavailable');
    }
    button.textContent = 'Copied';
    setTimeout(() => { button.textContent = 'Copy'; }, 1400);
  } catch {
    input.focus();
    input.select();
    button.textContent = 'Select & copy';
  }
}
for (const button of document.querySelectorAll('.copy')) {
  button.addEventListener('click', () => copyLink(button));
}

function setupUploads() {
  const drop = $('drop');
  if (!drop) return;
  const picker = $('picker');
  const choose = $('choose');
  const status = $('status');
  const progress = $('progress');

  function upload(files) {
    if (!files.length || busy) return;
    busy = true;
    choose.disabled = true;
    progress.hidden = false;
    progress.value = 0;
    status.textContent = `Uploading ${files.length} file(s)…`;
    const data = new FormData();
    for (const file of files) data.append('files', file, file.name);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', 'upload');
    for (const [name, value] of Object.entries(requestHeaders)) xhr.setRequestHeader(name, value);
    xhr.upload.onprogress = event => {
      if (!event.lengthComputable) return;
      progress.value = Math.round(event.loaded / event.total * 100);
      status.textContent = `Uploading… ${progress.value}%`;
    };
    xhr.onload = () => {
      let result;
      try { result = JSON.parse(xhr.responseText); }
      catch { status.textContent = `Upload failed (${xhr.status}).`; return; }
      const messages = [];
      if (result.saved.length) messages.push(`Saved: ${result.saved.join(', ')}`);
      messages.push(...result.errors);
      if (result.saved.length && !result.errors.length) {
        location.reload();
      } else {
        if (result.saved.length) messages.push('Refresh to see saved files.');
        status.textContent = messages.join('\n');
      }
    };
    xhr.onerror = () => { status.textContent = 'Connection lost. Refresh to see completed uploads.'; };
    xhr.onabort = () => { status.textContent = 'Upload cancelled.'; };
    xhr.onloadend = () => { busy = false; choose.disabled = false; progress.hidden = true; };
    xhr.send(data);
  }

  choose.addEventListener('click', () => picker.click());
  picker.addEventListener('change', () => { upload(picker.files); picker.value = ''; });
  drop.addEventListener('dragover', event => { event.preventDefault(); drop.classList.add('active'); });
  drop.addEventListener('dragleave', () => drop.classList.remove('active'));
  drop.addEventListener('drop', event => {
    event.preventDefault();
    drop.classList.remove('active');
    upload(event.dataTransfer.files);
  });
}
setupUploads();
$('refresh').addEventListener('click', () => { if (!busy) location.reload(); });

async function hostAction(path) {
  const response = await fetch(path, { method: 'POST', headers: requestHeaders });
  if (!response.ok) throw new Error(`Request failed (${response.status})`);
  return response;
}
$('folder')?.addEventListener('click', async () => {
  try { await hostAction('folder'); }
  catch { alert('Could not open folder.'); }
});
$('stop')?.addEventListener('click', async () => {
  if (!confirm('Stop sharing for everyone?')) return;
  try {
    const response = await hostAction('stop');
    document.querySelector('main').textContent = await response.text();
  } catch { alert('Could not confirm shutdown.'); }
});
