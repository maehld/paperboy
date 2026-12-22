// Device editor for Paperboy (ADR 0070). Vanilla JavaScript, no build step: the
// device model comes from the device API, and edits stay in the browser until
// Save writes devices/<id>.yaml with the hash it was read with.
(() => {
  'use strict';

  const el = (id) => document.getElementById(id);
  const start = JSON.parse(el('device-data').textContent);

  const state = {
    id: start.id,
    isNew: !!start.new,
    displays: start.displays || [],
    displayKinds: start.display_kinds || {},
    plans: start.plans || [],
    defaults: { refresh: start.refresh || '' },
    device: empty(),
    hash: '',
    readOnly: false,
    dirty: false,
    revision: 0, // counts edits so a pending save does not replace newer ones
    rename: start.rename || null,
    pairing: null, // set by the API: whether the display may take a key (ADR 0109)
    firmwareVersions: [], // image versions on disk, with whether this device can use them (ADR 0188)
    hardware: '', // last hardware the device reported, used for its settings section
  };

  function empty() {
    return {
      display_type: '',
      protocol: '',
      status_bar: '',
      mac: '',
      plan: '',
      refresh: '',
      alert_methods: 'none',
      touch: false,
      power: '',
      rotation: null,
      firmware: '',
      panel_invert: '',
      panel_gray4_waveform: '',
      panel_mono_waveform: '',
      touch_wake: '',
      motion_wake: '',
    };
  }

  // ---- status ----

  function setStatus(message, kind) {
    const s = el('status');
    s.textContent = message || '';
    s.className = 'status' + (kind ? ' ' + kind : '');
  }

  function updateWhere() {
    el('where').textContent =
      'config/devices/' + state.id + '.yaml' + (state.dirty ? ' · unsaved changes' : '');
  }

  function updateSave() {
    el('save').disabled = state.readOnly || (state.isNew && !state.device.mac);
    el('delete').hidden = state.isNew;
    el('rename').hidden = state.isNew || !state.rename;
    // A code on the panel is the moment to pair; without one the button stays
    // for a display that has not registered yet (ADR 0109).
    const p = state.pairing;
    el('pair').hidden = state.isNew || !p || !p.mac || (!p.waiting && p.paired);
  }

  function changed() {
    state.dirty = true;
    state.revision++;
    setStatus('unsaved changes', '');
    updateWhere();
    updateSave();
  }

  // ---- form ----

  function option(select, value, label) {
    const o = document.createElement('option');
    o.value = value;
    o.textContent = label;
    select.appendChild(o);
    return o;
  }

  function buildSelects() {
    // alert_methods is a list in the file and one choice in the form (ADR 0132).
    // "none" writes no key, because an unset list is the silent default.
    const alertMethods = el('alert_methods');
    option(alertMethods, 'both', 'both (beep and blink)');
    option(alertMethods, 'beep', 'beep only');
    option(alertMethods, 'blink', 'blink only');
    option(alertMethods, 'none', 'none (silent)');

    const power = el('power');
    option(power, '', "the display type's setting");
    option(power, 'auto', 'auto');
    option(power, 'battery', 'battery');
    option(power, 'mains', 'mains');

    const rotation = el('rotation');
    option(rotation, '', "the display type's setting");
    option(rotation, '0', '0° (as the firmware is built)');
    option(rotation, '90', '90° clockwise');
    option(rotation, '180', '180°');
    option(rotation, '270', '270° clockwise');

    const statusBar = el('status_bar');
    option(statusBar, '', 'above the grid (default)');
    option(statusBar, 'footer', 'below the grid');

    const triBoolean = (select, onLabel, offLabel) => {
      option(select, '', "the device's stored setting");
      option(select, 'true', onLabel);
      option(select, 'false', offLabel);
    };
    triBoolean(el('panel_invert'), 'on (inverted polarity)', 'off (normal polarity)');
    triBoolean(el('touch_wake'), 'on (wake from deep sleep on touch)', 'off (buttons and timer only)');
    triBoolean(el('motion_wake'), 'on (sync on motion)', 'off (buttons, touch and timer only)');

    const gray4 = el('panel_gray4_waveform');
    option(gray4, '', "the device's stored setting");
    option(gray4, 'register', 'register grayscale LUT');
    option(gray4, 'otp', 'panel OTP grayscale');

    const mono = el('panel_mono_waveform');
    option(mono, '', "the device's stored setting");
    option(mono, 'register', 'register binary LUT');
    option(mono, 'otp', 'panel OTP waveform');

    el('refresh').placeholder = 'default ' + (state.defaults.refresh || '5m');
    el('refresh-note').textContent =
      'Default: ' + (state.defaults.refresh || '5m') + '; a plan refresh window may override it.';
  }

  // fillFirmware offers the newest image, hold and the versions on disk. A
  // version without an image for this hardware, and a stored pin without an
  // image, stay visible instead of vanishing from the form (ADR 0188).
  function fillFirmware() {
    const firmware = el('firmware');
    firmware.textContent = '';
    option(firmware, '', 'offer updates (newest image)');
    option(firmware, 'hold', 'hold');
    const known = new Set();
    for (const v of state.firmwareVersions || []) {
      const value = 'v' + v.version;
      known.add(value);
      option(firmware, value, value + (v.image ? '' : ' · no image for this hardware'));
    }
    const current = firmwareValue(state.device.firmware);
    if (current && current !== 'hold' && !known.has(current)) {
      option(firmware, current, current + ' · no image on disk');
    }
  }

  // firmwareValue gives the option value of a stored pin: the file accepts
  // "1.2.3" and "v1.2.3", the select uses the v form.
  function firmwareValue(pin) {
    if (!pin || pin === 'hold') return pin || '';
    return 'v' + String(pin).replace(/^v/, '');
  }

  // deviceSettings returns the settings family of the hardware (ADR 0241,
  // 0242): E1001 has panel waveforms, Sticky and E1003 have touch wake and
  // Sticky also has motion wake. The reported hardware is the only source;
  // before the first sync the section stays hidden.
  function deviceSettings() {
    const kind = String(state.hardware || '').toLowerCase();
    if (kind === 'e1001') {
      return { kind: 'panel', title: 'E1001 panel settings' };
    }
    if (kind === 'sticky') {
      return { kind: 'touch', title: 'Sticky wake settings' };
    }
    if (kind === 'e1003') {
      return { kind: 'touch', title: 'E1003 touch settings' };
    }
    return { kind: '', title: '' };
  }

  // updateDeviceSettings shows only the section of the device's hardware and
  // names it for that hardware.
  function updateDeviceSettings() {
    const settings = deviceSettings();
    const section = el('device-settings');
    section.hidden = !settings.kind;
    el('device-settings-title').textContent = settings.title;
    el('panel-settings').hidden = settings.kind !== 'panel';
    el('touch-settings').hidden = settings.kind !== 'touch';
    el('motion-setting').hidden = String(state.hardware || '').toLowerCase() !== 'sticky';
  }

  function durations() {
    return [state.device.refresh];
  }
  // updateStatusBar disables the position for a text display, which has no
  // status bar (ADR 0195), and drops a stored footer that cannot apply.
  function updateStatusBar() {
    const text = state.displayKinds[state.device.display_type] === 'text';
    const select = el('status_bar');
    select.disabled = state.readOnly || text;
    if (text) {
      select.value = '';
      state.device.status_bar = '';
    }
  }

  // show fills the form from the model; it is called once per load or save.
  function show() {
    const d = state.device;
    fillDisplays(d.display_type);
    el('status_bar').value = d.status_bar || '';
    el('mac').value = d.mac || '';
    fillPlans(d.plan);
    el('refresh').value = d.refresh || '';
    el('alert_methods').value = d.alert_methods || 'none';
    el('touch').checked = !!d.touch;
    el('power').value = d.power || '';
    el('rotation').value = d.rotation === null || d.rotation === undefined ? '' : String(d.rotation);
    fillFirmware();
    el('firmware').value = firmwareValue(d.firmware);
    el('panel_invert').value = d.panel_invert || '';
    el('panel_gray4_waveform').value = d.panel_gray4_waveform || '';
    el('panel_mono_waveform').value = d.panel_mono_waveform || '';
    el('touch_wake').value = d.touch_wake || '';
    el('motion_wake').value = d.motion_wake || '';
    updateStatusBar();
    updateDeviceSettings();
    updateWhere();
    updateSave();
  }

  // fillPlans rebuilds the plan list; a plan that is not a file any more stays
  // visible instead of silently vanishing from the form.
  function fillPlans(current) {
    const plan = el('plan');
    plan.innerHTML = '';
    option(plan, '', '— no plan: notice page —');
    for (const name of state.plans) option(plan, name, name);
    if (current && !state.plans.includes(current)) option(plan, current, current + ' (no such file)');
    plan.value = current || '';
  }

  // fillDisplays rebuilds the display type list; a display type that is not a
  // file any more stays visible instead of silently vanishing from the form, so
  // its disappearance is what the operator sees (ADR 0079).
  function fillDisplays(current) {
    const display = el('display');
    display.innerHTML = '';
    option(display, '', '— choose a display type —');
    for (const name of state.displays) option(display, name, name);
    if (current && !state.displays.includes(current)) option(display, current, current + ' (no such display type)');
    display.value = current || '';
  }

  // serialize builds the body of PUT /api/devices: only what is set, so the
  // file stays close to what the operator wrote.
  function serialize() {
    const d = state.device;
    const out = { display_type: d.display_type, mac: d.mac };
    for (const key of ['protocol', 'plan', 'power', 'firmware', 'status_bar']) {
      if (d[key]) out[key] = d[key];
    }
    if (d.refresh) out.refresh = d.refresh;
    if (d.alert_methods === 'beep') out.alert_methods = ['beep'];
    else if (d.alert_methods === 'blink') out.alert_methods = ['blink'];
    else if (d.alert_methods === 'both') out.alert_methods = ['beep', 'blink'];
    if (d.touch) out.touch = true;
    if (d.rotation !== null && d.rotation !== undefined && d.rotation !== '') out.rotation = Number(d.rotation);
    if (d.panel_invert === 'true') out.panel_invert = true;
    else if (d.panel_invert === 'false') out.panel_invert = false;
    for (const key of ['panel_gray4_waveform', 'panel_mono_waveform']) {
      if (d[key]) out[key] = d[key];
    }
    if (d.touch_wake === 'true') out.touch_wake = true;
    else if (d.touch_wake === 'false') out.touch_wake = false;
    if (d.motion_wake === 'true') out.motion_wake = true;
    else if (d.motion_wake === 'false') out.motion_wake = false;
    return out;
  }

  // normalize keeps the model in the shape serialize expects.
  function normalize(doc) {
    const d = Object.assign(empty(), doc || {});
    const methods = d.alert_methods;
    d.alert_methods =
      methods === undefined || methods === null || methods.length === 0 ? 'none' :
      methods.length > 1 ? 'both' :
      methods[0] === 'beep' ? 'beep' : 'blink';
    d.rotation = d.rotation === undefined || d.rotation === null || d.rotation === '' ? null : Number(d.rotation);
    d.panel_invert = d.panel_invert === true ? 'true' : d.panel_invert === false ? 'false' : '';
    d.touch_wake = d.touch_wake === true ? 'true' : d.touch_wake === false ? 'false' : '';
    d.motion_wake = d.motion_wake === true ? 'true' : d.motion_wake === false ? 'false' : '';
    return d;
  }

  // ---- load and save ----

  async function load() {
    setStatus('');
    let res;
    try {
      res = await fetch('/api/devices/' + encodeURIComponent(state.id), { cache: 'no-store' });
    } catch (e) {
      setStatus('reading the device failed: ' + e, 'error');
      return;
    }
    if (res.status === 404 && state.isNew) {
      state.device = empty();
      if (start.mac) state.device.mac = start.mac;
      state.hash = '';
      state.dirty = false;
      state.readOnly = false;
      show();
      return;
    }
    if (!res.ok) {
      setStatus(res.status === 404 ? 'the device is gone' : 'reading the device failed (' + res.status + ')', 'error');
      state.readOnly = true;
      state.device = empty();
      show();
      return;
    }
    const doc = await res.json();
    state.hash = doc.hash || '';
    state.pairing = doc.pairing || null;
    state.hardware = doc.hardware || '';
    state.firmwareVersions = doc.firmware_versions || [];
    state.dirty = false;
    state.isNew = false;
    if (doc.error) {
      state.device = empty();
      state.readOnly = true;
      setStatus('this file does not read as a device: ' + doc.error, 'error');
    } else {
      state.device = normalize(doc.device);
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
      res = await fetch('/api/devices/' + encodeURIComponent(state.id), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ hash: state.hash, device: serialize() }),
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
    state.pairing = doc.pairing || null;
    state.hardware = doc.hardware || '';
    state.firmwareVersions = doc.firmware_versions || [];
    state.isNew = false;
    if (changedSince) {
      // The operator kept editing while the request ran: keep the newer draft
      // and the dirty state, but take the hash of the saved file.
      state.dirty = true;
      updateWhere();
      updateSave();
      setStatus('saved ' + new Date().toLocaleTimeString() + '; newer edits are not saved yet', '');
      return;
    }
    state.dirty = false;
    if (doc.device) state.device = normalize(doc.device);
    setStatus('saved ' + new Date().toLocaleTimeString(), 'ok');
    show();
  }

  // rename moves the device file and its state, so the cursor and the battery
  // reading survive; the firmware registers by MAC and does not notice
  // (ADR 0079).
  async function rename() {
    if (state.isNew || !state.rename) return;
    if (state.dirty && !(await pbAsk.confirm({
      title: 'Discard unsaved changes?',
      text: 'The file keeps what is on disk.',
      ok: 'Discard',
    }))) return;
    const id = await pbAsk.text({
      title: 'Rename device',
      label: 'New ID for ' + state.id,
      value: state.id,
      pattern: '[a-z0-9-]{1,40}',
      hint: 'Lower case letters, digits and -.',
    });
    if (!id || id === state.id) return;
    setStatus('renaming…', '');
    let res;
    try {
      res = await fetch(state.rename.url + '?hash=' + encodeURIComponent(state.hash), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: id }),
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
    location.href = '/ui/devices/' + encodeURIComponent(id);
  }

  // pair asks for the code the display shows and hands the confirmation to the
  // server; the display takes its key on its next register (ADR 0109).
  async function pair() {
    const p = state.pairing;
    if (!p || (!p.waiting && p.paired)) return;
    const code = await pbAsk.text({
      title: 'Pair the display',
      label: 'Code on the display ' + p.mac,
      hint: 'The display shows it while it waits for its key.',
      ok: 'Pair',
    });
    if (!code) return;
    setStatus('pairing…', '');
    let res;
    try {
      res = await fetch('/api/state/devices/' + encodeURIComponent(p.mac) + '/pair', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      });
    } catch (e) {
      setStatus('pairing failed: ' + e, 'error');
      return;
    }
    const body = await res.text();
    let doc = {};
    try {
      doc = JSON.parse(body);
    } catch (e) {
      doc.error = body.trim();
    }
    if (!res.ok) {
      setStatus(doc.error || 'pairing failed (' + res.status + ')', 'error');
      return;
    }
    state.pairing.paired = true;
    state.pairing.waiting = false;
    updateSave();
    setStatus('paired — the display registers within a minute', 'ok');
  }

  // remove deletes the file; the server refuses one that changed since it was
  // read (ADR 0073).
  async function remove() {
    if (state.isNew) return;
    const text = 'The device cannot sync until a device file with ' + (state.device.mac || 'its MAC') + ' exists again.' +
      (state.dirty ? '\n\nUnsaved changes are discarded.' : '') +
      '\n\nA copy stays under state/history/.';
    if (!(await pbAsk.confirm({ title: 'Delete devices/' + state.id + '.yaml?', text: text, ok: 'Delete', danger: true }))) return;
    setStatus('deleting…', '');
    let res;
    try {
      res = await fetch('/api/devices/' + encodeURIComponent(state.id) + '?hash=' + encodeURIComponent(state.hash), { method: 'DELETE' });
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
    location.href = '/ui/devices';
  }

  // check catches what the API would reject anyway, so the operator sees it
  // without a round trip.
  function check() {
    const d = state.device;
    if (!d.display_type) return 'choose a display type';
    if (!/^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$/.test(d.mac || '')) return 'the MAC address must look like AA:BB:CC:DD:EE:01';
    if (!state.displays.includes(d.display_type)) return 'display type ' + d.display_type + ' is not configured';
    if (d.status_bar && state.displayKinds[d.display_type] === 'text') return 'a text display has no status bar';
    for (const s of durations()) {
      if (s && !/^\d+(\.\d+)?(ns|us|µs|ms|s|m|h)(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))*$/.test(s)) {
        return 'durations are written like 5m, 30s or 1h' + (s ? ' (got ' + s + ')' : '');
      }
    }
    return '';
  }

  // ---- wiring ----

  function onField(id, key) {
    el(id).addEventListener('change', () => {
      if (state.readOnly) return;
      state.device[key] = el(id).value;
      changed();
    });
  }

  // onCheck is onField for a checkbox: the model carries a real boolean, and
  // false leaves the field out of the file (ADR 0082).
  function onCheck(id, key) {
    el(id).addEventListener('change', () => {
      if (state.readOnly) return;
      state.device[key] = el(id).checked;
      changed();
    });
  }

  el('save').addEventListener('click', save);
  el('delete').addEventListener('click', remove);
  el('rename').addEventListener('click', rename);
  el('pair').addEventListener('click', pair);
  el('reload').addEventListener('click', () => location.reload());
  onField('display', 'display_type');
  el('display').addEventListener('change', updateStatusBar);
  el('display').addEventListener('change', updateDeviceSettings);
  onField('status_bar', 'status_bar');
  onField('mac', 'mac');
  onField('plan', 'plan');
  onField('refresh', 'refresh');
  onField('alert_methods', 'alert_methods');
  onCheck('touch', 'touch');
  onField('power', 'power');
  onField('firmware', 'firmware');
  onField('panel_invert', 'panel_invert');
  onField('panel_gray4_waveform', 'panel_gray4_waveform');
  onField('panel_mono_waveform', 'panel_mono_waveform');
  onField('touch_wake', 'touch_wake');
  onField('motion_wake', 'motion_wake');
  el('rotation').addEventListener('change', () => {
    if (state.readOnly) return;
    state.device.rotation = el('rotation').value === '' ? null : Number(el('rotation').value);
    changed();
  });
  window.addEventListener('beforeunload', (e) => {
    if (!state.dirty) return;
    e.preventDefault();
    e.returnValue = '';
  });

  // The page picker of the card (ADR 0214). The card polls itself and morphs,
  // so a delegated click keeps the button working. The dialog sits outside
  // #live and survives a poll.
  const queue = el('queue');
  if (queue) {
    document.addEventListener('click', (event) => {
      if (event.target.closest('button[data-queue]')) {
        queue.showModal();
        return;
      }
      if (event.target === queue || event.target.closest('#queue [data-close]')) queue.close();
    });
  }

  buildSelects();
  load();
})();
