// Servers: list with live status and usage, creation, editing and lifecycle actions.
// Polled every few seconds while visible (status and usage of every server; the server page
// gets live status over WebSocket). Rows are keyed by server ID and updated in place so
// keyboard focus survives refreshes.
import { api } from '../api.js';
import { confirmDialog, openDialog } from '../dialog.js';
import { clearFormError, field, formValues, h, showFormError, toast } from '../dom.js';
import { bytes, percent } from '../format.js';
import { icons } from '../icons.js';
import { serverIcon } from '../icon-manager.js';
import { addressCopy } from '../server-address.js';
import { SOURCES, packIcon, pickModpack } from '../modpack-browser.js';
import { mountModpackManager } from '../modpack-manager.js';
import { versionFields } from '../version-fields.js';
import { detectModpack } from '../modpack-zip.js';
import { ACTIONS, ACTIVE, CREATING_POLL_MS, SOFTWARE, confirmAction, lifecycleActions, limitFields, runAction, softwareName, statusBadge } from '../server-actions.js';

const REFRESH_MS = 3000;
const EULA_URL = 'https://aka.ms/MinecraftEULA';

export function mount(root) {
  const rows = new Map(); // server ID -> row handle
  const busy = new Map(); // server ID -> label of the action in flight
  let servers = [];
  let usage = new Map(); // server ID -> container stats

  const tbody = h('tbody');
  const empty = h('p', { class: 'text-muted', hidden: true }, 'No servers yet. Create one to get started.');
  const notice = h('p', { class: 'mb-4 text-warning', role: 'status', hidden: true });

  root.replaceChildren(
    h('div', { class: 'mb-6 flex flex-wrap items-center justify-between gap-3' },
      h('h1', null, 'Servers'),
      h('button', { class: 'btn btn-primary', type: 'button', onclick: () => createDialog() }, 'New server')),
    notice,
    h('section', { class: 'card relative overflow-x-auto' },
      h('table', { class: 'w-full text-left' },
        h('thead', { class: 'text-xs text-muted' },
          h('tr', null, ['Name', 'Status', 'Address', 'Limits', 'Usage', h('span', { class: 'sr-only' }, 'Actions')]
            .map((c) => h('th', { class: 'pb-2 pr-4 font-medium', scope: 'col' }, c)))),
        tbody),
      empty));

  async function refresh() {
    try {
      const [list, stats] = await Promise.all([
        api('GET', '/servers'),
        api('GET', '/system/containers').catch(() => ({ containers: [] })),
      ]);
      servers = list.servers;
      usage = new Map(stats.containers.filter((c) => c.server_id).map((c) => [c.server_id, c]));
      notice.hidden = !servers.some((s) => s.status === 'unknown');
      notice.textContent = 'Docker is unreachable: server status is unknown.';
      render();
    } catch (err) {
      notice.hidden = false;
      notice.textContent = `Could not load servers: ${err.message}`;
    }
  }

  function render() {
    empty.hidden = servers.length > 0;
    const seen = new Set();
    servers.forEach((s, i) => {
      seen.add(s.id);
      let row = rows.get(s.id);
      if (!row) {
        row = createRow(s.id);
        rows.set(s.id, row);
      }
      row.update(s);
      // Move a row only when it is out of place: moving a node drops its focus.
      if (tbody.children[i] !== row.tr) tbody.insertBefore(row.tr, tbody.children[i] ?? null);
    });
    for (const [id, row] of rows) {
      if (!seen.has(id)) {
        row.tr.remove();
        rows.delete(id);
      }
    }
  }

  function createRow(id) {
    const name = h('a', { class: 'font-medium hover:underline' });
    const desc = h('span', { class: 'block max-w-xs truncate text-xs text-muted' });
    const failure = h('span', { class: 'block max-w-xs text-xs text-danger' });
    const status = h('span', { class: 'badge' });
    const addr = addressCopy(0);
    const port = h('td', { class: 'py-3 pr-4 whitespace-nowrap' }, addr.el);
    const limits = h('td', { class: 'py-3 pr-4 whitespace-nowrap tabular-nums' });
    const use = h('td', { class: 'py-3 pr-4 whitespace-nowrap tabular-nums text-muted' });
    const actions = h('div', { class: 'flex justify-end gap-1' });
    const tr = h('tr', { class: 'border-t border-border align-top' },
      h('td', { class: 'py-3 pr-4' },
        h('div', { class: 'flex items-start gap-3' }, serverIcon(id, 'size-8').el, h('div', null, name, desc, failure))),
      h('td', { class: 'py-3 pr-4' }, status),
      port, limits, use,
      h('td', { class: 'py-3' }, actions));
    let actionsKey = '';

    return {
      tr,
      update(s) {
        name.textContent = s.name;
        name.href = `#/servers/${s.id}`;
        desc.textContent = s.description;
        desc.hidden = !s.description;
        failure.textContent = s.failure ? `Creation failed: ${s.failure}` : '';
        failure.hidden = !s.failure;
        const st = statusBadge(s);
        const working = busy.get(s.id);
        status.textContent = working ?? st.label;
        status.className = `badge whitespace-nowrap ${working ? 'text-primary border-primary/40' : st.tone}`;
        addr.setPort(s.port);
        limits.textContent = `${bytes(s.memory_mb * 1048576)} · ${s.cpu_cores} CPU`;
        const u = usage.get(s.id);
        use.textContent = u && u.state === 'running'
          ? `${percent(u.cpu_percent)} · ${bytes(u.memory.used_bytes)}`
          : '—';
        // Rebuild buttons only when what they depend on changes, so focus is not lost.
        const key = `${s.status}|${working ?? ''}`;
        if (key !== actionsKey) {
          actionsKey = key;
          actions.replaceChildren(...actionButtons(s, Boolean(working)));
        }
      },
    };
  }

  function actionButtons(s, disabled) {
    // Icon-only buttons: the label is the accessible name and the tooltip.
    const btn = (label, icon, onclick, cls = '') =>
      h('button', {
        class: `btn btn-ghost p-1.5 ${cls}`, type: 'button', disabled, onclick,
        'aria-label': `${label} ${s.name}`, title: label, html: icon,
      });
    const list = lifecycleActions(s.status).map((a) => btn(ACTIONS[a].label, icons[a], async () => {
      if (await confirmAction(s, a)) act(s, a, ACTIONS[a].busy);
    }));
    // A server being created has nothing to act on yet; a failed one can only be deleted.
    if (!['unknown', 'creating', 'create_failed'].includes(s.status)) list.push(btn('Edit', icons.edit, () => editDialog(s)));
    if (!['unknown', 'creating'].includes(s.status)) list.push(btn('Delete', icons.trash, () => deleteServer(s), 'text-danger hover:text-danger'));
    return list;
  }

  // act runs a lifecycle request; the row shows the action until it finishes.
  // Resolves to true on success; failures are reported in a toast.
  async function act(s, action, label, request = () => runAction(s, action)) {
    busy.set(s.id, label);
    render();
    try {
      await request();
      return true;
    } catch (err) {
      toast(`${s.name}: ${err.message}`, 'error');
      return false;
    } finally {
      busy.delete(s.id);
      await refresh();
    }
  }

  async function deleteServer(s) {
    const ok = await confirmDialog({
      title: `Delete ${s.name}?`,
      message: 'The server is stopped and its container removed. Without the option below, its files are kept in servers/.deleted on the host.',
      confirmLabel: 'Delete', danger: true,
      checkbox: 'Also delete the world and all server files (cannot be undone)',
    });
    if (!ok) return;
    const deleted = await act(s, 'delete', 'Deleting…',
      () => api('DELETE', `/servers/${s.id}${ok.checked ? '?delete_files=true' : ''}`));
    if (deleted) toast(`${s.name} deleted.`, 'success');
  }

  // submitForm wires a dialog form: disables the button while sending, shows API errors inline.
  function submitForm(form, button, busyLabel, send, close) {
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      clearFormError(form);
      const label = button.textContent;
      button.disabled = true;
      button.textContent = busyLabel;
      try {
        const stay = await send(formValues(form));
        if (stay !== 'stay-open') close();
        refresh();
      } catch (err) {
        showFormError(form, err);
      } finally {
        button.disabled = false;
        button.textContent = label;
      }
    });
  }

  function createDialog() {
    const button = h('button', { class: 'btn btn-primary', type: 'submit' }, 'Create');
    const cancel = h('button', { class: 'btn btn-ghost', type: 'button' }, 'Cancel');
    const limits = limitFields();
    const memory = limits[0].querySelector('input');
    const defaultMemory = memory.value;
    let suggested = defaultMemory;
    const packInput = h('input', { class: 'input', name: 'modpack', type: 'file', accept: '.zip,application/zip' });
    const packField = field('Modpack server pack ZIP (optional)', packInput);
    const packStatus = h('p', { class: 'text-xs text-muted', role: 'status', hidden: true });
    let detected = null; // what the chosen pack's variables.txt declares
    let catalog = null; // modpack chosen on Modrinth or CurseForge: { source, project, version }
    const browseBtn = h('button', { class: 'btn btn-ghost self-start', type: 'button' }, 'Search Modrinth or CurseForge…');
    const catalogChoice = h('div', { class: 'flex min-w-0 items-center gap-3 rounded-md border border-border p-3', hidden: true });
    const moddedHint = h('p', { class: 'text-xs text-muted', hidden: true },
      'Mod loaders need more memory (4 GB or more for most modpacks). Forge and NeoForge install on the first start, which takes a few minutes. Add mods to the mods folder in the Files tab.');
    const pumpkinHint = h('p', { class: 'text-xs text-muted', hidden: true },
      'Pumpkin is a server written in Rust, still in early development: expect missing features and keep backups. It has its own plugins (plugins folder in the Files tab) and does not run mods. 1 GB of memory is plenty to start.');
    const versions = versionFields({
      onBusy: (busy) => { if (!detected && !catalog) button.disabled = busy; },
      onLoader: (kind) => {
        const modded = Boolean(SOFTWARE[kind].mods);
        moddedHint.hidden = !modded;
        pumpkinHint.hidden = kind !== 'pumpkin';
        // Follow the suggestion for the type until the user types another amount.
        const next = modded ? '4096' : kind === 'pumpkin' ? '1024' : defaultMemory;
        if (memory.value === suggested || (modded && Number(memory.value) < 4096)) memory.value = next;
        suggested = next;
      },
    });
    // Type and version fields: replaced by what the pack's variables.txt declares.
    const manual = h('div', { class: 'flex flex-col gap-4' }, versions.root, moddedHint, pumpkinHint);
    const form = h('form', { class: 'flex flex-col gap-4', novalidate: true },
      field('Name', h('input', { class: 'input', name: 'name', required: true, maxlength: '48', autocomplete: 'off' })),
      field('Description', h('input', { class: 'input', name: 'description', maxlength: '500', autocomplete: 'off' })),
      h('div', { class: 'flex flex-col gap-2' },
        h('span', { class: 'text-sm font-medium' }, 'Modpack (optional)'),
        browseBtn, catalogChoice),
      packField,
      packStatus,
      manual,
      h('div', { class: 'grid grid-cols-2 gap-4' }, ...limits),
      field('Port (empty = first free)', h('input', { class: 'input', name: 'port', type: 'number', min: '1024', max: '65535', autocomplete: 'off' })),
      h('label', { class: 'flex items-start gap-2' },
        h('input', { type: 'checkbox', name: 'accept_eula', class: 'mt-0.5 size-4' }),
        h('span', null, 'I accept the ',
          h('a', { href: EULA_URL, target: '_blank', rel: 'noopener noreferrer', class: 'text-primary underline' }, 'Minecraft EULA'),
          '.')),
      h('p', { class: 'text-xs text-muted' }, 'The first server of each kind downloads its game image, which can take a few minutes.'),
      h('p', { class: 'form-error', 'data-error': true, role: 'alert', hidden: true }),
      h('div', { class: 'flex justify-end gap-2' }, cancel, button));

    // A catalog modpack sets the game: the type, version and ZIP fields are hidden.
    const showCatalog = () => {
      catalogChoice.hidden = !catalog;
      browseBtn.hidden = Boolean(catalog);
      packField.hidden = Boolean(catalog);
      manual.hidden = Boolean(catalog) || Boolean(detected);
      button.disabled = false;
      if (!catalog) return;
      const { source, project, version } = catalog;
      const remove = h('button', { class: 'btn btn-ghost px-2 py-1 text-xs', type: 'button', onclick: () => { catalog = null; showCatalog(); } }, 'Remove');
      const change = h('button', { class: 'btn btn-ghost px-2 py-1 text-xs', type: 'button', onclick: browse }, 'Change');
      catalogChoice.replaceChildren(packIcon(source, project),
        h('div', { class: 'min-w-0 flex-1' },
          h('p', { class: 'truncate font-medium' }, project.title),
          h('p', { class: 'truncate text-xs text-muted' }, `${SOURCES[source]} · ${version.name} · ${softwareName(version.loader)} ${version.game_version}`)),
        change, remove);
      if (Number(memory.value) < 6144) memory.value = '6144';
    };
    async function browse() {
      const choice = await pickModpack();
      if (!choice) return;
      catalog = choice;
      packInput.value = '';
      detected = null;
      packStatus.hidden = true;
      showCatalog();
    }
    browseBtn.addEventListener('click', browse);

    packInput.addEventListener('change', async () => {
      const pack = packInput.files?.[0];
      detected = pack ? await detectModpack(pack) : null;
      if (packInput.files?.[0] !== pack) return; // a newer choice replaced this one
      manual.hidden = Boolean(detected);
      packStatus.hidden = !pack;
      if (detected) {
        packStatus.textContent = `Detected from the pack: ${softwareName(detected.loader)} ${detected.version}${detected.loaderVersion ? ` · ${detected.loaderVersion}` : ''}${detected.heapMB ? `, heap ${detected.heapMB} MB` : ''}.`;
        // The container limit needs headroom over the JVM heap (metaspace, threads, native memory).
        memory.value = String(Math.min(16384, detected.heapMB ? detected.heapMB + 1024 : Math.max(4096, Number(memory.value))));
        button.disabled = false;
      } else if (pack) {
        packStatus.textContent = 'No usable variables.txt in the ZIP: choose the server type and Minecraft version below.';
      }
    });

    let closed = false;
    let pollTimer = null;
    const { close } = openDialog({
      title: 'New server', content: form,
      onClose: () => { closed = true; clearTimeout(pollTimer); },
    });
    cancel.addEventListener('click', close);
    form.querySelector('[name="name"]').focus();
    submitForm(form, button, 'Creating…', async (v) => {
      if (catalog) {
        // The game image downloads and installs the pack on the first start.
        const created = await api('POST', '/servers', {
          name: v.name.trim(),
          description: v.description.trim(),
          modpack: { source: catalog.source, project_id: catalog.project.id, version_id: catalog.version.id },
          memory_mb: Number(v.memory_mb),
          cpu_cores: Number(v.cpu_cores),
          port: v.port ? Number(v.port) : 0,
          accept_eula: v.accept_eula === 'on',
          start: true,
        });
        toast(`${created.name} is being created on port ${created.port}. It installs ${catalog.project.title} on its first start; follow it in the console.`, 'success');
        return;
      }
      const pack = form.querySelector('[name="modpack"]').files?.[0];
      // The panel answers at once and builds the server in the background (status
      // "creating"). Without a modpack it starts by itself when ready; with one, the
      // modpack installer starts it.
      const created = await api('POST', '/servers', {
        name: v.name.trim(),
        description: v.description.trim(),
        loader: detected?.loader ?? v.loader,
        version: detected?.version ?? (v.version ?? '').trim(),
        ...((detected ? detected.loaderVersion : v.loader_version) ? { loader_version: detected ? detected.loaderVersion : v.loader_version } : {}),
        memory_mb: Number(v.memory_mb),
        cpu_cores: Number(v.cpu_cores),
        port: v.port ? Number(v.port) : 0,
        accept_eula: v.accept_eula === 'on',
        start: !pack,
      });
      if (!pack) {
        toast(`${created.name} is being created on port ${created.port}. It starts when ready.`, 'success');
        return;
      }
      // Keep the dialog: wait for the build, then continue with the modpack step.
      const root = h('div');
      const done = h('button', { class: 'btn btn-ghost', type: 'button' }, 'Close');
      done.addEventListener('click', close);
      const waiting = h('p', { class: 'text-sm text-muted', role: 'status' },
        `Creating ${created.name}… The first server of each kind downloads its game image, which can take a few minutes. Keep this dialog open: the modpack import continues here when the server is ready.`);
      root.append(waiting);
      form.replaceChildren(root, h('div', { class: 'flex justify-end' }, done));
      const poll = async () => {
        if (closed) return;
        let s;
        try {
          s = await api('GET', `/servers/${created.id}`);
        } catch {
          s = { status: 'creating' }; // transient: try again
        }
        if (closed) return;
        if (s.status === 'creating') {
          pollTimer = setTimeout(poll, CREATING_POLL_MS);
          return;
        }
        if (s.status === 'create_failed') {
          waiting.className = 'text-sm text-danger';
          waiting.textContent = `Could not create ${created.name}: ${s.failure}`;
          return;
        }
        root.replaceChildren();
        mountModpackManager(root, {
          id: created.id,
          initialFile: pack,
          onInstall: () => { close(); location.hash = `#/servers/${created.id}`; },
        });
      };
      poll();
      return 'stay-open';
    }, close);
  }

  function editDialog(s) {
    const running = ACTIVE.has(s.status);
    const button = h('button', { class: 'btn btn-primary', type: 'submit' }, 'Save');
    const cancel = h('button', { class: 'btn btn-ghost', type: 'button' }, 'Cancel');
    const limits = limitFields(s);
    if (running) limits.forEach((f) => { f.querySelector('input').disabled = true; });
    const form = h('form', { class: 'flex flex-col gap-4', novalidate: true },
      field('Name', h('input', { class: 'input', name: 'name', required: true, maxlength: '48', value: s.name, autocomplete: 'off' })),
      field('Description', h('input', { class: 'input', name: 'description', maxlength: '500', value: s.description, autocomplete: 'off' })),
      h('div', { class: 'grid grid-cols-2 gap-4' }, ...limits),
      running && h('p', { class: 'text-xs text-muted' }, 'Stop the server to change its memory or CPU limits.'),
      h('p', { class: 'form-error', 'data-error': true, role: 'alert', hidden: true }),
      h('div', { class: 'flex justify-end gap-2' }, cancel, button));

    const { close } = openDialog({ title: `Edit ${s.name}`, content: form });
    cancel.addEventListener('click', close);
    form.querySelector('[name="name"]').focus();
    submitForm(form, button, 'Saving…', (v) => {
      const body = { name: v.name.trim(), description: v.description.trim() };
      if (!running) Object.assign(body, { memory_mb: Number(v.memory_mb), cpu_cores: Number(v.cpu_cores) });
      return api('PATCH', `/servers/${s.id}`, body);
    }, close);
  }

  // Poll only while the tab is visible to keep idle cost near zero.
  let timer = null;
  const start = () => {
    stop();
    refresh();
    timer = setInterval(refresh, REFRESH_MS);
  };
  const stop = () => {
    clearInterval(timer);
    timer = null;
  };
  const onVisibility = () => (document.hidden ? stop() : start());
  document.addEventListener('visibilitychange', onVisibility);
  if (!document.hidden) start();

  return () => {
    stop();
    document.removeEventListener('visibilitychange', onVisibility);
    document.querySelectorAll('dialog.dialog').forEach((d) => d.close());
  };
}
