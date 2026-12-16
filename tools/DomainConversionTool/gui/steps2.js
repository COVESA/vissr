'use strict';
// Step 3, join, step 4, create files, and step 5, the VSS tree.

const CONVERSION_LABELS = {
  none: ['No conversion', ''], boolean: ['Boolean', 'info'], enum: ['Enum', 'info'], linear: ['Linear', 'info'], scaled: ['Scaled', 'info'], failed: ['Failed', 'bad'],
};

function conversionBadge(kind) {
  const [label, cls] = CONVERSION_LABELS[kind] || [kind, ''];
  return h('span', { class: 'badge ' + cls }, label);
}

// ---- step 3 ----

function renderJoin(root) {
  const wrap = h('div', { class: 'wrap' });
  wrap.append(h('h2', null, '3. Join the domains'),
    h('p', { class: 'lead' }, 'The mapping file says which signal of the VSS domain corresponds to which signal of the vehicle domain. The join works out how the data of each pair shall be converted.'));
  const blocked = blockedNotice('join');
  if (blocked) wrap.append(blocked);

  const card = h('div', { class: 'card' });
  const detected = h('div');
  const preview = h('div');
  const result = h('div');
  const joinBtn = h('button', { class: 'btn primary', type: 'button', id: 'joinBtn', disabled: true }, 'Join');
  const normal = h('input', { type: 'text', value: ui.normal, placeholder: state.defaults.normalMs + ' ms', 'aria-label': 'Default normal capture period', id: 'normalCapture', size: '10' });
  const fast = h('input', { type: 'text', value: ui.fast, placeholder: state.defaults.fastMs + ' ms', 'aria-label': 'Default fast capture period', id: 'fastCapture', size: '10' });
  const capErr = h('div', { class: 'err' });

  const captureValid = () => {
    const okN = validCapture(normal.value), okF = validCapture(fast.value);
    normal.classList.toggle('invalid', !okN); fast.classList.toggle('invalid', !okF);
    capErr.textContent = (okN && okF) ? '' : 'Use a whole number of milliseconds, optionally followed by ms or s. Periods of 15 s or more must be whole seconds.';
    return okN && okF;
  };
  const updateButton = () => {
    const p = ui.mapPreview;
    joinBtn.disabled = !(p && !p.problems.length && captureValid() && state.unitScaling.ok);
  };
  const doPreview = async (path) => {
    ui.mapPreview = null;
    if (!path || !ui.mapInfo || ui.mapInfo.kind !== 'mapping') { clear(preview); updateButton(); return; }
    try {
      const p = await api('POST', '/api/join', { file: path, preview: true });
      ui.mapPreview = p;
      showPreview(preview, p);
    } catch (e) { clear(preview).append(banner('bad', e.message)); }
    updateButton();
  };
  const fileRow = pathField({ label: 'Mapping file', value: ui.mapFile, mode: 'file', pickTitle: 'Select the mapping file (YAML)', id: 'mapFile',
    hint: 'A YAML file with NorthBoundDomain, SouthBoundDomain and a Mapping list of North and South signal names.',
    onChange: async (p) => {
      if (p === ui.mapFile && ui.mapInfo) return; // the field only lost focus
      ui.mapFile = p; ui.joinResult = null; clear(result);
      await inspectInto(p, (i) => { ui.mapInfo = i; }, detected);
      await doPreview(p);
    } });
  normal.addEventListener('input', () => { ui.normal = normal.value; updateButton(); });
  fast.addEventListener('input', () => { ui.fast = fast.value; updateButton(); });
  joinBtn.addEventListener('click', async () => {
    clear(result);
    joinBtn.disabled = true;
    try {
      const r = await api('POST', '/api/join', { file: fileRow.input.value.trim(), normalCapture: normal.value.trim(), fastCapture: fast.value.trim() });
      ui.joinResult = r;
      toast('Joined ' + plural(r.pairs, 'signal pair'));
      await show('join', true); // draws the page again, with the table of pairs
      return;
    } catch (e) { result.append(banner('bad', e.message)); }
    updateButton();
  });

  const capture = h('details', { open: !!(ui.normal || ui.fast) }, h('summary', null, 'Capture period defaults (optional)'),
    h('p', { class: 'hint' }, 'The capture period tells the feeder how often to read a signal from the vehicle. These values are used for the vehicle signals that do not have normal-capture or fast-capture in their domain file. 0 means that the feeder shall not read the signal.'),
    h('div', { class: 'row' }, h('label', null, 'Normal'), normal, h('label', null, 'Fast'), fast), capErr);
  card.append(fileRow, detected, preview, capture, h('div', { class: 'row' }, joinBtn), result);
  wrap.append(card);

  if (state.join.north && !ui.joinResult) {
    wrap.append(h('div', { class: 'card' }, h('h3', null, 'Latest join'),
      h('p', null, h('b', null, state.join.north + ' \u2192 ' + state.join.south), ', ' + plural(state.join.pairs, 'pair') + (state.join.failed ? ', ' : ''),
        state.join.failed ? h('span', { class: 'badge bad' }, state.join.failed + ' failed') : null),
      h('p', { class: 'hint' }, 'The result of the join is kept in the database. Join again to use another mapping file.')));
  }
  if (state.join.north) wrap.append(pairsCard());
  if (ui.mapInfo) { const d = describeFile(ui.mapInfo); detected.append(ui.mapInfo.error ? banner('bad', ui.mapInfo.error) : banner(d.level, h('span', { class: 'what' }, d.what), d.detail ? ' \u2013 ' + d.detail : '')); }
  if (ui.mapPreview) showPreview(preview, ui.mapPreview);
  if (ui.joinResult) showJoinResult(result, ui.joinResult);
  updateButton();
  wrap.append(nextBack('import', 'files', 'Next: create files \u2192'));
  root.append(wrap);
}

function showPreview(box, p) {
  clear(box);
  if (p.problems.length) box.append(banner('bad', h('span', { class: 'what' }, 'The join cannot be done with this file.'), h('ul', null, p.problems.map((x) => h('li', null, x)))));
  if (p.missing.length) box.append(banner('warn', h('span', { class: 'what' }, 'Signals that are not in the imported domains. ' ), 'Their pairs are skipped.', h('ul', null, p.missing.map((x) => h('li', { class: 'mono' }, x)))));
  if (!p.problems.length) box.append(banner(p.missing.length ? 'info' : 'ok', plural(p.pairs, 'pair') + ' to join: ' + p.north + ' \u2192 ' + p.south + '.'));
}

function showJoinResult(box, r) {
  clear(box);
  const bad = r.failed.length || r.skipped.length;
  box.append(h('div', null,
    h('span', { class: 'stat ' + (bad ? '' : 'ok') }, h('b', null, String(r.pairs)), h('span', null, 'pairs joined')),
    h('span', { class: 'stat ' + (r.failed.length ? 'bad' : '') }, h('b', null, String(r.failed.length)), h('span', null, 'failed')),
    h('span', { class: 'stat ' + (r.skipped.length ? 'bad' : '') }, h('b', null, String(r.skipped.length)), h('span', null, 'skipped'))));
  if (r.failed.length) box.append(banner('bad', h('span', { class: 'what' }, 'These pairs have no conversion, so the feeder cannot convert them. '),
    'Fix the signal descriptions, add the units to the unit scaling file, or remove the pair from the mapping file, then join again.',
    h('ul', null, r.failed.slice(0, 40).map((x) => h('li', { class: 'mono' }, x)), r.failed.length > 40 ? h('li', null, 'and ' + (r.failed.length - 40) + ' more, see the table below') : null)));
  if (r.skipped.length) box.append(banner('warn', h('span', { class: 'what' }, 'Mapping entries that were skipped because a signal was not found.'),
    h('ul', null, r.skipped.slice(0, 40).map((x) => h('li', { class: 'mono' }, x)))));
  if (r.normalDefaulted || r.fastDefaulted) box.append(banner('info', 'Capture periods: the default normal period ' + formatMs(r.defaults.NormalMs) + ' was used for ' + r.normalDefaulted +
    ' and the default fast period ' + formatMs(r.defaults.FastMs) + ' for ' + r.fastDefaulted + ' of the ' + plural(r.pairs, 'vehicle signal') + '.'));
  if (r.northCapture) box.append(banner('warn', plural(r.northCapture, 'VSS signal') + ' define capture periods. They are only used for vehicle signals, and are ignored.'));
  if (r.captureWarnings.length) box.append(banner('warn', h('span', { class: 'what' }, 'The fast period is longer than the normal period for ' + plural(r.captureWarnings.length, 'signal') + '. '),
    h('ul', null, r.captureWarnings.slice(0, 5).map((x) => h('li', { class: 'mono' }, x)), r.captureWarnings.length > 5 ? h('li', null, 'and more') : null)));
  box.append(banner('ok', 'Written: ' + r.scalingFile + ' and ' + r.datamodelFile + ' in the output directory.'));
}

function pairsCard() {
  const failedOnly = h('input', { type: 'checkbox', id: 'failedOnly' });
  const extra = { el: h('label', null, failedOnly, ' Only failed pairs'), onChange: null };
  failedOnly.addEventListener('change', () => { if (extra.onChange) extra.onChange(); });
  const table = pagedTable({
    filterLabel: 'Filter by signal name', extraFilters: extra, emptyText: 'No pairs',
    columns: [
      { title: VSSname(), render: (r) => h('span', { class: 'mono' }, r.north) },
      { title: 'Vehicle signal', render: (r) => h('span', { class: 'mono' }, r.south) },
      { title: 'Datatype', render: (r) => r.datatype },
      { title: 'Conversion', render: (r) => h('div', null, conversionBadge(r.conversion), r.note ? h('div', { class: 'hint' }, r.note) : null) },
      { title: 'Capture normal / fast', render: (r) => formatMs(r.normalMs) + ' / ' + formatMs(r.fastMs) },
    ],
    load: async (offset, filter) => {
      const r = await api('GET', '/api/pairs' + q({ filter, offset, limit: 50, failed: failedOnly.checked ? '1' : '' }));
      return { total: r.total, rows: r.pairs };
    },
  });
  return h('div', { class: 'card' }, h('h3', null, 'Signal pairs of the latest join'), table);
}
function VSSname() { return state.join.north ? 'VSS signal (' + state.join.north + ')' : 'VSS signal'; }

// ---- step 4 ----

function renderFiles(root) {
  const wrap = h('div', { class: 'wrap' });
  wrap.append(h('h2', null, '4. Create the feeder files'),
    h('p', { class: 'lead' }, 'This creates the conversion file (.cvt) that the feeder reads at startup. It is made from the latest join. The scaling file was created by the join.'));
  const blocked = blockedNotice('files');
  if (blocked) wrap.append(blocked);
  if (state.join.failed) wrap.append(banner('warn', h('span', { class: 'what' }, state.join.failed + ' pairs of the latest join have no conversion. '),
    'They will be in the file, but the feeder cannot convert them. Go back to the join step to see which.'));

  const card = h('div', { class: 'card' });
  const result = h('div');
  const sel = h('select', { id: 'cvtFormat', 'aria-label': 'Format of the conversion file' },
    h('option', { value: String(state.defaults.formatCurrent) }, 'Format ' + state.defaults.formatCurrent + ' (newest, with capture periods)'),
    h('option', { value: String(state.defaults.formatLegacy) }, 'Format ' + state.defaults.formatLegacy + ' (original, for the feeders that exist today)'));
  sel.value = String(ui.format);
  const note = h('div');
  const updateNote = () => {
    clear(note);
    if (sel.value === '2') note.append(banner('warn', h('span', { class: 'what' }, 'The feeders feederv2, feederv3, feederv4 and feeder-evic cannot read format 2 yet. '),
      'They read it as a file without signals. Select format 1 for them. See the compatibility section of the help.'));
    else note.append(banner('info', 'Format 1 has no capture periods. It is read by the existing feeders.'));
  };
  sel.addEventListener('change', () => { ui.format = Number(sel.value); updateNote(); });
  updateNote();
  const btn = h('button', { class: 'btn primary', type: 'button', id: 'createBtn', disabled: !state.join.north }, 'Create the conversion file');
  btn.addEventListener('click', async () => {
    clear(result); btn.disabled = true;
    try {
      const r = await api('POST', '/api/createfiles', { format: Number(sel.value) });
      ui.filesResult = r;
      toast(r.file + ' created');
      await show('files', true);
      return;
    } catch (e) { result.append(banner('bad', e.message)); }
    btn.disabled = !state.join.north;
  });
  card.append(h('div', { class: 'row' }, h('label', null, 'File format'), sel), note, h('div', { class: 'row' }, btn), result);
  wrap.append(card);

  const filesBox = h('div');
  function listBox() {
    clear(filesBox);
    filesBox.append(filesCard(['cvt', 'scaling'], 'Files for the feeder'));
  }
  listBox();
  wrap.append(filesBox);
  if (ui.filesResult) showFilesResult(result, ui.filesResult);
  wrap.append(h('div', { class: 'card' }, h('h3', null, 'Where the files go'),
    h('p', null, 'Store the conversion file and the scaling file in the directory of the feeder. The feeder reads the names given with its -m and -s options, or VssVehicle.cvt and VssVehicleScaling.json if the options are not used.')));
  wrap.append(nextBack('join', 'tree', 'Next: VSS tree \u2192'));
  root.append(wrap);
}

function showFilesResult(box, r) {
  clear(box);
  box.append(banner(r.warnings.length ? 'warn' : 'ok', h('span', { class: 'what' }, r.file + ' was created, '), plural(r.records, 'record') + ', format ' + r.format + '.'));
  if (r.warnings.length) box.append(banner('warn', h('span', { class: 'what' }, plural(r.warnings.length, 'warning') + '. '), h('ul', null, r.warnings.slice(0, 20).map((x) => h('li', { class: 'mono' }, x)),
    r.warnings.length > 20 ? h('li', null, 'and ' + (r.warnings.length - 20) + ' more') : null)));
}

// The generated files of the output directory, with ways to look at them and to download them.
function filesCard(kinds, title) {
  const files = state.files.filter((f) => kinds.includes(f.kind));
  const card = h('div', { class: 'card' }, h('h3', null, title));
  if (!files.length) { card.append(h('div', { class: 'empty' }, 'No files have been created yet in ' + state.settings.outDir)); return card; }
  card.append(h('div', { class: 'tablewrap' }, h('table', { class: 'grid' },
    h('thead', null, h('tr', null, h('th', null, 'File'), h('th', { class: 'num' }, 'Size'), h('th', null, 'Modified'), h('th'))),
    h('tbody', null, files.map((f) => h('tr', null, h('td', { class: 'mono' }, f.name), h('td', { class: 'num' }, formatSize(f.size)), h('td', null, new Date(f.modified).toLocaleString()),
      h('td', null, h('button', { class: 'btn small', type: 'button', onclick: () => (f.kind === 'cvt' ? inspectCvt(f.name) : viewFile(f.name)) }, f.kind === 'cvt' ? 'Inspect' : 'View'), ' ',
        h('a', { class: 'btn small', href: '/api/file' + q({ name: f.name, download: '1' }), download: f.name }, 'Download'))))))));
  card.append(h('p', { class: 'hint' }, 'Directory: ' + state.settings.outDir));
  return card;
}

async function viewFile(name) {
  try {
    const r = await api('GET', '/api/file' + q({ name }));
    const pre = h('pre', { tabindex: '0' }, h('code', { text: r.text }));
    await openModal(name, h('div', null, r.truncated ? banner('info', 'Only the start of the file is shown.') : null, pre), [{ label: 'Close', primary: true, action: () => true }]);
  } catch (e) { toast(e.message, true); }
}

async function inspectCvt(name) {
  const first = await api('GET', '/api/cvt' + q({ name, limit: 1 })).catch((e) => { toast(e.message, true); return null; });
  if (!first) return;
  const table = pagedTable({
    filterLabel: 'Filter by signal name', emptyText: 'No records match',
    columns: [
      { title: 'Signal', render: (r) => h('span', { class: 'mono' }, r.name) },
      { title: 'Pair', render: (r) => h('span', { class: 'mono' }, r.partner) },
      { title: 'Type', render: (r) => r.type },
      { title: 'Datatype', render: (r) => r.datatype },
      { title: 'Conversion', cls: 'num', render: (r) => r.convertIndex === 65535 ? h('span', { class: 'badge bad' }, 'failed') : String(r.convertIndex) },
      first.format >= 2 ? { title: 'Capture period', render: (r) => r.capturePeriodMs === null ? h('span', { class: 'badge bad' }, 'invalid (' + r.captureRaw + ')') : formatMs(r.capturePeriodMs) } : null,
    ].filter(Boolean),
    load: async (offset, filter) => {
      const r = await api('GET', '/api/cvt' + q({ name, filter, offset, limit: 50 }));
      return { total: r.total, rows: r.records };
    },
  });
  const intro = h('p', { class: 'hint' }, 'Format ' + first.format + ', ' + plural(first.all, 'record') + '. ' +
    (first.format >= 2 ? 'The capture period of a vehicle signal is its normal period, and the one of the VSS signal that it is paired with is its fast period.' : 'This format has no capture periods.'));
  await openModal(name, h('div', null, intro, table), [{ label: 'Close', primary: true, action: () => true }]);
}

// ---- step 5 ----

function renderTree(root) {
  const wrap = h('div', { class: 'wrap' });
  wrap.append(h('h2', null, '5. The VSS tree'),
    h('p', { class: 'lead' }, 'The VISS server needs the VSS signals of the join as a binary tree. DCT has written them as a VSS-tools YAML file. The binary tree is made from it with the VSS-tools.'));
  const blocked = blockedNotice('tree');
  if (blocked) wrap.append(blocked);

  const dm = state.join.north ? 'Datamodel-' + state.join.north + '-' + state.join.south + '.yaml' : '';
  const have = state.files.some((f) => f.name === dm);
  const card = h('div', { class: 'card' }, h('h3', null, 'The datamodel of the join'));
  if (have) {
    card.append(h('p', null, h('span', { class: 'badge ok' }, 'Ready'), ' ', h('span', { class: 'mono' }, dm), ' contains the ' + plural(state.join.pairs, 'signal') + ' of the join, with the branches that lead to them.'),
      h('div', { class: 'row' }, h('button', { class: 'btn', type: 'button', onclick: () => viewFile(dm) }, 'View'), h('a', { class: 'btn', href: '/api/file' + q({ name: dm, download: '1' }), download: dm }, 'Download')));
    const outDir = state.settings.outDir;
    const cmd = 'vspec export binary --vspec ' + dm + ' -u units.yaml -q quantities.yaml --output vss_vissv2.binary';
    const cmdBox = h('pre', { id: 'vspecCmd' }, h('code', { text: cmd }));
    card.append(h('h3', null, 'Create the binary tree'),
      h('p', null, 'Run this in ', h('span', { class: 'mono' }, outDir), ' (the exact syntax depends on the version of the VSS-tools). units.yaml and quantities.yaml are the files of the VSS release that the domain is based on.'),
      cmdBox, h('div', { class: 'row' }, h('button', { class: 'btn', type: 'button', onclick: () => copyText(cmd) }, 'Copy the command')),
      h('p', null, 'Put the resulting vss_vissv2.binary in the directory of the VISS server.'));
  } else {
    card.append(state.join.north ? h('p', null, 'The datamodel file ' + dm + ' is not in the output directory. Join again to create it.') : h('p', null, 'The datamodel of the join is created by the join step.'));
  }
  wrap.append(card);

  const other = h('div', { class: 'card' }, h('h3', null, 'The datamodel of a single domain'),
    h('p', { class: 'hint' }, 'Creates a VSS-tools file with all signals of one imported domain, not only the ones in the join.'));
  if (!state.domains.length) other.append(h('div', { class: 'empty' }, 'No domains have been imported.'));
  else {
    const dom = h('select', { id: 'dmDomain', 'aria-label': 'Domain' }, state.domains.map((d) => h('option', { value: d.name }, d.name + ' (' + d.signals + ')')));
    const content = h('select', { id: 'dmContent', 'aria-label': 'Content' }, h('option', { value: 'complete' }, 'Complete tree, with branches'), h('option', { value: 'leaf' }, 'Signals only'));
    const out = h('div');
    other.append(h('div', { class: 'row' }, h('label', null, 'Domain'), dom, content,
      h('button', { class: 'btn primary', type: 'button', id: 'dmBtn', onclick: async () => {
        clear(out);
        try {
          const r = await api('POST', '/api/datamodel', { domain: dom.value, content: content.value });
          ui.datamodelFile = r.file;
          await show('tree', true);
          return;
        } catch (e) { out.append(banner('bad', e.message)); }
      } }, 'Create')), out);
  }
  if (ui.datamodelFile) other.append(banner('ok', ui.datamodelFile + ' was created in the output directory.'));
  wrap.append(other, filesCard(['datamodel'], 'Datamodel files'));
  wrap.append(nextBack('files', null));
  root.append(wrap);
}
