// Plan editor for Paperboy (ADR 0069). Vanilla JavaScript, no build step: the
// plan model comes from the plan API (ADR 0066), the plugin values from the
// plugin descriptions, and edits stay in the browser until Save writes the
// file with the hash it was read with.
(() => {
  'use strict';

  const el = (id) => document.getElementById(id);
  const start = JSON.parse(el('plan-data').textContent);
  const DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];

  const state = {
    name: start.name,
    devices: start.devices || [],
    displays: start.displays || [], // display types of the devices that use this plan
    pages: start.pages || [], // page files of the instance
    plugins: [],
    plan: null,
    hash: '',
    isNew: !!start.new, // no file yet: the first save writes it (ADR 0073)
    rename: start.rename || null, // endpoint and confirmation for a rename (ADR 0079)
    readOnly: false,
    dirty: false,
    revision: 0, // counts edits so a pending save does not replace newer ones
  };

  let triggerNodes = [];

  // ---- status ----

  function setStatus(message, kind) {
    const s = el('status');
    s.textContent = message || '';
    s.className = 'status' + (kind ? ' ' + kind : '');
  }

  // showWarnings names the old keys the server read, so the operator knows
  // that the next save writes the new form (ADR 0192).
  function showWarnings(warnings) {
    const note = el('plan-note');
    if (!note) return;
    note.innerHTML = '';
    if (!warnings.length) return;
    for (const text of warnings) {
      const line = document.createElement('p');
      line.textContent = text + ' — the next save writes the new key.';
      note.appendChild(line);
    }
  }

  function updateWhere() {
    el('where').textContent = 'config/plans/' + state.name + '.yaml' +
      (state.isNew ? ' · not saved yet' : '') +
      (state.dirty ? ' · unsaved changes' : '');
  }

  function updateSave() {
    el('save').disabled = !state.plan || state.readOnly;
    el('delete').hidden = state.isNew || !state.plan;
    el('rename').hidden = state.isNew || !state.plan || !state.rename;
  }

  function changed() {
    state.dirty = true;
    state.revision++;
    setStatus('unsaved changes', '');
    updateWhere();
    updateSave();
    renderWarnings();
  }

  // ---- model ----

  function pageInfo(name) {
    return state.pages.find((p) => p.name === name) || null;
  }

  function planPages() {
    return state.plan ? state.plan.pages.map((p) => p.page) : [];
  }

  function asList(v) {
    if (Array.isArray(v)) return v;
    if (v === undefined || v === null || v === '') return [];
    return [v];
  }

  // normalizeCondition keeps the fields of all three forms. The value names
  // what the condition tests; the others stay so that switching back keeps
  // them.
  function normalizeCondition(c) {
    const cond = c && typeof c === 'object' ? c : {};
    return {
      value: cond.value || '',
      is: asList(cond.is).map(String),
      from: cond.from || '',
      to: cond.to || '',
    };
  }

  // asVisibility reads the written form: always, never, one window or a list
  // of windows. The editor keeps a flag and a list, so the controls stay
  // simple (ADR 0192).
  function asVisibility(v) {
    if (v === 'never') return { never: true, windows: [] };
    if (!v || v === 'always') return { never: false, windows: [] };
    return { never: false, windows: Array.isArray(v) ? v.map(String) : [String(v)] };
  }

  function normalize(p) {
    p.windows = Object.entries(p.windows || {})
      .map(([name, span]) => ({
        name,
        from: (span && span.from) || '',
        to: (span && span.to) || '',
        weekdays: ((span && span.weekdays) || []).map(String),
      }))
      .sort((a, b) => a.name.localeCompare(b.name));
    p.pages = (p.pages || []).map((entry) => {
      if (typeof entry === 'string') return { page: entry, never: false, windows: [] };
      const vis = asVisibility(entry && entry.visible);
      return { page: (entry && entry.page) || '', never: vis.never, windows: vis.windows };
    });
    p.on_refresh = p.on_refresh || 'current';
    const refresh = p.refresh;
    if (!refresh) p.refresh = { default: '', windows: [] };
    else if (typeof refresh === 'string') p.refresh = { default: refresh, windows: [] };
    else p.refresh = {
      default: refresh.default || '',
      windows: (refresh.windows || []).map((w) => ({
        window: w.window || '',
        interval: w.interval || '',
        on_refresh: w.on_refresh || '',
      })),
    };
    p.triggers = (p.triggers || []).map((t) => {
      const when = Array.isArray(t.when) ? t.when : t.when ? [t.when] : [];
      return {
        when: when.map(normalizeCondition),
        page: t.page || '',
        show: t.show === 'once' ? 'once' : 'always',
        alert: t.alert || '',
      };
    });
    return p;
  }

  // serializeCondition sends the value and the fields of its form.
  function serializeCondition(c) {
    if (c.value === 'time' || c.value === 'date') {
      const out = { value: c.value };
      if (c.from) out.from = c.from;
      if (c.to) out.to = c.to;
      return out;
    }
    return { value: c.value, is: c.is.slice() };
  }

  // serialize builds the body of PUT /api/plans: only what the API knows, with
  // empty windows, durations and optional keys left out.
  function serialize() {
    const p = state.plan;
    const out = {
      pages: p.pages.map((e) => {
        if (e.never) return { page: e.page, visible: 'never' };
        if (e.windows.length) return { page: e.page, visible: e.windows.slice() };
        return e.page;
      }),
    };
    if (p.windows.length) {
      const windows = {};
      for (const w of p.windows) {
        if (!w.name) continue;
        windows[w.name] = { from: w.from, to: w.to };
        if (w.weekdays.length) windows[w.name].weekdays = w.weekdays.slice();
      }
      out.windows = windows;
    }
    if (p.on_refresh && p.on_refresh !== 'current') out.on_refresh = p.on_refresh;
    const windows = p.refresh.windows
      .filter((w) => w.window && w.interval)
      .map((w) => {
        const entry = { window: w.window, interval: w.interval };
        if (w.on_refresh) entry.on_refresh = w.on_refresh;
        return entry;
      });
    if (windows.length) {
      const refresh = { windows };
      if (p.refresh.default) refresh.default = p.refresh.default;
      out.refresh = refresh;
    } else if (p.refresh.default) {
      out.refresh = p.refresh.default;
    }
    if (p.triggers.length) {
      out.triggers = p.triggers.map((t) => {
        const trigger = { when: t.when.map(serializeCondition), page: t.page };
        if (t.show === 'once') trigger.show = 'once';
        if (t.alert) trigger.alert = t.alert;
        return trigger;
      });
    }
    return out;
  }

  // ---- small builders ----

  function field(label, control) {
    const l = document.createElement('label');
    l.className = 'field';
    const span = document.createElement('span');
    span.textContent = label;
    l.append(span, control);
    return l;
  }

  function textInput(value, placeholder) {
    const input = document.createElement('input');
    input.type = 'text';
    input.autocomplete = 'off';
    input.value = value || '';
    if (placeholder) input.placeholder = placeholder;
    return input;
  }

  function timeInput(value) {
    const input = document.createElement('input');
    input.type = 'time';
    input.value = value || '';
    return input;
  }

  function dateInput(value) {
    const input = document.createElement('input');
    input.type = 'date';
    input.value = value || '';
    return input;
  }

  function small(label, action, title) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'small';
    b.textContent = label;
    if (title) b.title = title;
    if (action) b.addEventListener('click', action);
    else b.disabled = true;
    return b;
  }

  // dragHandle is the pointer target of a page row; the ↑ and ↓ buttons stay
  // the keyboard path. It is not a button, so it takes no focus and runs no
  // action on a click.
  function dragHandle() {
    const handle = document.createElement('span');
    handle.className = 'drag-handle';
    handle.textContent = '⠿';
    handle.title = 'Drag to reorder';
    handle.setAttribute('aria-hidden', 'true');
    return handle;
  }

  function renderMessages(box, messages) {
    box.innerHTML = '';
    const unique = [...new Set(messages)];
    if (!unique.length) return;
    const warn = document.createElement('div');
    warn.className = 'warn';
    if (unique.length === 1) {
      warn.textContent = unique[0];
    } else {
      const ul = document.createElement('ul');
      for (const m of unique) {
        const li = document.createElement('li');
        li.textContent = m;
        ul.appendChild(li);
      }
      warn.appendChild(ul);
    }
    box.appendChild(warn);
  }

  // ---- pages ----

  function renderPages() {
    const box = el('pages');
    box.innerHTML = '';
    if (state.readOnly || !state.plan) {
      box.innerHTML = '<p class="hint">The file does not read as a plan; fix it by hand and reload.</p>';
      renderAddPage();
      return;
    }
    if (!state.plan.pages.length) {
      box.innerHTML = '<p class="hint">No pages yet; a plan needs at least one visible page.</p>';
    }
    state.plan.pages.forEach((entry, i) => box.appendChild(pageRow(entry, i)));
    renderAddPage();
    renderWarnings();
  }

  function pageRow(entry, i) {
    const row = document.createElement('div');
    row.className = 'page-row' + (entry.never || entry.windows.length ? ' limited' : '');
    const info = pageInfo(entry.page);
    if (entry.page && !info) row.classList.add('missing');
    const labels = document.createElement('span');
    labels.className = 'labels';
    const name = document.createElement('span');
    name.className = 'name';
    name.textContent = entry.page || '(no page)';
    labels.appendChild(name);
    // The visibility chips of the row carry the state; a second label would
    // only repeat them.
    const meta = document.createElement('span');
    meta.className = 'muted';
    meta.textContent = info
      ? info.error || (info.serves && info.serves.length ? info.serves.join(' · ') : 'no display type')
      : 'no page file';
    labels.appendChild(meta);
    const handle = dragHandle();
    handle.addEventListener('pointerdown', (e) => startPageDrag(e, i));
    row.append(
      handle,
      labels,
      visibilityControl(entry),
      small('↑', i > 0 ? () => movePage(i, -1) : null),
      small('↓', i < state.plan.pages.length - 1 ? () => movePage(i, 1) : null),
      small('×', () => {
        state.plan.pages.splice(i, 1);
        changed();
        renderPages();
        renderTriggers();
      }, 'Remove the page from the plan'),
    );
    return row;
  }

  // visibilityControl switches a page between always, never and the windows of
  // the plan. Always is the empty choice; never and windows exclude each other.
  function visibilityControl(entry) {
    const wrap = document.createElement('span');
    wrap.className = 'vis';
    wrap.title = 'When this page is in the rotation';
    const add = (label, checked, toggle) => {
      const l = document.createElement('label');
      const box = document.createElement('input');
      box.type = 'checkbox';
      box.checked = checked;
      box.addEventListener('change', () => {
        toggle();
        changed();
        renderPages();
        renderTriggers();
      });
      const text = document.createElement('span');
      text.textContent = label;
      l.append(box, text);
      wrap.appendChild(l);
    };
    add('always', !entry.never && !entry.windows.length, () => {
      entry.never = false;
      entry.windows = [];
    });
    add('never', entry.never, () => {
      entry.never = !entry.never;
      entry.windows = [];
    });
    for (const w of state.plan.windows) {
      add(w.name, entry.windows.includes(w.name), () => {
        entry.never = false;
        const at = entry.windows.indexOf(w.name);
        if (at >= 0) entry.windows.splice(at, 1);
        else entry.windows.push(w.name);
      });
    }
    return wrap;
  }

  // reorderPage moves one page entry to a new index; movePage and a drop use it.
  // The trigger selects list the pages in order too, so they follow.
  function reorderPage(from, to) {
    if (from === to) return;
    const [entry] = state.plan.pages.splice(from, 1);
    state.plan.pages.splice(to, 0, entry);
    changed();
    renderPages();
    renderTriggers();
  }

  function movePage(i, step) {
    const to = i + step;
    if (to < 0 || to >= state.plan.pages.length) return;
    reorderPage(i, to);
  }

  // ---- page drag and drop ----

  let pageDrag = null; // {i, handle, pointerId, start, moved, target} while a row moves

  function pageRows() {
    return Array.from(el('pages').querySelectorAll('.page-row'));
  }

  function clearDropMarker() {
    for (const row of pageRows()) row.classList.remove('drop-before', 'drop-after');
  }

  // pageDropBoundary maps a pointer to the gap before a row: 0 is above the
  // first row, pageRows().length below the last. A pointer outside the list
  // names no gap, so a drop there changes nothing.
  function pageDropBoundary(e) {
    const box = el('pages');
    const rows = pageRows();
    if (!box || !rows.length) return null;
    const r = box.getBoundingClientRect();
    if (!r.height || e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) return null;
    let boundary = 0;
    rows.forEach((row, i) => {
      const b = row.getBoundingClientRect();
      if (e.clientY > b.top + b.height / 2) boundary = i + 1;
    });
    return boundary;
  }

  // pageInsertion turns a gap of the original list into the index after the
  // dragged row left it.
  function pageInsertion(from, boundary) {
    return boundary > from ? boundary - 1 : boundary;
  }

  function showDropMarker(boundary) {
    const rows = pageRows();
    clearDropMarker();
    if (boundary === null || !rows.length) return;
    if (boundary < rows.length) rows[boundary].classList.add('drop-before');
    else rows[rows.length - 1].classList.add('drop-after');
  }

  function startPageDrag(e, i) {
    if (pageDrag || e.button !== 0 || !state.plan) return;
    const handle = e.currentTarget;
    pageDrag = {
      i: i, handle: handle, pointerId: e.pointerId,
      start: [e.clientX, e.clientY], moved: false, target: null,
    };
    document.body.classList.add('page-dragging');
    if (handle.setPointerCapture && e.pointerId !== undefined) {
      try { handle.setPointerCapture(e.pointerId); } catch (err) { /* the window listens as well */ }
    }
    window.addEventListener('pointermove', pageDragMove);
    window.addEventListener('pointerup', pageDragEnd);
    window.addEventListener('pointercancel', pageDragCancel);
    e.preventDefault();
  }

  // samePointer keeps a second finger away from the active drag.
  function samePointer(e, d) {
    return e.pointerId === undefined || d.pointerId === undefined || e.pointerId === d.pointerId;
  }

  function pageDragMove(e) {
    const d = pageDrag;
    if (!d || !samePointer(e, d)) return;
    if (e.buttons === 0) {
      // A lost pointerup is not a drop: cancel and free the next drag.
      pageDragCancel(e);
      return;
    }
    if (!d.moved && Math.abs(e.clientX - d.start[0]) + Math.abs(e.clientY - d.start[1]) < 4) return;
    if (!d.moved) {
      d.moved = true;
      const row = d.handle.closest('.page-row');
      if (row) row.classList.add('dragging');
    }
    const boundary = pageDropBoundary(e);
    const target = boundary === null ? null : pageInsertion(d.i, boundary);
    d.target = target === d.i ? null : target;
    if (d.target === null) {
      clearDropMarker();
    } else {
      showDropMarker(boundary);
    }
    e.preventDefault();
  }

  function pageDragEnd(e) {
    const d = pageDrag;
    if (!d || (e && !samePointer(e, d))) return;
    pageDrag = null;
    window.removeEventListener('pointermove', pageDragMove);
    window.removeEventListener('pointerup', pageDragEnd);
    window.removeEventListener('pointercancel', pageDragCancel);
    document.body.classList.remove('page-dragging');
    clearDropMarker();
    const row = d.handle.closest('.page-row');
    if (row) row.classList.remove('dragging');
    if (d.handle.hasPointerCapture && d.pointerId !== undefined && d.handle.hasPointerCapture(d.pointerId)) {
      try { d.handle.releasePointerCapture(d.pointerId); } catch (err) { /* already gone */ }
    }
    if (d.moved && d.target !== null && d.target !== d.i) reorderPage(d.i, d.target);
  }

  // pageDragCancel abandons a drag, e.g. when the browser cancels the pointer.
  function pageDragCancel(e) {
    const d = pageDrag;
    if (!d || !samePointer(e, d)) return;
    d.target = null;
    pageDragEnd(e);
  }

  // renderAddPage offers the page files the plan does not name yet.
  function renderAddPage() {
    const select = el('add-page-select');
    select.innerHTML = '';
    const free = state.pages.filter((p) => !planPages().includes(p.name));
    const none = document.createElement('option');
    none.value = '';
    none.textContent = free.length ? 'add a page…' : 'no other page files';
    select.appendChild(none);
    for (const p of free) {
      const option = document.createElement('option');
      option.value = p.name;
      option.textContent = p.name;
      select.appendChild(option);
    }
    el('add-page').disabled = !free.length || !state.plan;
  }

  if (el('add-page')) {
    el('add-page').addEventListener('click', () => {
      const name = el('add-page-select').value;
      if (!name || !state.plan) return;
      state.plan.pages.push({ page: name, never: false, windows: [] });
      changed();
      renderPages();
      renderTriggers();
    });
  }

  // ---- windows ----

  function renderWindows() {
    const box = el('window-list');
    box.innerHTML = '';
    if (state.readOnly || !state.plan) {
      box.innerHTML = '<p class="hint">The file does not read as a plan; fix it by hand and reload.</p>';
      return;
    }
    if (!state.plan.windows.length) {
      box.innerHTML = '<p class="hint">No window; every page stays in the rotation.</p>';
    }
    state.plan.windows.forEach((w, i) => box.appendChild(windowDefinitionRow(w, i)));
  }

  function windowDefinitionRow(w, i) {
    const row = document.createElement('div');
    row.className = 'entry';
    const head = document.createElement('div');
    head.className = 'entry-head';
    const num = document.createElement('span');
    num.className = 'num';
    num.textContent = '#' + (i + 1);
    const buttons = document.createElement('div');
    buttons.className = 'buttons';
    buttons.append(small('×', () => removeWindow(w), 'Remove the window from the plan'));
    head.append(num, buttons);
    row.appendChild(head);

    const grid = document.createElement('div');
    grid.className = 'entry-grid';
    const name = textInput(w.name, 'e.g. day');
    name.addEventListener('change', () => renameWindow(w, name));
    grid.appendChild(field('Name', name));
    const from = timeInput(w.from);
    from.addEventListener('change', () => {
      w.from = from.value;
      changed();
      renderWarnings();
    });
    grid.appendChild(field('From', from));
    const to = timeInput(w.to);
    to.addEventListener('change', () => {
      w.to = to.value;
      changed();
      renderWarnings();
    });
    grid.appendChild(field('To', to));
    row.appendChild(grid);

    const days = document.createElement('div');
    days.className = 'days';
    for (const key of DAYS) {
      const label = document.createElement('label');
      const box = document.createElement('input');
      box.type = 'checkbox';
      box.checked = w.weekdays.includes(key);
      box.addEventListener('change', () => {
        const at = w.weekdays.indexOf(key);
        if (at >= 0) w.weekdays.splice(at, 1);
        else w.weekdays.push(key);
        changed();
        renderWarnings();
      });
      const text = document.createElement('span');
      text.textContent = key;
      label.append(box, text);
      days.appendChild(label);
    }
    row.appendChild(days);
    return row;
  }

  // renameWindow renames the definition and every page and refresh entry that
  // names it, so the plan never points at a window that is gone.
  function renameWindow(w, input) {
    const next = input.value.trim();
    if (next === w.name) return;
    const mistake = !/^[a-z0-9-]{1,40}$/.test(next)
      ? 'only a-z, 0-9 and -'
      : next === 'always' || next === 'never'
        ? 'always and never are visibilities, not windows'
        : state.plan.windows.some((x) => x !== w && x.name === next)
          ? next + ' already exists'
          : '';
    if (mistake) {
      input.value = w.name;
      setStatus('window ' + w.name + ': ' + mistake, 'error');
      return;
    }
    for (const entry of state.plan.pages) {
      entry.windows = entry.windows.map((n) => (n === w.name ? next : n));
    }
    for (const r of state.plan.refresh.windows) {
      if (r.window === w.name) r.window = next;
    }
    w.name = next;
    changed();
    renderAll();
  }

  // removeWindow drops the definition and every reference to it.
  function removeWindow(w) {
    state.plan.windows = state.plan.windows.filter((x) => x !== w);
    for (const entry of state.plan.pages) {
      entry.windows = entry.windows.filter((n) => n !== w.name);
    }
    state.plan.refresh.windows = state.plan.refresh.windows.filter((r) => r.window !== w.name);
    changed();
    renderAll();
  }

  // ---- refresh ----

  function renderRefresh() {
    if (state.readOnly || !state.plan) return;
    el('refresh-default').value = state.plan.refresh.default;
    el('on-refresh').value = state.plan.on_refresh;
    const box = el('refresh-windows-list');
    box.innerHTML = '';
    if (!state.plan.refresh.windows.length) {
      box.innerHTML = '<p class="hint">No window; the default applies all day.</p>';
    }
    state.plan.refresh.windows.forEach((w, i) => box.appendChild(windowRow(w, i)));
    renderWarnings();
  }

  function windowRow(w, i) {
    const row = document.createElement('div');
    row.className = 'entry';
    const head = document.createElement('div');
    head.className = 'entry-head';
    const num = document.createElement('span');
    num.className = 'num';
    num.textContent = '#' + (i + 1);
    const buttons = document.createElement('div');
    buttons.className = 'buttons';
    buttons.append(
      small('↑', i > 0 ? () => moveWindow(i, -1) : null),
      small('↓', i < state.plan.refresh.windows.length - 1 ? () => moveWindow(i, 1) : null),
      small('×', () => {
        state.plan.refresh.windows.splice(i, 1);
        changed();
        renderRefresh();
      }),
    );
    head.append(num, buttons);
    row.appendChild(head);

    const grid = document.createElement('div');
    grid.className = 'entry-grid';
    const select = document.createElement('select');
    const none = document.createElement('option');
    none.value = '';
    none.textContent = 'choose a window…';
    select.appendChild(none);
    for (const win of state.plan.windows) {
      const option = document.createElement('option');
      option.value = win.name;
      option.textContent = win.name;
      select.appendChild(option);
    }
    if (w.window && !state.plan.windows.some((x) => x.name === w.window)) {
      const option = document.createElement('option');
      option.value = w.window;
      option.textContent = w.window + ' (not declared)';
      select.appendChild(option);
    }
    select.value = w.window;
    select.addEventListener('change', () => {
      w.window = select.value;
      changed();
      renderWarnings();
    });
    grid.appendChild(field('Window', select));
    const interval = textInput(w.interval, 'e.g. 10m');
    interval.addEventListener('input', () => {
      w.interval = interval.value.trim();
      changed();
    });
    grid.appendChild(field('Interval', interval));
    const mode = document.createElement('select');
    for (const [value, label] of [['', 'default'], ['cycle', 'cycle'], ['first', 'first'], ['current', 'current']]) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = label;
      mode.appendChild(option);
    }
    mode.value = w.on_refresh || '';
    mode.addEventListener('change', () => {
      w.on_refresh = mode.value;
      changed();
    });
    grid.appendChild(field('On refresh', mode));
    row.appendChild(grid);
    return row;
  }

  function moveWindow(i, step) {
    const to = i + step;
    if (to < 0 || to >= state.plan.refresh.windows.length) return;
    const [w] = state.plan.refresh.windows.splice(i, 1);
    state.plan.refresh.windows.splice(to, 0, w);
    changed();
    renderRefresh();
  }

  if (el('add-window')) {
    el('add-window').addEventListener('click', () => {
      if (!state.plan) return;
      const first = state.plan.windows[0];
      state.plan.refresh.windows.push({ window: first ? first.name : '', interval: '10m', on_refresh: '' });
      changed();
      renderRefresh();
    });
    el('refresh-default').addEventListener('input', () => {
      if (!state.plan) return;
      state.plan.refresh.default = el('refresh-default').value.trim();
      changed();
    });
    el('on-refresh').addEventListener('change', () => {
      if (!state.plan) return;
      state.plan.on_refresh = el('on-refresh').value;
      changed();
    });
  }

  if (el('add-window-def')) {
    el('add-window-def').addEventListener('click', () => {
      if (!state.plan) return;
      let n = 1;
      while (state.plan.windows.some((w) => w.name === 'window-' + n)) n++;
      state.plan.windows.push({ name: 'window-' + n, from: '08:00', to: '16:00', weekdays: [] });
      changed();
      renderAll();
    });
  }

  // ---- triggers ----

  function renderTriggers() {
    const box = el('triggers');
    box.innerHTML = '';
    triggerNodes = [];
    if (state.readOnly || !state.plan) {
      box.innerHTML = '<p class="hint">The file does not read as a plan; fix it by hand and reload.</p>';
      return;
    }
    if (!state.plan.triggers.length) {
      box.innerHTML = '<p class="hint">No triggers; the device only cycles through its pages.</p>';
    }
    state.plan.triggers.forEach((trigger, i) => box.appendChild(triggerCard(trigger, i)));
    renderWarnings();
  }

  function triggerCard(trigger, i) {
    const card = document.createElement('section');
    card.className = 'entry';

    const head = document.createElement('div');
    head.className = 'entry-head';
    const num = document.createElement('span');
    num.className = 'num';
    num.textContent = '#' + (i + 1);
    const buttons = document.createElement('div');
    buttons.className = 'buttons';
    buttons.append(
      small('↑', i > 0 ? () => moveTrigger(i, -1) : null),
      small('↓', i < state.plan.triggers.length - 1 ? () => moveTrigger(i, 1) : null),
      small('×', () => {
        state.plan.triggers.splice(i, 1);
        changed();
        renderTriggers();
      }),
    );
    head.append(num, buttons);
    card.appendChild(head);

    const grid = document.createElement('div');
    grid.className = 'entry-grid trigger-grid';

    // The target page must be one of the plan's pages; a page that is never
    // visible is fine.
    const page = document.createElement('select');
    const none = document.createElement('option');
    none.value = '';
    none.textContent = 'choose a page…';
    page.appendChild(none);
    for (const entry of state.plan.pages) {
      const option = document.createElement('option');
      option.value = entry.page;
      option.textContent = entry.page + (entry.never ? ' (never)' : entry.windows.length ? ' (' + entry.windows.join(', ') + ')' : '');
      page.appendChild(option);
    }
    if (trigger.page && !planPages().includes(trigger.page)) {
      const option = document.createElement('option');
      option.value = trigger.page;
      option.textContent = trigger.page + ' (not in pages)';
      page.appendChild(option);
    }
    page.value = trigger.page;
    page.addEventListener('change', () => {
      trigger.page = page.value;
      changed();
    });
    grid.appendChild(field('Page', page));

    const showSelect = document.createElement('select');
    for (const value of ['always', 'once']) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = value;
      showSelect.appendChild(option);
    }
    showSelect.value = trigger.show;
    showSelect.addEventListener('change', () => {
      trigger.show = showSelect.value;
      changed();
    });
    grid.appendChild(field('Show', showSelect));

    const alertSelect = document.createElement('select');
    for (const [value, label] of [['', 'never'], ['once', 'once'], ['refresh', 'on refresh']]) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = label;
      alertSelect.appendChild(option);
    }
    alertSelect.value = trigger.alert;
    alertSelect.addEventListener('change', () => {
      trigger.alert = alertSelect.value;
      changed();
    });
    grid.appendChild(field('Alert', alertSelect));

    // Conditions are value keys, e.g. dexcom/state is low (ADR 0127). Every
    // entry must match; the keys of one entry are alternatives. A value or key
    // a configured plugin does not declare stays visible so that a plan written
    // by hand is not silently broken.
    const conds = document.createElement('div');
    conds.className = 'conditions';
    if (!trigger.when.length) {
      const note = document.createElement('span');
      note.className = 'muted';
      note.textContent = allValues().length ? 'no condition' : 'no plugin declares an enum value';
      conds.appendChild(note);
    }
    trigger.when.forEach((cond) => conds.appendChild(conditionRow(trigger, cond)));
    const addCond = document.createElement('button');
    addCond.type = 'button';
    addCond.textContent = 'Add condition';
    addCond.addEventListener('click', () => {
      const first = allValues()[0];
      trigger.when.push({ value: first ? first.value : '', is: [] });
      changed();
      renderTriggers();
    });
    conds.appendChild(addCond);
    card.appendChild(grid);

    const condField = field('Conditions', conds);
    condField.classList.add('wide');
    card.appendChild(condField);

    const warnings = document.createElement('div');
    card.appendChild(warnings);
    triggerNodes[i] = { card, warnings };
    return card;
  }

  function moveTrigger(i, step) {
    const to = i + step;
    if (to < 0 || to >= state.plan.triggers.length) return;
    const [trigger] = state.plan.triggers.splice(i, 1);
    state.plan.triggers.splice(to, 0, trigger);
    changed();
    renderTriggers();
  }

  function addTrigger() {
    if (!state.plan) return;
    const first = allValues()[0];
    const page = state.plan.pages.find((p) => p.never) || state.plan.pages[0];
    state.plan.triggers.push({
      when: first ? [{ value: first.value, is: [], from: '', to: '' }] : [],
      page: page ? page.page : '',
      show: 'always',
      alert: '',
    });
    changed();
    renderTriggers();
  }

  // ---- warnings ----

  function looksDuration(s) {
    return /^\d+(\.\d+)?(ns|us|µs|ms|s|m|h)(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))*$/.test(s);
  }

  // spanSet expands a window to the minutes it covers on each weekday, so
  // overlaps and gaps are visible on a week that wraps at midnight.
  function spanSet(span) {
    const out = new Set();
    if (!span || !span.from || !span.to) return out;
    const from = toMinutes(span.from);
    const to = toMinutes(span.to);
    if (from < 0 || to < 0 || from === to) return out;
    const days = span.weekdays && span.weekdays.length ? span.weekdays : DAYS;
    for (const day of days) {
      for (let m = from; m !== to; m = (m + 1) % 1440) out.add(day + ':' + m);
    }
    return out;
  }

  function toMinutes(clock) {
    const match = /^(\d\d):(\d\d)$/.exec(clock || '');
    if (!match) return -1;
    return Number(match[1]) * 60 + Number(match[2]);
  }

  // minuteText writes a minute of the day as HH:MM.
  function minuteText(minute) {
    return String(Math.floor(minute / 60)).padStart(2, '0') + ':' + String(minute % 60).padStart(2, '0');
  }

  // windowMessages checks the window definitions.
  function windowMessages() {
    const messages = [];
    const seen = {};
    for (const w of state.plan.windows) {
      const label = w.name || '(no name)';
      if (!w.name) messages.push('a window has no name');
      else if (!/^[a-z0-9-]{1,40}$/.test(w.name)) messages.push(label + ': only a-z, 0-9 and -');
      else if (w.name === 'always' || w.name === 'never') messages.push(label + ': a visibility, not a window');
      if (seen[w.name]) messages.push(label + ': declared twice');
      seen[w.name] = true;
      if (!w.from || !w.to) messages.push(label + ': from and to are required');
      else if (w.from === w.to) messages.push(label + ': from and to must differ');
    }
    return messages;
  }

  function pageMessages() {
    const messages = [];
    const seen = {};
    for (const entry of state.plan.pages) {
      if (!entry.page) {
        messages.push('a page entry is empty');
        continue;
      }
      if (seen[entry.page]) messages.push(entry.page + ': listed twice');
      seen[entry.page] = true;
      for (const name of entry.windows) {
        if (!state.plan.windows.some((w) => w.name === name)) {
          messages.push(entry.page + ': window ' + name + ' is not declared');
        }
      }
      const info = pageInfo(entry.page);
      if (!info) {
        messages.push(entry.page + ': no page file');
        continue;
      }
      if (info.error) messages.push(entry.page + ': ' + info.error);
      else if (state.displays.length && !state.displays.some((d) => info.serves && info.serves.includes(d))) {
        messages.push(entry.page + ': fits no display type of this plan');
      }
    }
    // Without a page that is always visible the windows must cover the week;
    // otherwise the device has no page at some moment (ADR 0192).
    if (state.plan.pages.length && !state.plan.pages.some((e) => !e.never && !e.windows.length)) {
      const covered = new Set();
      for (const entry of state.plan.pages) {
        for (const name of entry.windows) {
          const span = state.plan.windows.find((w) => w.name === name);
          for (const key of spanSet(span)) covered.add(key);
        }
      }
      for (const day of DAYS) {
        let gap = -1;
        for (let m = 0; m < 1440 && gap < 0; m++) {
          if (!covered.has(day + ':' + m)) gap = m;
        }
        if (gap >= 0) {
          messages.push('no page is visible on ' + day + ' at ' + minuteText(gap));
          break;
        }
      }
    }
    return messages;
  }

  function refreshMessages() {
    const messages = [];
    const refresh = state.plan.refresh;
    if (refresh.default && !looksDuration(refresh.default)) messages.push('default ' + refresh.default + ': expected a duration such as 1h');
    if (!refresh.default && !refresh.windows.length) messages.push('no default and no window: the device keeps its own refresh');
    const sets = refresh.windows.map((w) => spanSet(state.plan.windows.find((x) => x.name === w.window)));
    refresh.windows.forEach((w, i) => {
      const label = 'window #' + (i + 1);
      if (!w.window) messages.push(label + ': choose a window');
      else if (!state.plan.windows.some((x) => x.name === w.window)) messages.push(label + ': ' + w.window + ' is not declared');
      if (!w.interval) messages.push(label + ': interval is missing');
      else if (!looksDuration(w.interval)) messages.push(label + ': ' + w.interval + ' is not a duration such as 10m');
      for (let j = 0; j < i; j++) {
        if (sets[i] && sets[j] && [...sets[i]].some((m) => sets[j].has(m))) {
          messages.push('window #' + (i + 1) + ' overlaps window #' + (j + 1));
        }
      }
    });
    return messages;
  }

  function triggerKey(t) {
    return JSON.stringify(t.when.map(serializeCondition));
  }

  function triggerMessages(trigger, i) {
    const messages = [];
    if (!trigger.page) {
      messages.push('choose a page');
    } else if (!planPages().includes(trigger.page)) {
      messages.push(trigger.page + ' is not in pages; add it above or choose another page');
    } else {
      const info = pageInfo(trigger.page);
      if (info) {
        for (const display of state.displays) {
          const why = info.fits && info.fits[display];
          if (why) messages.push(display + ' skips ' + trigger.page + ' (' + why + ')');
        }
      }
    }
    if (!trigger.when.length) messages.push('a trigger needs at least one condition');
    const seen = {};
    trigger.when.forEach((cond, ci) => {
      const label = 'condition ' + (ci + 1);
      if (cond.value === 'time') {
        if ((cond.from && !cond.to) || (!cond.from && cond.to)) {
          messages.push(label + ': from and to must be given together');
        }
        if (cond.from && cond.from === cond.to) messages.push(label + ': from and to must differ');
        if (!cond.from && !cond.to) messages.push(label + ': give from and to');
        return;
      }
      if (cond.value === 'date') {
        if (!cond.from) messages.push(label + ': from is missing');
        else if (!/^\d{4}-\d{2}-\d{2}$/.test(cond.from)) messages.push(label + ': from is not YYYY-MM-DD');
        if (cond.to && !/^\d{4}-\d{2}-\d{2}$/.test(cond.to)) messages.push(label + ': to is not YYYY-MM-DD');
        if (cond.from && cond.to && cond.to <= cond.from) messages.push(label + ': from and to must be in order');
        return;
      }
      if (!cond.value) {
        messages.push(label + ': choose a value');
        return;
      }
      if (seen[cond.value]) messages.push('duplicate condition ' + cond.value);
      seen[cond.value] = true;
      const spec = valueSpec(cond.value);
      if (!spec) messages.push(cond.value + ': no plugin declares this value');
      else if (spec.type !== 'enum') messages.push(cond.value + ': not an enum value');
      if (!cond.is.length) messages.push(cond.value + ': choose at least one key');
      for (const key of cond.is) {
        if (spec && Array.isArray(spec.enum) && !spec.enum.includes(key)) {
          messages.push(cond.value + ': no key ' + key);
        }
      }
    });
    for (let j = 0; j < i; j++) {
      const other = state.plan.triggers[j];
      if (other.page === trigger.page && triggerKey(other) === triggerKey(trigger)) {
        messages.push('never fires: #' + (j + 1) + ' has the same condition and page and comes first');
      }
    }
    return messages;
  }

  function renderWarnings() {
    if (state.readOnly || !state.plan) return;
    renderMessages(el('window-warnings'), windowMessages());
    renderMessages(el('page-warnings'), pageMessages());
    renderMessages(el('refresh-warnings'), refreshMessages());
    state.plan.triggers.forEach((trigger, i) => {
      const node = triggerNodes[i];
      if (node) renderMessages(node.warnings, triggerMessages(trigger, i));
    });
    renderMessages(el('trigger-warnings'), []);
  }

  // ---- values ----

  // allValues lists the enum values a trigger condition may name.
  function allValues() {
    const out = [];
    for (const plugin of state.plugins) {
      for (const v of (plugin.description && plugin.description.values) || []) {
        if (v.type !== 'enum') continue;
        out.push({ value: plugin.name + '/' + v.name, spec: v });
      }
    }
    return out.sort((a, b) => a.value.localeCompare(b.value));
  }

  // The plan's own weekday enum; it needs no plugin (ADR 0156).
  const PLAN_ENUMS = { weekday: ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] };

  function valueSpec(value) {
    if (PLAN_ENUMS[value]) return { type: 'enum', enum: PLAN_ENUMS[value] };
    const found = allValues().find((v) => v.value === value);
    return found ? found.spec : null;
  }

  function conditionKeys(value) {
    if (PLAN_ENUMS[value]) return PLAN_ENUMS[value].slice();
    const spec = valueSpec(value);
    return spec && Array.isArray(spec.enum) ? spec.enum.slice() : [];
  }

  // conditionValues lists what a condition may test: the enum values of the
  // configured plugins and the two plan values for a window and a day.
  function conditionValues() {
    const out = allValues().map((v) => ({ value: v.value, label: v.value }));
    out.push(
      { value: 'weekday', label: 'weekday' },
      { value: 'time', label: 'time' },
      { value: 'date', label: 'date' },
    );
    return out.sort((a, b) => a.value.localeCompare(b.value));
  }

  // conditionRow edits one condition. Its value names what it tests, so the
  // value select is the only switch: an enum shows its keys, time the window,
  // and date its days. Unknown stored values stay visible.
  function conditionRow(trigger, cond) {
    const row = document.createElement('div');
    row.className = 'condition';

    const select = document.createElement('select');
    const offered = conditionValues();
    const none = document.createElement('option');
    none.value = '';
    none.textContent = offered.length ? 'choose a value…' : 'no enum value declared';
    select.appendChild(none);
    for (const v of offered) {
      const option = document.createElement('option');
      option.value = v.value;
      option.textContent = v.label;
      select.appendChild(option);
    }
    if (cond.value && !offered.some((v) => v.value === cond.value)) {
      const option = document.createElement('option');
      option.value = cond.value;
      option.textContent = cond.value + ' (not declared)';
      select.appendChild(option);
    }
    select.value = cond.value || '';
    select.addEventListener('change', () => {
      cond.value = select.value;
      changed();
      renderTriggers();
    });

    const fields = document.createElement('span');
    fields.className = 'fields';
    if (cond.value === 'time') {
      fields.appendChild(rangeFields(cond, 'time'));
    } else if (cond.value === 'date') {
      fields.appendChild(rangeFields(cond, 'date'));
    } else {
      fields.appendChild(valueConditionFields(cond));
    }

    const remove = document.createElement('button');
    remove.type = 'button';
    remove.className = 'remove';
    remove.title = 'Remove this condition';
    remove.textContent = '×';
    remove.addEventListener('click', () => {
      const i = trigger.when.indexOf(cond);
      if (i >= 0) trigger.when.splice(i, 1);
      changed();
      renderTriggers();
    });

    row.append(select, fields, remove);
    return row;
  }

  function tinyLabel(text, control) {
    const label = document.createElement('label');
    const span = document.createElement('span');
    span.textContent = text;
    label.append(span, control);
    return label;
  }

  function valueConditionFields(cond) {
    const wrap = document.createElement('span');
    wrap.className = 'keys';
    const declared = conditionKeys(cond.value);
    const all = declared.concat(cond.is.filter((key) => !declared.includes(key)));
    if (!all.length) {
      const note = document.createElement('span');
      note.className = 'muted';
      note.textContent = cond.value === 'paperboy/weekday' ? 'this value declares no keys' : cond.value ? 'this value declares no keys' : 'choose a value first';
      wrap.appendChild(note);
    }
    for (const key of all) {
      const label = document.createElement('label');
      const box = document.createElement('input');
      box.type = 'checkbox';
      box.checked = cond.is.includes(key);
      box.addEventListener('change', () => {
        cond.is = all.filter((k) => (k === key ? box.checked : cond.is.includes(k)));
        changed();
      });
      const text = document.createElement('span');
      text.textContent = declared.includes(key) ? key : key + ' (not declared)';
      label.append(box, text);
      wrap.appendChild(label);
    }
    return wrap;
  }

  // rangeFields edits the from and to of a window of the day or a range of
  // days. Both write plain strings; the server checks the format.
  function rangeFields(cond, kind) {
    const wrap = document.createElement('span');
    wrap.className = 'cond-time';
    const make = kind === 'time' ? timeInput : dateInput;
    const from = make(cond.from);
    from.addEventListener('change', () => {
      cond.from = from.value;
      changed();
    });
    wrap.appendChild(tinyLabel('From', from));
    const to = make(cond.to);
    to.addEventListener('change', () => {
      cond.to = to.value;
      changed();
    });
    wrap.appendChild(tinyLabel('To', to));
    return wrap;
  }

  // ---- devices ----

  function renderDevices() {
    const box = el('devices');
    box.innerHTML = '';
    if (!state.devices.length) {
      const p = document.createElement('p');
      p.textContent = 'No device uses this plan.';
      box.appendChild(p);
      return;
    }
    for (const d of state.devices) {
      const row = document.createElement('div');
      row.className = 'device';
      const a = document.createElement('a');
      a.href = '/ui/devices/' + encodeURIComponent(d.id) + '/plan';
      a.textContent = d.id + ' · ' + d.display + ' · preview';
      const edit = document.createElement('a');
      edit.className = 'edit';
      edit.href = '/ui/devices/' + encodeURIComponent(d.id);
      edit.textContent = 'edit';
      row.append(a, edit);
      box.appendChild(row);
    }
  }

  // ---- load and save ----

  async function loadPlugins() {
    try {
      const res = await fetch('/api/plugins', { cache: 'no-store' });
      if (!res.ok) return [];
      return (await res.json()).plugins || [];
    } catch (e) {
      return [];
    }
  }

  async function load() {
    setStatus('');
    if (state.isNew) {
      state.plan = normalize({ pages: [] });
      state.hash = '';
      state.readOnly = false;
      state.dirty = false;
      setStatus('a new plan; add its pages, then Save writes plans/' + state.name + '.yaml', '');
      renderAll();
      return;
    }
    let res;
    try {
      res = await fetch('/api/plans/' + encodeURIComponent(state.name), { cache: 'no-store' });
    } catch (e) {
      setStatus('reading the plan failed: ' + e, 'error');
      return;
    }
    if (!res.ok) {
      setStatus(res.status === 404 ? 'the plan is gone' : 'reading the plan failed (' + res.status + ')', 'error');
      state.readOnly = true;
      state.plan = null;
      renderAll();
      return;
    }
    const doc = await res.json();
    state.hash = doc.hash || '';
    state.dirty = false;
    if (doc.error) {
      state.plan = null;
      state.readOnly = true;
      setStatus('this file does not read as a plan: ' + doc.error, 'error');
    } else {
      state.plan = normalize(doc.plan || { pages: [] });
      state.readOnly = false;
    }
    showWarnings(doc.warnings || []);
    renderAll();
  }

  async function save() {
    if (!state.plan) return;
    const revision = state.revision;
    setStatus('saving…', '');
    let res;
    try {
      res = await fetch('/api/plans/' + encodeURIComponent(state.name), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ hash: state.hash, plan: serialize() }),
      });
    } catch (e) {
      setStatus('save failed: ' + e, 'error');
      return;
    }
    const body = await res.text();
    let doc = {};
    try {
      doc = JSON.parse(body);
    } catch (e) {
      doc.error = body.trim();
    }
    if (res.status === 409) {
      setStatus('the file changed on disk — Reload shows the newest version, Save would overwrite it', 'error');
      return;
    }
    if (!res.ok) {
      setStatus(doc.error || 'save failed (' + res.status + ')', 'error');
      return;
    }
    const changedSince = state.revision !== revision;
    state.hash = doc.hash || '';
    state.isNew = false;
    showWarnings([]);
    if (changedSince) {
      // The operator kept editing while the request ran: keep the newer draft
      // and the dirty state, but take the hash of the saved file.
      state.dirty = true;
      updateWhere();
      updateSave();
      setStatus('saved ' + new Date().toLocaleTimeString() + '; newer edits are not saved yet', '');
      return;
    }
    if (doc.plan) state.plan = normalize(doc.plan);
    state.dirty = false;
    setStatus('saved ' + new Date().toLocaleTimeString(), 'ok');
    renderAll();
  }

  // rename moves the plan file; the devices that use it keep the old name, so
  // the confirmation names them (ADR 0079).
  async function rename() {
    if (state.isNew || !state.plan || !state.rename) return;
    if (state.dirty && !(await pbAsk.confirm({
      title: 'Discard unsaved changes?',
      text: 'The file keeps what is on disk.',
      ok: 'Discard',
    }))) return;
    const name = await pbAsk.text({
      title: 'Rename plan',
      label: 'New name for ' + state.name,
      value: state.name,
      pattern: '[a-z0-9-]{1,40}',
      hint: 'Lower case letters, digits and -.',
    });
    if (!name || name === state.name) return;
    setStatus('renaming…', '');
    let res;
    try {
      res = await fetch(state.rename.url + '?hash=' + encodeURIComponent(state.hash), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      });
    } catch (e) {
      setStatus('rename failed: ' + e, 'error');
      return;
    }
    if (!res.ok) {
      const body = await res.text();
      let doc = {};
      try {
        doc = JSON.parse(body);
      } catch (e) {
        doc.error = body.trim();
      }
      setStatus(doc.error || 'rename failed (' + res.status + ')', 'error');
      return;
    }
    state.dirty = false;
    location.href = '/ui/plans/' + encodeURIComponent(name);
  }

  // remove deletes the file after naming the devices that use it; the server
  // refuses a file that changed since it was read (ADR 0073).
  async function remove() {
    if (state.isNew || !state.plan) return;
    const used = state.devices.map((d) => d.id);
    const text = (used.length ? 'Devices that use it: ' + used.join(', ') + '.' : 'No device uses this plan.') +
      (state.dirty ? '\n\nUnsaved changes are discarded.' : '') +
      '\n\nA copy stays under state/history/.';
    if (!(await pbAsk.confirm({ title: 'Delete plans/' + state.name + '.yaml?', text: text, ok: 'Delete', danger: true }))) return;
    setStatus('deleting…', '');
    let res;
    try {
      res = await fetch('/api/plans/' + encodeURIComponent(state.name) + '?hash=' + encodeURIComponent(state.hash), { method: 'DELETE' });
    } catch (e) {
      setStatus('delete failed: ' + e, 'error');
      return;
    }
    if (!res.ok) {
      const body = await res.text();
      let doc = {};
      try {
        doc = JSON.parse(body);
      } catch (e) {
        doc.error = body.trim();
      }
      setStatus(doc.error || 'delete failed (' + res.status + ')', 'error');
      return;
    }
    state.dirty = false;
    location.href = '/ui/plans';
  }

  function renderAll() {
    renderWindows();
    renderPages();
    renderRefresh();
    renderTriggers();
    renderDevices();
    updateWhere();
    updateSave();
  }

  // ---- wiring ----

  el('save').addEventListener('click', save);
  el('delete').addEventListener('click', remove);
  el('rename').addEventListener('click', rename);
  el('reload').addEventListener('click', () => location.reload());
  el('add-trigger').addEventListener('click', addTrigger);
  window.addEventListener('beforeunload', (e) => {
    if (!state.dirty) return;
    e.preventDefault();
    e.returnValue = '';
  });

  (async () => {
    state.plugins = await loadPlugins();
    await load();
  })();
})();
