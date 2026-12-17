'use strict';
// The help panel shows the part of the documentation that is relevant to the current step.
// The HTML of the documentation is made by the tool from its README, where all text is escaped.

const help = {
  index: null,
  phase: null,
  open: true,
};

async function helpLoadIndex() {
  if (!help.index) help.index = await api('GET', '/api/docs');
  return help.index;
}

function helpBody() { return document.getElementById('helpBody'); }

function helpWire(container) {
  container.querySelectorAll('a[data-doc]').forEach((a) => {
    a.addEventListener('click', (e) => { e.preventDefault(); helpShowSection(a.getAttribute('data-doc')); });
  });
}

function helpSectionEl(sec, level) {
  const box = h('section', { id: 'doc-' + sec.id });
  box.append(h('h' + Math.min(Math.max(level, 3), 5), null, sec.title));
  const body = h('div');
  body.innerHTML = sec.html || '';
  helpWire(body);
  box.append(body);
  return box;
}

async function helpShowPhase(name) {
  help.phase = name;
  const body = clear(helpBody());
  try {
    const r = await api('GET', '/api/docs/phase' + q({ name }));
    if (help.phase !== name) return;
    body.append(h('div', { class: 'hint' }, 'Documentation for this step'));
    for (const sec of r.sections) body.append(helpSectionEl(sec, 3));
    if (r.related.length) {
      body.append(h('h4', null, 'See also'));
      const rel = h('div', { class: 'related' });
      for (const s of r.related) rel.append(h('a', { href: '#' + s.id, onclick: (e) => { e.preventDefault(); helpShowSection(s.id); } }, s.title));
      body.append(rel);
    }
    body.scrollTop = 0;
  } catch (e) {
    body.append(banner('bad', 'The documentation could not be loaded: ' + e.message));
  }
}

async function helpShowSection(id) {
  const body = clear(helpBody());
  document.getElementById('docSearch').value = '';
  try {
    const sec = await api('GET', '/api/docs/section' + q({ id }));
    body.append(h('button', { class: 'btn small linklike', type: 'button', onclick: () => helpShowPhase(currentStep) }, '\u2190 Back to this step'));
    body.append(helpSectionEl(sec, sec.level));
    const idx = await helpLoadIndex();
    const children = idx.sections.filter((s) => s.parent === id);
    if (children.length) {
      body.append(h('h4', null, 'Subsections'));
      for (const c of children) body.append(h('div', null, h('a', { href: '#' + c.id, onclick: (e) => { e.preventDefault(); helpShowSection(c.id); } }, c.title)));
    }
    body.scrollTop = 0;
  } catch (e) {
    body.append(banner('bad', e.message));
  }
}

async function helpShowToc() {
  const body = clear(helpBody());
  const idx = await helpLoadIndex();
  body.append(h('button', { class: 'btn small linklike', type: 'button', onclick: () => helpShowPhase(currentStep) }, '\u2190 Back to this step'));
  body.append(h('h4', null, 'All of the documentation'));
  const toc = h('div', { class: 'toc' });
  for (const s of idx.sections) {
    if (s.level < 2) continue;
    toc.append(h('a', { href: '#' + s.id, class: 'l' + s.level, onclick: (e) => { e.preventDefault(); helpShowSection(s.id); } }, s.title));
  }
  body.append(toc);
}

async function helpSearch(text) {
  if (!text.trim()) { helpShowPhase(currentStep); return; }
  const body = clear(helpBody());
  try {
    const r = await api('GET', '/api/docs/search' + q({ q: text }));
    if (document.getElementById('docSearch').value !== text) return;
    body.append(h('div', { class: 'hint' }, plural(r.hits.length, 'section') + ' found'));
    for (const hit of r.hits) {
      body.append(h('div', { class: 'hit', tabindex: '0', onclick: () => helpShowSection(hit.id), onkeydown: (e) => { if (e.key === 'Enter') helpShowSection(hit.id); } },
        h('b', null, hit.title), h('div', { class: 'muted' }, hit.snippet)));
    }
  } catch (e) {
    body.append(banner('bad', e.message));
  }
}

function helpInit() {
  document.getElementById('docSearch').addEventListener('input', debounce((e) => helpSearch(e.target.value), 250));
  document.getElementById('docToc').addEventListener('click', helpShowToc);
  const toggle = document.getElementById('helpToggle');
  toggle.addEventListener('click', () => {
    help.open = !help.open;
    document.getElementById('layout').classList.toggle('nohelp', !help.open);
    toggle.setAttribute('aria-pressed', String(help.open));
  });
  // On a narrow window the panel covers the page, so it starts closed and closes when the window becomes narrow.
  const narrow = window.matchMedia('(max-width: 1000px)');
  const apply = () => {
    if (!narrow.matches) return;
    help.open = false;
    document.getElementById('layout').classList.add('nohelp');
    toggle.setAttribute('aria-pressed', 'false');
  };
  apply();
  narrow.addEventListener('change', apply);
}
