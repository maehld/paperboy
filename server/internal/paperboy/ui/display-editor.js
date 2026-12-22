// Display type editor for Paperboy (ADR 0071). Vanilla JavaScript, no build
// step: the model comes from the display type API, and edits stay in the
// browser until Save writes displays/<name>.yaml with the hash it was read
// with.
(() => {
  'use strict';

  const el = (id) => document.getElementById(id);
  const start = JSON.parse(el('display-data').textContent);

  const state = {
    name: start.name,
    isNew: !!start.new,
    pages: start.pages || [], // page variants that use the type, for the delete warning
    devices: start.devices || [], // devices that use the type
    display: empty('image'),
    hash: '',
    readOnly: false,
    dirty: false,
    revision: 0, // counts edits so a pending save does not replace newer ones
    rename: start.rename || null,
    previewTimer: 0,
    previewSeq: 0,
    previewURL: '', // object URL of the status bar preview
  };

  function empty(kind) {
    return kind === 'text'
      ? { kind: 'text', size: [20, 4], gray_levels: 0, ppi: 0, text_scale: 0, row_density: 0, column_density: 0, charset: 'utf8', min_refresh: '', power: '', rotation: 0, grid: [0, 0], status_bar: null }
      : { kind: 'image', size: [800, 480], gray_levels: 4, ppi: 125, text_scale: 1, row_density: 4, column_density: 6, charset: '', min_refresh: '', power: '', rotation: 0, grid: [0, 0], status_bar: null };
  }

  // ---- status ----

  function setStatus(message, kind) {
    const s = el('status');
    s.textContent = message || '';
    s.className = 'status' + (kind ? ' ' + kind : '');
  }

  function updateWhere() {
    el('where').textContent =
      'config/displays/' + state.name + '.yaml' + (state.dirty ? ' · unsaved changes' : '');
  }

  function changed() {
    state.dirty = true;
    state.revision++;
    setStatus('unsaved changes', '');
    updateWhere();
    schedulePreview();
  }

  // ---- form ----

  function buildSelects() {
    const kind = el('kind');
    for (const [value, label] of [['image', 'image (ePaper, pixels)'], ['text', 'text (character display)']]) {
      const o = document.createElement('option');
      o.value = value;
      o.textContent = label;
      kind.appendChild(o);
    }

    const gray = el('gray');
    for (const [value, label] of [
      ['1', '1 (black and white)'],
      ['4', '4 (four gray levels)'],
      ['16', '16 (sixteen gray levels)'],
    ]) {
      const o = document.createElement('option');
      o.value = value;
      o.textContent = label;
      gray.appendChild(o);
    }

    const charset = el('charset');
    for (const value of ['utf8', 'ascii', 'hd44780']) {
      const o = document.createElement('option');
      o.value = value;
      o.textContent = value;
      charset.appendChild(o);
    }

    const power = el('power');
    for (const [value, label] of [['', 'default (auto)'], ['auto', 'auto'], ['battery', 'battery'], ['mains', 'mains']]) {
      const o = document.createElement('option');
      o.value = value;
      o.textContent = label;
      power.appendChild(o);
    }

    const rotation = el('rotation');
    for (const [value, label] of [
      ['0', '0° (as the firmware is built)'],
      ['90', '90° clockwise'],
      ['180', '180°'],
      ['270', '270° clockwise'],
    ]) {
      const o = document.createElement('option');
      o.value = value;
      o.textContent = label;
      rotation.appendChild(o);
    }
  }

  // show fills the form from the model; it is called once per load or save.
  function show() {
    const d = state.display;
    el('kind').value = d.kind || 'image';
    el('width').value = d.size ? d.size[0] : '';
    el('height').value = d.size ? d.size[1] : '';
    el('gray').value = String(d.gray_levels === 4 || d.gray_levels === 16 ? d.gray_levels : 1);
    el('ppi').value = d.ppi || '';
    el('row-density').value = densityOf('row_density', 4);
    el('column-density').value = densityOf('column_density', 6);
    el('charset').value = d.charset || 'utf8';
    el('min_refresh').value = d.min_refresh || '';
    el('power').value = d.power || '';
    el('rotation').value = String(d.rotation || 0);
    el('grid-cols').value = d.grid && d.grid[0] ? d.grid[0] : '';
    el('grid-rows').value = d.grid && d.grid[1] ? d.grid[1] : '';
    renderStatusBar();
    el('delete').hidden = state.isNew;
    el('rename').hidden = state.isNew || !state.rename;
    el('ppi-calculator').disabled = state.readOnly;
    el('text-scale-calculator').disabled = state.readOnly;
    updateKind();
    updateTextScale(true);
    updateWhere();
  }

  // updateKind shows only the fields of the chosen kind and explains the size.
  function updateKind() {
    const text = state.display.kind === 'text';
    for (const node of document.querySelectorAll('.image-only')) node.hidden = text;
    for (const node of document.querySelectorAll('.text-only')) node.hidden = !text;
    el('width-label').firstChild.textContent = text ? 'columns ' : 'width, px ';
    el('height-label').firstChild.textContent = text ? 'rows ' : 'height, px ';
    el('width').max = text ? 80 : 4096;
    el('height').max = text ? 24 : 4096;
    el('size-note').textContent = text
      ? 'A text display grid of at most 80 columns × 24 rows.'
      : 'The page in pixels, as Paperboy composes it; rotation maps it onto the panel.';
    updatePPI();
    updateGrid();
    renderStatusBar();
  }

  // updatePPI names the physical size behind the pixel density, because ppi
  // silently changes the typography of every page (ADR 0050). The diagonal is
  // what a datasheet usually gives, so it comes along.
  function updatePPI() {
    const w = Number(state.display.size[0]);
    const h = Number(state.display.size[1]);
    const ppi = Number(state.display.ppi);
    el('ppi-note').textContent =
      ppi >= 20 && ppi <= 1000 && w > 0 && h > 0
        ? 'Physical size: ' + (w / ppi * 25.4).toFixed(1) + ' × ' + (h / ppi * 25.4).toFixed(1) + ' mm, diagonal ' +
          (Math.hypot(w, h) / ppi).toFixed(2) + ' in. ppi = pixels × 25.4 / mm.'
        : 'Pixels per inch of the active area, 20–1000: ppi = pixels × 25.4 / mm.';
    updateTextScale(false);
  }

  // ---- text scale ----
  //
  // The display type stores text_scale; the default is 1 (100 %). The
  // calculator suggests ppi / 72, which keeps 16 pt physical. The page derives
  // padding and rules from the scale, and 0.12 of the height caps the base
  // text (ADR 0208).

  const minTextScale = 0.5;
  const maxTextScale = 10;

  function round1(v) {
    return Math.round(v * 10) / 10;
  }

  function round2(v) {
    return Math.round(v * 100) / 100;
  }

  function textScaleOf() {
    const scale = Number(state.display.text_scale);
    return scale > 0 ? scale : 1;
  }

  function suggestedScale() {
    const ppi = Number(state.display.ppi);
    return ppi >= 20 && ppi <= 1000 ? ppi / 72 : 0;
  }

  function updateTextScale(updateInput) {
    const d = state.display;
    const note = el('text-scale-note');
    if (!note) return;
    if (d.kind === 'text') {
      note.textContent = '';
      note.className = 'hint image-only';
      return;
    }
    if (updateInput) el('text-scale').value = Math.round(textScaleOf() * 100);
    const scale = textScaleOf();
    const h = Number(d.size[1]);
    const base = 16 * scale;
    const cap = 0.12 * h;
    const barBase = Number(d.status_bar && d.status_bar.height) || 24;
    const inRange = scale >= minTextScale && scale <= maxTextScale;
    let text = 'Base text ' + round1(base) + ' px; the status bar is ' + Math.round(barBase * scale) + ' px.';
    if (h > 0 && base > cap) {
      text += ' The 12 % cap limits the base text to ' + round1(cap) + ' px.';
    }
    const suggestion = suggestedScale();
    if (suggestion > 0) {
      text += ' ppi / 72 suggests ' + Math.round(suggestion * 100) + ' %.';
    }
    if (scale < minTextScale) text += ' text_scale must be at least ' + minTextScale + '.';
    if (scale > maxTextScale) text += ' text_scale must be at most ' + maxTextScale + '.';
    note.className = 'hint image-only' + (inRange && (h <= 0 || base <= cap) ? '' : ' warn');
    note.textContent = text;
  }

  function onTextScale() {
    el('text-scale').addEventListener('input', () => {
      if (state.readOnly) return;
      const pct = Number(el('text-scale').value);
      if (!(pct > 0)) return;
      state.display.text_scale = pct / 100;
      updateTextScale(false);
      changed();
    });
  }

  // ---- row density ----
  //
  // The display type stores how many list rows and characters fit 100 base
  // pixels. The page resolves one row role from them, so an agenda and a
  // departures widget in the same cell draw the same rows (ADR 0218). The
  // defaults are 4 rows and 6 characters.

  const minRowDensity = 2;
  const maxRowDensity = 12;
  const minColumnDensity = 2;
  const maxColumnDensity = 20;

  function densityOf(key, fallback) {
    const v = Number(state.display[key]);
    return v > 0 ? v : fallback;
  }

  function onDensity() {
    for (const [id, key] of [
      ['row-density', 'row_density'],
      ['column-density', 'column_density'],
    ]) {
      el(id).addEventListener('input', () => {
        if (state.readOnly) return;
        const v = Number(el(id).value);
        if (!(v > 0)) return;
        state.display[key] = v;
        changed();
      });
    }
  }

  // ---- grid ----
  //
  // A page is a grid of cells, so an operator places widgets without pixels.
  // Cells of the suggested grid are square, and an even number of rows and
  // columns keeps half cells exact (ADR 0128). The grid is only a default:
  // a page owns its own grid, and the operator may override this one.

  // suggestedGrid names the coarsest grid whose cells are within 3 % of
  // square, even counts first so half cells stay exact. A ratio without such a
  // grid gets the closest one.
  function suggestedGrid(w, h) {
    if (!(w > 0 && h > 0)) return null;
    const near = (c) => (c.err <= 0.03 ? 0 : 1);
    const cands = [];
    for (let rows = 6; rows <= 12; rows++) {
      const cols = Math.round(w * rows / h);
      if (cols < 2 || cols > 40) continue;
      cands.push({ cols: cols, rows: rows, err: Math.abs((w / cols) / (h / rows) - 1),
        odd: cols % 2 || rows % 2 ? 1 : 0 });
    }
    cands.sort((a, b) => near(a) - near(b) || a.odd - b.odd ||
      a.cols * a.rows - b.cols * b.rows || Math.abs(a.rows - 6) - Math.abs(b.rows - 6) || a.err - b.err);
    return cands[0] || null;
  }

  // updateGrid names the cell size of the entered grid and suggests the square
  // one, so an operator can see what a page will look like.
  function updateGrid() {
    const d = state.display;
    const note = el('grid-note');
    const use = el('use-grid');
    const w = Number(d.size[0]);
    const h = Number(d.size[1]);
    const s = suggestedGrid(w, h);
    if (d.kind === 'text' || !s) {
      note.textContent = d.kind === 'text' ? '' : 'Enter the size to see a grid.';
      use.hidden = true;
      return;
    }
    const cols = Number(el('grid-cols').value) || 0;
    const rows = Number(el('grid-rows').value) || 0;
    const square = 'Square cells: ' + s.cols + ' × ' + s.rows +
      ' (' + Math.round(w / s.cols) + ' × ' + Math.round(h / s.rows) + ' px).';
    let cells = '';
    if (cols > 0 && rows > 0) {
      const dev = Math.round(Math.abs((w / cols) / (h / rows) - 1) * 100);
      cells = 'Cells ' + Math.round(w / cols) + ' × ' + Math.round(h / rows) + ' px' +
        (dev > 1 ? ', ' + dev + ' % ' + (w / cols > h / rows ? 'wider' : 'taller') : ', square') + '. ';
    }
    note.textContent = cells + square + ' Empty keeps 6 × 8.';
    use.hidden = cols === s.cols && rows === s.rows;
    use.textContent = 'use ' + s.cols + ' × ' + s.rows;
  }

  // ---- panel size → ppi ----
  //
  // A datasheet gives the diagonal in inches or one side of the active area in
  // millimetres; the pixel size is already in the form. The dialog converts the
  // figure and shows the result, and the form keeps its ppi until Apply.

  function ppiFromDiagonal(inches) {
    const w = Number(state.display.size[0]);
    const h = Number(state.display.size[1]);
    return w > 0 && h > 0 && inches > 0 ? Math.hypot(w, h) / inches : 0;
  }

  function ppiFromMM(px, mm) {
    return px > 0 && mm > 0 ? px * 25.4 / mm : 0;
  }

  // measuredPPI reads the chosen measurement and answers the ppi it implies,
  // or 0 while the figure is missing.
  function measuredPPI() {
    const value = Number(el('ppi-value').value);
    if (!(value > 0)) return 0;
    const measure = el('ppi-measure').value;
    if (measure === 'diagonal') return ppiFromDiagonal(value);
    if (measure === 'width') return ppiFromMM(Number(state.display.size[0]), value);
    return ppiFromMM(Number(state.display.size[1]), value);
  }

  function showDialogError(id, message) {
    const box = el(id);
    box.textContent = message || '';
    box.hidden = !message;
  }

  function updatePPIResult() {
    const ppi = measuredPPI();
    el('ppi-result').textContent = ppi > 0
      ? 'ppi ' + round1(ppi) + (ppi >= 20 && ppi <= 1000 ? '.' : ', outside 20–1000.')
      : 'Enter the measurement of the panel.';
  }

  function openPPI() {
    if (state.readOnly) return;
    el('ppi-measure').value = 'diagonal';
    el('ppi-value').value = '';
    showDialogError('ppi-error', '');
    updatePPIResult();
    el('ppi-dialog').showModal();
    el('ppi-value').focus();
  }

  // applyPPI takes the calculated value into the form. It stays a form value
  // until Save writes the file; Cancel and Escape leave it untouched.
  function applyPPI(event) {
    event.preventDefault();
    if (state.readOnly) return;
    const ppi = measuredPPI();
    if (!(ppi > 0)) {
      showDialogError('ppi-error', 'Enter the measurement of the panel.');
      return;
    }
    if (ppi < 20 || ppi > 1000) {
      showDialogError('ppi-error', 'That is ' + round1(ppi) + ' ppi, outside 20–1000. Check the panel size.');
      return;
    }
    showDialogError('ppi-error', '');
    state.display.ppi = round1(ppi);
    el('ppi').value = state.display.ppi;
    updatePPI();
    changed();
    setStatus('ppi ' + state.display.ppi + ' from the panel size', '');
    el('ppi-dialog').close();
  }

  // ---- text scale dialog ----
  //
  // The dialog names the current ppi, the ppi / 72 suggestion, the base text
  // and the status bar at the entered percentage. Apply writes text_scale.

  function updateTextScaleFacts() {
    const ppi = Number(state.display.ppi);
    const pct = Number(el('text-scale-value').value);
    const scale = pct > 0 ? pct / 100 : 0;
    const suggestion = suggestedScale();
    const parts = [
      ppi >= 20 && ppi <= 1000 ? 'ppi ' + round1(ppi) : 'ppi not set',
      'suggested ' + (suggestion > 0 ? Math.round(suggestion * 100) + ' %' : '—'),
    ];
    if (scale > 0) {
      parts.push('base text ' + round1(16 * scale) + ' px');
      const bar = Number(state.display.status_bar && state.display.status_bar.height) || 24;
      parts.push('status bar ' + Math.round(bar * scale) + ' px');
    }
    el('text-scale-facts').textContent = parts.join(' · ');
  }

  function openTextScale() {
    if (state.readOnly) return;
    const suggestion = suggestedScale();
    const pct = suggestion > 0 ? Math.round(suggestion * 100) : Math.round(textScaleOf() * 100);
    el('text-scale-value').value = Math.max(minTextScale * 100, Math.min(maxTextScale * 100, pct));
    showDialogError('text-scale-error', '');
    updateTextScaleFacts();
    el('text-scale-dialog').showModal();
    el('text-scale-value').focus();
    el('text-scale-value').select();
  }

  function applyTextScale(event) {
    event.preventDefault();
    if (state.readOnly) return;
    const pct = Number(el('text-scale-value').value);
    if (!(pct >= minTextScale * 100 && pct <= maxTextScale * 100)) {
      showDialogError('text-scale-error', 'text_scale must be between ' + minTextScale * 100 + ' and ' + maxTextScale * 100 + ' %.');
      return;
    }
    showDialogError('text-scale-error', '');
    state.display.text_scale = pct / 100;
    el('text-scale').value = pct;
    updateTextScale(false);
    changed();
    el('text-scale-dialog').close();
  }

  // serialize builds the body of PUT /api/displays: only what is set, so the
  // file stays close to what the operator wrote.
  function serialize() {
    const d = state.display;
    const out = {
      kind: d.kind,
      size: [Number(d.size[0]) || 0, Number(d.size[1]) || 0],
    };
    if (d.kind === 'text') {
      out.charset = d.charset || 'utf8';
    } else {
      if (d.gray_levels) out.gray_levels = Number(d.gray_levels);
      if (d.ppi) out.ppi = Number(d.ppi);
      out.text_scale = textScaleOf();
      out.row_density = Number(d.row_density) || 4;
      out.column_density = Number(d.column_density) || 6;
      if (d.rotation) out.rotation = Number(d.rotation);
      if (d.grid && d.grid[0] > 0 && d.grid[1] > 0) out.grid = [Number(d.grid[0]), Number(d.grid[1])];
      out.status_bar = statusBarOut(d.status_bar || { height: 24, clock: 'time' });
    }
    if (d.min_refresh) out.min_refresh = d.min_refresh;
    if (d.power) out.power = d.power;
    return out;
  }

  // normalize keeps the model in the shape serialize expects.
  function normalize(doc) {
    const d = Object.assign(empty('image'), doc || {});
    d.kind = d.kind === 'text' ? 'text' : 'image';
    d.size = d.size && d.size.length === 2 ? d.size : [0, 0];
    d.gray_levels = d.gray_levels === 4 || d.gray_levels === 16 ? d.gray_levels : 1;
    d.ppi = Number(d.ppi) || 0;
    d.text_scale = d.kind === 'text' ? 0 : Number(d.text_scale) || 1;
    d.row_density = d.kind === 'text' ? 0 : Number(d.row_density) || 4;
    d.column_density = d.kind === 'text' ? 0 : Number(d.column_density) || 6;
    d.charset = d.charset || '';
    d.min_refresh = d.min_refresh || '';
    d.power = d.power || '';
    d.rotation = Number(d.rotation) || 0;
    d.grid = Array.isArray(d.grid) && d.grid.length === 2 && d.grid[0] > 0 && d.grid[1] > 0
      ? [Number(d.grid[0]) || 0, Number(d.grid[1]) || 0] : [0, 0];
    const h = d.status_bar && typeof d.status_bar === 'object' ? d.status_bar : {};
    d.status_bar = d.kind === 'text' ? null : {
      height: Math.max(1, Math.min(144, Math.round(Number(h.height)) || 24)),
      page_indicator: h.page_indicator !== false,
      temperature: !!h.temperature,
      humidity: !!h.humidity,
      clock: ['time', 'date', 'datetime', 'none'].includes(h.clock) ? h.clock : 'time',
      battery: !!h.battery,
    };
    return d;
  }

  // ---- status bar ----
  //
  // Every image display type has a status bar (ADR 0168). The title and its page
  // indicator sit on the left; temperature, humidity, clock and battery follow
  // right-aligned. The editor only switches the parts on and off. The device picks above or below.

  function statusBarOut(h) {
    return {
      height: h.height,
      page_indicator: h.page_indicator !== false,
      temperature: !!h.temperature,
      humidity: !!h.humidity,
      clock: h.clock || 'time',
      battery: !!h.battery,
    };
  }

  function renderStatusBar() {
    const h = state.display.status_bar;
    const text = state.display.kind === 'text';
    const off = state.readOnly || text || !h;
    el('status-bar-height').value = h ? h.height : '';
    for (const id of ['status-bar-height', 'status-bar-page-indicator', 'status-bar-temperature', 'status-bar-humidity', 'status-bar-clock', 'status-bar-battery']) {
      el(id).disabled = off;
    }
    el('status-bar-page-indicator').checked = !!h && h.page_indicator !== false;
    el('status-bar-temperature').checked = !!(h && h.temperature);
    el('status-bar-humidity').checked = !!(h && h.humidity);
    el('status-bar-battery').checked = !!(h && h.battery);
    el('status-bar-clock').value = h ? (h.clock || 'time') : 'time';
    el('status-bar-hint').textContent = text
      ? ''
      : 'A page hides the bar with status_bar: false. The preview uses the saved size, text scale and gray levels.';
    schedulePreview();
  }

  function onStatusBar() {
    el('status-bar-height').addEventListener('change', () => {
      if (state.readOnly || !state.display.status_bar) return;
      state.display.status_bar.height = Math.max(1, Math.min(144, Math.round(Number(el('status-bar-height').value) || 24)));
      el('status-bar-height').value = state.display.status_bar.height;
      changed();
    });
    for (const [id, key] of [
      ['status-bar-page-indicator', 'page_indicator'],
      ['status-bar-temperature', 'temperature'],
      ['status-bar-humidity', 'humidity'],
      ['status-bar-battery', 'battery'],
    ]) {
      el(id).addEventListener('change', () => {
        if (state.readOnly || !state.display.status_bar) return;
        state.display.status_bar[key] = el(id).checked;
        changed();
      });
    }
    el('status-bar-clock').addEventListener('change', () => {
      if (state.readOnly || !state.display.status_bar) return;
      state.display.status_bar.clock = el('status-bar-clock').value || 'time';
      changed();
    });
  }

  // schedulePreview debounces the render while the operator types; the fetch
  // renders the draft on the server, so the preview matches the device path.
  function schedulePreview() {
    clearTimeout(state.previewTimer);
    state.previewTimer = setTimeout(renderPreview, 300);
  }

  async function renderPreview() {
    const img = el('status-bar-preview-img');
    const note = el('status-bar-preview-note');
    if (!img || !note) return;
    const h = state.display.status_bar;
    const show = (text) => {
      img.hidden = true;
      note.hidden = false;
      note.textContent = text;
    };
    if (state.display.kind === 'text' || !h) {
      show('No status bar.');
      return;
    }
    if (state.isNew) {
      show('Save the display type once to see its status bar.');
      return;
    }
    const seq = ++state.previewSeq;
    let res;
    try {
      res = await fetch('/api/displays/' + encodeURIComponent(state.name) + '/status-bar-preview', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ status_bar: statusBarOut(h), text_scale: textScaleOf() }),
      });
    } catch (e) {
      if (seq === state.previewSeq) show('preview failed: ' + e);
      return;
    }
    if (seq !== state.previewSeq) return;
    if (!res.ok) {
      const body = await res.text();
      let message = body.trim();
      try {
        message = JSON.parse(body).error || message;
      } catch (e) {
        // the text is the message
      }
      show(message || 'preview failed (' + res.status + ')');
      return;
    }
    const blob = await res.blob();
    if (seq !== state.previewSeq) return;
    if (state.previewURL) URL.revokeObjectURL(state.previewURL);
    state.previewURL = URL.createObjectURL(blob);
    img.src = state.previewURL;
    img.hidden = false;
    note.hidden = true;
  }

  // ---- load and save ----

  async function load() {
    setStatus('');
    let res;
    try {
      res = await fetch('/api/displays/' + encodeURIComponent(state.name), { cache: 'no-store' });
    } catch (e) {
      setStatus('reading the display type failed: ' + e, 'error');
      return;
    }
    if (res.status === 404 && state.isNew) {
      state.display = empty('image');
      state.hash = '';
      state.dirty = false;
      state.readOnly = false;
      show();
      return;
    }
    if (!res.ok) {
      setStatus(res.status === 404 ? 'the display type is gone' : 'reading the display type failed (' + res.status + ')', 'error');
      state.readOnly = true;
      show();
      return;
    }
    const doc = await res.json();
    state.hash = doc.hash || '';
    state.dirty = false;
    state.isNew = false;
    if (doc.error) {
      state.display = empty('image');
      state.readOnly = true;
      setStatus('this file does not read as a display type: ' + doc.error, 'error');
    } else {
      state.display = normalize(doc.display);
      state.readOnly = false;
    }
    show();
  }

  async function save() {
    if (state.readOnly) return;
    const bad = check();
    if (bad) {
      setStatus(bad, 'error');
      return;
    }
    const revision = state.revision;
    setStatus('saving…', '');
    let res;
    try {
      res = await fetch('/api/displays/' + encodeURIComponent(state.name), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ hash: state.hash, display: serialize() }),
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
    if (changedSince) {
      // The operator kept editing while the request ran: keep the newer draft
      // and the dirty state, but take the hash of the saved file.
      state.dirty = true;
      updateWhere();
      el('delete').hidden = state.isNew;
      el('rename').hidden = state.isNew || !state.rename;
      setStatus('saved ' + new Date().toLocaleTimeString() + '; newer edits are not saved yet', '');
      return;
    }
    state.dirty = false;
    if (doc.display) state.display = normalize(doc.display);
    setStatus('saved ' + new Date().toLocaleTimeString(), 'ok');
    show();
  }

  // rename moves only the display type file; the page variants and devices that
  // use the name keep it, and the confirmation names them (ADR 0079).
  async function rename() {
    if (state.isNew || !state.rename) return;
    if (state.dirty && !(await pbAsk.confirm({
      title: 'Discard unsaved changes?',
      text: 'The file keeps what is on disk.',
      ok: 'Discard',
    }))) return;
    const name = await pbAsk.text({
      title: 'Rename display type',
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
    location.href = '/ui/display-types/' + encodeURIComponent(name);
  }

  // remove deletes the file after naming the pages and devices that reference
  // the type; the server refuses one that changed since it was read (ADR 0073).
  async function remove() {
    if (state.isNew) return;
    const refs = [];
    if (state.pages.length) refs.push('page variants: ' + state.pages.join(', '));
    if (state.devices.length) refs.push('devices: ' + state.devices.join(', '));
    const text = (refs.length ? 'Also uses it → ' + refs.join('; ') + '.' : 'No page variant or device uses this display type.') +
      (state.dirty ? '\n\nUnsaved changes are discarded.' : '') +
      '\n\nA copy stays under state/history/.';
    if (!(await pbAsk.confirm({ title: 'Delete displays/' + state.name + '.yaml?', text: text, ok: 'Delete', danger: true }))) return;
    setStatus('deleting…', '');
    let res;
    try {
      res = await fetch('/api/displays/' + encodeURIComponent(state.name) + '?hash=' + encodeURIComponent(state.hash), { method: 'DELETE' });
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
    location.href = '/ui/display-types';
  }

  // check catches what the API would reject anyway, so the operator sees it
  // without a round trip.
  function check() {
    const d = state.display;
    const w = Number(d.size[0]);
    const h = Number(d.size[1]);
    if (!(w > 0 && h > 0)) return 'the size needs positive numbers';
    if (d.kind === 'text') {
      if (w > 80 || h > 24) return 'a text display is at most 80 × 24 characters';
    } else {
      if (w > 4096 || h > 4096) return 'the size is too large';
      const ppi = Number(d.ppi);
      if (!(ppi >= 20 && ppi <= 1000)) return 'an image display needs a pixel density between 20 and 1000 ppi';
      const scale = Number(d.text_scale) || 1;
      if (scale > maxTextScale) {
        return 'text_scale ' + round2(scale) + ' is above ' + maxTextScale;
      }
      if (scale < minTextScale) {
        return 'text_scale ' + round2(scale) + ' is below ' + minTextScale;
      }
      const rows = Number(d.row_density) || 4;
      if (rows < minRowDensity || rows > maxRowDensity) {
        return 'row_density ' + round2(rows) + ' is outside ' + minRowDensity + '–' + maxRowDensity;
      }
      const columns = Number(d.column_density) || 6;
      if (columns < minColumnDensity || columns > maxColumnDensity) {
        return 'column_density ' + round2(columns) + ' is outside ' + minColumnDensity + '–' + maxColumnDensity;
      }
      if (d.grid && d.grid[0] > 0 && (d.grid[0] > 80 || d.grid[1] > 80)) {
        return 'the grid is at most 80 × 80 cells';
      }
    }
    if (d.min_refresh && !/^\d+(\.\d+)?(ns|us|µs|ms|s|m|h)(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))*$/.test(d.min_refresh)) {
      return 'min_refresh is written like 60s or 1m' + (d.min_refresh ? ' (got ' + d.min_refresh + ')' : '');
    }
    return '';
  }

  // ---- wiring ----

  function onSize() {
    const set = () => {
      if (state.readOnly) return;
      state.display.size = [Number(el('width').value) || 0, Number(el('height').value) || 0];
      updatePPI();
      updateGrid();
      changed();
    };
    el('width').addEventListener('input', set);
    el('height').addEventListener('input', set);
  }

  function onPPI() {
    el('ppi').addEventListener('input', () => {
      if (state.readOnly) return;
      state.display.ppi = Number(el('ppi').value) || 0;
      updatePPI();
      changed();
    });
  }

  // onCalculators wires both dialogs: the result follows the input, Enter or
  // Apply takes the value over, Cancel and Escape leave the form untouched.
  function onCalculators() {
    el('ppi-calculator').addEventListener('click', openPPI);
    el('ppi-measure').addEventListener('change', updatePPIResult);
    el('ppi-value').addEventListener('input', updatePPIResult);
    el('ppi-form').addEventListener('submit', applyPPI);
    el('text-scale-calculator').addEventListener('click', openTextScale);
    el('text-scale-value').addEventListener('input', updateTextScaleFacts);
    el('text-scale-form').addEventListener('submit', applyTextScale);
    for (const d of document.querySelectorAll('dialog')) {
      for (const b of d.querySelectorAll('button[data-close]')) {
        b.addEventListener('click', () => d.close());
      }
      // A click beside the form closes the dialog.
      d.addEventListener('click', (e) => {
        if (e.target === d) d.close();
      });
      d.addEventListener('close', () => {
        const box = d.querySelector('.error');
        if (box) {
          box.textContent = '';
          box.hidden = true;
        }
      });
    }
  }

  el('save').addEventListener('click', save);
  el('delete').addEventListener('click', remove);
  el('rename').addEventListener('click', rename);
  el('reload').addEventListener('click', () => location.reload());
  el('kind').addEventListener('change', () => {
    if (state.readOnly) return;
    const d = state.display;
    d.kind = el('kind').value === 'text' ? 'text' : 'image';
    // A size that cannot work for the new kind starts from that kind's default
    // instead of leaving an invalid form behind.
    if (d.kind === 'text' && (d.size[0] > 80 || d.size[1] > 24)) {
      d.size = [20, 4];
      if (!d.charset) d.charset = 'utf8';
    } else if (d.kind === 'image' && (d.size[0] < 20 || d.size[1] < 20)) {
      d.size = [800, 480];
      if (!(d.ppi >= 20)) d.ppi = 125;
    }
    show();
    changed();
  });
  el('gray').addEventListener('change', () => {
    if (state.readOnly) return;
    state.display.gray_levels = Number(el('gray').value) || 1;
    changed();
  });
  el('charset').addEventListener('change', () => {
    if (state.readOnly) return;
    state.display.charset = el('charset').value;
    changed();
  });
  el('min_refresh').addEventListener('change', () => {
    if (state.readOnly) return;
    state.display.min_refresh = el('min_refresh').value;
    changed();
  });
  el('power').addEventListener('change', () => {
    if (state.readOnly) return;
    state.display.power = el('power').value;
    changed();
  });
  el('rotation').addEventListener('change', () => {
    if (state.readOnly) return;
    state.display.rotation = Number(el('rotation').value) || 0;
    changed();
  });
  // onGrid keeps the optional grid: both fields empty means the default 6 × 8.
  function onGrid() {
    const set = () => {
      if (state.readOnly) return;
      const cols = Number(el('grid-cols').value) || 0;
      const rows = Number(el('grid-rows').value) || 0;
      state.display.grid = cols > 0 && rows > 0 ? [cols, rows] : [0, 0];
      updateGrid();
      changed();
    };
    el('grid-cols').addEventListener('input', set);
    el('grid-rows').addEventListener('input', set);
    el('use-grid').addEventListener('click', () => {
      if (state.readOnly) return;
      const s = suggestedGrid(Number(state.display.size[0]), Number(state.display.size[1]));
      if (!s) return;
      state.display.grid = [s.cols, s.rows];
      el('grid-cols').value = s.cols;
      el('grid-rows').value = s.rows;
      updateGrid();
      changed();
    });
  }
  onSize();
  onPPI();
  onCalculators();
  onTextScale();
  onDensity();
  onGrid();
  onStatusBar();
  window.addEventListener('beforeunload', (e) => {
    if (!state.dirty) return;
    e.preventDefault();
    e.returnValue = '';
  });

  buildSelects();
  load();
})();
