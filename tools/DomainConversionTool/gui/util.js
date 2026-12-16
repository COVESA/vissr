'use strict';
// Helpers shared by the files of the user interface.
// Text from files and from the server is always put in the page with textContent, never as HTML.

function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === null || v === undefined || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'text') el.textContent = v;
      else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
      else if (v === true) el.setAttribute(k, '');
      else el.setAttribute(k, v);
    }
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c.nodeType ? c : document.createTextNode(String(c)));
  }
  return el;
}

function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }

async function api(method, path, body) {
  const opts = { method, headers: {} };
  if (method !== 'GET') {
    opts.headers['Content-Type'] = 'application/json';
    opts.headers['X-DCT-Request'] = '1';
    opts.body = JSON.stringify(body || {});
  }
  let resp;
  try {
    resp = await fetch(path, opts);
  } catch (e) {
    throw new Error('The tool does not answer. Has it been stopped?');
  }
  let data = null;
  const text = await resp.text();
  try { data = text ? JSON.parse(text) : null; } catch (e) { /* not JSON */ }
  if (!resp.ok) {
    throw new Error((data && data.error) || text || ('Request failed (' + resp.status + ')'));
  }
  return data;
}

function q(params) {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== '') u.set(k, v);
  const s = u.toString();
  return s ? '?' + s : '';
}

let toastTimer = null;
function toast(message, bad) {
  const t = document.getElementById('toast');
  t.textContent = message;
  t.className = 'toast' + (bad ? ' bad' : '');
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, bad ? 8000 : 3500);
}

function formatMs(ms) {
  if (ms === null || ms === undefined) return '\u2013';
  if (ms === 0) return 'off';
  if (ms >= 15000 && ms % 1000 === 0) return (ms / 1000) + ' s';
  return ms + ' ms';
}

function plural(n, one, many) { return n + ' ' + (n === 1 ? one : (many || one + 's')); }
function formatSize(n) {
  if (n < 1024) return n + ' B';
  if (n < 1048576) return (n / 1024).toFixed(1) + ' KB';
  return (n / 1048576).toFixed(1) + ' MB';
}

// A capture period as the user may type it: a whole number of ms, optionally followed by ms or s.
function validCapture(text) {
  const t = text.trim().toLowerCase();
  if (t === '') return true;
  const m = /^(\d{1,9})\s*(ms|s)?$/.exec(t);
  if (!m) return false;
  const ms = Number(m[1]) * (m[2] === 's' ? 1000 : 1);
  if (ms < 15000) return true;
  return ms % 1000 === 0 && ms / 1000 <= 50535;
}

function banner(kind, ...content) { return h('div', { class: 'banner ' + kind, role: kind === 'bad' ? 'alert' : null }, ...content); }

function debounce(fn, ms) {
  let t = null;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast('Copied');
  } catch (e) {
    toast('Could not copy, select the text and copy it', true);
  }
}

// ---- dialogs ----

let modalClose = null;
function openModal(title, bodyEl, buttons) {
  const modal = document.getElementById('modal');
  const previous = document.activeElement;
  const close = (result) => {
    modal.hidden = true;
    clear(modal);
    document.removeEventListener('keydown', onKey, true);
    modalClose = null;
    if (previous && previous.focus) previous.focus();
    return result;
  };
  const onKey = (e) => { if (e.key === 'Escape') { e.stopPropagation(); close(); if (modalResolve) modalResolve(null); } };
  let modalResolve = null;
  const promise = new Promise((res) => { modalResolve = res; });
  const footer = h('footer', null, buttons.map((b) => h('button', {
    class: 'btn' + (b.primary ? ' primary' : ''), type: 'button', id: b.id, onclick: async () => {
      const r = await b.action();
      if (r !== false) { close(); modalResolve(r === undefined ? true : r); }
    },
  }, b.label)));
  clear(modal).append(h('div', { class: 'dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
    h('header', null, h('h2', null, title), h('button', { class: 'btn ghost small', type: 'button', onclick: () => { close(); modalResolve(null); }, 'aria-label': 'Close' }, '\u2715')),
    h('div', { class: 'body' }, bodyEl), footer));
  modal.hidden = false;
  document.addEventListener('keydown', onKey, true);
  modalClose = () => { close(); modalResolve(null); };
  const first = modal.querySelector('input, button.primary, button');
  if (first) first.focus();
  return promise;
}

function confirmDialog(title, message, okLabel) {
  return openModal(title, h('p', null, message), [
    { label: 'Cancel', action: () => null },
    { label: okLabel || 'OK', primary: true, action: () => true },
  ]).then((r) => r === true);
}

// ---- the file picker ----
//
// A web page cannot find out the real path of a file that the user selects, so the tool lists the files itself.
// mode is file (an existing file), dir (a directory) or save (a file that may not exist yet).

async function pickPath({ title, mode, start, hint }) {
  let current = null;
  let selected = '';
  const list = h('div', { class: 'fb', role: 'listbox', 'aria-label': 'Files' });
  const pathInput = h('input', { type: 'text', 'aria-label': 'Directory', spellcheck: 'false' });
  const nameInput = mode === 'save' ? h('input', { type: 'text', 'aria-label': 'File name', placeholder: 'File name', spellcheck: 'false' }) : null;
  const shortcuts = h('div', { class: 'shortcuts' });
  const info = h('div', { class: 'hint' });
  const chosen = h('div', { class: 'hint mono' });
  const sep = () => (current && current.sep) || '/';

  const joinPath = (dir, name) => dir.endsWith(sep()) ? dir + name : dir + sep() + name;
  const update = () => {
    if (mode === 'save') selected = nameInput.value.trim() ? joinPath(current.path, nameInput.value.trim()) : '';
    chosen.textContent = selected ? 'Selected: ' + selected : (mode === 'dir' ? 'Selected: ' + (current ? current.path : '') : '');
    if (mode === 'dir' && !selected && current) selected = current.path;
  };
  const load = async (p) => {
    try {
      const r = await api('GET', '/api/fs' + q({ path: p }));
      current = r;
      pathInput.value = r.path;
      clear(shortcuts);
      for (const root of r.roots || []) shortcuts.append(h('button', { class: 'btn small', type: 'button', onclick: () => load(root) }, root));
      for (const s of r.shortcuts || []) shortcuts.append(h('button', { class: 'btn small', type: 'button', onclick: () => load(s.path), title: s.path }, s.name));
      clear(list);
      if (r.parent) list.append(h('div', { class: 'item', role: 'option', tabindex: '0', onclick: () => load(r.parent), onkeydown: (e) => { if (e.key === 'Enter') load(r.parent); } }, '\u2191', h('span', null, '..  (up)')));
      for (const e of r.entries) {
        const full = joinPath(r.path, e.name);
        const selectable = mode === 'dir' ? false : !e.isDir;
        const item = h('div', { class: 'item' + (e.isDir || selectable ? '' : ' dim'), role: 'option', tabindex: '0', 'data-path': full },
          e.isDir ? '\uD83D\uDCC1' : '\uD83D\uDCC4', h('span', null, e.name), e.isDir ? null : h('span', { class: 'sz' }, formatSize(e.size)));
        const activate = () => {
          if (e.isDir) { load(full); return; }
          if (mode === 'dir') return;
          list.querySelectorAll('.item.sel').forEach((n) => n.classList.remove('sel'));
          item.classList.add('sel');
          selected = full;
          if (nameInput) nameInput.value = e.name;
          update();
        };
        item.addEventListener('click', activate);
        item.addEventListener('dblclick', () => { if (!e.isDir && mode !== 'dir') { activate(); document.getElementById('pickOk').click(); } });
        item.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') activate(); });
        list.append(item);
      }
      if (!r.entries.length) list.append(h('div', { class: 'item dim' }, 'This directory is empty'));
      info.textContent = r.truncated ? 'Only the first 3000 entries are shown.' : '';
      if (mode === 'dir') selected = r.path;
      update();
    } catch (e) {
      info.textContent = e.message;
    }
  };
  pathInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') load(pathInput.value); });
  if (nameInput) nameInput.addEventListener('input', update);
  const body = h('div', null, hint ? h('p', { class: 'hint' }, hint) : null, shortcuts,
    h('div', { class: 'crumbs' }, pathInput, h('button', { class: 'btn', type: 'button', onclick: () => load(pathInput.value) }, 'Go')),
    list, info, nameInput ? h('div', { class: 'row' }, h('label', null, 'File name'), nameInput) : null, chosen);
  const result = openModal(title, body, [
    { label: 'Cancel', action: () => null },
    { id: 'pickOk', label: mode === 'dir' ? 'Select this directory' : 'Select', primary: true, action: () => {
      update();
      if (!selected) { info.textContent = 'Select a file first.'; return false; }
      return selected;
    } },
  ]);
  await load(start || '');
  return result;
}
