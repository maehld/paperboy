// Structured editor for declared plugin config lists, maps, objects and
// choices (ADR 0269). The server-rendered YAML textarea stays visible and
// usable without JavaScript; with JavaScript this replaces it and writes the
// JSON form of the value back into the textarea on every edit.
(() => {
  'use strict';

  const isMap = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
  const isScalar = (v) => typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean';

  function clone(v) {
    return v === undefined ? undefined : JSON.parse(JSON.stringify(v));
  }

  function typeLabel(schema) {
    if (!schema) return 'Text';
    if (schema.title) return schema.title;
    switch (schema.type) {
      case 'string': case 'duration': return 'Text';
      case 'int': case 'float': return 'Number';
      case 'bool': return 'Bool';
      case 'list': return 'List';
      case 'map': case 'object': return 'Map';
      default: return 'Text';
    }
  }

  function kindOf(v) {
    if (Array.isArray(v)) return 'list';
    if (isMap(v)) return 'map';
    if (typeof v === 'number') return 'number';
    if (typeof v === 'boolean') return 'bool';
    return 'string';
  }

  function defaultFor(schema) {
    if (!schema) return '';
    if (Array.isArray(schema.one_of) && schema.one_of.length) return defaultFor(schema.one_of[0]);
    switch (schema.type) {
      case 'list': return [];
      case 'map': case 'object': return {};
      case 'bool': return false;
      case 'int': case 'float': case 'number': return typeof schema.default === 'number' ? schema.default : 0;
      default: return '';
    }
  }

  function matchesSchema(schema, v) {
    if (!schema) return true;
    if (Array.isArray(schema.one_of) && schema.one_of.length) {
      return schema.one_of.some((alt) => matchesSchema(alt, v));
    }
    if (v === undefined) return false;
    switch (schema.type) {
      case 'string': case 'duration': return typeof v === 'string';
      case 'int': case 'float': return typeof v === 'number';
      case 'bool': return typeof v === 'boolean';
      case 'list': return Array.isArray(v);
      case 'map': case 'object': return isMap(v);
      default: return true;
    }
  }

  function button(text, className, title) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = className || '';
    b.textContent = text;
    if (title) {
      b.title = title;
      b.setAttribute('aria-label', title);
    }
    return b;
  }

  const SVG_NS = 'http://www.w3.org/2000/svg';

  // trashButton uses the shared trash pictogram of the project (editor-page).
  function trashButton(label) {
    const b = button('', 'icon-btn remove', label);
    const svg = document.createElementNS(SVG_NS, 'svg');
    svg.setAttribute('aria-hidden', 'true');
    svg.setAttribute('focusable', 'false');
    const use = document.createElementNS(SVG_NS, 'use');
    use.setAttribute('href', '#i-trash');
    svg.appendChild(use);
    b.appendChild(svg);
    return b;
  }

  function hint(text) {
    const p = document.createElement('p');
    p.className = 'cv-hint';
    p.textContent = text;
    return p;
  }

  function renderValueEditor(schema, initial, opts) {
    const optional = !!(opts && opts.optional);
    const onChange = (opts && opts.onChange) || (() => {});
    let value = initial;
    let chosen = -1;

    function findChoice(v) {
      if (!Array.isArray(schema.one_of) || !schema.one_of.length) return 0;
      const i = schema.one_of.findIndex((alt) => matchesSchema(alt, v));
      return i >= 0 ? i : 0;
    }

    // A one_of value chooses one alternative; its child edits the value.
    if (Array.isArray(schema.one_of) && schema.one_of.length) {
      chosen = findChoice(value);
      const box = document.createElement('div');
      box.className = 'cv-node cv-oneof';
      function drawOneOf() {
        box.innerHTML = '';
        box.classList.toggle('cv-inline', ['string', 'duration', 'int', 'float', 'bool'].includes(schema.one_of[chosen].type));
        if (schema.one_of.length > 1) {
          const select = document.createElement('select');
          select.className = 'cv-kind';
          select.setAttribute('aria-label', 'Value type');
          schema.one_of.forEach((alt, i) => {
            const o = document.createElement('option');
            o.value = String(i);
            o.textContent = typeLabel(alt) + (alt.type === 'object' && alt.fields ? ' { ' + Object.keys(alt.fields).join(', ') + ' }' : '');
            o.selected = i === chosen;
            select.appendChild(o);
          });
          select.addEventListener('change', () => {
            chosen = Number(select.value);
            value = defaultFor(schema.one_of[chosen]);
            onChange(value);
            drawOneOf();
          });
          box.appendChild(select);
        }
        const child = renderSchema(schema.one_of[chosen], value, {
          optional,
          onChange: (v) => { value = v; onChange(v); },
        });
        box.appendChild(child);
      }
      drawOneOf();
      return box;
    }

    switch (schema.type) {
      case 'list':
        if (schema.items) return renderList(schema.items, value, optional, onChange);
        return renderAny(value, optional, onChange);
      case 'map':
        return renderMap(value, schema.values || { type: 'any' }, onChange);
      case 'object':
        if (!schema.fields || !Object.keys(schema.fields).length) return renderMap(value, { type: 'any' }, onChange);
        return renderObject(schema, value, onChange);
      case 'bool':
        return renderBool(schema, value, optional, onChange);
      case 'string': case 'duration':
        return renderString(schema, value, optional, onChange);
      case 'int': case 'float':
        return renderNumber(schema, value, optional, onChange);
      default:
        return renderAny(value, optional, onChange);
    }
  }

  function renderSchema(schema, initial, opts) {
    return renderValueEditor(schema || { type: 'any' }, initial, opts);
  }

  function renderString(schema, initial, optional, onChange) {
    if (Array.isArray(schema.enum) && schema.enum.length) {
      const select = document.createElement('select');
      select.className = 'cv-control';
      const none = document.createElement('option');
      none.value = '';
      let noneLabel = optional ? 'default' : 'choose';
      if (optional && schema.default !== undefined && schema.default !== null) {
        noneLabel = 'default (' + String(schema.default) + ')';
      }
      none.textContent = noneLabel;
      select.appendChild(none);
      const current = initial === undefined || initial === null ? '' : String(initial);
      let known = false;
      for (const e of schema.enum) {
        const o = document.createElement('option');
        o.value = String(e);
        o.textContent = (schema.enum_labels && schema.enum_labels[String(e)]) || String(e);
        if (current === String(e)) {
          o.selected = true;
          known = true;
        }
        select.appendChild(o);
      }
      if (current !== '' && !known) {
        const o = document.createElement('option');
        o.value = current;
        o.textContent = current + ' (not available)';
        o.selected = true;
        select.appendChild(o);
      }
      select.addEventListener('change', () => {
        if (select.value === '') {
          onChange(optional ? undefined : '');
          return;
        }
        const picked = schema.enum.find((e) => String(e) === select.value);
        onChange(picked === undefined ? select.value : picked);
      });
      return select;
    }
    const input = document.createElement('input');
    input.type = 'text';
    input.className = 'cv-control';
    input.autocomplete = 'off';
    input.spellcheck = false;
    input.value = typeof initial === 'string' ? initial : (initial === undefined || initial === null ? '' : String(initial));
    if (schema.description) input.title = schema.description;
    if (schema.default !== undefined && schema.default !== null) input.placeholder = String(schema.default);
    input.addEventListener('input', () => {
      onChange(input.value === '' && optional ? undefined : input.value);
    });
    return input;
  }

  function renderNumber(schema, initial, optional, onChange) {
    if (Array.isArray(schema.enum) && schema.enum.length) {
      return renderString(schema, initial, optional, onChange);
    }
    const input = document.createElement('input');
    input.type = 'number';
    input.className = 'cv-control';
    input.step = schema.type === 'int' ? '1' : 'any';
    if (typeof initial === 'number') input.value = String(initial);
    else if (typeof initial === 'string') input.value = initial;
    if (schema.description) input.title = schema.description;
    if (schema.default !== undefined && schema.default !== null) input.placeholder = String(schema.default);
    input.addEventListener('input', () => {
      if (input.value === '') {
        onChange(optional ? undefined : 0);
        return;
      }
      const n = Number(input.value);
      onChange(Number.isFinite(n) ? n : input.value);
    });
    return input;
  }

  function renderBool(schema, initial, optional, onChange) {
    const select = document.createElement('select');
    select.className = 'cv-control';
    if (optional) {
      const o = document.createElement('option');
      o.value = '';
      let label = 'default';
      if (schema.default === true || schema.default === false) label = 'default (' + String(schema.default) + ')';
      o.textContent = label;
      o.selected = initial === undefined || initial === null;
      select.appendChild(o);
    }
    const truthy = schema.default === true;
    for (const v of [true, false]) {
      const o = document.createElement('option');
      o.value = String(v);
      o.textContent = String(v);
      if (initial === undefined || initial === null) {
        o.selected = !optional && v === truthy;
      } else {
        o.selected = initial === v;
      }
      select.appendChild(o);
    }
    select.addEventListener('change', () => {
      if (select.value === '') onChange(undefined);
      else onChange(select.value === 'true');
    });
    return select;
  }

  function renderList(itemSchema, initial, optional, onChange) {
    let items = Array.isArray(initial) ? initial.slice() : (initial === undefined || initial === null ? [] : [initial]);
    const box = document.createElement('div');
    box.className = 'cv-node cv-list value-list';

    function emit() {
      onChange(items.slice());
    }

    function drawList() {
      box.innerHTML = '';
      const list = document.createElement('div');
      list.className = 'value-list';
      items.forEach((item, i) => {
        const card = document.createElement('div');
        card.className = 'value-card';
        const row = document.createElement('div');
        row.className = 'value-card-row';
        const index = document.createElement('span');
        index.className = 'value-index';
        index.textContent = String(i + 1);
        row.appendChild(index);
        row.appendChild(renderSchema(itemSchema, item, {
          optional: false,
          onChange: (v) => { items[i] = v; emit(); },
        }));
        const tools = document.createElement('div');
        tools.className = 'row-tools';
        const up = button('↑', 'icon-btn', 'Move entry up');
        up.disabled = i === 0;
        up.addEventListener('click', () => {
          [items[i - 1], items[i]] = [items[i], items[i - 1]];
          emit();
          drawList();
        });
        const down = button('↓', 'icon-btn', 'Move entry down');
        down.disabled = i === items.length - 1;
        down.addEventListener('click', () => {
          [items[i + 1], items[i]] = [items[i], items[i + 1]];
          emit();
          drawList();
        });
        const remove = trashButton('Remove entry');
        remove.addEventListener('click', () => {
          items.splice(i, 1);
          emit();
          drawList();
        });
        tools.append(up, down, remove);
        row.appendChild(tools);
        card.appendChild(row);
        list.appendChild(card);
      });
      box.appendChild(list);
      const add = button('+', 'icon-btn add-btn', 'Add entry');
      add.addEventListener('click', () => {
        items.push(defaultFor(itemSchema));
        emit();
        drawList();
      });
      box.appendChild(add);
    }
    drawList();
    return box;
  }

  function mapEntries(initial) {
    if (!isMap(initial)) return [];
    return Object.keys(initial).map((key) => ({ key, value: initial[key] }));
  }

  function mapValue(entries) {
    const out = {};
    for (const e of entries) {
      const key = String(e.key === undefined || e.key === null ? '' : e.key);
      if (key === '') continue;
      out[key] = e.value;
    }
    return out;
  }

  function renderMap(initial, valueSchema, onChange) {
    let entries = mapEntries(initial);
    const box = document.createElement('div');
    box.className = 'cv-node cv-map value-list';

    function emit() {
      onChange(mapValue(entries));
    }

    function drawMap() {
      box.innerHTML = '';
      const list = document.createElement('div');
      list.className = 'value-list';
      entries.forEach((entry, i) => {
        const card = document.createElement('div');
        card.className = 'value-card';
        const row = document.createElement('div');
        row.className = 'value-card-row cv-map-row';
        const key = document.createElement('input');
        key.className = 'cv-key';
        key.type = 'text';
        key.autocomplete = 'off';
        key.spellcheck = false;
        key.placeholder = 'key';
        key.setAttribute('aria-label', 'Map key');
        key.value = String(entry.key);
        key.addEventListener('input', () => {
          entry.key = key.value;
          emit();
        });
        row.appendChild(key);
        row.appendChild(renderSchema(valueSchema, entry.value, {
          optional: false,
          onChange: (v) => { entry.value = v; emit(); },
        }));
        const tools = document.createElement('div');
        tools.className = 'row-tools';
        const up = button('↑', 'icon-btn', 'Move entry up');
        up.disabled = i === 0;
        up.addEventListener('click', () => {
          [entries[i - 1], entries[i]] = [entries[i], entries[i - 1]];
          emit();
          drawMap();
        });
        const down = button('↓', 'icon-btn', 'Move entry down');
        down.disabled = i === entries.length - 1;
        down.addEventListener('click', () => {
          [entries[i + 1], entries[i]] = [entries[i], entries[i + 1]];
          emit();
          drawMap();
        });
        const remove = trashButton('Remove entry');
        remove.addEventListener('click', () => {
          entries.splice(i, 1);
          emit();
          drawMap();
        });
        tools.append(up, down, remove);
        row.appendChild(tools);
        card.appendChild(row);
        list.appendChild(card);
      });
      box.appendChild(list);
      const add = button('+', 'icon-btn add-btn', 'Add entry');
      add.addEventListener('click', () => {
        entries.push({ key: '', value: defaultFor(valueSchema) });
        drawMap();
      });
      box.appendChild(add);
    }
    drawMap();
    return box;
  }

  function renderObject(schema, initial, onChange) {
    const value = isMap(initial) ? Object.assign({}, initial) : {};
    const box = document.createElement('div');
    box.className = 'cv-node cv-object cv-fields';
    for (const key of Object.keys(schema.fields).sort()) {
      const field = schema.fields[key];
      const row = document.createElement('div');
      row.className = 'cv-field';
      const label = document.createElement('span');
      label.className = 'cv-label' + (field.required ? ' req' : '');
      label.textContent = field.title || key;
      if (field.required) {
        const star = document.createElement('span');
        star.className = 'req';
        star.textContent = ' *';
        label.appendChild(star);
      }
      if (field.description) label.title = field.description;
      row.appendChild(label);
      const control = document.createElement('div');
      control.className = 'cv-field-control';
      const child = renderSchema(field, value[key], {
        optional: true,
        onChange: (v) => {
          if (v === undefined) delete value[key];
          else value[key] = v;
          onChange(value);
        },
      });
      control.appendChild(child);
      if (field.description) control.appendChild(hint(field.description));
      row.appendChild(control);
      box.appendChild(row);
    }
    return box;
  }

  function renderAny(initial, optional, onChange) {
    let value = initial;
    let kind = kindOf(value);
    const box = document.createElement('div');
    box.className = 'cv-node cv-any';
    const head = document.createElement('div');
    head.className = 'cv-any-head';
    const select = document.createElement('select');
    select.className = 'cv-kind';
    select.setAttribute('aria-label', 'Value type');
    for (const [k, label] of [
      ['string', 'Text'],
      ['number', 'Number'],
      ['bool', 'Bool'],
      ['list', 'List'],
      ['map', 'Map'],
    ]) {
      const o = document.createElement('option');
      o.value = k;
      o.textContent = label;
      o.selected = k === kind;
      select.appendChild(o);
    }
    head.appendChild(select);
    const body = document.createElement('div');
    body.className = 'cv-any-body';
    box.append(head, body);

    function set(v) {
      value = v;
      onChange(v);
    }

    function drawAny() {
      body.innerHTML = '';
      box.classList.toggle('cv-inline', ['string', 'number', 'bool'].includes(kind));
      if (kind === 'string') {
        const input = document.createElement('input');
        input.type = 'text';
        input.className = 'cv-control';
        input.autocomplete = 'off';
        input.spellcheck = false;
        input.value = typeof value === 'string' ? value : (value === undefined || value === null ? '' : String(value));
        input.addEventListener('input', () => set(input.value === '' && optional ? undefined : input.value));
        body.appendChild(input);
      } else if (kind === 'number') {
        const input = document.createElement('input');
        input.type = 'number';
        input.className = 'cv-control';
        input.step = 'any';
        input.value = typeof value === 'number' ? String(value) : (value === undefined ? '' : String(value));
        input.addEventListener('input', () => {
          if (input.value === '') set(optional ? undefined : 0);
          else {
            const n = Number(input.value);
            set(Number.isFinite(n) ? n : input.value);
          }
        });
        body.appendChild(input);
      } else if (kind === 'bool') {
        const s = document.createElement('select');
        s.className = 'cv-control';
        for (const v of [true, false]) {
          const o = document.createElement('option');
          o.value = String(v);
          o.textContent = String(v);
          o.selected = value === v;
          s.appendChild(o);
        }
        if (typeof value !== 'boolean') {
          s.value = String(!!value);
        }
        s.addEventListener('change', () => set(s.value === 'true'));
        body.appendChild(s);
      } else if (kind === 'list') {
        body.appendChild(renderList({ type: 'any' }, value, false, (v) => {
          value = v;
          onChange(v);
        }));
      } else {
        body.appendChild(renderMap(value, { type: 'any' }, (v) => {
          value = v;
          onChange(v);
        }));
      }
    }

    select.addEventListener('change', () => {
      kind = select.value;
      value = defaultFor({ type: kind });
      set(value);
      drawAny();
    });
    drawAny();
    return box;
  }

  function enhance(root) {
    if (!root || root.dataset.enhanced === '1') return null;
    let schema = {};
    let value = null;
    try {
      schema = JSON.parse(root.dataset.schema || '{}');
    } catch (e) {
      return null;
    }
    try {
      value = JSON.parse(root.dataset.value || 'null');
    } catch (e) {
      value = null;
    }
    const textarea = root.querySelector('textarea');
    if (!textarea) return null;
    root.dataset.enhanced = '1';
    const mount = document.createElement('div');
    mount.className = 'cv-editor';
    const sync = (model) => {
      const text = JSON.stringify(model);
      textarea.value = text === undefined ? '' : text;
    };
    const editor = renderSchema(schema, value, {
      optional: true,
      onChange: (model) => sync(model),
    });
    mount.appendChild(editor);
    textarea.hidden = true;
    root.appendChild(mount);
    return { textarea, editor };
  }

  function enhanceAll() {
    for (const root of document.querySelectorAll('.value-editor[data-schema]')) {
      enhance(root);
    }
  }

  window.pbConfigValue = { enhance, enhanceAll };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', enhanceAll);
  } else {
    enhanceAll();
  }
})();
