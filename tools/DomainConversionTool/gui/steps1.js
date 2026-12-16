'use strict';
// Step 1, setup, and step 2, import.

const ui = {
  importFile: '', importInfo: null, importDomain: '', importResult: null,
  mapFile: '', mapInfo: null, mapPreview: null, normal: '', fast: '', joinResult: null,
  format: 2, filesResult: null,
};

function blockedNotice(step) {
  const s = state.steps.find((x) => x.id === step);
  return s && s.status === 'blocked' ? banner('warn', h('span', { class: 'what' }, 'Not yet possible. '), s.reason) : null;
}

function nextBack(prev, next, nextLabel) {
  return h('div', { class: 'nav' },
    prev ? h('button', { class: 'btn', type: 'button', onclick: () => show(prev) }, '\u2190 Back') : h('span'),
    next ? h('button', { class: 'btn primary', type: 'button', onclick: () => show(next) }, nextLabel || 'Next \u2192') : h('span'));
}

// ---- step 1 ----

function renderSetup(root) {
  const s = state.settings;
  const wrap = h('div', { class: 'wrap' });
  wrap.append(h('h2', null, '1. Setup'),
    h('p', { class: 'lead' }, 'The tool keeps the signals of the domains in a database. Select the database to use, where the generated files shall be written, and the unit scaling file.'));

  const card = h('div', { class: 'card' });
  const dbRow = pathField({ label: 'Database file', value: s.dbFile, mode: 'save', pickTitle: 'Select or name the database file',
    hint: 'Select an existing database, or type the name of a new one. A new database is created when you apply.', id: 'dbFile' });
  const outRow = pathField({ label: 'Output directory', value: s.outDir, mode: 'dir', pickTitle: 'Select the directory for the generated files', id: 'outDir' });
  const unitRow = pathField({ label: 'Unit scaling file', value: s.unitScaling, mode: 'file', pickTitle: 'Select the unit scaling file', id: 'unitScaling' });
  const msg = h('div');
  const apply = h('button', { class: 'btn primary', type: 'button', id: 'applySetup', onclick: async () => {
    clear(msg);
    try {
      await api('POST', '/api/settings', { dbFile: dbRow.input.value.trim(), outDir: outRow.input.value.trim(), unitScaling: unitRow.input.value.trim() });
      toast('Settings applied');
      await show('setup');
    } catch (e) { msg.append(banner('bad', e.message)); }
  } }, 'Apply');
  card.append(dbRow, outRow, unitRow, h('div', { class: 'row' }, apply), msg);
  wrap.append(card);

  const us = state.unitScaling;
  const status = h('div', { class: 'card' }, h('h3', { style: null }, 'Status'));
  const dl = h('dl', { class: 'kv' });
  dl.append(h('dt', null, 'Database'), h('dd', null, state.domains.length ? plural(state.domains.length, 'domain') + ' imported: ' + state.domains.map((d) => d.name + ' (' + d.signals + ')').join(', ') : 'No domains imported yet'));
  dl.append(h('dt', null, 'Unit scaling'), h('dd', null, us.ok ? h('span', { class: 'badge ok' }, plural(us.entries, 'unit pair') + ' defined') : h('span', { class: 'badge bad' }, us.error)));
  dl.append(h('dt', null, 'Output directory'), h('dd', null, state.outDirExist ? 'Exists' : 'Does not exist yet, it is created when a file is written'));
  dl.append(h('dt', null, 'Latest join'), h('dd', null, state.join.north ? state.join.north + ' \u2192 ' + state.join.south + ', ' + plural(state.join.pairs, 'pair') : 'None'));
  status.append(dl);
  wrap.append(status);
  if (!us.ok) wrap.append(banner('warn', 'The unit scaling file is only needed for the join step, but it must be valid then. Select a correct file above.'));
  wrap.append(nextBack(null, 'import', 'Next: import domains \u2192'));
  root.append(wrap);
}

// ---- step 2 ----

// Finds out what a file is and shows it in the container. The earlier content stays until the answer comes,
// as content that disappears and appears moves the buttons under the mouse pointer.
async function inspectInto(path, assign, container) {
  if (!path) { clear(container); assign(null); return null; }
  let info = null, content;
  try {
    info = await api('GET', '/api/inspect' + q({ path }));
    assign(info);
    const d = describeFile(info);
    content = info.error ? banner('bad', h('span', { class: 'what' }, 'Cannot use this file. '), info.error)
      : banner(d.level, h('span', { class: 'what' }, d.what), d.detail ? ' \u2013 ' + d.detail : '');
  } catch (e) {
    content = banner('bad', e.message);
    assign(null);
  }
  clear(container).append(content);
  return info;
}

function renderImport(root) {
  const wrap = h('div', { class: 'wrap' });
  wrap.append(h('h2', null, '2. Import the domains'),
    h('p', { class: 'lead' }, 'Import the signals of the VSS (northbound) domain and of the vehicle (southbound) domain. Do it once for each of them. Importing a file again adds the signals that are new, and updates capture periods.'));
  const blocked = null;
  const card = h('div', { class: 'card' });
  const detected = h('div');
  const result = h('div');
  const domainInput = h('input', { type: 'text', value: ui.importDomain, placeholder: 'as in the file', 'aria-label': 'Domain name', id: 'domainName', spellcheck: 'false' });
  const importBtn = h('button', { class: 'btn primary', type: 'button', id: 'importBtn', disabled: !ui.importInfo || ui.importInfo.kind !== 'domain' });
  importBtn.textContent = 'Import';
  const fileRow = pathField({ label: 'Domain file', value: ui.importFile, mode: 'file', pickTitle: 'Select a domain file (YAML)', id: 'importFile',
    hint: 'A YAML file with the signals of a domain, in the syntax of VSS. It may have a Domain: line first, that names the domain.',
    onChange: async (p) => {
      if (p === ui.importFile && ui.importInfo) return; // the field only lost focus
      ui.importFile = p; ui.importResult = null; clear(result);
      const info = await inspectInto(p, (i) => { ui.importInfo = i; }, detected);
      importBtn.disabled = !(info && !info.error && (info.kind === 'domain'));
      if (info && info.kind === 'domain' && info.domain) domainInput.placeholder = info.domain;
    } });
  importBtn.addEventListener('click', async () => {
    clear(result);
    importBtn.disabled = true;
    try {
      const r = await api('POST', '/api/import', { file: fileRow.input.value.trim(), domain: domainInput.value.trim() });
      ui.importResult = r;
      ui.importDomain = '';
      toast(plural(r.imported, 'signal') + ' imported into ' + r.domain);
      await refresh();
      renderStepper();
      showImportResult(result, r);
      renderDomains();
    } catch (e) { result.append(banner('bad', e.message)); }
    importBtn.disabled = false;
  });
  domainInput.addEventListener('input', () => { ui.importDomain = domainInput.value; });
  card.append(fileRow, detected,
    h('div', { class: 'row' }, h('label', null, 'Domain name'), h('div', { class: 'field' }, domainInput)),
    h('p', { class: 'hint' }, 'Only needed if the file has no Domain: line, or if the domain shall be stored under another name.'),
    h('div', { class: 'row' }, importBtn), result);
  wrap.append(card);

  const domainsBox = h('div');
  wrap.append(domainsBox);
  function renderDomains() {
    clear(domainsBox);
    const card2 = h('div', { class: 'card' }, h('h3', null, 'Imported domains'));
    if (!state.domains.length) {
      card2.append(h('div', { class: 'empty' }, 'No domains have been imported yet.'));
    } else {
      card2.append(h('div', { class: 'tablewrap' }, h('table', { class: 'grid' },
        h('thead', null, h('tr', null, h('th', null, 'Domain'), h('th', { class: 'num' }, 'Signals'), h('th', { class: 'num' }, 'With capture periods'), h('th'))),
        h('tbody', null, state.domains.map((d) => h('tr', null, h('td', null, d.name), h('td', { class: 'num' }, String(d.signals)), h('td', { class: 'num' }, String(d.withCapture)),
          h('td', null, h('button', { class: 'btn small', type: 'button', onclick: () => browseSignals(d.name) }, 'Browse signals'))))))));
      if (state.domains.length < 2) card2.append(h('p', { class: 'hint' }, 'One more domain is needed for the join: import the vehicle domain too.'));
    }
    domainsBox.append(card2);
  }
  renderDomains();
  if (ui.importInfo) {
    const d = describeFile(ui.importInfo);
    detected.append(ui.importInfo.error ? banner('bad', ui.importInfo.error) : banner(d.level, h('span', { class: 'what' }, d.what), d.detail ? ' \u2013 ' + d.detail : ''));
  }
  if (ui.importResult) showImportResult(result, ui.importResult);
  wrap.append(nextBack('setup', 'join', 'Next: join \u2192'));
  root.append(wrap);
}

function showImportResult(box, r) {
  clear(box);
  const kind = r.imported === 0 && r.duplicates > 0 && !r.captureUpdated ? 'info' : 'ok';
  const b = banner(kind, h('span', { class: 'what' }, plural(r.imported, 'signal') + ' imported into the domain ' + r.domain + '.'));
  if (r.duplicates) b.append(' ' + plural(r.duplicates, 'signal') + ' had been imported before and ' + (r.duplicates === 1 ? 'was' : 'were') + ' left as they were' +
    (r.captureUpdated ? ' (capture periods were updated for ' + r.captureUpdated + ')' : '') + '.');
  const ig = Object.entries(r.ignored || {});
  if (ig.length) b.append(h('div', { class: 'hint' }, 'Properties that DCT does not use were skipped: ' + ig.map(([k, v]) => k + ' (' + v + ')').join(', ') + '.'));
  const msgs = (r.messages || []).filter((m) => !m.startsWith('Duplicate'));
  if (msgs.length) b.append(h('ul', null, msgs.map((m) => h('li', null, m))));
  box.append(b);
}

async function browseSignals(domain) {
  const table = pagedTable({
    filterLabel: 'Filter by name, unit or description', emptyText: 'No signals match',
    columns: [
      { title: 'Signal', render: (r) => h('span', { class: 'mono' }, r.Path) },
      { title: 'Type', render: (r) => r.Type },
      { title: 'Datatype', render: (r) => r.Datatype },
      { title: 'Unit', render: (r) => r.Unit },
      { title: 'Allowed', render: (r) => r.EnumValues ? (JSON.parse(r.EnumValues).length + ' values') : '' },
      { title: 'Capture normal / fast', render: (r) => (r.NormalCapture === null && r.FastCapture === null) ? '' : formatMs(r.NormalCapture) + ' / ' + formatMs(r.FastCapture) },
    ],
    load: async (offset, filter) => {
      const r = await api('GET', '/api/signals' + q({ domain, filter, offset, limit: 50 }));
      return { total: r.total, rows: r.signals };
    },
    onRow: (row) => showSignal(row),
  });
  await openModal('Signals of ' + domain, table, [{ label: 'Close', primary: true, action: () => true }]);
}

function showSignal(sig) {
  const dl = h('dl', { class: 'kv' });
  const add = (k, v) => { if (v !== '' && v !== null && v !== undefined) dl.append(h('dt', null, k), h('dd', null, v)); };
  add('Name', sig.Path); add('Type', sig.Type); add('Datatype', sig.Datatype); add('Unit', sig.Unit);
  add('Min', sig.Min); add('Max', sig.Max); add('Default', sig.Default);
  if (sig.EnumValues) add('Allowed values', JSON.parse(sig.EnumValues).join(', '));
  add('Description', sig.Description); add('Comment', sig.Comment); add('UUID', sig.Uid);
  if (sig.NormalCapture !== null || sig.FastCapture !== null) add('Capture periods', 'normal ' + formatMs(sig.NormalCapture) + ', fast ' + formatMs(sig.FastCapture));
  openModal(sig.Path, dl, [{ label: 'Close', primary: true, action: () => true }]);
}
