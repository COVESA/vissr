'use strict';
// The main program of the user interface: state, the bar of steps, and moving between the steps.

const STEPS = [
  { id: 'setup', title: 'Setup', render: renderSetup },
  { id: 'import', title: 'Import', render: renderImport },
  { id: 'join', title: 'Join', render: renderJoin },
  { id: 'files', title: 'Create files', render: renderFiles },
  { id: 'tree', title: 'VSS tree', render: renderTree },
];

let state = null;
let currentStep = 'setup';

async function refresh() {
  state = await api('GET', '/api/state');
  document.getElementById('dbline').textContent = 'Database: ' + state.settings.dbFile;
  document.getElementById('dbline').title = state.settings.dbFile;
}

function renderStepper() {
  const nav = clear(document.getElementById('stepper'));
  STEPS.forEach((s, i) => {
    const st = state.steps.find((x) => x.id === s.id) || { status: 'ready' };
    const mark = st.status === 'done' ? '\u2713' : String(i + 1);
    const btn = h('button', {
      class: 'step ' + st.status + (s.id === currentStep ? ' current' : ''), type: 'button', 'data-step': s.id,
      'aria-current': s.id === currentStep ? 'step' : null, title: st.reason || (st.status === 'done' ? 'Done' : ''),
      onclick: () => show(s.id),
    }, h('span', { class: 'num' }, mark), s.title);
    nav.append(btn);
  });
}

async function show(id, keepScroll) {
  const step = STEPS.find((s) => s.id === id);
  if (!step) return;
  const changed = currentStep !== id;
  currentStep = id;
  try { await refresh(); } catch (e) { toast(e.message, true); }
  renderStepper();
  const main = document.getElementById('main');
  const scroll = main.scrollTop;
  clear(main);
  try { step.render(main); } catch (e) { main.append(banner('bad', 'Something went wrong in the page: ' + e.message)); console.error(e); }
  main.scrollTop = keepScroll ? scroll : 0;
  if (changed || !help.phase) helpShowPhase(id);
  history.replaceState(null, '', '#' + id);
  if (changed) main.focus({ preventScroll: true });
}

async function start() {
  helpInit();
  document.getElementById('quitBtn').addEventListener('click', async () => {
    if (!(await confirmDialog('Stop the tool', 'The tool will stop and this page will no longer work. Files that have been created are kept.', 'Stop'))) return;
    try { await api('POST', '/api/quit'); } catch (e) { /* it stops while answering */ }
    clear(document.getElementById('main')).append(h('div', { class: 'wrap' }, banner('info', 'The tool has been stopped. You can close this page.')));
    clear(document.getElementById('stepper'));
    document.getElementById('help').hidden = true;
  });
  try {
    await refresh();
  } catch (e) {
    document.getElementById('main').append(banner('bad', e.message));
    return;
  }
  const wanted = location.hash.replace('#', '');
  let first = STEPS.some((s) => s.id === wanted) ? wanted : null;
  if (!first) {
    // Start at the first step that is not done, but not in the setup if that has been done before
    const todo = state.steps.find((s) => s.status !== 'done' && s.id !== 'setup');
    first = state.domains.length === 0 && !state.join.north ? 'setup' : (todo ? todo.id : 'files');
  }
  await show(first);
}

window.addEventListener('DOMContentLoaded', start);
