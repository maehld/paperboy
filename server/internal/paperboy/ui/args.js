// The argument fields of one cell or header part, built from the plugin
// description. The page editor and the display type editor share this file, so
// an argument looks and behaves the same in both (ADR 0168).
(() => {
  'use strict';
  let descSeq = 0;

  // enumLabel is the display text of an enum value; the stored value stays
  // the key, and plugins without labels keep the key as the label.
  function enumLabel(arg, value) {
    const key = String(value);
    return (arg && arg.enum_labels && arg.enum_labels[key]) || key;
  }

  // argChoices returns the allowed values of an argument. An argument with
  // depends_on and enum_by takes its choices from the sibling argument's
  // current value (or its declared default). A missing entry means no choices,
  // not every value.
  function argChoices(arg, cell, args) {
    if (arg && arg.enum_by && arg.depends_on) {
      let value = cell.args ? cell.args[arg.depends_on] : undefined;
      if (value === undefined && args[arg.depends_on]) value = args[arg.depends_on].default;
      if (value === undefined || value === null) return [];
      const list = arg.enum_by[String(value)];
      return Array.isArray(list) ? list : [];
    }
    return Array.isArray(arg && arg.enum) ? arg.enum : [];
  }

  function jsonOrString(s) {
    try {
      return JSON.parse(s);
    } catch (e) {
      return s;
    }
  }

  function argValue(raw, arg) {
    const type = arg && arg.type;
    if (type === 'string' || type === 'duration') return raw;
    if (type === 'list') {
      if (Array.isArray(raw)) return raw.map((s) => jsonOrString(String(s)));
      return raw.split(',').map((s) => s.trim()).filter((s) => s !== '').map(jsonOrString);
    }
    return jsonOrString(raw);
  }

  function setArg(cell, name, raw, arg, change) {
    if (!arg || arg.type !== 'bool') {
      if (raw === '' || raw === null || (Array.isArray(raw) && raw.length === 0)) delete cell.args[name];
      else cell.args[name] = argValue(raw, arg);
      (change || (() => {}))();
      return;
    }
    // A bool that differs from its declared default is written out, so an
    // unchecked box can still mean false for a default of true.
    const value = raw === true;
    const fallback = arg.default === true;
    if (value === fallback) delete cell.args[name];
    else cell.args[name] = value;
    (change || (() => {}))();
  }

  // valueText shows a stored argument value as JSON, so a string stays
  // distinct from a bool with the same text.
  function valueText(value) {
    const text = JSON.stringify(value);
    return text === undefined ? String(value) : text;
  }

  // renderUnknown lists the stored arguments that the plugin does not offer.
  // They stay in the file until the operator removes them, so a stopped or
  // older plugin never loses a value (issue #633).
  function renderUnknown(box, c, args, change, rerender) {
    const names = Object.keys(c.args)
      .filter((name) => !Object.prototype.hasOwnProperty.call(args, name)).sort();
    if (!names.length) return;
    const h = document.createElement('h4');
    h.textContent = 'Not offered by the plugin';
    box.appendChild(h);
    for (const name of names) {
      const wrap = document.createElement('div');
      wrap.className = 'arg';
      const label = document.createElement('span');
      label.className = 'name';
      label.textContent = name;
      const value = document.createElement('span');
      value.className = 'desc';
      value.textContent = 'value: ' + valueText(c.args[name]);
      const remove = document.createElement('button');
      remove.type = 'button';
      remove.textContent = 'Remove';
      remove.title = 'Remove ' + name;
      remove.setAttribute('aria-label', 'Remove ' + name);
      remove.addEventListener('click', () => {
        delete c.args[name];
        change();
        rerender();
      });
      wrap.append(label, value, remove);
      box.appendChild(wrap);
    }
    const hint = document.createElement('p');
    hint.className = 'warn';
    hint.textContent = names.length === 1
      ? 'The plugin does not offer this argument; the cell may show an error until it is removed.'
      : 'The plugin does not offer these arguments; the cell may show an error until they are removed.';
    box.appendChild(hint);
  }

  // render draws one field per declared argument. A bool is a checkbox, an
  // enum a select, a fixed list a row of checkboxes, everything else a text
  // field. change() records the edit; rerender() rebuilds the surrounding
  // panel when a control needs the new value in its own markup.
  function render(box, c, args, opts) {
    const rebuild = !!(opts && opts.rebuild);
    const change = (opts && opts.change) || (() => {});
    const rerender = (opts && opts.rerender) || (() => {});
    c.args = c.args || {};
    // A dependent argument follows the field it depends on. DFS keeps every
    // dependency before its dependents and siblings in alphabetical order.
    const isDependency = (name) => Object.keys(args).some((key) => args[key] && args[key].depends_on === name);
    const argChanged = (name) => { if (rebuild || isDependency(name)) rerender(); };
    const sorted = Object.keys(args).sort();
    const names = [];
    const seen = new Set();
    const visiting = new Set();
    const visit = (name) => {
      if (seen.has(name) || visiting.has(name)) return;
      visiting.add(name);
      const dep = args[name] && args[name].depends_on;
      if (dep && dep !== name && Object.prototype.hasOwnProperty.call(args, dep)) visit(dep);
      visiting.delete(name);
      seen.add(name);
      names.push(name);
    };
    for (const name of sorted) visit(name);
    if (names.length && !(opts && opts.heading === false)) {
      const h = document.createElement('h4');
      h.textContent = (opts && opts.heading) || 'Arguments';
      box.appendChild(h);
    }
    for (const name of names) {
      const arg = args[name];
      const wrap = document.createElement('div');
      wrap.className = 'arg';
      const label = document.createElement('span');
      label.className = 'name';
      label.textContent = name + (arg.required ? ' *' : '');
      if (arg.description) label.title = arg.description;
      wrap.appendChild(label);
      const current = c.args[name];
      const dynamic = !!(arg.enum_by && arg.depends_on);
      const choices = argChoices(arg, c, args);
      const constrained = dynamic || (Array.isArray(arg.enum) && arg.enum.length > 0);
      let control;
      if (arg.type === 'bool') {
        control = document.createElement('input');
        control.type = 'checkbox';
        control.checked = current === undefined ? arg.default === true : current === true;
        control.addEventListener('change', () => {
          setArg(c, name, control.checked, arg, change);
          argChanged(name);
        });
      } else if (constrained) {
        if (arg.type !== 'list') {
          control = document.createElement('select');
          const none = document.createElement('option');
          none.value = '';
          // An argument may label its empty value, e.g. the device that shows
          // the page (ADR 0123).
          none.textContent = enumLabel(arg, '') ||
            (arg.default === undefined || arg.default === null ? 'default' : 'default (' + arg.default + ')');
          control.appendChild(none);
          for (const value of choices) {
            const option = document.createElement('option');
            option.value = String(value);
            option.textContent = enumLabel(arg, value);
            control.appendChild(option);
          }
          // A stored value that is no longer configured stays visible, so the
          // select does not show the empty value for a page that names it.
          const stored = current === undefined || current === null ? '' : String(current);
          if (stored !== '' && !choices.some((v) => String(v) === stored)) {
            const option = document.createElement('option');
            option.value = stored;
            option.textContent = stored + (dynamic ? ' (not available)' : ' (not configured)');
            control.appendChild(option);
          }
          control.value = stored;
          control.addEventListener('change', () => {
            if (control.value === '') setArg(c, name, '', arg, change);
            else {
              const chosen = choices.find((v) => String(v) === control.value);
              c.args[name] = chosen === undefined ? control.value : chosen;
              change();
            }
            argChanged(name);
          });
        } else {
          // A list with a fixed or dependent set: one check box per value in
          // two columns, with a select all/none bar when the list is long
          // enough to need it.
          control = document.createElement('div');
          control.className = 'checks';
          control.setAttribute('role', 'group');
          control.setAttribute('aria-label', name);
          const chosen = (Array.isArray(current) ? current : Array.isArray(arg.default) ? arg.default : []).map(String);
          // A stored value that is no longer configured keeps its box, so the
          // page does not lose it unnoticed (ADR 0123).
          const baseChoices = choices.map(String);
          const list = baseChoices.slice();
          for (const value of chosen) {
            if (value !== '' && !list.includes(value)) list.push(value);
          }
          const grid = document.createElement('div');
          grid.className = 'checks-grid';
          const boxes = [];
          let count = null;
          for (const value of list) {
            const item = document.createElement('label');
            item.className = 'check';
            const box2 = document.createElement('input');
            box2.type = 'checkbox';
            box2.value = String(value);
            box2.checked = chosen.includes(String(value));
            const text = document.createElement('span');
            text.textContent = enumLabel(arg, value);
            if (!baseChoices.includes(String(value))) {
              text.textContent += dynamic ? ' (not available)' : ' (not configured)';
            }
            text.title = String(value);
            item.append(box2, text);
            grid.appendChild(item);
            boxes.push(box2);
          }
          const pick = () => {
            const picked = boxes.filter((i) => i.checked).map((i) => i.value);
            if (count) count.textContent = picked.length + ' of ' + boxes.length;
            // An empty pick stays an empty list when the arg has a default, so
            // "None" means none and not "show the defaults again".
            if (picked.length === 0 && Array.isArray(arg.default)) {
              c.args[name] = [];
              change();
              argChanged(name);
              return;
            }
            setArg(c, name, picked, arg, change);
            argChanged(name);
          };
          if (list.length > 3) {
            const bar = document.createElement('div');
            bar.className = 'checks-bar';
            count = document.createElement('span');
            count.className = 'checks-count';
            count.textContent = chosen.length + ' of ' + list.length;
            const actions = document.createElement('span');
            actions.className = 'checks-actions';
            for (const [label, title, on] of [['All', 'Select all values', true], ['None', 'Clear the selection', false]]) {
              const button = document.createElement('button');
              button.type = 'button';
              button.textContent = label;
              button.title = title;
              button.addEventListener('click', () => {
                for (const box2 of boxes) box2.checked = on;
                pick();
              });
              actions.appendChild(button);
            }
            bar.append(count, actions);
            control.appendChild(bar);
          }
          control.appendChild(grid);
          // No checked box means the device that shows the page; the plugin's
          // label for the empty value says so (ADR 0123).
          if (arg.enum_labels && arg.enum_labels['']) {
            const note = document.createElement('span');
            note.className = 'desc';
            note.textContent = 'none: ' + arg.enum_labels[''];
            control.appendChild(note);
          }
          for (const box2 of boxes) box2.addEventListener('change', pick);
        }
      } else {
        control = null;
      }
      if (!control) {
        control = document.createElement('input');
        control.type = 'text';
        control.autocomplete = 'off';
        if (arg.default !== undefined && arg.default !== null) control.placeholder = String(arg.default);
        if (Array.isArray(current)) control.value = current.join(', ');
        else if (current !== undefined) control.value = String(current);
        control.addEventListener('input', () => setArg(c, name, control.value, arg, change));
        if (rebuild || isDependency(name)) control.addEventListener('change', () => argChanged(name));
      }
      wrap.appendChild(control);
      if (arg.description) {
        const desc = document.createElement('span');
        desc.className = 'arg-desc';
        desc.id = 'arg-desc-' + (++descSeq);
        desc.textContent = arg.description;
        control.setAttribute('aria-describedby', desc.id);
        wrap.appendChild(desc);
      }
      box.appendChild(wrap);
    }
    // The description is the only source for the offered names, so an
    // unknown description or widget shows no removal either.
    if (opts && opts.known === true) renderUnknown(box, c, args, change, rerender);
  }

  window.pbArgs = { render: render, argValue: argValue, setArg: setArg, enumLabel: enumLabel, argChoices: argChoices, jsonOrString: jsonOrString };
})();
