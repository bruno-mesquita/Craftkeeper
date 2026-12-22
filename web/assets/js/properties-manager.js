// A server's configuration file as a form. `config` (config-files.js) knows the file: its
// format and the settings to show. Reads and writes go through the file API
// (docs/API.md, "Files": GET/PUT /files/content), so writes stay atomic, confined to the
// server directory and guarded by the file version. Only the lines of changed keys are
// rewritten: comments, order and unknown lines are kept as they are.
import { api, ApiError } from './api.js';
import { confirmDialog } from './dialog.js';
import { h, toast } from './dom.js';

// --- MOTD ----------------------------------------------------------------------------------

const MOTD_COLORS = {
  0: ['Black', '#000000'], 1: ['Dark blue', '#0000AA'], 2: ['Dark green', '#00AA00'], 3: ['Dark aqua', '#00AAAA'],
  4: ['Dark red', '#AA0000'], 5: ['Dark purple', '#AA00AA'], 6: ['Gold', '#FFAA00'], 7: ['Gray', '#AAAAAA'],
  8: ['Dark gray', '#555555'], 9: ['Blue', '#5555FF'], a: ['Green', '#55FF55'], b: ['Aqua', '#55FFFF'],
  c: ['Red', '#FF5555'], d: ['Light purple', '#FF55FF'], e: ['Yellow', '#FFFF55'], f: ['White', '#FFFFFF'],
};
const MOTD_STYLES = [['l', 'B', 'Bold'], ['o', 'I', 'Italic'], ['n', 'U', 'Underline'], ['m', 'S', 'Strikethrough'], ['r', 'R', 'Reset']];

// renderMotd turns § codes into styled spans, as the multiplayer list shows them.
function renderMotd(target, value) {
  const lines = value.split('\n').slice(0, 2);
  target.replaceChildren(...lines.map((line) => {
    const row = h('div', { class: 'min-h-5 truncate' });
    let style = {};
    for (const part of line.split(/(§[0-9a-fk-or])/i)) {
      if (/^§[0-9a-fk-or]$/i.test(part)) {
        const c = part[1].toLowerCase();
        if (MOTD_COLORS[c]) style = { color: MOTD_COLORS[c][1] };
        else if (c === 'r') style = {};
        else style = { ...style, [c]: true };
        continue;
      }
      if (!part) continue;
      const span = h('span', null, part);
      span.style.color = style.color ?? '#AAAAAA';
      if (style.l) span.style.fontWeight = '700';
      if (style.o) span.style.fontStyle = 'italic';
      span.style.textDecoration = [style.n && 'underline', style.m && 'line-through'].filter(Boolean).join(' ') || 'none';
      row.append(span);
    }
    return row;
  }));
}

// --- manager ---------------------------------------------------------------------------------

export function mountPropertiesManager(root, { id, config, onRestart }) {
  const { file: FILE, parse, serialize, groups: GROUPS } = config;
  const KNOWN = new Set(GROUPS.flatMap((g) => g.fields.map((f) => f.key)));
  const base = `/servers/${id}/files/content`;
  let running = false;
  let file = null; // { exists, version, lines, values }
  let rows = []; // { def, control, row, original }
  const edits = new Map(); // key → new value, only keys that differ from `original`
  let loading = 0;
  let saving = false;

  const search = h('input', {
    class: 'input max-w-xs', type: 'search', placeholder: 'Search settings…', 'aria-label': 'Search settings',
    autocomplete: 'off', spellcheck: 'false',
  });
  const note = h('p', { class: 'text-xs text-muted', role: 'status' });
  const form = h('div', { class: 'flex flex-col gap-8' });
  const empty = h('p', { class: 'text-muted', hidden: true }, 'No setting matches your search.');
  const status = h('p', { class: 'text-xs text-muted', role: 'status' });

  const count = h('p', { class: 'text-sm font-medium' });
  const discardBtn = h('button', { class: 'btn btn-ghost', type: 'button', onclick: () => discard() }, 'Discard');
  const saveBtn = h('button', { class: 'btn btn-ghost', type: 'button', onclick: () => save(false) }, 'Save');
  const restartBtn = h('button', { class: 'btn btn-primary', type: 'button', onclick: () => save(true) }, 'Save and restart');
  const bar = h('div', {
    class: 'sticky bottom-0 z-10 -mx-5 -mb-5 mt-6 flex flex-wrap items-center justify-between gap-3 rounded-b-xl border-t border-border-strong bg-surface px-5 py-3',
    hidden: true,
  }, count, h('div', { class: 'flex flex-wrap gap-2' }, discardBtn, saveBtn, restartBtn));

  root.replaceChildren(
    h('div', { class: 'flex flex-wrap items-center justify-between gap-3' },
      search,
      h('button', { class: 'btn btn-ghost', type: 'button', onclick: () => refresh(true) }, 'Reload')),
    h('div', { class: 'mt-2 mb-6' }, note),
    form, empty, status, bar);

  search.addEventListener('input', applyFilter);

  // --- controls -----------------------------------------------------------------------

  // Each control exposes { el, get(), set(v) } plus the element that takes the label.
  function control(def, inputId, describedBy) {
    const common = { id: inputId, 'aria-describedby': describedBy, disabled: def.readonly };
    if (def.type === 'bool') {
      const sw = h('button', {
        ...common, type: 'button', role: 'switch', 'aria-checked': 'false',
        class: 'group relative inline-flex h-6 w-11 shrink-0 items-center rounded-full border border-border-strong bg-surface transition-colors aria-checked:border-primary aria-checked:bg-primary',
      }, h('span', { class: 'inline-block size-4 translate-x-1 rounded-full bg-foreground transition-transform group-aria-checked:translate-x-6' }));
      sw.addEventListener('click', () => {
        sw.setAttribute('aria-checked', String(sw.getAttribute('aria-checked') !== 'true'));
        sw.dispatchEvent(new Event('input', { bubbles: true }));
      });
      return {
        el: sw, focus: sw,
        get: () => sw.getAttribute('aria-checked'),
        // Anything but "false" reads as false in the game too; show it as such.
        set: (v) => sw.setAttribute('aria-checked', String(v.trim() === 'true')),
      };
    }
    if (def.type === 'enum') {
      const select = h('select', { ...common, class: 'input sm:w-72' });
      return {
        el: select, focus: select,
        get: () => select.value,
        set(v) {
          const opts = def.options.map(([value, label]) => h('option', { value }, label));
          // Values written in another form (older versions, typos) are kept as they are.
          if (!def.options.some(([value]) => value === v)) opts.push(h('option', { value: v }, `${v || '(empty)'} · custom`));
          select.replaceChildren(...opts);
          select.value = v;
        },
      };
    }
    if (def.type === 'motd') {
      const area = h('textarea', { ...common, class: 'input min-h-16 resize-y font-mono', rows: '2', spellcheck: 'false' });
      const preview = h('div', { class: 'rounded-md border border-border bg-black px-3 py-2 font-mono text-sm', 'aria-hidden': 'true' });
      const insert = (code) => {
        const { selectionStart: s, selectionEnd: e, value } = area;
        area.value = value.slice(0, s) + code + value.slice(e);
        area.setSelectionRange(s + code.length, s + code.length);
        area.focus();
        area.dispatchEvent(new Event('input', { bubbles: true }));
      };
      const swatches = Object.entries(MOTD_COLORS).map(([c, [name, hex]]) => {
        const b = h('button', { type: 'button', class: 'size-5 rounded-sm border border-border-strong', title: name, 'aria-label': `Insert ${name.toLowerCase()} color` });
        b.style.backgroundColor = hex;
        b.addEventListener('click', () => insert(`§${c}`));
        return b;
      });
      const styles = MOTD_STYLES.map(([c, label, name]) => h('button', {
        type: 'button', class: 'btn btn-ghost px-2 py-0.5 font-mono text-xs', title: name, 'aria-label': `Insert ${name.toLowerCase()} style`,
        onclick: () => insert(`§${c}`),
      }, label));
      area.addEventListener('input', () => {
        // The list shows two lines at most.
        const parts = area.value.split('\n');
        if (parts.length > 2) area.value = `${parts[0]}\n${parts.slice(1).join(' ')}`;
        renderMotd(preview, area.value);
      });
      return {
        el: h('div', { class: 'flex flex-col gap-2' },
          area,
          h('div', { class: 'flex flex-wrap items-center gap-1' }, swatches, h('span', { class: 'mx-1 h-5 w-px bg-border' }), styles),
          preview),
        focus: area,
        get: () => area.value,
        set(v) { area.value = v; renderMotd(preview, v); },
      };
    }
    const input = h('input', {
      ...common, class: `input sm:w-72 ${def.mono || def.type === 'int' ? 'font-mono' : ''}`,
      type: def.type === 'int' ? 'number' : (def.secret ? 'password' : 'text'),
      inputmode: def.type === 'int' ? 'numeric' : null, step: def.type === 'int' ? '1' : null,
      min: def.min, max: def.max, autocomplete: 'off', spellcheck: 'false',
    });
    return { el: input, focus: input, get: () => input.value, set: (v) => { input.value = v; } };
  }

  function buildRow(def, i) {
    const present = file.values.has(def.key);
    const original = present ? file.values.get(def.key) : (def.default ?? '');
    const inputId = `prop-${i}`;
    const descId = `prop-${i}-desc`;
    const c = control(def, inputId, descId);
    c.set(original);
    // What the control shows for the file's value (e.g. "TRUE" reads as on): untouched
    // controls compare equal to it, so they never rewrite their line.
    const baseline = c.get();

    const changed = h('span', { class: 'badge text-primary border-primary/40', hidden: true }, 'Changed');
    const warn = h('p', { class: 'text-xs text-warning', hidden: true });
    const reset = h('button', { class: 'btn btn-ghost px-2 py-1 text-xs', type: 'button', hidden: true }, 'Undo');
    const row = h('div', { class: 'grid gap-3 py-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-start' },
      h('div', { class: 'min-w-0' },
        h('div', { class: 'flex flex-wrap items-center gap-2' },
          h('label', { class: 'font-medium', for: inputId }, def.label), changed),
        h('p', { id: descId, class: 'text-xs text-muted' },
          def.description ?? 'Not a setting the panel knows; edited as text.',
          !present && !def.readonly && def.description ? ` Not in the file yet: the game uses ${def.default === '' ? 'an empty value' : `"${def.default}"`}.` : ''),
        h('p', { class: 'mt-1 font-mono text-[11px] text-muted/70' }, def.key),
        warn),
      h('div', { class: `flex items-start gap-2 ${def.type === 'motd' ? 'sm:w-[28rem]' : ''}` }, c.el, reset));

    const r = { def, control: c, row, search: `${def.label} ${def.key} ${def.description ?? ''}`.toLowerCase() };
    const update = () => {
      const v = c.get();
      if (v === baseline) edits.delete(def.key);
      else edits.set(def.key, v);
      const dirty = edits.has(def.key);
      changed.hidden = !dirty;
      reset.hidden = !dirty;
      const risky = (def.warnWhen !== undefined && v === def.warnWhen) || (def.warnWhenNot !== undefined && v !== def.warnWhenNot);
      warn.hidden = !risky;
      warn.textContent = risky ? `Careful: ${def.description}` : '';
      renderBar();
    };
    row.addEventListener('input', update);
    row.addEventListener('change', update);
    reset.addEventListener('click', () => { c.set(original); update(); c.focus.focus(); });
    if (edits.has(def.key)) c.set(edits.get(def.key)); // keep unsaved edits across a reload
    update();
    return r;
  }

  function render() {
    rows = [];
    let i = 0;
    const other = !config.showOther ? [] : [...file.values.keys()].filter((k) => !KNOWN.has(k))
      .map((key) => ({ key, label: key, type: 'text', mono: true }));
    const groups = [...GROUPS.slice(0, -1), { title: 'Other', hint: 'Settings from mods or newer versions that the panel does not describe.', fields: other }, GROUPS.at(-1)];
    form.replaceChildren(...groups.filter((g) => g.fields.length).map((g) => {
      const groupRows = g.fields.map((def) => buildRow(def, i++));
      rows.push(...groupRows);
      return h('section', { class: 'prop-group' },
        h('h2', { class: 'text-sm font-semibold' }, g.title),
        g.hint && h('p', { class: 'text-xs text-muted' }, g.hint),
        h('div', { class: 'mt-1 divide-y divide-border' }, groupRows.map((r) => r.row)));
    }));
    applyFilter();
  }

  function applyFilter() {
    const q = search.value.trim().toLowerCase();
    for (const r of rows) r.row.hidden = Boolean(q) && !r.search.includes(q);
    let any = false;
    for (const section of form.children) {
      const visible = [...section.querySelectorAll(':scope > div > div')].some((el) => !el.hidden);
      section.hidden = !visible;
      any ||= visible;
    }
    empty.hidden = any || rows.length === 0;
  }

  function renderBar() {
    bar.hidden = edits.size === 0;
    count.textContent = `${edits.size} unsaved ${edits.size === 1 ? 'change' : 'changes'}`;
    restartBtn.hidden = !running;
    saveBtn.className = `btn ${running ? 'btn-ghost' : 'btn-primary'}`;
    saveBtn.textContent = running ? 'Save only' : 'Save';
    for (const b of [discardBtn, saveBtn, restartBtn]) b.disabled = saving;
  }

  function renderNote() {
    const parts = [];
    if (file && !file.exists) parts.push(`The game creates ${FILE} on its first start; only the settings you change are written now, the game fills in the rest.`);
    parts.push(running
      ? 'The server is running: changes take effect after a restart. Commands such as /whitelist rewrite this file, so restart soon after saving.'
      : 'Changes take effect the next time the server starts.');
    if (!config.showOther) parts.push(`Only the main settings are listed; edit ${FILE} in the Files tab for the rest.`);
    note.textContent = parts.join(' ');
  }

  // --- loading and saving ---------------------------------------------------------------

  async function read() {
    try {
      const out = await api('GET', `${base}?path=${encodeURIComponent(FILE)}`);
      return { exists: true, version: out.version, ...parse(out.content) };
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) return { exists: false, version: '', ...parse('') };
      throw err;
    }
  }

  async function load() {
    const current = ++loading;
    try {
      const f = await read();
      if (current !== loading) return;
      file = f;
      status.textContent = '';
      renderNote();
      render();
    } catch (err) {
      if (current !== loading) return;
      status.textContent = `Could not load ${FILE}: ${err.message}`;
    }
  }

  async function refresh(force) {
    if (edits.size && !force) return; // never drop unsaved edits behind the user's back
    if (edits.size) {
      const ok = await confirmDialog({
        title: 'Reload from disk?',
        message: `You have ${edits.size} unsaved ${edits.size === 1 ? 'change' : 'changes'}. They are kept and shown on top of what is on disk now.`,
        confirmLabel: 'Reload',
      });
      if (!ok) return;
    }
    await load();
  }

  async function discard() {
    edits.clear();
    render();
    renderBar();
  }

  function invalid() {
    for (const r of rows) {
      if (!edits.has(r.def.key) || r.def.type !== 'int') continue;
      const v = edits.get(r.def.key).trim();
      const n = Number(v);
      if (!/^-?\d+$/.test(v) || n < r.def.min || n > r.def.max) return { r, msg: `${r.def.label} must be a whole number from ${r.def.min} to ${r.def.max}.` };
    }
    return null;
  }

  async function write(f) {
    return api('PUT', base, { path: FILE, content: serialize(f.lines, edits), version: f.version });
  }

  async function save(restart) {
    const bad = invalid();
    if (bad) {
      search.value = '';
      applyFilter();
      bad.r.control.focus.setAttribute('aria-invalid', 'true');
      bad.r.control.focus.focus();
      toast(bad.msg, 'error');
      return;
    }
    for (const r of rows) r.control.focus.removeAttribute('aria-invalid');
    saving = true;
    renderBar();
    try {
      // A file that did not exist has no version to guard the write; make sure the game did
      // not create it meanwhile, or this partial file would replace the full one.
      let target = file.exists ? file : await read();
      if (!file.exists && target.exists) {
        file = target;
        throw new ApiError(409, 'file_changed', 'conflict');
      }
      try {
        await write(target);
      } catch (err) {
        if (!(err instanceof ApiError && err.code === 'file_changed')) throw err;
        target = await read();
        const ok = await confirmDialog({
          title: `${FILE} changed on disk`,
          message: 'Someone (often the game itself) changed the file after it was loaded. Apply your changes on top of the new version? Other settings keep what is on disk now.',
          confirmLabel: 'Apply my changes',
        });
        if (!ok) {
          file = target;
          render();
          return;
        }
        await write(target);
      }
      const n = edits.size;
      edits.clear();
      toast(`${n} ${n === 1 ? 'setting' : 'settings'} saved.`, 'success');
      await load();
      if (restart) onRestart?.();
    } catch (err) {
      if (err instanceof ApiError && err.code === 'file_changed') {
        toast(`${FILE} was just created by the game. Review the form and save again.`, 'error');
        render();
      } else {
        toast(err.message, 'error');
      }
    } finally {
      saving = false;
      renderBar();
    }
  }

  renderNote();
  load();

  return {
    setRunning(value) {
      if (running === value) return;
      running = value;
      renderNote();
      renderBar();
      refresh(false);
    },
    refresh: () => refresh(false),
  };
}
