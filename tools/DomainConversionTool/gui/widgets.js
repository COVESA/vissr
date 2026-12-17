'use strict';
// Widgets that are used by several steps.

// A table that loads a page at a time from the tool, with a filter field.
//   columns: [{ title, render(row) -> string|Node, cls }]
//   load(offset, filter) -> Promise<{ total, rows }>
function pagedTable({ columns, load, pageSize = 50, filterLabel, extraFilters, onRow, emptyText }) {
  let offset = 0;
  let filter = '';
  let seq = 0;
  const filterInput = filterLabel ? h('input', { type: 'search', placeholder: filterLabel, 'aria-label': filterLabel }) : null;
  const status = h('span');
  const prev = h('button', { class: 'btn small', type: 'button' }, 'Previous');
  const next = h('button', { class: 'btn small', type: 'button' }, 'Next');
  const tbody = h('tbody');
  const wrap = h('div', { class: 'tablewrap' }, h('table', { class: 'grid' },
    h('thead', null, h('tr', null, columns.map((c) => h('th', { class: c.cls }, c.title)))), tbody));
  const root = h('div', null,
    h('div', { class: 'tools' }, filterInput, extraFilters ? extraFilters.el : null),
    wrap, h('div', { class: 'pager' }, prev, next, status));

  async function refresh() {
    const my = ++seq;
    let r;
    try {
      r = await load(offset, filter);
    } catch (e) {
      clear(tbody);
      status.textContent = e.message;
      return;
    }
    if (my !== seq) return;
    clear(tbody);
    for (const row of r.rows) {
      const tr = h('tr', onRow ? { class: 'clickable', tabindex: '0' } : null, columns.map((c) => {
        const v = c.render(row);
        return h('td', { class: c.cls }, v);
      }));
      if (onRow) {
        tr.addEventListener('click', () => onRow(row));
        tr.addEventListener('keydown', (e) => { if (e.key === 'Enter') onRow(row); });
      }
      tbody.append(tr);
    }
    if (!r.rows.length) tbody.append(h('tr', null, h('td', { colspan: String(columns.length), class: 'muted' }, emptyText || 'Nothing to show')));
    const first = r.total === 0 ? 0 : offset + 1;
    status.textContent = first + '\u2013' + (offset + r.rows.length) + ' of ' + r.total;
    prev.disabled = offset === 0;
    next.disabled = offset + r.rows.length >= r.total;
  }
  prev.addEventListener('click', () => { offset = Math.max(0, offset - pageSize); refresh(); });
  next.addEventListener('click', () => { offset += pageSize; refresh(); });
  if (filterInput) filterInput.addEventListener('input', debounce(() => { filter = filterInput.value.trim(); offset = 0; refresh(); }, 250));
  if (extraFilters) extraFilters.onChange = () => { offset = 0; refresh(); };
  root.reload = refresh;
  refresh();
  return root;
}

// A field with a text input and a button that opens the file picker.
function pathField({ label, value, mode, pickTitle, hint, placeholder, onChange, id }) {
  const input = h('input', { type: 'text', value: value || '', placeholder: placeholder || '', 'aria-label': label, spellcheck: 'false', id });
  const fire = () => { if (onChange) onChange(input.value.trim()); };
  input.addEventListener('change', fire);
  // also while typing, so that the file has been looked at when the user gets to the button
  input.addEventListener('input', debounce(fire, 400));
  const browse = h('button', { class: 'btn', type: 'button', onclick: async () => {
    const start = input.value.trim();
    const p = await pickPath({ title: pickTitle || label, mode, start, hint });
    if (p) { input.value = p; fire(); }
  } }, 'Browse...');
  const row = h('div', { class: 'row' }, h('label', null, label), h('div', { class: 'field' }, input, browse));
  row.input = input;
  return row;
}

// What DCT found out about a file, in words.
function describeFile(info) {
  switch (info.kind) {
    case 'domain': {
      const parts = [plural(info.signals, 'signal')];
      if (info.capture) parts.push(info.capture + ' with capture periods');
      return { level: 'ok', what: 'Domain file' + (info.domain ? ': ' + info.domain : ' without a Domain: line'), detail: parts.join(', ') };
    }
    case 'mapping':
      return { level: 'ok', what: 'Mapping file: ' + (info.north || '?') + ' \u2192 ' + (info.south || '?'), detail: plural(info.signals, 'mapping entry', 'mapping entries') };
    case 'unitscaling': return { level: 'info', what: 'Unit scaling file', detail: plural(info.signals, 'unit pair') };
    case 'cvt': return { level: 'info', what: 'Conversion file, format ' + info.format, detail: plural(info.signals, 'record') };
    case 'scaling': return { level: 'info', what: 'Scaling file for the feeder', detail: '' };
    case 'directory': return { level: 'bad', what: 'This is a directory', detail: '' };
    case 'yaml': return { level: 'warn', what: 'A YAML file that is not recognised as a domain file or a mapping file', detail: '' };
    default: return { level: 'warn', what: 'Not recognised as a file that DCT reads', detail: '' };
  }
}
