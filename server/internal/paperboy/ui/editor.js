// Page editor for Paperboy (ADR 0068). Vanilla JavaScript, no build step: the
// page model and the plugin schema come from the page API (ADR 0066), edits
// stay in the browser until Save writes the file with the hash it was read
// with.
(() => {
  'use strict';

  const el = (id) => document.getElementById(id);
  const start = JSON.parse(el('editor-data').textContent);

  // pageHref builds the route of one page file (ADR 0152): the name sits in the
  // path, the rest stays in the query.
  function pageHref(name, params) {
    const rest = params ? params.toString() : '';
    return '/ui/pages/' + encodeURIComponent(name) + (rest ? '?' + rest : '');
  }

  const state = {
    name: start.name,
    title: start.name, // page title, shared by the base layout and its variants (ADR 0264)
    display: start.display, // preview display type
    kind: start.kind, // image or text: the kind of the open file
    width: start.width, // characters of a text display, pixels of an image display
    height: start.height,
    textScale: start.text_scale || 1, // base text and status bar follow it (ADR 0208)
    size: Array.isArray(start.size) && start.size.length === 2 ? start.size.slice() : null, // widget preview size in pixels
    pageHash: start.page_hash || '', // hash of the saved page file
    pageExists: !!start.page_exists, // the saved page file exists
    displays: start.displays || [], // configured display types (ADR 0110)
    widgetsPage: !!start.widgets_page, // the widgets page: one widget, no page
    usedBy: start.usedBy || [], // plans that name the page, for the delete warning
    rename: start.rename || null, // endpoint and confirmation for a rename (ADR 0079)
    copy: start.copy || null, // endpoint of a page copy (ADR 0185)
    hash: '',
    base: null, // base layout, cells and page settings (ADR 0264)
    variants: {}, // display type -> variant layout, cells and settings (ADR 0264)
    template: null, // active draft: base or the variant of the preview display type
    statusBar: null, // the preview display type's bar; the preview draws it (ADR 0168)
    readOnly: false,
    selected: -1, // text page: selected box; image pages use selectedPath
    selectedPath: null, // image page: path of the selected leaf or split ([] is the root)
    drag: null, // text page: {kind, i, axis, grab, at, span, start, moved} while a box moves or resizes
    leafDrag: null, // image page: {path, start, target, moved} while a leaf is dragged to swap
    dividerDrag: null, // image page: {path, rect, start, moved} while a split line is dragged
    dropTarget: null, // image page: {path, zone} under a palette drag
    undoStack: [], // image page: snapshots of the layout tree
    redoStack: [],
    placing: null, // {plugin, widget} or {plugin, name, value: true} waiting for a cell
    placingTarget: null, // image page: small cell path whose action bar is open
    filter: '', // text of the palette filter
    collapsed: new Set(), // plugins whose values the palette hides
    collapsedSections: new Set(), // shortcut groups the palette folds (Pinned)
    openPlugin: '', // the one plugin group the widget palette shows (ADR 0152)
    openResolved: false, // the palette picked its group after the plugins answered
    plugins: [],
    dirty: false,
    revision: 0, // counts edits so a pending save does not replace newer ones
    previewURL: '',
    previewTimer: 0,
    signedOut: false, // the UI password changed: stop previews until the page reloads (ADR 0096)
    previewKind: '', // '' none, 'image' or 'text'
    previewLines: [], // the text lines of a text display, one char per cell
  };

  state.statusBar = start.status_bar || null;

  // Keep the size limits in step with the container queries of editor-page.html.
  const MIN_CELL_WIDTH = 96;
  const MIN_CELL_HEIGHT = 88;
  const PLACING_ACTIONS = [
    ['left', 'Insert left', 'insert-left'],
    ['right', 'Insert right', 'insert-right'],
    ['top', 'Insert above', 'insert-top'],
    ['bottom', 'Insert below', 'insert-bottom'],
    ['center', 'Replace widget', 'replace'],
  ];

  let suppressPaletteClick = false; // a finished palette drag must not toggle placing

  const text = () => state.kind === 'text';
  // A text page is a layout of rows of values (ADR 0111). The palette offers
  // the declared values, and the inspector edits rows and cells.
  const rowsPage = () => !state.widgetsPage && text();
  const textCellsValid = () => {
    const t = state.template;
    if (!t || !Array.isArray(t.cells) || t.cells.length === 0) return false;
    for (const c of t.cells) {
      const at = c.at, span = c.span;
      if (!Array.isArray(at) || !Array.isArray(span)) return false;
      if (at[0] < 0 || at[1] < 0 || span[0] < 1 || span[1] < 1 ||
        at[0] + span[0] > state.width || at[1] + span[1] > state.height) return false;
      if ((c.text || '') === (c.value || '')) return false;
    }
    for (let i = 0; i < t.cells.length; i++) {
      const a = t.cells[i];
      for (let j = i + 1; j < t.cells.length; j++) {
        const b = t.cells[j];
        if (a.at[0] < b.at[0] + b.span[0] && b.at[0] < a.at[0] + a.span[0] &&
          a.at[1] < b.at[1] + b.span[1] && b.at[1] < a.at[1] + a.span[1]) return false;
      }
    }
    return true;
  };
  const targetPath = () => 'config/pages/' + state.name + '.yaml';

  // ---- status and where ----

  function setStatus(message, kind) {
    const s = el('status');
    s.textContent = message || '';
    s.className = 'status' + (kind ? ' ' + kind : '');
  }

  // updateWhere names what the widgets page shows; the page editor keeps its
  // bar to the name and the actions (ADR 0093).
  function updateWhere() {
    if (!state.widgetsPage) return;
    const leaf = state.template && state.template.layout;
    const size = previewSize();
    el('preview-where').textContent = [
      leaf && leaf.widget ? leaf.widget + ' · ' + size[0] + '×' + size[1] + ' px' : 'no widget yet',
      state.display + ' display',
    ].join(' · ');
    renderPreviewSizeInputs();
  }

  // previewSize is the pixel size of the Playground preview: the chosen size,
  // else the full display canvas.
  function previewSize() {
    if (state.size && state.size[0] > 0 && state.size[1] > 0) return state.size.slice();
    return [Math.max(1, state.width), Math.max(1, state.height)];
  }

  // renderPreviewSizeInputs keeps the Playground size fields in step with the
  // selected display type and the current preview canvas (issue #938).
  function renderPreviewSizeInputs() {
    if (!state.widgetsPage) return;
    const w = el('preview-width'), h = el('preview-height');
    if (!w || !h) return;
    const size = previewSize();
    w.max = String(Math.max(1, state.width));
    h.max = String(Math.max(1, state.height));
    w.value = String(size[0]);
    h.value = String(size[1]);
  }

  function updateSave() {
    const content = rowsPage() ? textCellsValid() : !!state.template && !!state.template.layout;
    const hasCell = !!state.template && !state.readOnly && content;
    const save = el('save');
    if (save) save.disabled = !hasCell;
    const del = el('delete');
    if (del) del.hidden = state.widgetsPage || !state.hash;
    const rename = el('rename');
    if (rename) rename.hidden = state.widgetsPage || !state.rename;
    // Copy page… writes the saved page file under a new name; a new page and a
    // broken file have none (ADR 0185).
    const copyButton = el('copy');
    if (copyButton) copyButton.hidden = state.widgetsPage || !state.copy || state.readOnly;
  }

  // Rebuilding the board and the preview after a change, without touching the
  // inputs the operator is typing in: `origin` names the panel the edit came
  // from, and that panel keeps its elements (and so its focus and caret).
  function changed(origin) {
    if (!state.widgetsPage) {
      state.dirty = true;
      state.revision++;
      setStatus('unsaved changes', '');
      updateWhere();
    } else {
      updateURL();
      updateWhere();
    }
    updateSave();
    updateVariantToggle();
    updateUndoButtons();
    renderBoard();
    // An edit in a card keeps its elements, and so its focus.
    if (origin !== 'inspector') renderWidgetInspector();
    else refreshWidgetSizes();
    if (origin !== 'layout') renderLayoutCard();
    else updateTreeSizing();
    schedulePreview();
  }

  // ---- model ----

  // blankTarget is the starting layout or cells of a new page or variant.
  function blankTarget() {
    if (rowsPage()) {
      return {
        style: {},
        overflow: 'strip',
        cells: [{ at: [0, 0], span: [Math.max(1, state.width), 1], text: 'Text' }],
      };
    }
    return { style: {}, layout: { widget: 'paperboy/blank', args: {} } };
  }

  // normalizeTarget keeps one layout, base or variant, in the shape serialize
  // writes back: two-element coordinates, args and styles present. Text pages
  // use cells; image pages use the split tree of ADR 0261, 0262. Title and kind
  // belong to the page (ADR 0264).
  function normalizeTarget(t) {
    const src = plainObject(t) ? t : {};
    if (rowsPage()) {
      const out = {
        style: plainObject(src.style) ? src.style : {},
        overflow: src.overflow || 'strip',
        cells: (Array.isArray(src.cells) ? src.cells : []).map((c) => {
          const at = Array.isArray(c.at) && c.at.length === 2 ? [Math.round(Number(c.at[0])) || 0, Math.round(Number(c.at[1])) || 0] : [0, 0];
          const span = Array.isArray(c.span) && c.span.length === 2 ? [Math.max(1, Math.round(Number(c.span[0])) || 1), Math.max(1, Math.round(Number(c.span[1])) || 1)] : [1, 1];
          return {
            at,
            span,
            text: c.text || '',
            value: c.value || '',
            label: c.label || '',
            labels: c.labels && typeof c.labels === 'object' ? c.labels : {},
            unit: c.unit || '',
            scale: typeof c.scale === 'string' ? c.scale : '',
            flow: c.flow === 'arrow' || (c.flow && typeof c.flow === 'object' && c.flow.out && c.flow.in) ? c.flow : null,
            align: c.align === 'right' || c.align === 'decimal' ? c.align : 'left',
            overflow: c.overflow === 'wrap' || c.overflow === 'scroll' ? c.overflow : '',
            args: c.args || {},
          };
        }),
      };
      return out;
    }
    const out = { style: plainObject(src.style) ? src.style : {} };
    if (src.status_bar === false) out.status_bar = false;
    out.layout = normalizeLayout(src.layout || { widget: 'paperboy/blank', args: {} });
    return out;
  }

  // applyPageTemplate loads a full page model: shared title, base layout and
  // variants, then points state.template at the active display type's layout.
  function applyPageTemplate(t) {
    const src = plainObject(t) ? t : {};
    state.title = typeof src.title === 'string' ? src.title : state.name;
    state.base = normalizeTarget(src);
    const variants = {};
    if (plainObject(src.variants)) {
      for (const [display, value] of Object.entries(src.variants)) {
        if (!plainObject(value)) continue;
        variants[display] = normalizeTarget(value);
      }
    }
    state.variants = variants;
    state.template = state.variants[state.display] || state.base;
  }

  function hasVariant(display) {
    return !!(state.variants && Object.prototype.hasOwnProperty.call(state.variants, display));
  }

  // baseTypes counts the configured display types of this page's kind that
  // still use the base layout. At least one must stay on the base (ADR 0264).
  function baseTypeCount() {
    return (state.displays || []).filter((d) => d.kind === state.kind && !hasVariant(d.name)).length;
  }

  function updateVariantToggle() {
    const b = el('variant-toggle');
    if (!b) return;
    if (state.widgetsPage || !state.template || state.readOnly) {
      b.hidden = true;
      return;
    }
    b.hidden = false;
    const active = hasVariant(state.display);
    b.setAttribute('aria-pressed', active ? 'true' : 'false');
    if (active) {
      b.disabled = false;
      b.title = 'Remove variant for ' + state.display;
      b.setAttribute('aria-label', b.title);
    } else {
      const can = baseTypeCount() > 1;
      b.disabled = !can;
      b.title = can ? 'Create variant for ' + state.display : 'At least one display type must use the base layout';
      b.setAttribute('aria-label', b.title);
    }
  }

  function createVariant() {
    if (!state.template || hasVariant(state.display) || baseTypeCount() <= 1) return;
    if (!rowsPage()) pushUndo();
    state.variants[state.display] = normalizeTarget(JSON.parse(JSON.stringify(state.template)));
    state.template = state.variants[state.display];
    if (rowsPage()) selectFirstCell(); else state.selectedPath = firstLeaf();
    changed();
    renderAll();
  }

  // sameData compares JSON-like values with object keys in any order.
  function sameData(a, b) {
    if (a === b) return true;
    if (typeof a !== typeof b || a === null || b === null) return false;
    if (Array.isArray(a) || Array.isArray(b)) {
      if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
      return a.every((value, i) => sameData(value, b[i]));
    }
    if (typeof a === 'object') {
      const keys = Object.keys(a);
      if (keys.length !== Object.keys(b).length) return false;
      return keys.every((key) => Object.prototype.hasOwnProperty.call(b, key) && sameData(a[key], b[key]));
    }
    return false;
  }

  // variantDiffersFromBase reports whether removing the current variant would
  // lose anything beyond the base layout.
  function variantDiffersFromBase() {
    if (!hasVariant(state.display)) return false;
    return !sameData(serializeTarget(state.variants[state.display]), serializeTarget(state.base));
  }

  function removeVariant() {
    if (!hasVariant(state.display)) return;
    if (!rowsPage()) pushUndo();
    delete state.variants[state.display];
    state.template = state.base;
    if (rowsPage()) selectFirstCell(); else state.selectedPath = firstLeaf();
    changed();
    renderAll();
  }

  // normalizeLayout keeps one node of the n-ary split tree in editor shape. A
  // leaf has widget, args, weight, size and aspect; a split has row or column,
  // weight, size, aspect and children (ADR 0261, 0262). Weight is stored in
  // hundredths; size is in base pixels; aspect is width / height.
  function weightValue(value) {
    const n = Math.round(Number(value) * 100);
    return Number.isFinite(n) && n >= 1 ? n : 100;
  }

  function weightText(value) {
    const n = Math.max(1, Math.round(Number(value) || 100));
    if (n % 100 === 0) return String(n / 100);
    return (n / 100).toFixed(2).replace(/0$/, '');
  }

  function positiveNumber(value, max) {
    if (value === null || value === undefined || value === '') return null;
    const n = Number(value);
    return Number.isFinite(n) && n > 0 && n <= max ? n : null;
  }

  function isFixedNode(node) {
    return !!node && (typeof node.size === 'number' || typeof node.aspect === 'number');
  }

  function normalizeLayout(n) {
    const weight = weightValue(n && n.weight !== undefined ? n.weight : 1);
    const size = positiveNumber(n && n.size, 1000000);
    const aspect = size === null ? positiveNumber(n && n.aspect, 1000) : null;
    if (!n || typeof n !== 'object') return { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null };
    if (typeof n.widget === 'string' && n.widget) {
      return { widget: n.widget, args: plainObject(n.args) ? n.args : {}, weight, size, aspect };
    }
    if (n.split === 'row' || n.split === 'column') {
      let children = Array.isArray(n.children) ? n.children.map(normalizeLayout) : [];
      if (!children.length) children = [
        { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null },
        { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null },
      ];
      if (children.length === 1) children.push({ widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null });
      return { split: n.split, weight, size, aspect, children };
    }
    return { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null };
  }

  function effectiveWeight(node) {
    const n = Math.round(Number(node && node.weight));
    return Number.isFinite(n) && n >= 1 ? n : 100;
  }

  function textScale() {
    const scale = Number(state.textScale);
    return Number.isFinite(scale) && scale > 0 ? scale : 1;
  }

  function numberText(value, places) {
    const n = Number(value);
    if (!Number.isFinite(n)) return '';
    return String(Number(n.toFixed(places === undefined ? 2 : places)));
  }

  function plainObject(value) {
    return !!value && typeof value === 'object' && !Array.isArray(value);
  }

  // statusBarPixels is the status bar height on the preview: its base height
  // times the display's text scale, never taller than the page itself
  // (ADR 0168, 0208).
  function statusBarPixels() {
    const h = state.statusBar;
    if (!h || (state.template && state.template.status_bar === false)) return 0;
    return Math.max(1, Math.min(state.height - 1, Math.round(h.height * state.textScale)));
  }

  function num(value) {
    if (value === '' || value === null || value === undefined) return null;
    const n = Number(value);
    return Number.isFinite(n) ? n : null;
  }

  function styleOut(style) {
    return style && style.divider === true ? { divider: true } : {};
  }

  // serializeLayout writes one node of the split tree without editor fields.
  function serializeLayout(n, isRoot) {
    if (n && typeof n.widget === 'string' && n.widget) {
      const leaf = { widget: n.widget };
      if (!isRoot) {
        if (typeof n.size === 'number') leaf.size = n.size;
        else if (typeof n.aspect === 'number') leaf.aspect = n.aspect;
        else if (effectiveWeight(n) !== 100) leaf.weight = Number(weightText(n.weight));
      }
      if (n.args && Object.keys(n.args).length) leaf.args = n.args;
      return leaf;
    }
    const split = { split: n && n.split === 'column' ? 'column' : 'row' };
    if (!isRoot && n) {
      if (typeof n.size === 'number') split.size = n.size;
      else if (typeof n.aspect === 'number') split.aspect = n.aspect;
      else if (effectiveWeight(n) !== 100) split.weight = Number(weightText(n.weight));
    }
    split.children = (n && Array.isArray(n.children) ? n.children : []).map((child) => serializeLayout(child, false));
    return split;
  }

  // serializeTarget writes the layout, cells and page settings of the base or
  // of one variant, without title and kind (ADR 0264).
  function serializeTarget(t) {
    const src = t || {};
    if (rowsPage()) {
      return {
        overflow: src.overflow || 'strip',
        style: styleOut(src.style || {}),
        cells: (src.cells || []).map((c) => {
          const cell = { at: [c.at[0], c.at[1]], span: [c.span[0], c.span[1]] };
          if (c.text) cell.text = c.text;
          else {
            cell.value = c.value;
            if (c.label) cell.label = c.label;
            if (c.labels && Object.keys(c.labels).length) cell.labels = c.labels;
            if (c.unit) cell.unit = c.unit;
            if (c.scale) cell.scale = c.scale;
            if (c.flow === 'arrow') cell.flow = 'arrow';
            else if (c.flow && c.flow.out && c.flow.in) cell.flow = { out: c.flow.out, in: c.flow.in };
          }
          if (c.align && c.align !== 'left') cell.align = c.align;
          if (c.overflow) cell.overflow = c.overflow;
          if (c.args && Object.keys(c.args).length) cell.args = c.args;
          return cell;
        }),
      };
    }
    const out = { style: styleOut(src.style || {}), layout: serializeLayout(src.layout, true) };
    if (src.status_bar === false) out.status_bar = false;
    return out;
  }

  // serialize builds the body of PUT /api/pages: only the fields the API
  // knows, with the defaults Page.Encode leaves out. The base always exists and
  // variants are keyed by display type (ADR 0264).
  function serialize() {
    const base = serializeTarget(state.base);
    const out = { title: state.title || '', kind: rowsPage() ? 'text' : 'image' };
    if (rowsPage()) {
      out.overflow = base.overflow;
      out.style = base.style;
      out.cells = base.cells;
    } else {
      out.style = base.style;
      if (base.status_bar === false) out.status_bar = false;
      out.layout = base.layout;
    }
    const variants = {};
    for (const display of Object.keys(state.variants || {}).sort()) {
      const v = serializeTarget(state.variants[display]);
      const entry = { style: v.style };
      if (v.status_bar === false) entry.status_bar = false;
      if (rowsPage()) {
        entry.overflow = v.overflow || 'strip';
        entry.cells = v.cells;
      } else {
        entry.layout = v.layout;
      }
      variants[display] = entry;
    }
    if (Object.keys(variants).length) out.variants = variants;
    return out;
  }

  // previewBody builds the body of POST /api/preview. The status bar comes from
  // the display type; the page editor only shows it.
  function previewBody() {
    return serialize();
  }

  function widgetInfo(plugin, widget) {
    const p = state.plugins.find((x) => x.name === plugin);
    if (!p || !p.description) return null;
    return (p.description.widgets || []).find((w) => w.widget === widget) || null;
  }

  // textValues flattens the value declarations of /api/plugins. A text cell
  // shows one of them; protocol 7 answers single values only (ADR 0111).
  function textValues() {
    const out = [];
    for (const p of state.plugins) {
      for (const v of (p.description && p.description.values) || []) {
        if (v.kind === 'list') continue;
        out.push({ plugin: p.name, name: v.name, title: v.title || v.name, type: v.type || '', unit: v.unit || '',
          precision: v.precision || 0, progression: v.progression || [], enum: v.enum || [],
          args: v.args || {} });
      }
    }
    return out;
  }

  function valueKey(v) { return v.plugin + '/' + v.name; }

  function valueInfo(key) {
    return textValues().find((v) => valueKey(v) === key) || null;
  }

  function firstValueKey() {
    const v = textValues()[0];
    return v ? valueKey(v) : '';
  }

  // defaultValueWidth leaves room for a sample of the value and its unit; a
  // progression offers several units (ADR 0122).
  function defaultValueWidth(info) {
    let sample = 'Text';
    let unit = '';
    if (info) {
      switch (info.type) {
        case 'number': {
          let best = '0';
          for (const step of [{ unit: info.unit, precision: info.precision || 0 }].concat(info.progression || [])) {
            const n = step.precision > 0 ? '0,' + '0'.repeat(step.precision) : '0';
            const text = step.unit ? n + ' ' + step.unit : n;
            if (text.length > best.length) best = text;
          }
          sample = best;
          break;
        }
        case 'duration': sample = '00min'; break;
        case 'timestamp': sample = '00:00'; break;
        case 'direction': sample = '^'; break;
        default: sample = (info.title || info.name || 'Text').slice(0, 4);
      }
      if (info.type !== 'number') unit = info.unit ? ' ' + info.unit : '';
    }
    return Math.max(5, Math.min(state.width, (sample + unit).length));
  }

  // startPaletteDrag drags a value or the literal Text entry onto the board.
  function startPaletteDrag(e, button, plugin, name, literal) {
    const startX = e.clientX;
    const startY = e.clientY;
    const pointerId = e.pointerId;
    const info = valueInfo(plugin + '/' + name);
    const width = literal ? 0 : defaultValueWidth(info);
    let active = false;
    let pos = null;
    let ghost = null;
    let finished = false;
    const move = (ev) => {
      const dx = ev.clientX - startX;
      const dy = ev.clientY - startY;
      if (!active && Math.abs(dx) + Math.abs(dy) < 4) return;
      if (!active) {
        active = true;
        state.placing = null;
        state.placingTarget = null;
        button.classList.add('dragging');
        ghost = document.createElement('div');
        ghost.className = 'palette-ghost';
        ghost.textContent = literal ? 'Text' : plugin + '/' + name;
        document.body.appendChild(ghost);
      }
      if (ev.cancelable) ev.preventDefault();
      ghost.style.left = (ev.clientX + 12) + 'px';
      ghost.style.top = (ev.clientY + 12) + 'px';
      pos = cellAtPointer(ev);
      if (pos) {
        const w = literal ? Math.min(10, state.width - pos.x) : width;
        showDropMarker(pos.x, pos.y, Math.max(1, w), 1, !fitsText(pos.x, pos.y, Math.max(1, w), 1, -1));
      } else {
        clearDropMarker();
      }
    };
    const finish = (ev, dropIt) => {
      if (finished) return;
      finished = true;
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', cancel);
      button.classList.remove('dragging');
      if (ghost) ghost.remove();
      clearDropMarker();
      if (button.hasPointerCapture && button.hasPointerCapture(pointerId)) {
        try { button.releasePointerCapture(pointerId); } catch (err) { /* already gone */ }
      }
      if (!active) return;
      suppressPaletteClick = true;
      setTimeout(() => { suppressPaletteClick = false; }, 0);
      if (dropIt) {
        const at = cellAtPointer(ev);
        if (at) {
          placeTextAt(at.x, at.y, plugin, name, literal);
          return;
        }
      }
    };
    const up = (ev) => finish(ev, true);
    const cancel = (ev) => finish(ev, false);
    try { button.setPointerCapture && button.setPointerCapture(pointerId); } catch (err) { /* no capture */ }
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', cancel);
  }

  // startWidgetDrag drags an image widget from the palette onto a cell. It
  // uses pointer events, so touch drives the same edge split as a mouse; a
  // touch drag starts on the thumbnail.
  function startWidgetDrag(e, button, plugin, widget, id) {
    if (e.button !== undefined && e.button !== 0) return;
    if (e.pointerType === 'touch' && !(e.target.closest && e.target.closest('.thumb'))) return;
    const startX = e.clientX;
    const startY = e.clientY;
    const pointerId = e.pointerId;
    let active = false;
    let ghost = null;
    let finished = false;
    const move = (ev) => {
      const dx = ev.clientX - startX;
      const dy = ev.clientY - startY;
      if (!active && Math.abs(dx) + Math.abs(dy) < 4) return;
      if (!active) {
        active = true;
        state.placing = null;
        state.placingTarget = null;
        button.classList.add('dragging');
        ghost = document.createElement('div');
        ghost.className = 'palette-ghost';
        ghost.textContent = id;
        document.body.appendChild(ghost);
      }
      if (ev.cancelable) ev.preventDefault();
      ghost.style.left = (ev.clientX + 12) + 'px';
      ghost.style.top = (ev.clientY + 12) + 'px';
      const drop = dropTargetOnBoard(ev);
      state.dropTarget = drop;
      if (drop) showImageDropMarker(drop);
      else clearDropMarker();
    };
    const finish = (ev, dropIt) => {
      if (finished) return;
      finished = true;
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', cancel);
      button.classList.remove('dragging');
      if (ghost) ghost.remove();
      const drop = dropIt ? dropTargetOnBoard(ev) : null;
      clearDropMarker();
      state.dropTarget = null;
      if (button.hasPointerCapture && button.hasPointerCapture(pointerId)) {
        try { button.releasePointerCapture(pointerId); } catch (err) { /* already gone */ }
      }
      if (!active) return;
      suppressPaletteClick = true;
      setTimeout(() => { suppressPaletteClick = false; }, 0);
      if (drop) insertWidgetAt(drop, plugin, widget);
      else {
        renderPalette();
        renderBoard();
      }
    };
    const up = (ev) => finish(ev, true);
    const cancel = (ev) => finish(ev, false);
    try { button.setPointerCapture && button.setPointerCapture(pointerId); } catch (err) { /* no capture */ }
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', cancel);
  }

  // pickTextValue and pickTextLiteral toggle click-then-place mode.
  function pickTextValue(plugin, name) {
    if (!state.template) return;
    const same = state.placing && state.placing.value && !state.placing.literal &&
      state.placing.plugin === plugin && state.placing.name === name;
    state.placing = same ? null : { plugin, name, value: true };
    if (state.placing) setCellsVisible(true);
    renderPalette();
    renderBoard();
  }

  function pickTextLiteral() {
    if (!state.template) return;
    state.placing = state.placing && state.placing.literal ? null : { literal: true, value: true };
    if (state.placing) setCellsVisible(true);
    renderPalette();
    renderBoard();
  }

  function fitsText(x, y, w, h, ignore) {
    if (x < 0 || y < 0 || w < 1 || h < 1 || x+w > state.width || y+h > state.height) return false;
    return !overlaps(x, y, w, h, ignore);
  }

  // placeTextAt puts a value or literal text box at the clicked slot.
  function placeTextAt(x, y, plugin, name, literal) {
    const t = state.template;
    if (!t) return;
    const info = valueInfo(plugin + '/' + name);
    let w = literal ? Math.min(10, state.width - x) : defaultValueWidth(info);
    w = Math.max(1, Math.min(w, state.width - x));
    if (!fitsText(x, y, w, 1, -1)) {
      if (fitsText(x, y, 1, 1, -1)) w = 1;
      else { setStatus('That area is taken; click a free slot.', 'error'); return; }
    }
    t.cells = t.cells || [];
    t.cells.push({
      at: [x, y], span: [w, 1],
      text: literal ? 'Text' : '', value: literal ? '' : plugin + '/' + name,
      label: '', labels: {}, unit: '', scale: '', flow: null, args: {},
      align: !literal && info && info.type === 'number' ? 'decimal' : 'left',
      overflow: '',
    });
    state.selected = t.cells.length - 1;
    state.placing = null;
    changed();
    renderPalette();
  }

  // cellAtPointer maps the pointer to a slot only while it is over the board;
  // a drop outside the board cancels.
  function cellAtPointer(e) {
    const grid = boardGrid();
    const t = state.template;
    if (!grid || !t) return null;
    const r = grid.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    if (e.clientX < r.left || e.clientX >= r.right || e.clientY < r.top || e.clientY >= r.bottom) return null;
    return cellAt(e);
  }

  function overlaps(x, y, w, h, skip) {
    return state.template.cells.some((c, i) => i !== skip &&
      x < c.at[0] + c.span[0] && c.at[0] < x + w &&
      y < c.at[1] + c.span[1] && c.at[1] < y + h);
  }

  // ---- layout tree and undo ----

  function cloneNode(value) {
    return JSON.parse(JSON.stringify(value));
  }

  // nodeAt follows child indices from the layout root.
  function nodeAt(path, root) {
    let node = root !== undefined ? root : (state.template && state.template.layout);
    if (!Array.isArray(path) || !node) return null;
    for (const step of path) {
      if (!node || !Array.isArray(node.children)) return null;
      node = node.children[step];
    }
    return node || null;
  }

  // replaceNodeAt writes one node at its path; the root replaces layout.
  function replaceNodeAt(path, replacement) {
    if (!state.template) return;
    if (!path || path.length === 0) {
      state.template.layout = replacement;
      return;
    }
    const parent = nodeAt(path.slice(0, -1));
    if (parent && Array.isArray(parent.children)) parent.children[path[path.length - 1]] = replacement;
  }

  function selectedNode() {
    return nodeAt(state.selectedPath);
  }

  function selectedLeafNode() {
    const n = selectedNode();
    return n && typeof n.widget === 'string' ? n : null;
  }

  function samePath(a, b) {
    return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((v, i) => v === b[i]);
  }

  // firstLeafPath finds the first widget leaf below a node, in drawing order.
  function firstLeafPath(node, base) {
    if (!node) return null;
    if (typeof node.widget === 'string') return base.slice();
    for (let i = 0; i < (node.children || []).length; i++) {
      const found = firstLeafPath(node.children[i], base.concat(i));
      if (found) return found;
    }
    return null;
  }

  // distribute divides total pixels among weights with cumulative rounding.
  function distributeJS(total, weights) {
    const out = weights.map(() => 0);
    let sum = 0;
    for (const w of weights) sum += w;
    if (!weights.length || sum <= 0 || total <= 0) return out;
    let cum = 0, used = 0;
    for (let i = 0; i < weights.length; i++) {
      cum += weights[i];
      let boundary = total;
      if (i < weights.length - 1) boundary = Math.round(total * cum / sum);
      let size = boundary - used;
      if (size < 0) size = 0;
      out[i] = size;
      used += size;
    }
    return out;
  }

  // childRectsJS mirrors childRects in server/internal/page/compose.go.
  function childRectsJS(node, rect) {
    const children = (node && Array.isArray(node.children)) ? node.children : [];
    if (!children.length) return [];
    const row = !node || node.split !== 'column';
    const main = row ? rect.w : rect.h;
    const cross = row ? rect.h : rect.w;
    const scale = textScale();
    const fixed = [];
    const fixedSizes = [];
    const flexIdx = [];
    const flexWeights = [];
    let fixedSum = 0;
    children.forEach((child, i) => {
      let px = 0;
      if (typeof child.size === 'number') {
        px = Math.max(1, Math.round(child.size * scale));
      } else if (typeof child.aspect === 'number' && child.aspect > 0) {
        px = row
          ? Math.max(1, Math.round(cross * child.aspect))
          : Math.max(1, Math.round(cross / child.aspect));
      }
      if (px > 0) {
        fixed[i] = true;
        fixedSizes[i] = px;
        fixedSum += px;
      } else {
        fixed[i] = false;
        fixedSizes[i] = 0;
        flexIdx.push(i);
        flexWeights.push(effectiveWeight(child));
      }
    });
    const sizes = children.map(() => 0);
    if (fixedSum > main) {
      const idx = [], weights = [];
      children.forEach((_, i) => { if (fixed[i]) { idx.push(i); weights.push(fixedSizes[i]); } });
      distributeJS(main, weights).forEach((size, k) => { sizes[idx[k]] = size; });
    } else if (flexIdx.length) {
      const remaining = Math.max(main - fixedSum, 0);
      children.forEach((_, i) => { if (fixed[i]) sizes[i] = fixedSizes[i]; });
      distributeJS(remaining, flexWeights).forEach((size, k) => { sizes[flexIdx[k]] = size; });
    } else {
      children.forEach((_, i) => { sizes[i] = fixedSizes[i]; });
    }
    const out = [];
    let start = row ? rect.x : rect.y;
    for (let i = 0; i < children.length; i++) {
      const end = start + sizes[i];
      if (row) out.push({ x: start, y: rect.y, w: end - start, h: rect.h });
      else out.push({ x: rect.x, y: start, w: rect.w, h: end - start });
      start = end;
    }
    return out;
  }

  // layoutGeometry flattens the layout into leaves and splits in display
  // pixels. The editor previews the status bar above the page (ADR 0168).
  function layoutGeometry() {
    const empty = { area: { x: 0, y: 0, w: state.width, h: state.height }, leaves: [], splits: [] };
    if (!state.template || !state.template.layout) return empty;
    if (state.widgetsPage) {
      const size = previewSize();
      const rect = { x: 0, y: 0, w: size[0], h: size[1] };
      return { area: rect, leaves: [{ node: state.template.layout, path: [], rect: rect }], splits: [] };
    }
    const bar = statusBarPixels();
    let top = bar, h = state.height - bar;
    if (h < 1) { top = 0; h = state.height; }
    const area = { x: 0, y: top, w: state.width, h: h };
    const leaves = [];
    const splits = [];
    const walk = (node, path, rect) => {
      if (!node) return;
      if (typeof node.widget === 'string') {
        leaves.push({ node: node, path: path, rect: rect });
        return;
      }
      const rects = childRectsJS(node, rect);
      splits.push({ node: node, path: path, rect: rect, rects: rects });
      (node.children || []).forEach((child, i) => walk(child, path.concat(i), rects[i]));
    };
    walk(state.template.layout, [], area);
    return { area: area, leaves: leaves, splits: splits };
  }

  function leafPixelRect(path) {
    const leaf = layoutGeometry().leaves.find((l) => samePath(l.path, path));
    return leaf ? leaf.rect : null;
  }

  function splitPixel(path) {
    return layoutGeometry().splits.find((sp) => samePath(sp.path, path)) || null;
  }

  function pluginOfPath(path) {
    const n = nodeAt(path);
    return n && typeof n.widget === 'string' ? n.widget.split('/')[0] : '';
  }

  // ---- undo and redo ----

  function layoutSnapshot() {
    if (!state.template || rowsPage() || state.widgetsPage) return null;
    return JSON.stringify({
      title: state.title,
      base: state.base,
      variants: state.variants,
      display: state.display,
      selectedPath: state.selectedPath,
      selected: state.selected,
    });
  }

  // setDisplayInfo applies the size, text scale and status bar of a display
  // type, without touching the active draft.
  function setDisplayInfo(name) {
    const info = (state.displays || []).find((d) => d.name === name);
    if (!info) return false;
    state.display = name;
    state.width = info.width;
    state.height = info.height;
    state.textScale = info.text_scale || 1;
    state.statusBar = info.status_bar || null;
    return true;
  }

  function updateUndoButtons() {
    for (const [id, stack] of [['undo', state.undoStack], ['redo', state.redoStack]]) {
      const b = el(id);
      if (b) b.disabled = !stack || !stack.length;
    }
  }

  function pushUndoSnapshot(snap) {
    if (!snap) return false;
    state.undoStack.push(snap);
    if (state.undoStack.length > 100) state.undoStack.shift();
    state.redoStack.length = 0;
    updateUndoButtons();
    return true;
  }

  function pushUndo() {
    return pushUndoSnapshot(layoutSnapshot());
  }

  function restoreUndo(snap) {
    const doc = JSON.parse(snap);
    state.title = typeof doc.title === 'string' ? doc.title : state.name;
    state.base = normalizeTarget(doc.base || {});
    const variants = {};
    if (plainObject(doc.variants)) {
      for (const [display, value] of Object.entries(doc.variants)) {
        if (plainObject(value)) variants[display] = normalizeTarget(value);
      }
    }
    state.variants = variants;
    if (doc.display && doc.display !== state.display) setDisplayInfo(doc.display);
    state.template = state.variants[state.display] || state.base;
    state.selectedPath = Array.isArray(doc.selectedPath) ? doc.selectedPath : null;
    state.placingTarget = null;
    if (typeof doc.selected === 'number') state.selected = doc.selected;
    if (state.selectedPath && !nodeAt(state.selectedPath)) {
      state.selectedPath = firstLeafPath(state.template.layout, []);
    }
    state.dirty = true;
    state.revision++;
    setStatus('unsaved changes', '');
    renderAll();
  }

  function undo() {
    if (!state.undoStack.length) return;
    const current = layoutSnapshot();
    if (current) state.redoStack.push(current);
    restoreUndo(state.undoStack.pop());
    updateUndoButtons();
  }

  function redo() {
    if (!state.redoStack.length) return;
    const current = layoutSnapshot();
    if (current) state.undoStack.push(current);
    restoreUndo(state.redoStack.pop());
    updateUndoButtons();
  }

  // selectPath selects a leaf or split in the image layout tree without
  // rebuilding the board, so a drag keeps its element and pointer capture.
  function selectPath(path) {
    state.selectedPath = path;
    if (state.placingTarget && !samePath(path, state.placingTarget)) {
      state.placingTarget = null;
      renderPlacingBar();
    }
    const node = nodeAt(path);
    const board = el('board');
    if (board) {
      for (const cell of board.querySelectorAll('.cell.image')) {
        cell.classList.toggle('selected', samePath(JSON.parse(cell.dataset.path || 'null'), path));
      }
      for (const div of board.querySelectorAll('.divider')) {
        div.classList.toggle('selected', samePath(JSON.parse(div.dataset.path || 'null'), path));
      }
    }
    updateSplitSelection();
    renderInspector();
    if (node && typeof node.widget === 'string') followSelectionPath(path);
  }

  // updateSplitSelection outlines the whole area of the selected split, so a
  // row or column is visible as a container and not only as one blue line.
  function updateSplitSelection() {
    const grid = document.getElementById('board-grid');
    if (!grid) return;
    let marker = grid.querySelector('.split-selection');
    const node = selectedNode();
    const sp = node && node.split ? splitPixel(state.selectedPath) : null;
    if (!sp) {
      if (marker) marker.remove();
      return;
    }
    if (!marker) {
      marker = document.createElement('div');
      marker.className = 'split-selection';
      grid.prepend(marker);
    }
    const area = layoutGeometry().area;
    marker.style.left = ((sp.rect.x - area.x) / Math.max(1, area.w) * 100) + '%';
    marker.style.top = ((sp.rect.y - area.y) / Math.max(1, area.h) * 100) + '%';
    marker.style.width = (sp.rect.w / Math.max(1, area.w) * 100) + '%';
    marker.style.height = (sp.rect.h / Math.max(1, area.h) * 100) + '%';
  }

  function followSelectionPath(path) {
    const plugin = pluginOfPath(path);
    if (!plugin || plugin === state.openPlugin || !knownPlugin(plugin)) return;
    setOpenPlugin(plugin);
    renderPalette();
  }

  function clearSelection() {
    if (rowsPage()) {
      select(-1);
      return;
    }
    state.selectedPath = null;
    state.selected = -1;
    const board = el('board');
    if (board) {
      for (const node of board.querySelectorAll('.selected')) node.classList.remove('selected');
    }
    updateSplitSelection();
    renderInspector();
  }

  function firstLeaf() {
    return firstLeafPath(state.template && state.template.layout, []);
  }

  function selectFirstLeaf() {
    if (rowsPage()) {
      selectFirstCell();
      return;
    }
    state.selectedPath = firstLeaf();
  }

  // showDragTip shows the ratio shares beside the pointer while a divider is
  // dragged or focused with the arrow keys (ADR 0261).
  function showDragTip(e, text) {
    let tip = el('drag-tip');
    if (!tip) {
      tip = document.createElement('div');
      tip.id = 'drag-tip';
      tip.className = 'drag-tip';
      document.body.appendChild(tip);
    }
    tip.textContent = text;
    tip.hidden = false;
    if (e) {
      tip.style.left = (e.clientX + 12) + 'px';
      tip.style.top = (e.clientY + 12) + 'px';
    }
  }

  function hideDragTip() {
    const tip = el('drag-tip');
    if (tip) tip.hidden = true;
  }

  // ---- page settings ----

  function renderSettings() {
    if (state.widgetsPage) return;
    const t = state.template;
    const off = !t || state.readOnly;
    const hist = el('history-actions');
    if (hist) hist.hidden = text();
    for (const id of ['title', 'divider']) {
      if (el(id)) el(id).disabled = off;
    }
    if (el('overflow')) el('overflow').disabled = off;
    if (!t) {
      if (el('title')) el('title').value = state.title || '';
      if (el('divider')) el('divider').checked = false;
      if (el('show-status-bar')) el('show-status-bar').disabled = true;
      return;
    }
    const s = t.style || {};
    if (el('title')) el('title').value = state.title || '';
    if (el('divider')) {
      el('divider').checked = s.divider === true;
      el('divider').disabled = off;
    }
    if (el('overflow')) el('overflow').value = t.overflow || 'strip';
    const hasBar = !text() && !!state.statusBar;
    if (el('show-status-bar')) {
      el('show-status-bar').checked = t.status_bar !== false;
      el('show-status-bar').disabled = off || text() || !hasBar;
    }
  }

  // ---- palette ----

  // renderValuePalette lists the values the plugins declare, grouped by
  // plugin, so a text page picks data instead of widgets (ADR 0111).
  function renderValuePalette(box) {
    if (!state.plugins.length) {
      box.innerHTML = '<p class="hint">No plugin answered.</p>';
      return;
    }
    const filter = state.filter.trim().toLowerCase();
    let shown = 0;
    if (!filter || 'text literal'.includes(filter)) {
      const textButton = document.createElement('button');
      textButton.type = 'button';
      textButton.className = 'widget' + (state.placing && state.placing.literal ? ' active' : '');
      textButton.textContent = 'Text — literal text';
      const note = document.createElement('span');
      note.className = 'note';
      note.textContent = 'a plain label';
      textButton.appendChild(note);
      textButton.addEventListener('click', () => {
        if (suppressPaletteClick) { suppressPaletteClick = false; return; }
        pickTextLiteral();
      });
      box.appendChild(textButton);
      shown++;
    }
    for (const p of state.plugins) {
      const values = ((p.description && p.description.values) || []).filter((v) => v.kind !== 'list');
      const matches = values.filter((v) => !filter ||
        (p.name + ' ' + v.name + ' ' + (v.title || '')).toLowerCase().includes(filter));
      if (!matches.length) continue;
      const section = document.createElement('div');
      section.className = 'plugin';
      const head = document.createElement('div');
      head.className = 'plugin-head';
      head.title = 'Show or hide the values of this plugin';
      const collapsed = state.collapsed.has(p.name);
      const chev = document.createElement('span');
      chev.className = 'chev';
      chev.textContent = collapsed ? '▸' : '▾';
      const name = document.createElement('span');
      name.textContent = p.name + (p.description && p.description.title ? ' · ' + p.description.title : '');
      const count = document.createElement('span');
      count.className = 'count';
      count.textContent = String(matches.length);
      head.append(chev, name, count);
      head.addEventListener('click', () => {
        if (collapsed) state.collapsed.delete(p.name);
        else state.collapsed.add(p.name);
        renderPalette();
      });
      section.appendChild(head);
      if (collapsed) {
        box.appendChild(section);
        continue;
      }
      if (p.error) {
        const note = document.createElement('span');
        note.className = 'note';
        note.textContent = p.error;
        section.appendChild(note);
      }
      for (const v of matches) {
        shown++;
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'widget' + (state.placing && state.placing.value && !state.placing.literal &&
          state.placing.plugin === p.name && state.placing.name === v.name ? ' active' : '');
        b.textContent = v.name + ' — ' + (v.title || v.name);
        const note = document.createElement('span');
        note.className = 'note';
        note.textContent = [v.type, v.unit].filter(Boolean).join(' · ');
        if (note.textContent) b.appendChild(note);
        b.addEventListener('click', () => {
          if (suppressPaletteClick) {
            suppressPaletteClick = false;
            return;
          }
          pickTextValue(p.name, v.name);
        });
        b.addEventListener('pointerdown', (e) => {
          if (e.button !== undefined && e.button !== 0) return;
          startPaletteDrag(e, b, p.name, v.name, false);
        });
        section.appendChild(b);
      }
      box.appendChild(section);
    }
    if (!shown) {
      const p = document.createElement('p');
      p.className = 'hint';
      p.textContent = filter ? 'No value matches “' + state.filter.trim() + '”.' : 'No plugin declares a value.';
      box.appendChild(p);
    }
  }

  // ---- palette ----

  const pinnedKey = 'pb-pinned-widgets';
  const openKey = 'pb-open-plugin';

  // storedList reads a list of widget ids the browser keeps.
  function storedList(key) {
    try {
      const value = JSON.parse(localStorage.getItem(key) || '[]');
      return Array.isArray(value) ? value.filter((item) => typeof item === 'string') : [];
    } catch (e) {
      return [];
    }
  }

  function storeList(key, list) {
    try {
      localStorage.setItem(key, JSON.stringify(list));
    } catch (e) {
      // A browser that refuses storage keeps only the list in memory.
    }
  }

  // storedValue reads a string the browser keeps; '' when it refuses storage.
  function storedValue(key) {
    try {
      return localStorage.getItem(key) || '';
    } catch (e) {
      return '';
    }
  }

  function storeValue(key, value) {
    try {
      localStorage.setItem(key, value);
    } catch (e) {
      // A browser that refuses storage keeps only the choice in memory.
    }
  }

  function isPinned(id) {
    return storedList(pinnedKey).includes(id);
  }

  // togglePin keeps a widget at the top of the palette (ADR 0152).
  function togglePin(id) {
    const pinned = storedList(pinnedKey);
    storeList(pinnedKey, pinned.includes(id) ? pinned.filter((item) => item !== id) : [id, ...pinned]);
    renderPalette();
  }

  // pluginHasImageWidget says whether the widget palette can list the plugin.
  function pluginHasImageWidget(p) {
    return ((p.description && p.description.widgets) || [])
      .some((w) => !w.kinds || !w.kinds.length || w.kinds.includes('image'));
  }

  function knownPlugin(name) {
    return state.plugins.some((p) => p.name === name && pluginHasImageWidget(p));
  }

  // pluginOfCell names the plugin of a placed text box, or ''.
  function pluginOfCell(i) {
    const cells = state.template && state.template.cells;
    const cell = cells && typeof i === 'number' && i >= 0 ? cells[i] : null;
    return cell && typeof cell.widget === 'string' ? cell.widget.split('/')[0] : '';
  }

  function pluginOfSelected() {
    return pluginOfPath(state.selectedPath);
  }

  // setOpenPlugin makes one plugin group the open one and remembers the choice
  // in the browser, like the pins (ADR 0152). An empty name folds every group.
  function setOpenPlugin(name) {
    state.openPlugin = name;
    storeValue(openKey, name);
  }

  // toggleSection folds or unfolds one shortcut group; both start open.
  function toggleSection(key) {
    if (state.collapsedSections.has(key)) state.collapsedSections.delete(key);
    else state.collapsedSections.add(key);
    renderPalette();
  }

  function selectedCellLabel() {
    const leaf = selectedLeafNode();
    if (!leaf) return '';
    const rect = leafPixelRect(state.selectedPath);
    return leaf.widget + (rect ? ' in ' + rect.w + ' × ' + rect.h + ' px' : '');
  }

  // Thumbnails load when the entry scrolls into view, so a folded or long
  // palette asks the server for no picture it does not show. The server caches
  // each picture per size and arguments (ADR 0139). A browser without an
  // IntersectionObserver sets every source at once.
  const thumbObserver = typeof IntersectionObserver === 'function'
    ? new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        const img = entry.target;
        thumbObserver.unobserve(img);
        if (img.dataset.src) {
          img.src = img.dataset.src;
          delete img.dataset.src;
        }
      }
    }, { rootMargin: '200px' })
    : null;

  // widgetThumb renders the widget small, so a long palette stays scannable.
  function widgetThumb(plugin, widget) {
    const img = document.createElement('img');
    img.className = 'thumb';
    img.loading = 'lazy';
    img.alt = '';
    img.draggable = false;
    const w = Math.max(1, Math.round(state.width / 2));
    const h = Math.max(1, Math.round(state.height / 2));
    const src = '/api/widget/' + encodeURIComponent(plugin) + '/' + encodeURIComponent(widget) +
      '?' + new URLSearchParams({ display: state.display, width: String(w), height: String(h) }).toString();
    if (thumbObserver) {
      img.dataset.src = src;
      thumbObserver.observe(img);
    } else {
      img.src = src;
    }
    return img;
  }

  // widgetButton builds one entry: the picture, the name, the title and the
  // pin.
  function widgetButton(plugin, widget) {
    const id = plugin + '/' + widget.widget;
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'widget' + (state.placing && state.placing.plugin === plugin &&
      state.placing.widget === widget.widget ? ' active' : '');
    b.appendChild(widgetThumb(plugin, widget.widget));
    const label = document.createElement('span');
    label.className = 'label';
    const strong = document.createElement('strong');
    strong.textContent = widget.widget;
    label.appendChild(strong);
    if (widget.title) {
      const note = document.createElement('span');
      note.className = 'note';
      note.textContent = widget.title;
      label.appendChild(note);
    }
    b.appendChild(label);
    const pin = document.createElement('span');
    pin.className = 'pin' + (isPinned(id) ? ' on' : '');
    pin.textContent = isPinned(id) ? '★' : '☆';
    pin.title = isPinned(id) ? 'Unpin this widget' : 'Pin this widget';
    pin.setAttribute('role', 'button');
    pin.tabIndex = -1;
    pin.addEventListener('click', (e) => {
      e.stopPropagation();
      togglePin(id);
    });
    b.appendChild(pin);
    b.addEventListener('click', () => {
      if (suppressPaletteClick) {
        suppressPaletteClick = false;
        return;
      }
      pick(plugin, widget.widget);
    });
    b.addEventListener('pointerdown', (e) => {
      startWidgetDrag(e, b, plugin, widget.widget, id);
    });
    return b;
  }

  // paletteHead builds the head of a palette group. A toggle makes it a button
  // that folds the group; without one the head is a plain label, as in the
  // filtered palette where every group shows its matches.
  function paletteHead(title, count, open, toggle) {
    const head = document.createElement(toggle ? 'button' : 'div');
    head.className = 'plugin-head';
    if (toggle) {
      head.type = 'button';
      head.title = open ? 'Hide this group' : 'Show this group';
      head.setAttribute('aria-expanded', open ? 'true' : 'false');
      head.appendChild(Object.assign(document.createElement('span'), {
        className: 'chev',
        textContent: open ? '▾' : '▸',
      }));
      head.addEventListener('click', toggle);
    } else {
      head.classList.add('static');
    }
    head.appendChild(Object.assign(document.createElement('span'), { textContent: title }));
    head.appendChild(Object.assign(document.createElement('span'), {
      className: 'count',
      textContent: String(count),
    }));
    return head;
  }

  // widgetSection renders the shortcut group (Pinned). It folds on its own and
  // starts open; the plugin groups below share one open group.
  function widgetSection(title, entries, folded, toggle) {
    const section = document.createElement('div');
    section.className = 'plugin';
    section.appendChild(paletteHead(title, entries.length, !folded, toggle));
    if (folded) return section;
    for (const entry of entries) section.appendChild(entry);
    return section;
  }

  // renderPalette lists the widgets of the plugins with a picture each. Pinned
  // widgets come first, one plugin group is open and a selected cell opens the
  // group of its widget (ADR 0152, 0157). A filter shows every group with a
  // match and suspends the fold.
  function renderPalette() {
    const box = el('palette');
    box.innerHTML = '';
    if (thumbObserver) thumbObserver.disconnect();
    if (rowsPage()) {
      renderValuePalette(box);
      return;
    }
    if (state.readOnly || !state.template) {
      box.innerHTML = '<p class="hint">The file does not read as a page.</p>';
      return;
    }
    if (!state.plugins.length) {
      box.innerHTML = '<p class="hint">No plugin answered.</p>';
      return;
    }
    // A text page returns above; the Playground shows image display types only
    // (ADR 0124), so this palette lists image widgets and no text entry.
    const filter = state.filter.trim().toLowerCase();
    const known = new Map();
    for (const p of state.plugins) {
      for (const w of (p.description && p.description.widgets) || []) {
        if (w.kinds && w.kinds.length && !w.kinds.includes('image')) continue;
        known.set(p.name + '/' + w.widget, { plugin: p.name, widget: w });
      }
    }
    const matches = (list) => list.filter((item) => {
      const entry = known.get(item);
      if (!entry) return false;
      if (!filter) return true;
      return (entry.plugin + ' ' + entry.widget.widget + ' ' + (entry.widget.title || '')).toLowerCase().includes(filter);
    });
    // The first palette open picks the group of the selected cell, else the one
    // the operator opened last, else the first plugin that offers a widget.
    if (!state.openResolved) {
      state.openResolved = true;
      const remembered = storedValue(openKey);
      const own = pluginOfSelected();
      const first = (state.plugins.find(pluginHasImageWidget) || {}).name || '';
      state.openPlugin = [own, remembered].find((name) => name && knownPlugin(name)) || first;
    }
    let shown = 0;

    if (!filter) {
      const pinned = matches(storedList(pinnedKey));
      if (pinned.length) {
        box.appendChild(widgetSection('Pinned', pinned.map((id) => {
          const entry = known.get(id);
          return widgetButton(entry.plugin, entry.widget);
        }), state.collapsedSections.has('pinned'), () => toggleSection('pinned')));
      }
    }

    for (const p of state.plugins) {
      const widgets = (p.description && p.description.widgets) || [];
      const fitting = widgets.filter((w) => !w.kinds || !w.kinds.length || w.kinds.includes('image'));
      const found = fitting.filter((w) => !filter ||
        (p.name + ' ' + w.widget + ' ' + (w.title || '')).toLowerCase().includes(filter));
      if (filter && !found.length) continue;
      // One plugin group is open; a filter expands every group with a match.
      const open = !!filter || p.name === state.openPlugin;
      const title = p.name + (p.description && p.description.title ? ' · ' + p.description.title : '');
      const section = document.createElement('div');
      section.className = 'plugin';
      const toggle = filter ? null : () => {
        setOpenPlugin(open ? '' : p.name);
        renderPalette();
      };
      section.appendChild(paletteHead(title, found.length, open, toggle));
      if (!open) {
        box.appendChild(section);
        continue;
      }
      if (p.error) {
        const note = document.createElement('span');
        note.className = 'note';
        note.textContent = p.error;
        section.appendChild(note);
      }
      const sorted = found.slice().sort((a, b) => a.widget.localeCompare(b.widget));
      for (const item of sorted) {
        shown++;
        section.appendChild(widgetButton(p.name, item));
      }
      box.appendChild(section);
    }
    if (!shown && filter) {
      const p = document.createElement('p');
      p.className = 'hint';
      p.textContent = 'No widget matches “' + state.filter.trim() + '”.';
      box.appendChild(p);
    }
  }

  function pick(plugin, widget) {
    if (!state.template || rowsPage()) return;
    if (state.widgetsPage) {
      showWidget(plugin, widget);
      return;
    }
    const same = state.placing && state.placing.plugin === plugin && state.placing.widget === widget;
    state.placing = same ? null : { plugin: plugin, widget: widget };
    state.placingTarget = null;
    // Placing needs the boxes: a hidden overlay turns itself back on.
    if (state.placing) setCellsVisible(true);
    renderPalette();
    renderBoard();
  }

  // setWidget puts one widget into the widgets page's single leaf.
  function setWidget(plugin, widget) {
    state.template.layout = { widget: plugin + '/' + widget, args: {} };
    state.selectedPath = [];
    setOpenPlugin(plugin);
  }

  function showWidget(plugin, widget) {
    if (!state.template) return;
    setWidget(plugin, widget);
    state.selected = -1;
    setStatus('');
    changed();
    renderPalette();
  }

  // firstWidget names the first widget the palette offers for a display kind,
  // in the order the palette lists the plugins (the built-in status bar), so the
  // widgets page and a new page open with a preview instead of an error
  // (ADR 0084).
  function firstWidget(kind) {
    for (const p of state.plugins) {
      const widgets = (p.description && p.description.widgets) || [];
      const w = widgets.find((x) => !x.kinds || !x.kinds.length || x.kinds.includes(kind));
      if (w) return { plugin: p.name, widget: w.widget };
    }
    return null;
  }


  // moveCell puts a placed text box on another slot and keeps its span. A drop
  // near an edge lands as far as the box still fits, an occupied stretch
  // refuses it.
  function moveCell(i, x, y) {
    const t = state.template;
    const c = t && t.cells[i];
    if (!c) return;
    const span = [Math.min(c.span[0], state.width), Math.min(c.span[1], state.height)];
    const at = [
      Math.max(0, Math.min(state.width - span[0], x)),
      Math.max(0, Math.min(state.height - span[1], y)),
    ];
    if (overlaps(at[0], at[1], span[0], span[1], i)) {
      setStatus('that cell is taken', 'error');
      return;
    }
    if (at[0] === c.at[0] && at[1] === c.at[1] && span[0] === c.span[0] && span[1] === c.span[1]) return;
    c.at = at;
    c.span = span;
    state.selected = i;
    setStatus('');
    changed();
  }

  // setSpan commits a new size of a placed text box; it clamps to the
  // character grid and refuses a size that would cover another box.
  function setSpan(i, w, h) {
    const t = state.template;
    const c = t && t.cells[i];
    if (!c) return;
    w = Math.max(1, Math.min(state.width - c.at[0], w));
    h = Math.max(1, Math.min(state.height - c.at[1], h));
    if (w === c.span[0] && h === c.span[1]) return;
    if (overlaps(c.at[0], c.at[1], w, h, i)) {
      setStatus('that size overlaps another widget', 'error');
      return;
    }
    c.span = [w, h];
    state.selected = i;
    setStatus('');
    changed();
  }

  // boardGrid is the element the page area lives in: below the status bar on
  // an image page, the board itself on a text page (ADR 0166).
  function boardGrid() {
    return document.getElementById('board-grid') || el('board');
  }

  // cellAt maps a pointer to a text page slot, clamped to the character grid.
  function cellAt(e) {
    const board = boardGrid();
    const t = state.template;
    if (!board || !t) return null;
    const r = board.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    const x = Math.floor(((e.clientX - r.left) / r.width) * state.width);
    const y = Math.floor(((e.clientY - r.top) / r.height) * state.height);
    return { x: Math.max(0, Math.min(state.width - 1, x)), y: Math.max(0, Math.min(state.height - 1, y)) };
  }

  // followSelection opens the palette group of the selected text cell, so a
  // widget can be replaced without a search.
  function followSelection(i) {
    const plugin = pluginOfCell(i);
    if (!plugin || plugin === state.openPlugin || !knownPlugin(plugin)) return;
    setOpenPlugin(plugin);
    renderPalette();
  }

  function selectCell(i) {
    state.selected = i;
    const board = el('board');
    if (board) {
      for (const node of board.querySelectorAll('.cell')) {
        node.classList.toggle('selected', Number(node.dataset.i) === i);
      }
    }
    renderInspector();
    followSelection(i);
  }

  // paintCell moves a text box on the board while the pointer drags it; the
  // model and the preview follow on pointerup.
  function paintCell(i, at, span) {
    const board = el('board');
    const node = board && board.querySelector('.cell[data-i="' + i + '"]');
    if (!node) return;
    node.style.gridArea = (at[1] + 1) + ' / ' + (at[0] + 1) + ' / span ' + span[1] + ' / span ' + span[0];
    const pos = node.querySelector('.pos');
    if (pos) pos.textContent = at[0] + ',' + at[1] + ' · ' + span[0] + '×' + span[1];
  }

  // releaseFocus clears a focused field or a text selection before the board
  // takes the press, so copy and paste act on the selected cell. A press that
  // starts from nothing keeps the focus where it is.
  function releaseFocus() {
    const node = document.activeElement;
    const tag = node && node.nodeType === 1 ? (node.tagName || '').toLowerCase() : '';
    const field = tag === 'input' || tag === 'textarea' || tag === 'select' || !!(node && node.isContentEditable);
    if (!field && !textSelected()) return;
    if (node && node.blur) node.blur();
    const selection = window.getSelection && window.getSelection();
    if (selection && selection.removeAllRanges) selection.removeAllRanges();
  }

  // startDrag begins moving a text box (kind "move") or resizing it (kind
  // "resize", axis x, y or both). The grabbed point stays under the pointer
  // (ADR 0085).
  function startDrag(e, i, kind, axis) {
    const t = state.template;
    const c = t && t.cells[i];
    if (!c || e.button !== 0) return;
    const pos = cellAt(e);
    if (!pos) return;
    state.drag = {
      kind: kind, i: i, axis: axis || '',
      grab: [pos.x - c.at[0], pos.y - c.at[1]],
      at: [c.at[0], c.at[1]], span: [c.span[0], c.span[1]],
      start: [e.clientX, e.clientY], moved: false,
    };
    releaseFocus();
    selectCell(i);
    const node = e.currentTarget.closest('.cell');
    if (node) {
      node.classList.add('dragging');
      try {
        node.setPointerCapture(e.pointerId);
      } catch (err) {
        // the window listens as well; capture only makes fast drags smoother
      }
    }
    window.addEventListener('pointermove', dragMove);
    window.addEventListener('pointerup', dragEnd);
    window.addEventListener('pointercancel', dragEnd);
    e.preventDefault();
  }

  function dragMove(e) {
    const d = state.drag;
    const t = state.template;
    const c = d && t && t.cells[d.i];
    if (!d || !c) return;
    if (!d.moved && Math.abs(e.clientX - d.start[0]) + Math.abs(e.clientY - d.start[1]) < 3) return;
    const pos = cellAt(e);
    if (!pos) return;
    if (d.kind === 'move') {
      const at = [
        Math.max(0, Math.min(state.width - c.span[0], pos.x - d.grab[0])),
        Math.max(0, Math.min(state.height - c.span[1], pos.y - d.grab[1])),
      ];
      if (overlaps(at[0], at[1], c.span[0], c.span[1], d.i)) return;
      if (at[0] === d.at[0] && at[1] === d.at[1]) return;
      d.moved = true;
      d.at = at;
      paintCell(d.i, at, c.span);
      return;
    }
    let w = d.span[0], h = d.span[1];
    if (d.axis !== 'y') w = pos.x - c.at[0] + 1;
    if (d.axis !== 'x') h = pos.y - c.at[1] + 1;
    w = Math.max(1, Math.min(state.width - c.at[0], w));
    h = Math.max(1, Math.min(state.height - c.at[1], h));
    if (overlaps(c.at[0], c.at[1], w, h, d.i)) return;
    if (w === d.span[0] && h === d.span[1]) return;
    d.moved = true;
    d.span = [w, h];
    paintCell(d.i, c.at, d.span);
  }

  function dragEnd() {
    window.removeEventListener('pointermove', dragMove);
    window.removeEventListener('pointerup', dragEnd);
    window.removeEventListener('pointercancel', dragEnd);
    const d = state.drag;
    state.drag = null;
    const board = el('board');
    const node = board && board.querySelector('.cell.dragging');
    if (node) node.classList.remove('dragging');
    if (!d || !d.moved) return;
    if (d.kind === 'move') moveCell(d.i, d.at[0], d.at[1]);
    else setSpan(d.i, d.span[0], d.span[1]);
  }

  // ---- split layout interactions (ADR 0261) ----

  function pointOnBoard(e) {
    const grid = document.getElementById('board-grid');
    const t = state.template;
    if (!grid || !t) return null;
    const r = grid.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    if (e.clientX < r.left || e.clientX >= r.right || e.clientY < r.top || e.clientY >= r.bottom) return null;
    const area = layoutGeometry().area;
    return {
      x: (e.clientX - r.left) / r.width * area.w,
      y: area.y + (e.clientY - r.top) / r.height * area.h,
    };
  }

  function leafAtPoint(pt) {
    if (!pt) return null;
    const geom = layoutGeometry();
    return geom.leaves.find((leaf) =>
      pt.x >= leaf.rect.x && pt.x < leaf.rect.x + leaf.rect.w &&
      pt.y >= leaf.rect.y && pt.y < leaf.rect.y + leaf.rect.h) || null;
  }

  // dropTargetOnBoard names the leaf and the zone under the pointer: an edge
  // splits the cell, the center replaces its widget.
  function dropTargetOnBoard(e) {
    const pt = pointOnBoard(e);
    const leaf = leafAtPoint(pt);
    if (!leaf) return null;
    const lx = (pt.x - leaf.rect.x) / Math.max(1, leaf.rect.w);
    const ly = (pt.y - leaf.rect.y) / Math.max(1, leaf.rect.h);
    const distances = [
      { zone: 'left', d: lx },
      { zone: 'right', d: 1 - lx },
      { zone: 'top', d: ly },
      { zone: 'bottom', d: 1 - ly },
    ].sort((a, b) => a.d - b.d);
    return {
      path: leaf.path,
      zone: distances[0].d < 0.25 ? distances[0].zone : 'center',
      rect: leaf.rect,
    };
  }

  function clearDropMarker() {
    const board = el('board');
    if (!board) return;
    for (const node of board.querySelectorAll('.drop-marker')) node.remove();
    for (const slot of board.querySelectorAll('.slot.drop')) slot.classList.remove('drop');
  }

  // showDropMarker draws the rectangle a text palette drop would create.
  function showDropMarker(x, y, w, h, invalid) {
    const board = el('board');
    if (!board || !state.template) return;
    clearDropMarker();
    const width = Math.max(1, Math.min(w, state.width));
    const height = Math.max(1, Math.min(h, state.height));
    const col = Math.max(0, Math.min(state.width - width, x));
    const row = Math.max(0, Math.min(state.height - height, y));
    const marker = document.createElement('div');
    marker.className = 'drop-marker' + (invalid ? ' invalid' : '');
    marker.style.gridArea = (row + 1) + ' / ' + (col + 1) + ' / span ' + height + ' / span ' + width;
    boardGrid().appendChild(marker);
  }

  // showImageDropMarker highlights the whole cell or the target half.
  function showImageDropMarker(drop) {
    const grid = document.getElementById('board-grid');
    if (!grid || !drop) return;
    clearDropMarker();
    const area = layoutGeometry().area;
    let rect = drop.rect;
    if (drop.zone === 'left' || drop.zone === 'right') {
      const w = Math.round(rect.w / 2);
      rect = drop.zone === 'left'
        ? { x: rect.x, y: rect.y, w: w, h: rect.h }
        : { x: rect.x + w, y: rect.y, w: rect.w - w, h: rect.h };
    } else if (drop.zone === 'top' || drop.zone === 'bottom') {
      const h = Math.round(rect.h / 2);
      rect = drop.zone === 'top'
        ? { x: rect.x, y: rect.y, w: rect.w, h: h }
        : { x: rect.x, y: rect.y + h, w: rect.w, h: rect.h - h };
    }
    const marker = document.createElement('div');
    marker.className = 'drop-marker cell-drop';
    marker.style.left = ((rect.x - area.x) / Math.max(1, area.w) * 100) + '%';
    marker.style.top = ((rect.y - area.y) / Math.max(1, area.h) * 100) + '%';
    marker.style.width = (rect.w / Math.max(1, area.w) * 100) + '%';
    marker.style.height = (rect.h / Math.max(1, area.h) * 100) + '%';
    grid.appendChild(marker);
  }

  // withPath returns a copy of path with one more step appended.
  function withPath(path, step) {
    return path.concat(step);
  }

  // insertLeafAtPath replaces a leaf or inserts fresh at the chosen edge of
  // targetPath. On a matching parent split the leaf joins that split;
  // otherwise the target becomes a new split with two children (ADR 0261,
  // 0262).
  function insertLeafAtPath(targetPath, zone, fresh) {
    const leaf = nodeAt(targetPath);
    if (!leaf || typeof leaf.widget !== 'string') return null;
    let newPath;
    if (zone === 'center') {
      leaf.widget = fresh.widget;
      leaf.args = fresh.args || {};
      newPath = targetPath.slice();
    } else {
      const row = zone === 'left' || zone === 'right';
      const orientation = row ? 'row' : 'column';
      const before = zone === 'left' || zone === 'top';
      const parentPath = targetPath.slice(0, -1);
      const parent = targetPath.length ? nodeAt(parentPath) : null;
      const at = targetPath[targetPath.length - 1];
      if (parent && parent.split === orientation) {
        const pos = at + (before ? 0 : 1);
        parent.children.splice(pos, 0, fresh);
        newPath = parentPath.concat(pos);
      } else {
        const old = cloneNode(leaf);
        old.weight = 100;
        old.size = null;
        old.aspect = null;
        const fixed = typeof leaf.size === 'number' || typeof leaf.aspect === 'number';
        const split = {
          split: orientation,
          weight: fixed ? 100 : effectiveWeight(leaf),
          size: typeof leaf.size === 'number' ? leaf.size : null,
          aspect: typeof leaf.aspect === 'number' ? leaf.aspect : null,
          children: before ? [fresh, old] : [old, fresh],
        };
        replaceNodeAt(targetPath, split);
        newPath = targetPath.concat(before ? 0 : 1);
      }
    }
    return newPath;
  }

  // insertWidgetAt replaces a leaf or adds it at the chosen edge. On an edge
  // that matches the parent split the widget joins that split; otherwise the
  // leaf becomes a new split with two children (ADR 0261, 0262).
  function insertWidgetAt(drop, plugin, widget) {
    if (!state.template || !drop) return;
    const leaf = nodeAt(drop.path);
    if (!leaf || typeof leaf.widget !== 'string') return;
    pushUndo();
    const fresh = { widget: plugin + '/' + widget, args: {}, weight: 100, size: null, aspect: null };
    const newPath = insertLeafAtPath(drop.path, drop.zone, fresh);
    if (!newPath) return;
    state.placing = null;
    state.placingTarget = null;
    state.selectedPath = newPath;
    setOpenPlugin(plugin);
    setStatus('');
    changed();
    renderPalette();
    renderInspector();
  }

  // pathOfNode finds a node object in the layout tree after a move.
  function pathOfNode(target, node, base) {
    node = node || (state.template && state.template.layout);
    base = base || [];
    if (!node) return null;
    if (node === target) return base;
    if (Array.isArray(node.children)) {
      for (let i = 0; i < node.children.length; i++) {
        const found = pathOfNode(target, node.children[i], base.concat(i));
        if (found) return found;
      }
    }
    return null;
  }

  // moveLeafToDrop moves an existing cell to an edge of another cell. The
  // source cell leaves its split, collapsing a split with one child left.
  function moveLeafToDrop(sourcePath, drop) {
    if (!state.template || !drop || !sourcePath || sourcePath.length === 0) return false;
    if (drop.zone === 'center' || samePath(sourcePath, drop.path)) return false;
    const from = nodeAt(sourcePath);
    const to = nodeAt(drop.path);
    if (!from || !to || typeof from.widget !== 'string' || typeof to.widget !== 'string') return false;
    const parentPath = sourcePath.slice(0, -1);
    const parent = nodeAt(parentPath);
    if (!parent || !parent.split || !Array.isArray(parent.children)) return false;
    const moved = { widget: from.widget, args: cloneNode(from.args || {}), weight: 100, size: null, aspect: null };
    pushUndo();
    parent.children.splice(sourcePath[sourcePath.length - 1], 1);
    if (parent.children.length === 1) {
      const only = parent.children[0];
      only.weight = effectiveWeight(parent);
      only.size = typeof parent.size === 'number' ? parent.size : null;
      only.aspect = typeof parent.aspect === 'number' ? parent.aspect : null;
      replaceNodeAt(parentPath, only);
    }
    const targetPath = pathOfNode(to);
    if (!targetPath) return false;
    const newPath = insertLeafAtPath(targetPath, drop.zone, moved);
    if (!newPath) return false;
    state.selectedPath = newPath;
    setOpenPlugin(moved.widget.split('/')[0]);
    setStatus('');
    changed();
    renderPalette();
    renderInspector();
    return true;
  }

  // startLeafDrag selects a cell and starts a pointer drag; dropping it on
  // another cell's center swaps the widgets, and dropping it on an edge moves
  // it into a new split (ADR 0261, 0262).
  function startLeafDrag(e, path) {
    if (e.button !== 0 || !state.template) return;
    releaseFocus();
    selectPath(path);
    if (state.placing) {
      insertWidgetAt({ path: path.slice(), zone: 'center' }, state.placing.plugin, state.placing.widget);
      e.preventDefault();
      return;
    }
    state.leafDrag = { path: path.slice(), start: [e.clientX, e.clientY], target: null, moved: false };
    window.addEventListener('pointermove', leafMove);
    window.addEventListener('pointerup', leafEnd);
    window.addEventListener('pointercancel', leafEnd);
  }

  function leafMove(e) {
    const d = state.leafDrag;
    if (!d) return;
    if (!d.moved && Math.abs(e.clientX - d.start[0]) + Math.abs(e.clientY - d.start[1]) < 4) return;
    d.moved = true;
    const drop = dropTargetOnBoard(e);
    d.target = drop && !samePath(drop.path, d.path) ? drop : null;
    const board = el('board');
    if (board) {
      const source = board.querySelector('.cell.image.selected');
      if (source) source.classList.add('dragging');
      if (d.target) showImageDropMarker(d.target);
      else clearDropMarker();
    }
  }

  function leafEnd() {
    window.removeEventListener('pointermove', leafMove);
    window.removeEventListener('pointerup', leafEnd);
    window.removeEventListener('pointercancel', leafEnd);
    const d = state.leafDrag;
    state.leafDrag = null;
    clearDropMarker();
    const board = el('board');
    if (board) {
      const node = board.querySelector('.cell.image.dragging');
      if (node) node.classList.remove('dragging');
    }
    if (!d || !d.moved || !d.target) return;
    const sourcePath = d.path.slice();
    const targetPath = d.target.path.slice();
    if (d.target.zone !== 'center') {
      moveLeafToDrop(sourcePath, d.target);
      return;
    }
    const from = nodeAt(sourcePath);
    const to = nodeAt(targetPath);
    if (!from || !to || from === to) return;
    pushUndo();
    const widget = from.widget;
    const args = from.args || {};
    from.widget = to.widget;
    from.args = to.args || {};
    to.widget = widget;
    to.args = args;
    state.selectedPath = targetPath;
    setStatus('');
    changed();
    renderInspector();
  }

  // pairWeights returns the two weights around a split boundary.
  function pairWeights(node, edge) {
    const a = effectiveWeight(node.children[edge]);
    const b = effectiveWeight(node.children[edge + 1]);
    return [a, b];
  }

  function boundaryShares(path, edge) {
    const sp = splitPixel(path);
    if (!sp || !sp.rects || !sp.rects[edge] || !sp.rects[edge + 1]) return '50 % / 50 %';
    const row = sp.node.split === 'row';
    const a = row ? sp.rects[edge].w : sp.rects[edge].h;
    const b = row ? sp.rects[edge + 1].w : sp.rects[edge + 1].h;
    const total = a + b;
    if (total <= 0) return '50 % / 50 %';
    const pct = Math.round(a * 100 / total);
    return pct + ' % / ' + (100 - pct) + ' %';
  }

  // pairRect is the combined rectangle of the two children around a boundary.
  function pairRect(sp, edge) {
    const a = sp.rects[edge], b = sp.rects[edge + 1];
    if (sp.node.split === 'row') return { x: a.x, y: a.y, w: (b.x + b.w) - a.x, h: a.h };
    return { x: a.x, y: a.y, w: a.w, h: (b.y + b.h) - a.y };
  }

  // setFixedPixels writes the fixed size or aspect that gives a child px pixels
  // along the split axis.
  function setFixedPixels(child, row, px, cross) {
    const scale = textScale();
    if (typeof child.size === 'number') {
      child.size = Math.max(0.01, Math.round(px / scale * 100) / 100);
    } else if (typeof child.aspect === 'number') {
      const value = row ? px / Math.max(1, cross) : cross / Math.max(1, px);
      child.aspect = Math.max(0.01, Math.round(value * 100) / 100);
    }
  }

  // applyBoundary moves one boundary to a pixels from the start of its pair.
  // Flexible pairs keep their total weight; fixed children keep their mode and
  // the other children keep their size.
  function applyBoundary(path, edge, target) {
    const sp = splitPixel(path);
    if (!sp || !sp.rects || !sp.rects[edge] || !sp.rects[edge + 1]) return false;
    const node = sp.node;
    const row = node.split === 'row';
    const aRect = sp.rects[edge], bRect = sp.rects[edge + 1];
    const oldPx = sp.rects.map((r) => row ? r.w : r.h);
    const pairTotal = oldPx[edge] + oldPx[edge + 1];
    if (pairTotal < 2) return false;
    const aPx = Math.max(1, Math.min(pairTotal - 1, Math.round(target)));
    const bPx = pairTotal - aPx;
    const a = node.children[edge], b = node.children[edge + 1];
    const fixedA = isFixedNode(a), fixedB = isFixedNode(b);
    const cross = row ? sp.rect.h : sp.rect.w;
    if (!fixedA && !fixedB) {
      const [wa, wb] = pairWeights(node, edge);
      const total = wa + wb;
      const next = Math.max(1, Math.min(total - 1, Math.round(aPx / pairTotal * total)));
      if (next === wa) return false;
      a.weight = next;
      b.weight = total - next;
      return true;
    }
    if (fixedA && fixedB) {
      const before = [a.size, a.aspect, b.size, b.aspect];
      setFixedPixels(a, row, aPx, cross);
      setFixedPixels(b, row, bPx, cross);
      return before[0] !== a.size || before[1] !== a.aspect || before[2] !== b.size || before[3] !== b.aspect;
    }
    const flexIdx = [];
    node.children.forEach((child, i) => { if (!isFixedNode(child)) flexIdx.push(i); });
    if (!flexIdx.length) return false;
    const totalWeight = flexIdx.reduce((sum, i) => sum + effectiveWeight(node.children[i]), 0);
    const fixedIndex = fixedA ? edge : edge + 1;
    const flexEdge = fixedA ? edge + 1 : edge;
    const newFixedPx = fixedA ? aPx : bPx;
    const delta = newFixedPx - oldPx[fixedIndex];
    const newTargets = flexIdx.map((i) => i === flexEdge ? oldPx[i] - delta : oldPx[i]);
    if (newTargets.some((px) => px < 1)) return false;
    if (fixedA) setFixedPixels(a, row, aPx, cross);
    else setFixedPixels(b, row, bPx, cross);
    const total = flexIdx.reduce((sum, i) => sum + oldPx[i], 0) - delta;
    if (total <= 0) return false;
    const weights = distributeJS(totalWeight, newTargets);
    flexIdx.forEach((i, k) => {
      node.children[i].weight = Math.max(1, weights[k]);
    });
    return true;
  }

  // startDividerDrag drags one split line. A flexible pair keeps its total
  // weight; a fixed child changes its size or aspect and the fill siblings
  // absorb the difference.
  function startDividerDrag(e, path, edge) {
    if (e.button !== 0 || !state.template) return;
    e.preventDefault();
    e.stopPropagation();
    releaseFocus();
    selectPath(path);
    const sp = splitPixel(path);
    if (!sp || !sp.rects || edge < 0 || edge >= sp.rects.length - 1) return;
    state.dividerDrag = {
      path: path.slice(),
      edge: edge,
      rect: pairRect(sp, edge),
      axis: nodeAt(path).split,
      start: [e.clientX, e.clientY],
      moved: false,
    };
    window.addEventListener('pointermove', dividerMove);
    window.addEventListener('pointerup', dividerEnd);
    window.addEventListener('pointercancel', dividerEnd);
  }

  function dividerMove(e) {
    const d = state.dividerDrag;
    if (!d) return;
    if (!d.moved && Math.abs(e.clientX - d.start[0]) + Math.abs(e.clientY - d.start[1]) < 3) return;
    const grid = document.getElementById('board-grid');
    if (!grid) return;
    const r = grid.getBoundingClientRect();
    if (!r.width || !r.height) return;
    const area = layoutGeometry().area;
    let frac;
    if (d.axis === 'row') {
      const x = (e.clientX - r.left) / r.width * area.w;
      frac = (x - d.rect.x) / Math.max(1, d.rect.w);
    } else {
      const y = area.y + (e.clientY - r.top) / r.height * area.h;
      frac = (y - d.rect.y) / Math.max(1, d.rect.h);
    }
    const total = d.axis === 'row' ? d.rect.w : d.rect.h;
    const target = Math.max(1, Math.min(total - 1, Math.round(frac * total)));
    const snap = d.moved ? null : layoutSnapshot();
    if (!applyBoundary(d.path, d.edge, target)) return;
    if (snap) {
      pushUndoSnapshot(snap);
      d.moved = true;
    }
    changed('pointer');
    showDragTip(e, boundaryShares(d.path, d.edge));
  }

  function dividerEnd() {
    window.removeEventListener('pointermove', dividerMove);
    window.removeEventListener('pointerup', dividerEnd);
    window.removeEventListener('pointercancel', dividerEnd);
    const d = state.dividerDrag;
    state.dividerDrag = null;
    hideDragTip();
    if (d && d.moved) {
      // Save the final normalization and refresh the inspector.
      renderInspector();
    }
  }

  function setSplitType(path, value) {
    const node = nodeAt(path);
    if (!node || !node.split || (value !== 'row' && value !== 'column')) return;
    if (node.split === value) return;
    pushUndo();
    node.split = value;
    changed();
  }

  function resetSplit(path, edge) {
    const sp = splitPixel(path);
    if (!sp || !sp.rects || !sp.rects[edge] || !sp.rects[edge + 1]) return;
    const row = sp.node.split === 'row';
    const total = (row ? sp.rects[edge].w + sp.rects[edge + 1].w : sp.rects[edge].h + sp.rects[edge + 1].h);
    if (total < 2) return;
    const snap = layoutSnapshot();
    if (!applyBoundary(path, edge, Math.round(total / 2))) return;
    pushUndoSnapshot(snap);
    changed();
    showDragTip(null, boundaryShares(path, edge));
    setTimeout(hideDragTip, 700);
  }

  function onDividerKey(e, path, edge) {
    const sp = splitPixel(path);
    if (!sp || !sp.rects || !sp.rects[edge] || !sp.rects[edge + 1]) return;
    const row = sp.node.split === 'row';
    let delta = 0;
    if (row) {
      if (e.key === 'ArrowLeft') delta = -1;
      else if (e.key === 'ArrowRight') delta = 1;
    } else {
      if (e.key === 'ArrowUp') delta = -1;
      else if (e.key === 'ArrowDown') delta = 1;
    }
    if (!delta) return;
    e.preventDefault();
    selectPath(path);
    const aPx = row ? sp.rects[edge].w : sp.rects[edge].h;
    const bPx = row ? sp.rects[edge + 1].w : sp.rects[edge + 1].h;
    const total = aPx + bPx;
    const step = Math.max(1, Math.round(total * 0.01));
    const snap = layoutSnapshot();
    if (!applyBoundary(path, edge, aPx + delta * step)) return;
    pushUndoSnapshot(snap);
    changed();
    showDragTip({ clientX: e.clientX, clientY: e.clientY }, boundaryShares(path, edge));
    setTimeout(hideDragTip, 900);
  }

  // ---- board ----

  // boardClasses keeps the board's state classes together: a text display draws
  // its character grid, placement highlights the free slots, and the Cells
  // switch hides the boxes (ADR 0074).
  function boardClasses() {
    return [text() ? 'text' : '', state.placing ? 'placing' : '', cellsHidden() ? 'hide-cells' : '']
      .filter(Boolean).join(' ');
  }

  function cellsHidden() {
    const box = el('show-cells');
    return !!box && box.getAttribute('aria-pressed') === 'false';
  }

  // setCellsVisible drives the Cells toggle and remembers the choice per
  // browser, so the overlay comes back the way the operator left it.
  function setCellsVisible(on) {
    const box = el('show-cells');
    if (box) box.setAttribute('aria-pressed', on ? 'true' : 'false');
    const board = el('board');
    if (board) board.classList.toggle('hide-cells', !on);
    try {
      localStorage.setItem('paperboy.editor.cells', on ? '1' : '0');
    } catch (e) {
      // storage may be off; the switch still works for this view
    }
    if (state.template && !state.widgetsPage) renderBoard();
  }

  // cellIsSmall reports a cell too small for the five inline placing buttons.
  // The board scales on small screens, so the CSS content box decides, not base
  // pixels; the container queries in editor-page.html measure the same box.
  function cellIsSmall(cell) {
    const r = cell.getBoundingClientRect();
    if (!r.width || !r.height) return false;
    const style = window.getComputedStyle ? window.getComputedStyle(cell) : null;
    const px = (name) => style ? parseFloat(style[name]) || 0 : 0;
    const width = r.width - px('paddingLeft') - px('paddingRight') - px('borderLeftWidth') - px('borderRightWidth');
    const height = r.height - px('paddingTop') - px('paddingBottom') - px('borderTopWidth') - px('borderBottomWidth');
    return width < MIN_CELL_WIDTH || height < MIN_CELL_HEIGHT;
  }

  // placingAction builds one icon-only insert or replace action of a cell.
  function placingAction(path, action, className) {
    const [zone, label, icon] = action;
    const b = document.createElement('button');
    b.type = 'button';
    b.className = className;
    b.dataset.zone = zone;
    b.title = label;
    b.setAttribute('aria-label', label);
    b.appendChild(svgIcon(icon));
    b.addEventListener('pointerdown', (e) => e.stopPropagation());
    b.addEventListener('click', (e) => {
      e.stopPropagation();
      if (!state.placing || !state.placing.plugin || !state.placing.widget) return;
      insertWidgetAt({ path: path.slice(), zone: zone }, state.placing.plugin, state.placing.widget);
    });
    return b;
  }

  // renderPlacingBar shows the action bar below the board for a selected small
  // cell, because inline buttons do not fit there.
  function renderPlacingBar() {
    const bar = el('placing-bar');
    if (!bar) return;
    bar.innerHTML = '';
    const placing = !!(state.placing && state.placing.plugin && state.placing.widget);
    const leaf = placing && state.placingTarget
      ? layoutGeometry().leaves.find((l) => samePath(l.path, state.placingTarget) && samePath(l.path, state.selectedPath))
      : null;
    if (!leaf) {
      bar.hidden = true;
      return;
    }
    bar.hidden = false;
    bar.setAttribute('aria-label', 'Place ' + state.placing.plugin + '/' + state.placing.widget);
    for (const action of PLACING_ACTIONS) bar.appendChild(placingAction(leaf.path, action, 'placing-action'));
  }

  // fitBoard caps the board width so its aspect ratio fits the height of the
  // editor column as well as its width. A portrait display type then fits
  // without scrolling. The CSS keeps width: 100% and centers the capped board.
  function fitBoard() {
    const board = el('board');
    if (!board) return;
    const panel = board.closest ? board.closest('.board-panel') : null;
    const col = panel && panel.closest('.col');
    if (!panel || !col) return;
    board.style.maxWidth = '';
    const colH = col.clientHeight;
    const panelH = panel.getBoundingClientRect().height;
    const boardH = board.getBoundingClientRect().height;
    if (!(colH > 0) || !(boardH > 0) || !(panelH >= boardH)) return;
    const maxH = colH - (panelH - boardH);
    if (!(maxH > 0)) return;
    const ratio = Math.max(1, state.width) / Math.max(1, state.height);
    const maxW = Math.floor(maxH * ratio);
    if (maxW > 0) board.style.maxWidth = maxW + 'px';
  }

  function renderBoard() {
    if (state.widgetsPage) return;
    const board = el('board');
    const active = document.activeElement;
    const focusedDivider = active && active.classList && active.classList.contains('divider')
      ? active.dataset.path + '|' + active.dataset.edge : '';
    board.innerHTML = '';
    board.className = boardClasses();
    board.style.gridTemplateColumns = '';
    board.style.gridTemplateRows = '';
    board.style.maxWidth = '';
    const t = state.template;
    if (!t) {
      renderPlacingBar();
      el('board-note').textContent = 'The file cannot be edited until it reads as a page again.';
      return;
    }
    board.style.aspectRatio = state.width + ' / ' + state.height;
    if (rowsPage()) {
      const cols = state.width;
      const rows = state.height;
      board.style.gridTemplateColumns = 'repeat(' + cols + ', 1fr)';
      board.style.gridTemplateRows = 'repeat(' + rows + ', 1fr)';
      for (let y = 0; y < rows; y++) {
        for (let x = 0; x < cols; x++) board.appendChild(boardSlot(t, x, y));
      }
      t.cells.forEach((c, i) => {
        const box = document.createElement('div');
        box.className = 'cell text' + (i === state.selected ? ' selected' : '');
        box.dataset.i = String(i);
        box.style.gridArea = (c.at[1] + 1) + ' / ' + (c.at[0] + 1) + ' / span ' + c.span[1] + ' / span ' + c.span[0];
        box.title = (c.text ? 'text' : c.value || 'no value') + ' · ' + c.at[0] + ',' + c.at[1] + ' · ' + c.span[0] + '×' + c.span[1];
        box.addEventListener('pointerdown', (e) => {
          e.stopPropagation();
          startDrag(e, i, 'move');
        });
        for (const [axis, cls, label] of [
          ['x', 'handle-x', 'Drag to change the width'],
          ['y', 'handle-y', 'Drag to change the height'],
          ['both', 'handle-xy', 'Drag to resize'],
        ]) {
          const handle = document.createElement('span');
          handle.className = 'handle ' + cls;
          handle.title = label;
          handle.addEventListener('pointerdown', (e) => {
            e.stopPropagation();
            startDrag(e, i, 'resize', axis);
          });
          box.appendChild(handle);
        }
        board.appendChild(box);
      });
      let note = state.width + '×' + state.height + ' characters · ' + t.cells.length + ' boxes';
      const scrollers = t.cells.filter((c) => (c.overflow || t.overflow || 'strip') === 'scroll');
      if (scrollers.length) {
        const display = state.displays.find((d) => d.name === state.display);
        const step = (display && display.scroll_step) || 300;
        note += ' · scrolls, step ' + step + ' ms';
      }
      el('board-note').textContent = note;
      renderPlacingBar();
      fitBoard();
      applyBoardPreview();
      return;
    }

    // An image page is a split tree below the display type's status bar
    // (ADR 0261). Leaf cells are boxes; split boundaries are drag handles.
    const statusBarHeight = statusBarPixels();
    const geom = layoutGeometry();
    const area = geom.area;
    const placing = !!(state.placing && state.placing.plugin && state.placing.widget);
    const grid = document.createElement('div');
    grid.id = 'board-grid';
    grid.style.top = (statusBarHeight / state.height * 100) + '%';
    board.appendChild(grid);
    for (const leaf of geom.leaves) {
      const cell = document.createElement('div');
      cell.className = 'cell image' + (samePath(leaf.path, state.selectedPath) ? ' selected' : '');
      cell.dataset.path = JSON.stringify(leaf.path);
      cell.style.left = ((leaf.rect.x - area.x) / Math.max(1, area.w) * 100) + '%';
      cell.style.top = ((leaf.rect.y - area.y) / Math.max(1, area.h) * 100) + '%';
      cell.style.width = (leaf.rect.w / Math.max(1, area.w) * 100) + '%';
      cell.style.height = (leaf.rect.h / Math.max(1, area.h) * 100) + '%';
      const name = document.createElement('span');
      name.className = 'w';
      name.textContent = leaf.node.widget;
      const pos = document.createElement('span');
      pos.className = 'pos';
      pos.textContent = leaf.rect.w + '×' + leaf.rect.h + ' px';
      cell.append(name, pos);
      // While a palette widget waits for a cell, a large cell carries square
      // icon buttons on its edges and in its center (issue #1032). The
      // container queries in editor-page.html hide them on small cells.
      if (placing) {
        for (const action of PLACING_ACTIONS) {
          const zone = action[0];
          cell.appendChild(placingAction(leaf.path, action, zone === 'center' ? 'replace' : 'insert ' + zone));
        }
      }
      cell.addEventListener('pointerdown', (e) => {
        e.stopPropagation();
        if (e.button === 0 && state.placing && state.placing.plugin && state.placing.widget && cellIsSmall(cell)) {
          e.preventDefault();
          selectPath(leaf.path.slice());
          state.placingTarget = leaf.path.slice();
          renderBoard();
          return;
        }
        startLeafDrag(e, leaf.path);
      });
      grid.appendChild(cell);
    }
    for (const sp of geom.splits) {
      const vertical = sp.node.split === 'row';
      for (let edge = 0; edge < sp.rects.length - 1; edge++) {
        const div = document.createElement('div');
        const a = sp.rects[edge];
        div.className = 'divider ' + (vertical ? 'vertical' : 'horizontal') +
          (samePath(sp.path, state.selectedPath) ? ' selected' : '');
        div.dataset.path = JSON.stringify(sp.path);
        div.dataset.edge = String(edge);
        div.tabIndex = 0;
        div.setAttribute('role', 'separator');
        div.setAttribute('aria-orientation', vertical ? 'vertical' : 'horizontal');
        div.setAttribute('aria-valuemin', '1');
        div.setAttribute('aria-valuemax', '99');
        const shares = boundaryShares(sp.path, edge);
        const rowAxis = sp.node.split === 'row';
        const wa = rowAxis ? sp.rects[edge].w : sp.rects[edge].h;
        const wb = rowAxis ? sp.rects[edge + 1].w : sp.rects[edge + 1].h;
        div.setAttribute('aria-valuenow', String(wa + wb > 0 ? Math.round(wa * 100 / (wa + wb)) : 50));
        div.setAttribute('aria-valuetext', shares);
        div.title = shares + ' — drag, double-click for 50/50, arrow keys for 1 %';
        if (vertical) {
          div.style.left = ((a.x + a.w - area.x) / Math.max(1, area.w) * 100) + '%';
          div.style.top = ((sp.rect.y - area.y) / Math.max(1, area.h) * 100) + '%';
          div.style.height = (sp.rect.h / Math.max(1, area.h) * 100) + '%';
        } else {
          div.style.top = ((a.y + a.h - area.y) / Math.max(1, area.h) * 100) + '%';
          div.style.left = ((sp.rect.x - area.x) / Math.max(1, area.w) * 100) + '%';
          div.style.width = (sp.rect.w / Math.max(1, area.w) * 100) + '%';
        }
        div.addEventListener('pointerdown', (e) => startDividerDrag(e, sp.path, edge));
        div.addEventListener('dblclick', (e) => {
          e.preventDefault();
          resetSplit(sp.path, edge);
        });
        div.addEventListener('keydown', (e) => onDividerKey(e, sp.path, edge));
        div.addEventListener('focus', () => selectPath(sp.path));
        grid.appendChild(div);
      }
    }
    let note = state.width + ' × ' + state.height + ' px on ' + state.display + ' · ' + geom.leaves.length + ' cells';
    if (statusBarPixels() > 0) {
      note = 'status bar ' + state.statusBar.height + ' px · ' + note;
    }
    const targetOpen = placing && state.placingTarget && samePath(state.placingTarget, state.selectedPath) &&
      geom.leaves.some((l) => samePath(l.path, state.placingTarget));
    if (placing) {
      note += targetOpen
        ? ' · pick an action for the selected cell'
        : ' · tap an edge icon to insert or the center icon to replace';
    }
    if (cellsHidden()) note += ' · overlay hidden';
    updateSplitSelection();
    el('board-note').textContent = note;
    if (focusedDivider) {
      for (const div of grid.querySelectorAll('.divider')) {
        if (div.dataset.path + '|' + div.dataset.edge === focusedDivider) {
          div.focus({ preventScroll: true });
          break;
        }
      }
    }
    renderPlacingBar();
    fitBoard();
    applyBoardPreview();
  }

  // boardSlot is one character slot of a text page; a click places the
  // pending value or clears the selection.
  function boardSlot(t, x, y) {
    const slot = document.createElement('div');
    slot.className = 'slot';
    slot.dataset.x = String(x);
    slot.dataset.y = String(y);
    slot.style.gridArea = (y + 1) + ' / ' + (x + 1);
    slot.addEventListener('click', () => {
      releaseFocus();
      if (state.placing) placeTextAt(x, y, state.placing.plugin, state.placing.name, state.placing.literal);
      else select(-1);
    });
    return slot;
  }

  // applyBoardPreview paints the latest preview into the board it fetched for:
  // an image as the board background, the text lines as one character per slot.
  // It only touches the background and the slot text, so the cells and the
  // selection stay where they are.
  function applyBoardPreview() {
    const board = el('board');
    if (!board) return;
    if (state.previewKind === 'image' && state.previewURL) {
      board.style.backgroundImage = 'url("' + state.previewURL + '")';
    } else {
      board.style.backgroundImage = '';
    }
    for (const slot of board.querySelectorAll('.slot')) slot.textContent = '';
    if (!rowsPage() || state.previewKind !== 'text' || !state.template) return;
    const cols = state.width;
    const rows = state.height;
    for (let y = 0; y < rows; y++) {
      const line = state.previewLines[y] || '';
      for (let x = 0; x < cols; x++) {
        const slot = board.querySelector('.slot[data-x="' + x + '"][data-y="' + y + '"]');
        if (slot) slot.textContent = line[x] || '';
      }
    }
    // The pixel font fills the glyph box of one slot (ADR 0116).
    const cell = board.querySelector('.slot');
    if (cell) {
      const h = cell.getBoundingClientRect().height;
      if (h > 0) board.style.setProperty('--lcd-glyph', (h * 1.0) + 'px');
    }
  }

  function select(i) {
    state.selected = i;
    renderBoard();
    renderInspector();
    followSelection(i);
  }

  // selectFirstCell marks the first cell in file order after a file
  // or a new page loads. It changes no data, so the page stays clean; a page
  // without cells keeps no selection.
  function selectFirstCell() {
    const cells = state.template && state.template.cells;
    state.selected = Array.isArray(cells) && cells.length ? 0 : -1;
  }

  // ---- clipboard ----

  // CELL_MARKER tags a copied cell. The marker and the kind let a paste reject
  // any other clipboard content and a cell from a page of the other kind.
  const CELL_MARKER = 'paperboy.cell';

  // pageKind names the kind of the open page for the copied payload.
  function pageKind() {
    return rowsPage() ? 'text' : 'image';
  }

  // The clipboard holds the whole cell: these fields are copied and accepted.
  const IMAGE_CELL_FIELDS = ['at', 'span', 'widget', 'args'];
  const TEXT_CELL_FIELDS = ['at', 'span', 'text', 'value', 'label', 'labels', 'unit', 'scale', 'flow', 'align', 'overflow', 'args'];

  // typedElsewhere reports a focus in a field the browser edits itself, so the
  // shortcuts leave its own copy and paste alone.
  function typedElsewhere(e) {
    for (const node of [e.target, document.activeElement]) {
      if (!node || node.nodeType !== 1) continue;
      const tag = (node.tagName || '').toLowerCase();
      if (tag === 'input' || tag === 'textarea' || tag === 'select' || node.isContentEditable) return true;
    }
    return false;
  }

  // textSelected reports a selection to copy, which the browser keeps.
  function textSelected() {
    const selection = window.getSelection && window.getSelection();
    return !!selection && !selection.isCollapsed && String(selection).length > 0;
  }

  function shortcutAllowed(e) {
    return !!state.template && !state.readOnly && !typedElsewhere(e) && !textSelected();
  }

  // copyCell copies the selected text box or image cell with the fields of
  // its kind.
  function copyCell(e) {
    if (!shortcutAllowed(e)) return;
    const data = e.clipboardData;
    if (!data || !data.setData) return;
    const payload = { [CELL_MARKER]: 1, kind: pageKind(), cell: {} };
    if (rowsPage()) {
      const cell = state.template && state.template.cells[state.selected];
      if (!cell) return;
      for (const name of TEXT_CELL_FIELDS) {
        if (cell[name] !== undefined) payload.cell[name] = cell[name];
      }
    } else {
      const leaf = selectedLeafNode();
      if (!leaf) return;
      payload.cell = { widget: leaf.widget, args: leaf.args || {} };
    }
    data.setData('text/plain', JSON.stringify(payload));
    e.preventDefault();
  }

  // cellPair reads a two-number coordinate or span. Any other value is invalid.
  function cellPair(value) {
    if (!Array.isArray(value) || value.length !== 2) return null;
    if (typeof value[0] !== 'number' || typeof value[1] !== 'number') return null;
    if (!Number.isFinite(value[0]) || !Number.isFinite(value[1])) return null;
    return [Math.round(value[0]), Math.round(value[1])];
  }

  // copiedFlow reads null, arrow or the word pair of a signed number.
  function copiedFlow(flow) {
    if (flow === undefined || flow === null || flow === '') return null;
    if (flow === 'arrow') return 'arrow';
    if (!plainObject(flow) || typeof flow.out !== 'string' || typeof flow.in !== 'string') return undefined;
    return flow.out && flow.in ? { out: flow.out, in: flow.in } : null;
  }

  // copiedImageCell validates an image cell from the clipboard and builds a
  // fresh leaf, so no unknown field reaches the draft.
  function copiedImageCell(raw) {
    if (!plainObject(raw)) return null;
    if (typeof raw.widget !== 'string' || !raw.widget) return null;
    if (raw.args !== undefined && !plainObject(raw.args)) return null;
    return { widget: raw.widget, args: raw.args || {} };
  }

  // copiedTextCell validates a text cell from the clipboard.
  function copiedTextCell(raw) {
    if (!plainObject(raw)) return null;
    const span = cellPair(raw.span);
    if (!span || span[0] < 1 || span[1] < 1) return null;
    const text = raw.text === undefined ? '' : raw.text;
    const value = raw.value === undefined ? '' : raw.value;
    if (typeof text !== 'string' || typeof value !== 'string' || (!text && !value)) return null;
    const label = raw.label === undefined ? '' : raw.label;
    const unit = raw.unit === undefined ? '' : raw.unit;
    const scale = raw.scale === undefined ? '' : raw.scale;
    if (typeof label !== 'string' || typeof unit !== 'string' || typeof scale !== 'string') return null;
    const align = raw.align === undefined ? 'left' : raw.align;
    if (align !== 'left' && align !== 'right' && align !== 'decimal') return null;
    const overflow = raw.overflow === undefined ? '' : raw.overflow;
    if (overflow !== '' && overflow !== 'strip' && overflow !== 'wrap' && overflow !== 'scroll') return null;
    if (raw.labels !== undefined && !plainObject(raw.labels)) return null;
    if (raw.args !== undefined && !plainObject(raw.args)) return null;
    const labels = {};
    for (const [key, labelText] of Object.entries(raw.labels || {})) {
      if (typeof labelText !== 'string') return null;
      labels[key] = labelText;
    }
    const flow = copiedFlow(raw.flow);
    if (flow === undefined) return null;
    return { at: [0, 0], span: span, text: text, value: value, label: label, labels: labels,
      unit: unit, scale: scale, flow: flow, align: align, overflow: overflow, args: raw.args || {} };
  }

  // freeArea finds the first free area for a span, row by row from the top left.
  function freeArea(w, h, grid) {
    for (let y = 0; y + h <= grid[1]; y++) {
      for (let x = 0; x + w <= grid[0]; x++) {
        if (!overlaps(x, y, w, h, -1)) return [x, y];
      }
    }
    return null;
  }

  // pasteCell replaces the selected image cell, or places a copied text box in
  // the first free area of a text page.
  function pasteCell(e) {
    if (!shortcutAllowed(e)) return;
    // The Playground has one widget that a pick replaces; a paste has no place.
    if (state.widgetsPage) {
      setStatus('paste is not available in the Playground', 'error');
      e.preventDefault();
      return;
    }
    const data = e.clipboardData;
    const raw = data && data.getData ? data.getData('text/plain') : '';
    if (!raw) return;
    let payload = null;
    try {
      payload = JSON.parse(raw);
    } catch (err) {
      payload = null;
    }
    const kind = payload && plainObject(payload) ? payload.kind : '';
    if (!payload || payload[CELL_MARKER] !== 1 || (kind !== 'text' && kind !== 'image')) {
      setStatus('the clipboard does not hold a Paperboy cell', 'error');
      e.preventDefault();
      return;
    }
    if (kind !== pageKind()) {
      setStatus('the clipboard holds ' + (kind === 'image' ? 'an image' : 'a text') + ' cell; this page is ' +
        (pageKind() === 'image' ? 'an image page' : 'a text page'), 'error');
      e.preventDefault();
      return;
    }
    if (!rowsPage()) {
      const leaf = copiedImageCell(payload.cell);
      if (!leaf) {
        setStatus('the clipboard holds an invalid cell', 'error');
        e.preventDefault();
        return;
      }
      if (!state.selectedPath) {
        setStatus('select a cell to paste into', 'error');
        e.preventDefault();
        return;
      }
      const target = nodeAt(state.selectedPath);
      if (!target || typeof target.widget !== 'string') {
        setStatus('select a cell to paste into', 'error');
        e.preventDefault();
        return;
      }
      pushUndo();
      target.widget = leaf.widget;
      target.args = leaf.args;
      e.preventDefault();
      changed();
      followSelectionPath(state.selectedPath);
      return;
    }
    const cell = copiedTextCell(payload.cell);
    if (!cell) {
      setStatus('the clipboard holds an invalid cell', 'error');
      e.preventDefault();
      return;
    }
    const grid = [state.width, state.height];
    const span = [Math.max(1, Math.min(grid[0], cell.span[0])), Math.max(1, Math.min(grid[1], cell.span[1]))];
    const at = freeArea(span[0], span[1], grid);
    if (!at) {
      setStatus('no free ' + span[0] + '×' + span[1] + ' area fits this cell', 'error');
      e.preventDefault();
      return;
    }
    cell.at = at;
    cell.span = span;
    state.template.cells.push(cell);
    state.selected = state.template.cells.length - 1;
    e.preventDefault();
    changed();
    followSelection(state.selected);
  }

  // ---- inspector ----

  function field(label, control) {
    const l = document.createElement('label');
    l.className = 'field';
    const span = document.createElement('span');
    span.textContent = label;
    l.append(span, control);
    return l;
  }

  function numberInput(value, step, min) {
    const input = document.createElement('input');
    input.type = 'number';
    input.step = String(step);
    if (min !== undefined) input.min = String(min);
    input.value = value === undefined || value === null ? '' : String(value);
    return input;
  }

  // The argument fields are shared with the display type editor, so both
  // editors offer the same controls for a plugin's arguments (ADR 0168).
  const args = window.pbArgs;
  const argValue = args.argValue;

  function renderArgFields(box, c, specs, opts) {
    let pending = null;
    const capture = () => {
      if (!rowsPage() && !state.widgetsPage) pending = layoutSnapshot();
    };
    box.onfocusin = capture;
    box.onpointerdown = capture;
    args.render(box, c, specs, Object.assign({
      change: () => {
        if (!rowsPage() && !state.widgetsPage) {
          if (pending) {
            pushUndoSnapshot(pending);
            pending = null;
          }
        }
        changed('inspector');
      },
      rerender: renderInspector,
    }, opts || {}));
  }

  function renderInspector() {
    renderWidgetInspector();
    renderLayoutCard();
  }

  const SVG_NS = 'http://www.w3.org/2000/svg';

  // svgIcon references one symbol of the sprite in editor-page.html.
  function svgIcon(name) {
    const svg = document.createElementNS(SVG_NS, 'svg');
    svg.setAttribute('aria-hidden', 'true');
    svg.setAttribute('focusable', 'false');
    const use = document.createElementNS(SVG_NS, 'use');
    use.setAttribute('href', '#i-' + name);
    svg.appendChild(use);
    return svg;
  }

  // iconButton builds an icon-only card action with its label as tooltip and
  // accessible name.
  function iconButton(icon, label, onclick, opts) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'icon-button' + (opts && opts.danger ? ' danger' : '');
    b.title = label;
    b.setAttribute('aria-label', label);
    if (opts && opts.pressed !== undefined) b.setAttribute('aria-pressed', opts.pressed ? 'true' : 'false');
    if (opts && opts.dataset) {
      for (const [key, value] of Object.entries(opts.dataset)) b.dataset[key] = value;
    }
    b.appendChild(svgIcon(icon));
    b.addEventListener('click', onclick);
    return b;
  }

  // panelHead builds a card header with its actions aligned to the top right.
  function panelHead(title, actions) {
    const head = document.createElement('div');
    head.className = 'panel-head';
    const h = document.createElement('h3');
    h.textContent = title;
    head.appendChild(h);
    if (actions && actions.length) {
      const wrap = document.createElement('div');
      wrap.className = 'panel-actions';
      for (const action of actions) wrap.appendChild(action);
      head.appendChild(wrap);
    }
    return head;
  }

  function renderWidgetInspector() {
    const box = el('inspector');
    box.innerHTML = '';
    if (rowsPage()) {
      const cell = state.template && state.template.cells && state.selected >= 0 ? state.template.cells[state.selected] : null;
      box.appendChild(panelHead('Cell', cell ? [iconButton('trash', 'Delete cell', removeCell, { danger: true })] : []));
      renderTextInspector(box);
      updateUndoButtons();
      updateSave();
      return;
    }
    const node = selectedNode();
    const actions = [];
    if (node && typeof node.widget === 'string') {
      const label = state.selectedPath && state.selectedPath.length ? 'Delete widget' : 'Clear widget';
      actions.push(iconButton('trash', label, removeSelectedLeaf, { danger: true }));
    }
    box.appendChild(panelHead('Widget', actions));
    if (!node) {
      const p = document.createElement('p');
      p.className = 'empty';
      p.textContent = state.widgetsPage
        ? 'Pick a widget from the palette to change its arguments.'
        : 'Select a cell to edit its widget arguments.';
      box.appendChild(p);
      updateUndoButtons();
      updateSave();
      return;
    }
    if (typeof node.widget === 'string') {
      renderLeafInspector(box, node);
    } else {
      const p = document.createElement('p');
      p.className = 'empty';
      p.textContent = 'Select a cell to edit its widget.';
      box.appendChild(p);
    }
    updateUndoButtons();
    updateSave();
  }

  // layoutNodeLabel names the two sides of a split, so a nested split is
  // visible in the layout card.
  function layoutNodeLabel(node) {
    if (!node) return 'empty';
    if (typeof node.widget === 'string') return node.widget;
    return 'nested ' + (node.split === 'column' ? 'column' : 'row') + ' split';
  }

  // applyFitSize writes a measured base-pixel size into the selected leaf
  // along its parent split axis (ADR 0280).
  function applyFitSize(path, base) {
    const leaf = nodeAt(path);
    if (!leaf || typeof leaf.widget !== 'string') return;
    if (leaf.size === base && typeof leaf.aspect !== 'number') return;
    pushUndo();
    leaf.size = base;
    leaf.aspect = null;
    changed();
  }

  // chip builds one size chip; buttons start disabled until the probe answers.
  function sizeChip(name, value, button) {
    const node = document.createElement(button ? 'button' : 'span');
    node.className = 'size-chip' + (name === 'cell' ? ' cell' : '');
    if (button) node.type = 'button';
    node.dataset.sizeHint = name;
    const label = document.createElement('span');
    label.className = 'size-label';
    label.textContent = name;
    const number = document.createElement('span');
    number.className = 'size-value';
    number.textContent = value;
    node.append(label, number);
    return node;
  }

  // probeWidgetSizes asks the server for the minimum and preferred base-pixel
  // sizes along axis for the current cell cross size (ADR 0280).
  async function probeWidgetSizes(path, leaf, rect, axis, minChip, prefChip) {
    const [plugin, widget] = leaf.widget.split('/');
    const args = leaf.args || {};
    const key = JSON.stringify([state.display, plugin, widget, args, rect.w, rect.h, axis]);
    if (!state.fitCache) state.fitCache = new Map();
    const apply = (data) => {
      if (!minChip.isConnected) return;
      const set = (chip, verb, value, title, unavailable) => {
        const number = chip.querySelector('.size-value');
        if (value) {
          number.textContent = axis + ' ' + value + ' base px';
          chip.disabled = false;
          chip.title = title;
          chip.onclick = () => applyFitSize(path, value);
        } else {
          number.textContent = axis + ' –';
          chip.disabled = true;
          chip.title = unavailable;
        }
      };
      set(minChip, 'min', data.min,
        'Use ' + (data.min || 0) + ' base px as ' + axis,
        'The widget does not draw at this cross size');
      set(prefChip, 'preferred', data.preferred,
        'Use ' + (data.preferred || 0) + ' base px as ' + axis,
        data.min ? 'The widget does not report full content' : 'The widget does not draw at this cross size');
    };
    const cached = state.fitCache.get(key);
    if (cached) {
      apply(cached);
      return;
    }
    try {
      const params = new URLSearchParams({ display: state.display, width: String(rect.w), height: String(rect.h), axis: axis });
      for (const [name, value] of Object.entries(args)) params.set('arg.' + name, JSON.stringify(value));
      const res = await fetch('/api/widget/' + encodeURIComponent(plugin) + '/' + encodeURIComponent(widget) +
        '/fit?' + params.toString(), { cache: 'no-store' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      const data = await res.json();
      state.fitCache.set(key, data);
      apply(data);
    } catch (e) {
      if (!minChip.isConnected) return;
      minChip.querySelector('.size-value').textContent = axis + ' –';
      prefChip.querySelector('.size-value').textContent = axis + ' –';
      minChip.title = prefChip.title = 'Sizing probe failed: ' + e.message;
    }
  }

  // widgetSizesNode builds the current cell and, for a split child, the two
  // clickable base-pixel sizes along the parent axis (ADR 0280). It appends
  // the nodes before starting the probe so a cached result can fill them.
  function widgetSizesNode(leaf, rect) {
    if (!rect) return null;
    const sizes = document.createElement('div');
    sizes.className = 'widget-sizes';
    sizes.appendChild(sizeChip('cell', rect.w + ' × ' + rect.h + ' px', false));
    const parent = state.selectedPath && state.selectedPath.length
      ? nodeAt(state.selectedPath.slice(0, -1)) : null;
    const axis = parent && parent.split === 'row' ? 'width' : parent && parent.split === 'column' ? 'height' : '';
    if (axis) {
      const minChip = sizeChip('min', axis + ' …', true);
      const prefChip = sizeChip('preferred', axis + ' …', true);
      minChip.disabled = prefChip.disabled = true;
      minChip.title = prefChip.title = 'Measuring…';
      sizes.append(minChip, prefChip);
      queueMicrotask(() => probeWidgetSizes(state.selectedPath.slice(), leaf, rect, axis, minChip, prefChip));
    }
    return sizes;
  }

  // renderWidgetSizes shows the measured sizes under the widget name.
  function renderWidgetSizes(box, leaf, rect) {
    const sizes = widgetSizesNode(leaf, rect);
    if (sizes) box.appendChild(sizes);
  }

  // refreshWidgetSizes replaces only the chips after an argument change, so
  // the argument field keeps focus and the probe follows the new arguments.
  function refreshWidgetSizes() {
    const box = el('inspector');
    const old = box && box.querySelector('.widget-sizes');
    const leaf = selectedLeafNode();
    if (!old || !leaf) return;
    const next = widgetSizesNode(leaf, leafPixelRect(state.selectedPath));
    if (next) old.replaceWith(next);
  }

  // renderLeafInspector edits the widget arguments of one cell.
  function renderLeafInspector(box, leaf) {
    const rect = leafPixelRect(state.selectedPath);
    const info = widgetInfo(leaf.widget.split('/')[0], leaf.widget.split('/')[1]);
    const where = document.createElement('p');
    where.className = 'widget-leaf';
    where.textContent = leaf.widget;
    box.appendChild(where);
    renderWidgetSizes(box, leaf, rect);
    renderArgFields(box, leaf, (info && info.args) || {}, { known: !!info });
  }

  // sizingOf names the sizing mode icon and tooltip of a widget leaf.
  function sizingOf(node) {
    if (typeof node.size === 'number') return ['size', 'size ' + numberText(node.size, 2) + ' base px'];
    if (typeof node.aspect === 'number') return ['aspect', 'aspect ' + numberText(node.aspect, 3)];
    return ['fill', 'fill weight ' + weightText(effectiveWeight(node))];
  }

  // updateTreeSizing refreshes the leaf icons and tooltips without rebuilding
  // the Layout card, so the focused field keeps focus while it edits.
  function updateTreeSizing() {
    const box = el('layout-card');
    if (!box) return;
    for (const button of box.querySelectorAll('.tree-node')) {
      let path = null;
      try {
        path = JSON.parse(button.dataset.path || 'null');
      } catch (e) {
        path = null;
      }
      const node = Array.isArray(path) ? nodeAt(path) : null;
      if (!node || typeof node.widget !== 'string') continue;
      const sizing = sizingOf(node);
      const use = button.querySelector('use');
      if (use) use.setAttribute('href', '#i-' + sizing[0]);
      button.title = node.widget + ' · ' + sizing[1];
    }
  }

  // layoutTree builds the compact outline of the layout. A click selects the
  // node on the board and in the fields below, so deep splits stay reachable.
  function layoutTree(root) {
    const outline = document.createElement('div');
    outline.className = 'layout-tree-wrap';
    const build = (node, path) => {
      const li = document.createElement('li');
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'tree-node' + (samePath(path, state.selectedPath) ? ' selected' : '');
      button.dataset.path = JSON.stringify(path);
      button.addEventListener('click', () => {
        selectPath(path.slice());
        const nextBox = el('layout-card');
        const key = JSON.stringify(path);
        const next = nextBox && Array.from(nextBox.querySelectorAll('.tree-node'))
          .find((node) => node.dataset.path === key);
        if (next) next.focus({ preventScroll: true });
      });
      if (node && typeof node.widget === 'string') {
        const sizing = sizingOf(node);
        const icon = document.createElementNS(SVG_NS, 'svg');
        icon.setAttribute('class', 'tree-icon');
        icon.setAttribute('aria-hidden', 'true');
        icon.setAttribute('focusable', 'false');
        const use = document.createElementNS(SVG_NS, 'use');
        use.setAttribute('href', '#i-' + sizing[0]);
        icon.appendChild(use);
        const name = document.createElement('span');
        name.className = 'tree-name';
        name.textContent = node.widget;
        button.title = node.widget + ' · ' + sizing[1];
        button.append(icon, name);
        li.appendChild(button);
        return li;
      }
      if (node && node.split) {
        const icon = document.createElementNS(SVG_NS, 'svg');
        icon.setAttribute('class', 'tree-icon');
        icon.setAttribute('aria-hidden', 'true');
        icon.setAttribute('focusable', 'false');
        const use = document.createElementNS(SVG_NS, 'use');
        use.setAttribute('href', '#i-split-' + node.split);
        icon.appendChild(use);
        const name = document.createElement('span');
        name.className = 'tree-name';
        name.textContent = node.split;
        const count = document.createElement('span');
        count.className = 'tree-count';
        count.textContent = String((node.children || []).length);
        button.append(icon, name, count);
        li.appendChild(button);
        const children = document.createElement('ul');
        children.className = 'layout-tree-children';
        (node.children || []).forEach((child, i) => {
          children.appendChild(build(child, path.concat(i)));
        });
        li.appendChild(children);
        return li;
      }
      return li;
    };
    const list = document.createElement('ul');
    list.className = 'layout-tree';
    list.appendChild(build(root, []));
    outline.appendChild(list);
    return outline;
  }

  // renderLayoutCard edits the split tree around the selected node: split
  // actions for a cell, orientation for a selected split, a layout tree for
  // navigation, and the sizing rows of the selected node.
  function renderLayoutCard() {
    const box = el('layout-card');
    if (!box) return;
    box.innerHTML = '';
    const node = selectedNode();
    const actions = [];
    if (node && typeof node.widget === 'string') {
      actions.push(iconButton('split-row', 'Split row (side by side)', () => splitSelectedLeaf('row'),
        { dataset: { action: 'split-row' } }));
      actions.push(iconButton('split-column', 'Split column (stacked)', () => splitSelectedLeaf('column'),
        { dataset: { action: 'split-column' } }));
    } else if (node && node.split) {
      const path = state.selectedPath.slice();
      for (const [value, icon, label] of [
        ['row', 'split-row', 'row: side by side'],
        ['column', 'split-column', 'column: top and bottom'],
      ]) {
        actions.push(iconButton(icon, label, () => {
          setSplitType(path, value);
          const next = box.querySelector('.panel-actions [data-split="' + value + '"]');
          if (next) next.focus();
        }, { pressed: node.split === value, dataset: { split: value } }));
      }
    }
    box.appendChild(panelHead('Layout', actions));
    const layout = state.template && state.template.layout;
    if (layout) box.appendChild(layoutTree(layout));
    if (!node) {
      const p = document.createElement('p');
      p.className = 'empty';
      p.textContent = 'Select a cell or a split to change its layout.';
      box.appendChild(p);
      return;
    }
    if (typeof node.widget === 'string') {
      const parent = state.selectedPath && state.selectedPath.length ? nodeAt(state.selectedPath.slice(0, -1)) : null;
      if (!parent || !parent.split) return;
      const own = state.selectedPath[state.selectedPath.length - 1];
      renderSplitFields(box, parent, state.selectedPath.slice(0, -1), own);
      return;
    }
    renderSplitFields(box, node, state.selectedPath.slice());
  }

  // renderSplitFields edits the orientation and per-child sizing of one split.
  // Each child is fill (weight), size (base pixels) or aspect (width / height);
  // values validate like the file parser (ADR 0262). ownIndex limits the rows
  // to one child, so a selected cell edits its own value in its Layout card.
  function renderSplitFields(box, split, path, ownIndex) {
    const list = document.createElement('div');
    list.className = 'weights';
    const shares = [];
    const modes = [];
    const inputs = [];
    const updateShares = () => {
      const sp = splitPixel(path);
      if (!sp || !sp.rects) {
        for (const share of shares) share.textContent = '';
        return;
      }
      const row = split.split === 'row';
      const total = row ? sp.rect.w : sp.rect.h;
      split.children.forEach((_, i) => {
        const rect = sp.rects[i];
        if (!shares[i]) return;
        const size = rect ? (row ? rect.w : rect.h) : 0;
        shares[i].textContent = total > 0 ? Math.round(size * 100 / total) + ' %' : '0 %';
      });
    };
    const syncChild = (i) => {
      const child = split.children[i];
      const mode = modes[i], input = inputs[i];
      if (!child || !mode || !input) return;
      if (typeof child.size === 'number') mode.value = 'size';
      else if (typeof child.aspect === 'number') mode.value = 'aspect';
      else mode.value = 'fill';
      if (mode.value === 'fill') {
        input.value = weightText(effectiveWeight(child));
        input.setAttribute('aria-label', 'Weight ' + (i + 1));
        input.step = '0.01';
        input.title = 'Weight of the filling space';
      } else if (mode.value === 'size') {
        input.value = numberText(child.size, 2);
        input.setAttribute('aria-label', 'Size ' + (i + 1));
        input.step = '1';
        input.title = 'Fixed size in base pixels';
      } else {
        input.value = numberText(child.aspect, 3);
        input.setAttribute('aria-label', 'Aspect ' + (i + 1));
        input.step = '0.01';
        input.title = 'Fixed aspect ratio (width / height)';
      }
    };
    const indices = typeof ownIndex === 'number' ? [ownIndex] : split.children.map((_, i) => i);
    indices.forEach((i) => {
      const child = split.children[i];
      const row = document.createElement('div');
      row.className = 'weight-row' + (i === ownIndex ? ' own' : '');
      const name = document.createElement('span');
      name.className = 'weight-name';
      name.textContent = layoutNodeLabel(child);
      const mode = document.createElement('select');
      mode.className = 'child-mode';
      mode.setAttribute('aria-label', 'Sizing ' + (i + 1));
      for (const [value, label] of [['fill', 'fill'], ['size', 'base px'], ['aspect', 'aspect']]) {
        const option = document.createElement('option');
        option.value = value;
        option.textContent = label;
        mode.appendChild(option);
      }
      const input = document.createElement('input');
      input.type = 'number';
      input.min = '0.01';
      const share = document.createElement('span');
      share.className = 'weight-share';
      shares[i] = share;
      modes[i] = mode;
      inputs[i] = input;
      mode.addEventListener('change', () => {
        const rect = (splitPixel(path) || { rects: [] }).rects[i];
        pushUndo();
        if (mode.value === 'fill') {
          child.size = null;
          child.aspect = null;
        } else if (mode.value === 'size') {
          const px = rect ? (split.split === 'row' ? rect.w : rect.h) : 100;
          child.size = Math.max(0.01, Math.round(px / textScale() * 100) / 100);
          child.aspect = null;
        } else {
          const ratio = rect && rect.h > 0 ? rect.w / rect.h : 1;
          child.aspect = Math.max(0.01, Math.round(ratio * 1000) / 1000);
          child.size = null;
        }
        syncChild(i);
        changed('layout');
        updateShares();
      });
      input.addEventListener('change', () => applyChild(i));
      input.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          applyChild(i);
        }
      });
      row.append(name, mode, input, share);
      list.appendChild(row);
    });
    indices.forEach((i) => syncChild(i));
    box.appendChild(list);
    const hint = document.createElement('p');
    hint.className = 'error';
    hint.hidden = true;
    const fail = (message) => {
      hint.textContent = message;
      hint.hidden = false;
    };
    const applyChild = (i) => {
      const child = split.children[i];
      const mode = modes[i], input = inputs[i];
      if (!child || !mode || !input) return;
      const raw = input.value.trim();
      if (mode.value === 'fill') {
        if (!/^\d+(\.\d{1,2})?$/.test(raw)) {
          fail('Expected a positive weight with at most two decimals.');
          return;
        }
        const hundredths = Math.round(Number(raw) * 100);
        if (!Number.isFinite(hundredths) || hundredths < 1) {
          fail('Expected a positive weight with at most two decimals.');
          return;
        }
        hint.hidden = true;
        if (hundredths === effectiveWeight(child) && typeof child.size !== 'number' && typeof child.aspect !== 'number') {
          syncChild(i);
          return;
        }
        pushUndo();
        child.weight = hundredths;
        child.size = null;
        child.aspect = null;
        syncChild(i);
        changed('layout');
        updateShares();
        return;
      }
      if (mode.value === 'size') {
        if (!/^\d+(\.\d{1,2})?$/.test(raw)) {
          fail('Expected a positive size in base pixels with at most two decimals.');
          return;
        }
        const value = Number(raw);
        if (!Number.isFinite(value) || value < 0.01 || value > 1000000) {
          fail('Expected a positive size in base pixels with at most two decimals.');
          return;
        }
        hint.hidden = true;
        if (value === child.size) {
          syncChild(i);
          return;
        }
        pushUndo();
        child.size = value;
        child.aspect = null;
        syncChild(i);
        changed('layout');
        updateShares();
        return;
      }
      if (!/^\d+(\.\d{1,3})?$/.test(raw)) {
        fail('Expected a positive aspect ratio with at most three decimals.');
        return;
      }
      const value = Number(raw);
      if (!Number.isFinite(value) || value < 0.01 || value > 1000) {
        fail('Expected a positive aspect ratio with at most three decimals.');
        return;
      }
      hint.hidden = true;
      if (value === child.aspect) {
        syncChild(i);
        return;
      }
      pushUndo();
      child.aspect = value;
      child.size = null;
      syncChild(i);
      changed('layout');
      updateShares();
    };
    updateShares();
    box.appendChild(hint);
  }

  // splitSelectedLeaf adds a sibling in the matching parent split, or wraps
  // the leaf in a new split of two children. The new half starts blank, or
  // takes the pending palette widget (ADR 0261, 0262).
  function splitSelectedLeaf(dir) {
    const leaf = selectedLeafNode();
    if (!leaf || !state.selectedPath) return;
    pushUndo();
    const pending = state.placing;
    const fresh = pending
      ? { widget: pending.plugin + '/' + pending.widget, args: {}, weight: 100, size: null, aspect: null }
      : { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null };
    const orientation = dir === 'column' ? 'column' : 'row';
    const parentPath = state.selectedPath.slice(0, -1);
    const parent = parentPath.length || state.selectedPath.length ? nodeAt(parentPath) : null;
    const at = state.selectedPath[state.selectedPath.length - 1];
    let newPath;
    if (parent && parent.split === orientation) {
      const pos = at + 1;
      parent.children.splice(pos, 0, fresh);
      newPath = parentPath.concat(pos);
    } else {
      const old = cloneNode(leaf);
      old.weight = 100;
      old.size = null;
      old.aspect = null;
      const fixed = typeof leaf.size === 'number' || typeof leaf.aspect === 'number';
      const node = {
        split: orientation,
        weight: fixed ? 100 : effectiveWeight(leaf),
        size: typeof leaf.size === 'number' ? leaf.size : null,
        aspect: typeof leaf.aspect === 'number' ? leaf.aspect : null,
        children: [old, fresh],
      };
      replaceNodeAt(state.selectedPath, node);
      newPath = state.selectedPath.concat(1);
    }
    state.selectedPath = newPath;
    if (pending) {
      state.placing = null;
      state.placingTarget = null;
      setOpenPlugin(pending.plugin);
    }
    setStatus('');
    changed();
    renderPalette();
    renderInspector();
  }

  // removeSelectedLeaf removes a child from its parent split. A split with one
  // child left collapses to it; removing the root widget clears it to blank
  // (ADR 0261, 0262).
  function removeSelectedLeaf() {
    const leaf = selectedLeafNode();
    if (!leaf || !state.selectedPath) return;
    pushUndo();
    if (state.widgetsPage || state.selectedPath.length === 0) {
      replaceNodeAt([], { widget: 'paperboy/blank', args: {}, weight: 100, size: null, aspect: null });
      state.selectedPath = [];
    } else {
      const parentPath = state.selectedPath.slice(0, -1);
      const parent = nodeAt(parentPath);
      if (!parent || !parent.split || !Array.isArray(parent.children)) return;
      const idx = state.selectedPath[state.selectedPath.length - 1];
      parent.children.splice(idx, 1);
      if (parent.children.length === 1) {
        const only = parent.children[0];
        only.weight = effectiveWeight(parent);
        only.size = typeof parent.size === 'number' ? parent.size : null;
        only.aspect = typeof parent.aspect === 'number' ? parent.aspect : null;
        replaceNodeAt(parentPath, only);
        state.selectedPath = parentPath.slice();
      } else if (parent.children.length === 0) {
        replaceNodeAt(parentPath, {
          widget: 'paperboy/blank', args: {}, weight: effectiveWeight(parent),
          size: typeof parent.size === 'number' ? parent.size : null,
          aspect: typeof parent.aspect === 'number' ? parent.aspect : null,
        });
        state.selectedPath = parentPath.slice();
      } else {
        state.selectedPath = parentPath.concat(Math.min(idx, parent.children.length - 1));
      }
    }
    setStatus('unsaved changes', '');
    changed();
    renderInspector();
  }

  // renderTextInspector shows the fields of the selected text box.
  function renderTextInspector(box) {
    const t = state.template;
    const c = t && t.cells && state.selected >= 0 ? t.cells[state.selected] : null;
    if (!c) {
      const hint = document.createElement('p');
      hint.className = 'empty';
      hint.textContent = 'Select a cell on the board.';
      box.appendChild(hint);
      return;
    }
    const where = document.createElement('p');
    where.className = 'muted';
    where.textContent = ((c.text || '') !== '' ? 'text' : (c.value || 'no value')) + ' at ' + c.at[0] + ',' + c.at[1];
    box.appendChild(where);
    textCellFields(box, c);
  }

  // textCellFields edits one text box in the inspector panel.
  function textCellFields(box, c) {

    const spanWrap = document.createElement('span');
    spanWrap.className = 'grid2';
    const cols = numberInput(c.span[0], 1, 1);
    cols.max = String(state.width - c.at[0]);
    const rows = numberInput(c.span[1], 1, 1);
    rows.max = String(state.height - c.at[1]);
    spanWrap.append(cols, rows);
    box.appendChild(field('Span', spanWrap));
    const applySpan = () => {
      const w = Math.max(1, Math.min(state.width - c.at[0], Math.round(num(cols.value) || 1)));
      const h = Math.max(1, Math.min(state.height - c.at[1], Math.round(num(rows.value) || 1)));
      setSpan(state.selected, w, h);
    };
    cols.addEventListener('change', applySpan);
    rows.addEventListener('change', applySpan);

    const posWrap = document.createElement('span');
    posWrap.className = 'grid2';
    const atX = numberInput(c.at[0], 1, 0);
    atX.max = String(state.width - c.span[0]);
    const atY = numberInput(c.at[1], 1, 0);
    atY.max = String(state.height - c.span[1]);
    posWrap.append(atX, atY);
    box.appendChild(field('Position', posWrap));
    const applyPos = () => {
      const x = Math.max(0, Math.min(state.width - c.span[0], Math.round(num(atX.value) || 0)));
      const y = Math.max(0, Math.min(state.height - c.span[1], Math.round(num(atY.value) || 0)));
      moveCell(state.selected, x, y);
    };
    atX.addEventListener('change', applyPos);
    atY.addEventListener('change', applyPos);

    const isText = (c.text || '') !== '';
    const kind = document.createElement('select');
    for (const [value, text] of [['value', 'Value'], ['text', 'Text']]) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = text;
      kind.appendChild(option);
    }
    kind.value = isText ? 'text' : 'value';
    kind.addEventListener('change', () => {
      c.args = {};
      if (kind.value === 'text') {
        c.text = c.text || 'Text';
        c.value = '';
        c.label = '';
        c.labels = {};
        c.unit = '';
        c.scale = '';
        c.flow = null;
      } else {
        c.value = c.value || firstValueKey();
        c.text = '';
      }
      changed();
    });
    box.appendChild(field('Content', kind));

    if (isText) {
      const area = document.createElement('textarea');
      area.rows = 3;
      area.value = c.text;
      area.addEventListener('input', () => {
        c.text = area.value;
        changed('inspector');
      });
      box.appendChild(field('Text', area));
    } else {
      const values = textValues();
      const select = document.createElement('select');
      const none = document.createElement('option');
      none.value = '';
      none.textContent = values.length ? '— choose a value —' : '— no value declared —';
      select.appendChild(none);
      const groups = new Map();
      for (const v of values) {
        const key = valueKey(v);
        if (!groups.has(v.plugin)) {
          const plugin = state.plugins.find((p) => p.name === v.plugin) || {};
          const group = document.createElement('optgroup');
          group.label = v.plugin + (plugin.description && plugin.description.title ? ' · ' + plugin.description.title : '');
          groups.set(v.plugin, group);
          select.appendChild(group);
        }
        const option = document.createElement('option');
        option.value = key;
        option.textContent = v.name + ' — ' + v.title + (v.unit ? ' (' + v.unit + ')' : '');
        groups.get(v.plugin).appendChild(option);
      }
      if (c.value && !values.some((v) => valueKey(v) === c.value)) {
        const option = document.createElement('option');
        option.value = c.value;
        option.textContent = c.value + ' — not declared';
        select.appendChild(option);
      }
      select.value = c.value || '';
      select.addEventListener('change', () => {
        c.value = select.value;
        // the arguments, the scale and the enum labels belong to the value, so
        // a new one starts without them
        c.args = {};
        c.scale = '';
        c.labels = {};
        c.flow = null;
        changed();
      });
      box.appendChild(field('Value', select));
      const info = valueInfo(c.value);
      if (info) {
        const note = document.createElement('span');
        note.className = 'desc';
        const units = info.progression && info.progression.length
          ? (info.unit ? info.unit + ' → ' : '') + info.progression.map((s) => s.unit).join(', ')
          : info.unit;
        note.textContent = [info.type, units].filter(Boolean).join(' · ');
        box.appendChild(note);
      }

      const label = document.createElement('input');
      label.type = 'text';
      label.autocomplete = 'off';
      label.value = c.label || '';
      label.addEventListener('input', () => {
        c.label = label.value;
        changed('inspector');
      });
      box.appendChild(field('Label', label));

      // An enum value shows readable text per key; the file keeps the key
      // (ADR 0127). One input per declared key, empty means the key itself.
      const enumKeys = (info && info.type === 'enum' && Array.isArray(info.enum)) ? info.enum : [];
      if (enumKeys.length) {
        const heading = document.createElement('h4');
        heading.textContent = 'Labels';
        box.appendChild(heading);
        for (const key of enumKeys) {
          const input = document.createElement('input');
          input.type = 'text';
          input.autocomplete = 'off';
          input.placeholder = key;
          input.value = (c.labels && c.labels[key]) || '';
          input.addEventListener('input', () => {
            c.labels = c.labels || {};
            if (input.value === '') delete c.labels[key];
            else c.labels[key] = input.value;
            changed('inspector');
          });
          box.appendChild(field(key, input));
        }
      }

      // The unit is a choice of declared, none and custom, because an empty
      // text field cannot tell "declared" from "none" (ADR 0122).
      const unitChoice = document.createElement('select');
      for (const [value, text] of [['', 'declared'], ['none', 'none'], ['custom', 'custom']]) {
        const option = document.createElement('option');
        option.value = value;
        option.textContent = text;
        unitChoice.appendChild(option);
      }
      const customUnit = document.createElement('input');
      customUnit.type = 'text';
      customUnit.autocomplete = 'off';
      customUnit.placeholder = info && info.unit ? info.unit : '';
      const isCustom = c.unit !== '' && c.unit !== 'none';
      customUnit.value = isCustom ? c.unit : '';
      customUnit.hidden = !isCustom;
      unitChoice.value = c.unit === 'none' ? 'none' : isCustom ? 'custom' : '';
      unitChoice.addEventListener('change', () => {
        if (unitChoice.value === 'none') {
          c.unit = 'none';
        } else if (unitChoice.value === 'custom') {
          if (!customUnit.value) customUnit.value = (info && info.unit) || '';
          c.unit = customUnit.value;
        } else {
          c.unit = '';
        }
        customUnit.hidden = unitChoice.value !== 'custom';
        changed('inspector');
        if (unitChoice.value === 'custom') customUnit.focus();
      });
      customUnit.addEventListener('input', () => {
        c.unit = customUnit.value;
        changed('inspector');
      });
      const unitWrap = document.createElement('span');
      unitWrap.style.display = 'flex';
      unitWrap.style.gap = '.4rem';
      customUnit.style.width = '6rem';
      unitWrap.append(unitChoice, customUnit);
      box.appendChild(field('Unit', unitWrap));

      // A value with a progression lets the page force one of its steps; auto
      // lets Paperboy choose it from the value (ADR 0122).
      const steps = (info && info.progression) || [];
      if (steps.length || (c.scale && c.scale !== 'auto')) {
        const scale = document.createElement('select');
        const auto = document.createElement('option');
        auto.value = 'auto';
        auto.textContent = 'auto';
        scale.appendChild(auto);
        if (info && info.unit) {
          const base = document.createElement('option');
          base.value = info.unit;
          base.textContent = info.unit + ' (base)';
          scale.appendChild(base);
        }
        for (const step of steps) {
          const option = document.createElement('option');
          option.value = step.unit;
          option.textContent = step.unit;
          scale.appendChild(option);
        }
        if (c.scale && c.scale !== 'auto' && !steps.some((s) => s.unit === c.scale) && c.scale !== (info && info.unit)) {
          const option = document.createElement('option');
          option.value = c.scale;
          option.textContent = c.scale + ' (not declared)';
          scale.appendChild(option);
        }
        scale.value = c.scale || 'auto';
        scale.addEventListener('change', () => {
          c.scale = scale.value === 'auto' ? '' : scale.value;
          changed();
        });
        box.appendChild(field('Scale', scale));
      }

      // A signed number may show its direction as < or >, or as words that
      // belong to the page (issue #399).
      if (info && info.type === 'number') {
        const flow = document.createElement('select');
        const arrow = c.flow === 'arrow';
        const words = c.flow && typeof c.flow === 'object';
        for (const [value, text] of [['', 'none'], ['arrow', 'arrow < >'], ['words', 'words']]) {
          const option = document.createElement('option');
          option.value = value;
          option.textContent = text;
          flow.appendChild(option);
        }
        flow.value = arrow ? 'arrow' : words ? 'words' : '';

        const out = document.createElement('input');
        out.type = 'text';
        out.autocomplete = 'off';
        out.placeholder = 'out';
        out.value = words ? (c.flow.out || '') : '';
        const into = document.createElement('input');
        into.type = 'text';
        into.autocomplete = 'off';
        into.placeholder = 'in';
        into.value = words ? (c.flow.in || '') : '';
        const wordWrap = document.createElement('span');
        wordWrap.style.display = 'flex';
        wordWrap.style.gap = '.4rem';
        out.style.width = '6rem';
        into.style.width = '6rem';
        wordWrap.append(out, into);
        wordWrap.hidden = flow.value !== 'words';

        const editWords = () => {
          c.flow = { out: out.value, in: into.value };
          changed('inspector');
        };
        out.addEventListener('input', editWords);
        into.addEventListener('input', editWords);
        flow.addEventListener('change', () => {
          if (flow.value === 'arrow') c.flow = 'arrow';
          else if (flow.value === 'words') c.flow = { out: out.value, in: into.value };
          else c.flow = null;
          wordWrap.hidden = flow.value !== 'words';
          changed('inspector');
        });
        box.appendChild(field('Flow', flow));
        box.appendChild(field('Out / in', wordWrap));
      }

      renderArgFields(box, c, (info && info.args) || {}, { known: !!info });
    }

    const align = document.createElement('select');
    for (const [value, text] of [['left', 'left'], ['right', 'right'], ['decimal', 'decimal']]) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = text;
      align.appendChild(option);
    }
    align.value = c.align === 'right' || c.align === 'decimal' ? c.align : 'left';
    align.addEventListener('change', () => {
      c.align = align.value;
      changed();
    });
    box.appendChild(field('Align', align));

    const overflow = document.createElement('select');
    for (const [value, text] of [['', 'page default'], ['strip', 'strip'], ['wrap', 'wrap'], ['scroll', 'scroll']]) {
      const option = document.createElement('option');
      option.value = value;
      option.textContent = text;
      overflow.appendChild(option);
    }
    overflow.value = c.overflow || '';
    overflow.addEventListener('change', () => {
      c.overflow = overflow.value;
      changed();
    });
    box.appendChild(field('Overflow', overflow));
  }

  function removeCell() {
    if (rowsPage()) {
      if (!state.template || state.selected < 0) return;
      state.template.cells.splice(state.selected, 1);
      state.selected = -1;
      changed();
      renderInspector();
      return;
    }
    removeSelectedLeaf();
  }

  // ---- widgets page ----

  // updateURL keeps the widgets page's link in step with the widget, so the view
  // can be shared and a reload comes back to it, and so does the display type
  // switch, which opens the same cell on another display type. Args travel as
  // the plain text the gallery forms send, not as JSON: the script reads them
  // back by their declared type, so a JSON-quoted string would keep its quotes.
  function updateURL() {
    if (!state.widgetsPage) return;
    const leaf = state.template && state.template.layout;
    const params = widgetParams(leaf);
    const links = el('display-switch');
    if (links) {
      for (const a of links.querySelectorAll('a[data-display]')) {
        const own = new URLSearchParams(params);
        own.set('display', a.dataset.display);
        a.href = '/ui/playground?' + own.toString();
      }
    }
    history.replaceState(null, '', '/ui/playground?' + params.toString());
  }

  // widgetParams is the query of a widgets page link: the display type, the
  // widget, its preview size in pixels and its args.
  function widgetParams(leaf) {
    const params = new URLSearchParams({ display: state.display });
    if (!leaf || typeof leaf.widget !== 'string') return params;
    const size = previewSize();
    params.set('widget', leaf.widget);
    params.set('width', String(size[0]));
    params.set('height', String(size[1]));
    for (const [name, value] of Object.entries(leaf.args || {})) {
      params.set('arg.' + name, Array.isArray(value) ? value.join(', ') : String(value));
    }
    return params;
  }

  // renderDisplaySwitch marks the preview type and, on the page editor, keeps
  // the fallback links in step with the current URL.
  function renderDisplaySwitch() {
    const links = el('display-switch');
    if (!links) return;
    for (const a of links.querySelectorAll('a[data-display]')) {
      a.classList.toggle('active', a.dataset.display === state.display);
      if (!state.widgetsPage) {
        const own = new URL(location.href);
        own.searchParams.set('display', a.dataset.display);
        a.href = own.pathname + own.search + own.hash;
        const mark = a.querySelector('.variant-mark');
        if (mark) mark.toggleAttribute('hidden', !hasVariant(a.dataset.display));
      }
    }
  }

  // updatePageURL records the preview type in the query without reloading, so
  // a reload opens the same view and unsaved edits stay in memory (issue #938).
  function updatePageURL() {
    if (state.widgetsPage) return;
    const url = new URL(location.href);
    url.searchParams.set('display', state.display);
    history.replaceState(null, '', url.pathname + url.search + url.hash);
  }

  // switchDisplay previews the current draft on another display type of the
  // page's kind: size, text scale and status bar change, and the active draft
  // becomes that type's variant or the base layout (ADR 0264).
  function switchDisplay(name) {
    const info = (state.displays || []).find((d) => d.name === name);
    if (!info || info.kind !== state.kind || name === state.display) return;
    setDisplayInfo(name);
    if (state.widgetsPage) {
      if (state.size) {
        state.size = [Math.min(state.size[0], Math.max(1, state.width)), Math.min(state.size[1], Math.max(1, state.height))];
      }
      updateURL();
    } else {
      state.template = state.variants[name] || state.base;
      state.placingTarget = null;
      if (rowsPage()) selectFirstCell(); else state.selectedPath = firstLeaf();
      updatePageURL();
    }
    renderAll();
  }

  // ---- preview ----

  // setRendering marks the board while a preview is on its way; only the page
  // editor has the hint, so the widgets page skips it.
  function setRendering(on) {
    const hint = el('render-hint');
    if (hint) hint.textContent = on ? 'rendering…' : '';
  }

  function schedulePreview() {
    if (state.signedOut) return;
    clearTimeout(state.previewTimer);
    setRendering(true);
    state.previewTimer = setTimeout(preview, 350);
  }

  // signedOut reports a stale UI password (ADR 0096): the credentials the
  // browser cached no longer match, so every preview would fail the same way.
  // The page has to be reloaded, which asks for the new password.
  function signedOut() {
    state.signedOut = true;
    setRendering(false);
    return 'signed out — the UI password changed, reload the page to sign in again';
  }

  // showPanelResult puts the widgets page's answer into the preview panel: an
  // image, text lines or the error.
  async function showPanelResult(res) {
    const img = el('preview-img');
    const pre = el('preview-text');
    const error = el('preview-error');
    setRendering(false);
    if (res.status === 401) {
      img.hidden = pre.hidden = true;
      error.hidden = false;
      error.textContent = signedOut();
      return;
    }
    if (!res.ok) {
      let message = (await res.text()).trim();
      try {
        message = JSON.parse(message).error || message;
      } catch (e) {
        // not JSON: keep the text
      }
      img.hidden = pre.hidden = true;
      error.hidden = false;
      error.textContent = message || 'preview failed (' + res.status + ')';
      return;
    }
    error.hidden = true;
    if ((res.headers.get('Content-Type') || '').startsWith('text/plain')) {
      pre.textContent = (await res.text()).replace(/\n$/, '');
      pre.hidden = false;
      img.hidden = true;
      return;
    }
    const blob = await res.blob();
    if (state.previewURL) URL.revokeObjectURL(state.previewURL);
    state.previewURL = URL.createObjectURL(blob);
    img.src = state.previewURL;
    img.hidden = false;
    pre.hidden = true;
  }

  // clearBoardPreview drops a preview that no longer belongs to the page, so an
  // empty or broken draft does not keep the last picture on the board.
  function clearBoardPreview() {
    state.previewKind = '';
    state.previewLines = [];
    if (state.previewURL) {
      URL.revokeObjectURL(state.previewURL);
      state.previewURL = '';
    }
    applyBoardPreview();
  }

  // showBoardResult paints the draft preview into the board: an image becomes
  // its background, text lines fill the character slots. The cells are not
  // rebuilt, so the selection survives the answer.
  async function showBoardResult(res) {
    const error = el('preview-error');
    setRendering(false);
    if (res.status === 401) {
      clearBoardPreview();
      if (error) {
        error.hidden = false;
        error.textContent = signedOut();
      }
      return;
    }
    if (!res.ok) {
      let message = (await res.text()).trim();
      try {
        message = JSON.parse(message).error || message;
      } catch (e) {
        // not JSON: keep the text
      }
      clearBoardPreview();
      if (error) {
        error.hidden = false;
        error.textContent = message || 'preview failed (' + res.status + ')';
      }
      return;
    }
    if (error) error.hidden = true;
    if ((res.headers.get('Content-Type') || '').startsWith('text/plain')) {
      const body = (await res.text()).replace(/\n$/, '');
      state.previewLines = body.split('\n');
      state.previewKind = 'text';
      if (state.previewURL) {
        URL.revokeObjectURL(state.previewURL);
        state.previewURL = '';
      }
      applyBoardPreview();
      return;
    }
    const blob = await res.blob();
    if (state.previewURL) URL.revokeObjectURL(state.previewURL);
    state.previewURL = URL.createObjectURL(blob);
    state.previewKind = 'image';
    state.previewLines = [];
    applyBoardPreview();
  }

  async function preview() {
    if (state.widgetsPage) return previewPanel();
    const error = el('preview-error');
    if (!state.template) {
      clearBoardPreview();
      if (error) error.hidden = true;
      setRendering(false);
      return;
    }
    if (!state.template || (rowsPage() ? !Array.isArray(state.template.cells) || state.template.cells.length === 0 : !state.template.layout)) {
      clearBoardPreview();
      if (error) {
        error.hidden = false;
        error.textContent = rowsPage() ? 'Place a cell to see a preview.' : 'Add a widget to see a preview.';
      }
      setRendering(false);
      return;
    }
    let res;
    try {
      res = await fetch('/api/preview/' + encodeURIComponent(state.display), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ template: previewBody() }),
        cache: 'no-store',
      });
    } catch (e) {
      clearBoardPreview();
      if (error) {
        error.hidden = false;
        error.textContent = 'preview failed: ' + e;
      }
      setRendering(false);
      return;
    }
    await showBoardResult(res);
  }

  // previewPanel is the widgets page's preview: one widget in its own size, not
  // the page around it.
  async function previewPanel() {
    const img = el('preview-img');
    const pre = el('preview-text');
    const error = el('preview-error');
    if (!state.template) {
      img.hidden = pre.hidden = error.hidden = true;
      setRendering(false);
      return;
    }
    const leaf = state.template && state.template.layout;
    if (!leaf || typeof leaf.widget !== 'string') {
      img.hidden = pre.hidden = true;
      error.hidden = false;
      error.textContent = 'Pick a widget from the palette.';
      setRendering(false);
      return;
    }
    await previewWidget();
  }

  // previewWidget renders the widgets page's widget in its own pixel size, not
  // the page around it.
  async function previewWidget() {
    const img = el('preview-img');
    const pre = el('preview-text');
    const error = el('preview-error');
    const leaf = state.template.layout;
    const [plugin, widget] = leaf.widget.split('/');
    const size = previewSize();
    const params = new URLSearchParams({ display: state.display, width: String(size[0]), height: String(size[1]) });
    for (const [name, value] of Object.entries(leaf.args || {})) params.set('arg.' + name, JSON.stringify(value));
    let res;
    try {
      res = await fetch('/api/widget/' + encodeURIComponent(plugin) + '/' + encodeURIComponent(widget) + '?' + params.toString(), { cache: 'no-store' });
    } catch (e) {
      img.hidden = pre.hidden = true;
      error.hidden = false;
      error.textContent = 'preview failed: ' + e;
      setRendering(false);
      return;
    }
    await showPanelResult(res);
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
    if (state.widgetsPage) {
      loadWidgetsPage();
      return;
    }
    // A new page has no file yet; it starts from the preview display type.
    if (start.new) {
      state.title = state.name;
      state.base = normalizeTarget(blankTarget());
      state.variants = {};
      state.template = state.base;
      state.hash = '';
      state.readOnly = false;
      state.dirty = false;
      selectFirstLeaf();
      renderAll();
      return;
    }
    const res = await fetch('/api/pages/' + encodeURIComponent(state.name), { cache: 'no-store' });
    if (res.status === 401) {
      setStatus(signedOut(), 'error');
      return;
    }
    if (res.status === 404) {
      state.title = state.name;
      state.base = normalizeTarget(blankTarget());
      state.variants = {};
      state.template = state.base;
      state.hash = '';
      state.readOnly = false;
      state.dirty = false;
      selectFirstLeaf();
      renderAll();
      return;
    }
    if (!res.ok) {
      setStatus('reading the page failed (' + res.status + ')', 'error');
      return;
    }
    const doc = await res.json();
    state.hash = doc.hash || '';
    state.pageHash = state.hash;
    state.dirty = false;
    if (doc.error) {
      // A broken file answers with its error and no model. Editing it would
      // write over the text the operator still has to repair.
      state.base = null;
      state.variants = {};
      state.template = null;
      state.readOnly = true;
      setStatus('this file does not read as a page: ' + doc.error, 'error');
    } else {
      applyPageTemplate(doc.template || { title: state.name, kind: rowsPage() ? 'text' : 'image', ...blankTarget() });
      state.readOnly = false;
      selectFirstLeaf();
    }
    renderAll();
  }

  // loadWidgetsPage starts the widgets page: it fills the single cell from the
  // link when it names a widget, else with the first fitting widget, so the
  // preview never opens on an error.
  function loadWidgetsPage() {
    state.title = state.name;
    state.base = normalizeTarget(blankTarget());
    state.variants = {};
    state.template = state.base;
    state.hash = '';
    state.readOnly = false;
    state.dirty = false;
    if (start.widget) {
      const [plugin, widget] = String(start.widget).split('/');
      if (plugin && widget) {
        setWidget(plugin, widget);
        const leaf = state.template.layout;
        const info = widgetInfo(plugin, widget);
        const known = (info && info.args) || {};
        for (const [name, raw] of Object.entries(start.args || {})) leaf.args[name] = argValue(raw, known[name]);
      }
    } else {
      // The Playground offers image display types only (ADR 0124).
      const first = firstWidget('image');
      if (first) setWidget(first.plugin, first.widget);
    }
    selectFirstLeaf();
    renderAll();
    updateURL();
  }

  async function save() {
    if (!state.template) return;
    if (state.widgetsPage) return;
    const revision = state.revision;
    setStatus('saving…', '');
    let res;
    try {
      res = await fetch('/api/pages/' + encodeURIComponent(state.name), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ hash: state.hash, template: serialize() }),
      });
    } catch (e) {
      setStatus('save failed: ' + e, 'error');
      return;
    }
    if (res.status === 401) {
      setStatus(signedOut(), 'error');
      return;
    }
    let doc = {};
    const body = await res.text();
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
    const firstSave = !state.pageExists;
    const changedSince = state.revision !== revision;
    state.hash = doc.hash || '';
    state.pageHash = state.hash;
    state.pageExists = true;
    if (changedSince) {
      // The operator kept editing while the request ran: keep the newer draft
      // and the dirty state, but take the hash of the saved file.
      state.dirty = true;
      updateSave();
      setStatus('saved ' + new Date().toLocaleTimeString() + '; newer edits are not saved yet', '');
      return;
    }
    if (doc.template) applyPageTemplate(doc.template);
    state.dirty = false;
    setStatus('saved ' + new Date().toLocaleTimeString(), 'ok');
    if (firstSave) {
      // The rename and delete actions appear with the file.
      location.reload();
      return;
    }
    renderAll();
  }

  // blankLeaf starts a new image page with the first widget the
  // palette offers for an image display, in one cell that fills the page.
  function blankLeaf() {
    const first = firstWidget('image');
    return { widget: first ? first.plugin + '/' + first.widget : 'paperboy/clock', args: {} };
  }

  // showDialogError puts the answer of a refused action into its dialog, so the
  // operator reads it where the form is.
  function showDialogError(form, message) {
    const box = form.querySelector('[data-error]');
    if (!box) return;
    box.textContent = message || '';
    box.hidden = !message;
  }

  // copyPage writes the saved page file under a new name and opens the copy
  // (ADR 0185). The draft stays in the editor: the action copies the file, so
  // unsaved changes ask for a save first.
  async function copyPage() {
    if (!state.copy) return;
    if (state.dirty) {
      setStatus('save the page first; Copy page… copies the saved file', 'error');
      return;
    }
    const name = await pbAsk.text({
      title: 'Copy page',
      label: 'New name for ' + state.name,
      value: '',
      placeholder: state.name + '-copy',
      pattern: '[a-z0-9-]{1,40}',
      hint: 'Lower case letters, digits and -.',
    });
    if (!name || name === state.name) return;
    setStatus('copying…', '');
    let res;
    try {
      res = await fetch(state.copy.url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: name, hash: state.pageHash }),
      });
    } catch (e) {
      setStatus('copy failed: ' + e, 'error');
      return;
    }
    if (res.status === 401) {
      setStatus(signedOut(), 'error');
      return;
    }
    if (!res.ok) {
      let msg = '(' + res.status + ')';
      try {
        msg = (await res.json()).error || msg;
      } catch (e) { /* not JSON */ }
      setStatus('copy failed: ' + msg, 'error');
      return;
    }
    state.dirty = false;
    const params = new URLSearchParams({ display: state.display, copied: state.name });
    location.href = pageHref(name, params);
  }

  // rename moves the page file; the plans that name the page keep the old
  // name, so the confirmation names them (ADR 0079).
  async function rename() {
    if (!state.rename) return;
    if (state.dirty && !(await pbAsk.confirm({
      title: 'Discard unsaved changes?',
      text: 'The file keeps what is on disk.',
      ok: 'Discard',
    }))) return;
    const name = await pbAsk.text({
      title: 'Rename page',
      label: 'New name for ' + state.name,
      value: state.name,
      pattern: '[a-z0-9-]{1,40}',
      hint: 'Lower case letters, digits and -.',
    });
    if (!name || name === state.name) return;
    setStatus('renaming…', '');
    let res;
    try {
      res = await fetch(state.rename.url + (state.pageHash ? '?hash=' + encodeURIComponent(state.pageHash) : ''), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      });
    } catch (e) {
      setStatus('rename failed: ' + e, 'error');
      return;
    }
    if (!res.ok) {
      let msg = '(' + res.status + ')';
      try {
        msg = (await res.json()).error || msg;
      } catch (e) { /* not JSON */ }
      setStatus('rename failed: ' + msg, 'error');
      return;
    }
    state.dirty = false;
    location.href = pageHref(name, new URLSearchParams({ display: state.display }));
  }

  // remove deletes the one file that was opened, after naming the plans that use
  // the page; the server refuses one that changed since it was read (ADR 0073,
  // 0110).
  async function remove() {
    if (!state.hash) return;
    const used = state.usedBy || [];
    let text = (used.length ? 'Plans that name it: ' + used.join(', ') + '.' : 'No plan names this page.') +
      (state.dirty ? '\n\nUnsaved changes are discarded.' : '') +
      '\n\nA copy stays under state/history/.';
    if (!(await pbAsk.confirm({ title: 'Delete ' + targetPath() + '?', text: text, ok: 'Delete', danger: true }))) return;
    setStatus('deleting…', '');
    let res;
    try {
      res = await fetch('/api/pages/' + encodeURIComponent(state.name) +
        '?hash=' + encodeURIComponent(state.hash), { method: 'DELETE' });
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
    location.href = '/ui/pages';
  }

  function renderAll() {
    renderSettings();
    renderDisplaySwitch();
    updateVariantToggle();
    renderPalette();
    renderBoard();
    renderInspector();
    updateWhere();
    updateSave();
    schedulePreview();
  }

  // ---- wiring ----

  // The widgets page shares this script but not every panel, so each hook asks
  // whether its element is there.
  const on = (id, event, handler) => {
    const node = el(id);
    if (node) node.addEventListener(event, handler);
  };

  on('save', 'click', save);
  on('reload', 'click', () => location.reload());
  on('delete', 'click', remove);
  on('rename', 'click', rename);
  on('copy', 'click', copyPage);
  // The page editor switches the preview display type in place, with the
  // unsaved draft intact (issue #938). Modified clicks keep the fallback link.
  const displaySwitch = el('display-switch');
  if (displaySwitch) {
    displaySwitch.addEventListener('click', (e) => {
      const a = e.target.closest && e.target.closest('a[data-display]');
      if (!a || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      switchDisplay(a.dataset.display);
    });
  }
  // A dialog opens from its button; a click beside the form closes it again.
  for (const b of document.querySelectorAll('button[data-dialog]')) {
    b.addEventListener('click', () => {
      const d = document.getElementById(b.dataset.dialog);
      if (!d || b.disabled) return;
      for (const box of d.querySelectorAll('[data-error]')) {
        box.textContent = '';
        box.hidden = true;
      }
      d.showModal();
      const first = d.querySelector('select[name], input[name]');
      if (first) first.focus();
    });
  }
  for (const d of document.querySelectorAll('dialog')) {
    for (const b of d.querySelectorAll('button[data-close]')) {
      b.addEventListener('click', () => d.close());
    }
    d.addEventListener('click', (e) => {
      if (e.target === d) d.close();
    });
  }
  const changePreviewSize = () => {
    if (!state.widgetsPage) return;
    let w = Math.round(Number(el('preview-width').value));
    let h = Math.round(Number(el('preview-height').value));
    w = Number.isFinite(w) && w >= 1 ? Math.min(w, Math.max(1, state.width)) : Math.max(1, state.width);
    h = Number.isFinite(h) && h >= 1 ? Math.min(h, Math.max(1, state.height)) : Math.max(1, state.height);
    state.size = [w, h];
    renderWidgetInspector();
    updateWhere();
    updateURL();
    schedulePreview();
  };
  on('preview-width', 'change', changePreviewSize);
  on('preview-height', 'change', changePreviewSize);
  on('preview-width', 'keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); changePreviewSize(); }
  });
  on('preview-height', 'keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); changePreviewSize(); }
  });
  on('palette-filter', 'input', () => {
    state.filter = el('palette-filter').value;
    renderPalette();
  });
  // The palette answers to the keyboard: / focuses the filter, the arrow keys
  // walk the entries and Enter places the focused one (ADR 0152).
  const paletteButtons = () => Array.from(el('palette').querySelectorAll('button.widget'));
  on('palette-filter', 'keydown', (e) => {
    if (e.key !== 'ArrowDown') return;
    const first = paletteButtons()[0];
    if (!first) return;
    e.preventDefault();
    first.focus();
  });
  on('palette', 'keydown', (e) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const list = paletteButtons();
    const at = list.indexOf(document.activeElement);
    if (at < 0) return;
    const next = list[at + (e.key === 'ArrowDown' ? 1 : -1)];
    if (!next) return;
    e.preventDefault();
    next.focus();
  });
  document.addEventListener('keydown', (e) => {
    const tag = (e.target.tagName || '').toLowerCase();
    if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return;
    if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
    if (!el('palette-filter')) return;
    e.preventDefault();
    el('palette-filter').focus();
  });
  // The Cells toggle over the board; the choice is remembered (ADR 0074).
  if (el('show-cells')) {
    let saved = '1';
    try {
      saved = localStorage.getItem('paperboy.editor.cells') || '1';
    } catch (e) {
      // storage may be off; the boxes stay visible
    }
    setCellsVisible(saved !== '0');
    on('show-cells', 'click', () => setCellsVisible(cellsHidden()));
  }
  on('undo', 'click', undo);
  on('redo', 'click', redo);
  on('variant-toggle', 'click', async () => {
    if (!hasVariant(state.display)) {
      createVariant();
      return;
    }
    if (variantDiffersFromBase() && !(await pbAsk.confirm({
      title: 'Remove variant for ' + state.display + '?',
      text: 'The display type returns to the base layout.',
      ok: 'Remove variant',
      danger: true,
    }))) return;
    removeVariant();
  });
  window.addEventListener('resize', () => {
    fitBoard();
    applyBoardPreview();
  });
  on('title', 'input', () => {
    if (!state.template) return;
    pushUndo();
    state.title = el('title').value;
    changed();
  });
  on('divider', 'change', () => {
    if (!state.template) return;
    pushUndo();
    state.template.style = state.template.style || {};
    if (el('divider').checked) state.template.style.divider = true;
    else delete state.template.style.divider;
    changed();
  });
  on('show-status-bar', 'change', () => {
    if (!state.template) return;
    pushUndo();
    if (el('show-status-bar').checked) delete state.template.status_bar;
    else state.template.status_bar = false;
    changed();
  });
  on('overflow', 'change', () => {
    if (!state.template || !rowsPage()) return;
    pushUndo();
    state.template.overflow = el('overflow').value || 'strip';
    changed();
  });
  document.addEventListener('keydown', (e) => {
    const typing = /^(INPUT|SELECT|TEXTAREA)$/.test(e.target.tagName);
    if ((e.ctrlKey || e.metaKey) && !typing && !state.widgetsPage && !rowsPage()) {
      const key = e.key.toLowerCase();
      if (key === 'z' && !e.shiftKey) {
        e.preventDefault();
        undo();
        return;
      }
      if ((key === 'z' && e.shiftKey) || key === 'y') {
        e.preventDefault();
        redo();
        return;
      }
    }
    if (e.key === 'Escape') {
      if (state.placing) {
        state.placing = null;
        state.placingTarget = null;
        state.dropTarget = null;
        clearDropMarker();
        renderPalette();
        renderBoard();
      } else if (rowsPage()) {
        if (state.selected >= 0) select(-1);
      } else {
        clearSelection();
      }
      return;
    }
    if (!typing && (e.key === 'Delete' || e.key === 'Backspace')) {
      if (rowsPage() && state.selected >= 0) {
        e.preventDefault();
        removeCell();
      } else if (!rowsPage() && !state.widgetsPage && state.selectedPath) {
        e.preventDefault();
        removeSelectedLeaf();
      }
    }
  });
  // Copy and paste use the events and their clipboardData, not
  // navigator.clipboard, so they also work over plain HTTP (issue #651).
  document.addEventListener('copy', copyCell);
  document.addEventListener('paste', pasteCell);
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
