// Resources tab: memory and CPU limits of a server, changed through PATCH /servers/{id}, and
// auto-pause, changed through PUT /servers/{id}/auto-pause (docs/API.md). The API accepts both
// only while the server is stopped, so the forms are enabled only in that state; the Java heap
// follows the memory limit on the next start.
import { api } from './api.js';
import { clearFormError, formValues, h, showFormError, toast } from './dom.js';
import { ACTIVE, STOPPED, limitFields } from './server-actions.js';

export function mountResourcesManager(root, { id, onSaved }) {
  let server = null;
  let saving = false;

  const fields = limitFields();
  const inputs = fields.map((f) => f.querySelector('input'));
  const [memory, cpu] = inputs;
  const note = h('p', { class: 'text-xs text-muted', role: 'status' });
  const saveBtn = h('button', { class: 'btn btn-primary', type: 'submit' }, 'Save');
  const form = h('form', { class: 'flex max-w-md flex-col gap-4', novalidate: true },
    h('div', { class: 'grid grid-cols-2 gap-4' }, ...fields),
    h('p', { class: 'text-xs text-muted' }, 'The Java heap uses 75% of the memory limit. Changes apply on the next start.'),
    note,
    h('p', { class: 'form-error', 'data-error': true, role: 'alert', hidden: true }),
    h('div', { class: 'flex justify-end' }, saveBtn));

  // Auto-pause: the game image freezes the game while nobody plays and wakes it on connect.
  let pausing = false;
  const pauseBox = h('input', { type: 'checkbox', class: 'size-4 accent-primary' });
  const pauseNote = h('p', { class: 'text-xs text-muted', role: 'status' });
  const pauseBtn = h('button', { class: 'btn btn-primary', type: 'submit' }, 'Save');
  const pauseForm = h('form', { class: 'mt-6 flex max-w-md flex-col gap-3 border-t border-border pt-4', novalidate: true },
    h('h2', { class: 'text-sm font-semibold' }, 'Pause when empty'),
    h('label', { class: 'flex items-center gap-2 text-sm' }, pauseBox, 'Freeze the game while nobody is playing'),
    h('p', { class: 'text-xs text-muted' },
      'The game freezes 10 minutes after a start without players and 1 hour after the last player leaves. ' +
      'The first player to connect wakes it: that attempt may time out, the next one joins. ' +
      'Saves CPU, not memory. Saving replaces the container; the world and files stay.'),
    pauseNote,
    h('div', { class: 'flex justify-end' }, pauseBtn));
  root.replaceChildren(form, pauseForm);

  const editable = () => STOPPED.has(server?.status);
  const changed = () => server && (Number(memory.value) !== server.memory_mb || Number(cpu.value) !== server.cpu_cores);

  function fill() {
    memory.value = String(server.memory_mb);
    cpu.value = String(server.cpu_cores);
  }

  function renderPause() {
    const on = editable() && !pausing;
    pauseBox.disabled = !on;
    pauseBtn.disabled = !on || !server || pauseBox.checked === server.auto_pause;
    pauseBtn.textContent = pausing ? 'Saving…' : 'Save';
    if (!server || editable()) pauseNote.textContent = '';
    else pauseNote.textContent = 'Stop the server to change this.';
  }

  pauseBox.addEventListener('change', renderPause);

  pauseForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!editable() || pausing || pauseBox.checked === server.auto_pause) return;
    pausing = true;
    renderPause();
    try {
      const view = await api('PUT', `/servers/${id}/auto-pause`, { enabled: pauseBox.checked });
      server = view;
      toast(view.auto_pause ? 'Pause when empty is on. It applies on the next start.' : 'Pause when empty is off.', 'success');
      onSaved?.(view);
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      pausing = false;
      renderPause();
    }
  });

  function render() {
    renderPause();
    const on = editable() && !saving;
    for (const i of inputs) i.disabled = !on;
    saveBtn.disabled = !on || !changed();
    saveBtn.textContent = saving ? 'Saving…' : 'Save';
    if (!server || editable()) note.textContent = '';
    else if (ACTIVE.has(server.status)) note.textContent = 'Stop the server to change its memory or CPU limits.';
    else note.textContent = 'Limits can only be changed while the server is stopped.';
  }

  for (const i of inputs) i.addEventListener('input', render);

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!editable() || !changed() || saving) return;
    clearFormError(form);
    const v = formValues(form);
    saving = true;
    render();
    try {
      const view = await api('PATCH', `/servers/${id}`, { memory_mb: Number(v.memory_mb), cpu_cores: Number(v.cpu_cores) });
      server = view;
      fill();
      toast('Limits saved. They apply on the next start.', 'success');
      onSaved?.(view);
      saving = false;
      render();
    } catch (err) {
      saving = false;
      render(); // re-enable the inputs first so the error can focus the offending field
      showFormError(form, err);
    }
  });

  return {
    // setServer follows the page's server view; values the user is editing are kept.
    setServer(next) {
      const dirty = changed();
      const pauseDirty = server && pauseBox.checked !== server.auto_pause;
      server = next;
      if (!dirty) fill();
      if (!pauseDirty) pauseBox.checked = server.auto_pause;
      render();
    },
  };
}
