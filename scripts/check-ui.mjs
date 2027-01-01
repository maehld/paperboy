// Smoke-runs the browser scripts in jsdom, so an undefined identifier that
// `node --check` cannot see fails here. The first run loads the virtual
// display, answers one sync with a scrolling text page and waits for one
// marquee step. The dialog helper and the page editor follow below.
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

let JSDOM;
try {
  ({ JSDOM } = createRequire(import.meta.url)("jsdom"));
} catch {
  console.error("jsdom is not installed; run `npm install --no-save jsdom` or set NODE_PATH.");
  process.exit(1);
}

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const script = await readFile(join(root, "server/internal/paperboy/ui/virtual.js"), "utf8");

const html = `<!doctype html><html><body data-sync="/ui/virtual/sync" data-reset="/ui/virtual/reset">
<img id="image" hidden><div id="text" data-cols="10" data-rows="2" hidden></div>
<p id="debug"></p><pre id="json"></pre>
<button id="reset" type="button">Reset</button><button id="full" type="button">Full screen</button>
<button data-role="previous" type="button">←</button><button data-role="home" type="button">Home</button><button data-role="next" type="button">→</button>
</body></html>`;

const answer = {
  text: {
    lines: ["ABCDEFGHIJ", "abcdefghij"],
    scrolls: [{
      row: 1,
      col: 0,
      width: 4,
      height: 1,
      text: ["0123456789"],
      window: ["0123"],
      step_ms: 50,
      direction: "horizontal",
    }],
    scroll_changed: true,
    hash: "h1",
  },
  refresh_s: 0,
  listen_s: 0,
  sleep: false,
  time: 1,
  debug: {},
};

const dom = new JSDOM(html, { url: "http://localhost/ui/virtual?plan=text&display=lcd", runScripts: "outside-only", pretendToBeVisual: true });
const { window } = dom;
const errors = [];
window.addEventListener("error", (event) => errors.push(event.error || event.message));
window.addEventListener("unhandledrejection", (event) => errors.push(event.reason));
window.fetch = async () => ({ ok: true, status: 200, json: async () => answer, text: async () => "" });

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const row = () => Array.from(window.document.querySelectorAll("#text .cell")).slice(10).map((cell) => cell.textContent).join("");

try {
  window.eval(script);
  await sleep(30);
  const debug = window.document.getElementById("debug").textContent;
  if (debug.includes("sync failed")) errors.push(debug);
  if (window.document.querySelectorAll("#text .cell").length !== 20) errors.push("the text grid has no cells");
  const first = row();
  await sleep(80);
  const next = row();
  if (first === next) errors.push("the scrolling box did not move: " + first);
  if (errors.length) {
    for (const error of errors) console.error(error);
    process.exitCode = 1;
  } else {
    console.log("virtual.js painted 20 cells and scrolled " + first + " → " + next);
  }
} finally {
  dom.window.close();
}

// dialog.js backs every prompt and confirmation of the editors (ADR 0150). jsdom
// has no modal dialog, so the check provides the two methods the helper calls
// and drives the promise instead of a click.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/dialog.js"), "utf8");
  const dialogDom = new JSDOM("<!doctype html><body></body>", { runScripts: "outside-only" });
  const { window } = dialogDom;
  window.HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  window.HTMLDialogElement.prototype.close = function (value) {
    this.returnValue = value;
    this.dispatchEvent(new window.Event("close"));
  };
  window.eval(script);

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };

  const asked = window.pbAsk.text({ title: "Rename page", label: "New name", value: "alt" });
  const dialog = window.document.querySelector("dialog.ask");
  const input = dialog.querySelector("input");
  const ok = dialog.querySelector(".ask-ok");
  check(dialog.querySelector(".ask-title").textContent === "Rename page", "the dialog lost its title");
  check(dialog.querySelector(".ask-actions button") === ok, "a prompt makes Cancel its default button");
  check(input.value === "alt" && !ok.disabled, "the dialog did not start with its value");
  input.value = "";
  input.dispatchEvent(new window.Event("input"));
  check(ok.disabled, "the dialog accepts an empty name");
  input.value = "neu";
  input.dispatchEvent(new window.Event("input"));
  dialog.close("ok");
  check((await asked) === "neu", "the dialog lost the entered name");

  const cancelled = window.pbAsk.confirm({ title: "Delete?" });
  dialog.close("");
  check((await cancelled) === false, "a cancelled confirmation answered true");
  check(dialog.querySelector(".ask-actions button") === ok, "a confirmation makes Cancel its default button");

  const destructive = window.pbAsk.confirm({ title: "Delete?", danger: true });
  check(dialog.querySelector(".ask-actions button") === dialog.querySelector(".ask-cancel"), "a danger dialog makes OK its default button");
  check(window.document.activeElement === dialog.querySelector(".ask-cancel"), "a danger dialog focuses OK");
  dialog.close("");
  check((await destructive) === false, "a cancelled danger confirmation answered true");

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("dialog.js asked, validated and cancelled");
  }
  dialogDom.window.close();
}

// args.js offers choices that depend on another argument (ADR 0231): the
// dependency field comes first, the choices follow its current value, a stale
// value stays visible, and a change of the dependency rerenders the fields.
{
  const argsScript = await readFile(join(root, "server/internal/paperboy/ui/args.js"), "utf8");
  const dom = new JSDOM('<!doctype html><body><div id="box"></div></body>', { url: "http://localhost/ui", runScripts: "outside-only" });
  const { window } = dom;
  window.eval(argsScript);
  const box = window.document.getElementById("box");
  const specs = {
    stop: { type: "string", default: "A", enum: ["A", "B"], enum_labels: { A: "Stop A", B: "Stop B" }, description: "stop name" },
    direction: { type: "list", depends_on: "stop", enum: ["a1", "a2", "b1"], enum_by: { A: ["a1", "a2"], B: ["b1"] } },
    target: { type: "string", depends_on: "stop", enum: ["ta", "tb"], enum_by: { A: ["ta"], B: ["tb"] } },
  };
  const cell = { args: { direction: ["a1"] } };
  let rerenders = 0;
  const draw = () => {
    box.innerHTML = "";
    window.pbArgs.render(box, cell, specs, {
      change: () => {},
      rerender: () => { rerenders++; draw(); },
    });
  };
  draw();

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const names = Array.from(box.querySelectorAll(".arg .name")).map((n) => n.textContent);
  check(names.join(",") === "stop,direction,target",
    "the dependent fields do not follow the stop in stable order: " + names.join(","));
  const chainBox = window.document.createElement("div");
  window.document.body.appendChild(chainBox);
  window.pbArgs.render(chainBox, { args: {} }, {
    a: { type: "string", depends_on: "b" },
    apple: { type: "string", depends_on: "c" },
    b: { type: "string", depends_on: "c" },
    banana: { type: "string", depends_on: "c" },
    c: { type: "string" },
  }, {});
  const chainNames = Array.from(chainBox.querySelectorAll(".arg .name")).map((n) => n.textContent);
  check(chainNames.join(",") === "c,b,a,apple,banana",
    "chained or sibling dependencies lost their order: " + chainNames.join(","));
  const argOf = (name) => Array.from(box.querySelectorAll(".arg"))
    .find((arg) => arg.querySelector(".name").textContent === name);
  const stopArg = argOf("stop");
  check(stopArg.querySelector(".name").title === "stop name", "the argument description is not a tooltip on the label");
  check(!stopArg.querySelector("button.info") && !stopArg.querySelector(".desc"), "the argument description is still shown beside the field");
  const stopControl = stopArg.querySelector("select");
  const stopDesc = stopArg.querySelector(".arg-desc");
  check(!!stopControl && !!stopDesc && stopControl.getAttribute("aria-describedby") === stopDesc.id &&
    stopDesc.textContent === "stop name", "the field does not carry its argument description");
  check(!argOf("direction").querySelector(".name").title && !argOf("direction").querySelector(".arg-desc"),
    "an argument without a description gets a label tooltip");
  const stopSelect = () => argOf("stop").querySelector("select");
  const directionBoxes = () => Array.from(argOf("direction").querySelectorAll("input[type=checkbox]")).map((b) => b.value);
  check(JSON.stringify(directionBoxes()) === JSON.stringify(["a1", "a2"]), "the direction choices ignore the stop: " + directionBoxes());
  check(argOf("direction").querySelector('input[value="a1"]').checked, "the stored direction is not checked");
  const targetOptions = () => Array.from(argOf("target").querySelector("select").options).map((o) => o.value);
  check(JSON.stringify(targetOptions()) === JSON.stringify(["", "ta"]), "the dependent select ignores the stop: " + targetOptions());
  check(window.pbArgs.argChoices(specs.direction, { args: { stop: "C" } }, specs).length === 0,
    "an unknown dependency value still shows choices");

  stopSelect().value = "B";
  stopSelect().dispatchEvent(new window.Event("change"));
  check(rerenders === 1, "changing the stop did not rerender the fields");
  const changed = directionBoxes();
  check(changed.includes("b1") && changed.includes("a1") && !changed.includes("a2"),
    "the choices did not follow the new stop: " + changed);
  check(argOf("direction").textContent.includes("a1 (not available)"),
    "a stale direction lost its unavailable mark");
  const b1 = argOf("direction").querySelector('input[value="b1"]');
  b1.checked = true;
  b1.dispatchEvent(new window.Event("change"));
  const stale = argOf("direction").querySelector('input[value="a1"]');
  stale.checked = false;
  stale.dispatchEvent(new window.Event("change"));
  check(JSON.stringify(cell.args.direction) === JSON.stringify(["b1"]),
    "picking the new direction did not store only it: " + JSON.stringify(cell.args.direction));
  const targetSelect = argOf("target").querySelector("select");
  check(JSON.stringify(Array.from(targetSelect.options).map((o) => o.value)) === JSON.stringify(["", "tb"]),
    "the dependent select did not follow the new stop");
  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("args.js rendered dependent choices and followed the stop");
  }
  dom.window.close();
}

// editor.js draws the palette, the split layout and the text editor. The checks
// run it in jsdom and drive clicks, drags, fields, undo and save (ADR 0261).
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/editor.js"), "utf8");
  const argsScript = await readFile(join(root, "server/internal/paperboy/ui/args.js"), "utf8");
  const plugins = {
    plugins: [{
      name: "demo",
      description: {
        title: "Demo",
        widgets: [
          { widget: "clock", title: "Clock", args: { step: { type: "number", default: 1 } } },
          { widget: "chart", title: "Chart" },
        ],
      },
    }, {
      name: "extra",
      description: {
        title: "Extra",
        widgets: [
          { widget: "gauge", title: "Gauge" },
        ],
      },
    }],
  };
  const start = {
    name: "demo", display: "e1001", kind: "image", width: 800, height: 480, ppi: 125,
    displays: [{ name: "e1001", kind: "image", width: 800, height: 480 }],
  };
  const palette = `<input id="palette-filter" type="search"><div id="palette"></div>`;
  const playground = `<span id="status"></span><div id="display-switch"><a href="#" data-display="e1001" class="active">e1001</a><a href="#" data-display="e1003">e1003</a></div>
${palette}<span id="preview-where"></span><img id="preview-img" hidden><pre id="preview-text" hidden></pre>
<label>Width <input id="preview-width" type="number"></label><label>Height <input id="preview-height" type="number"></label><p id="preview-error" hidden></p>
<section id="inspector"></section>`;
  const editor = `<h2><span id="file-label"></span></h2><span id="preview-where"></span><span id="status"></span>
<button id="copy" type="button" hidden></button><button id="rename" type="button"></button><button id="delete" type="button"></button><button id="save" type="button"></button>
<input id="title">
<label class="field"><span>Status bar</span><span><input id="show-status-bar" type="checkbox"> show</span></label>
<input id="divider" type="checkbox">
${palette}<span id="render-hint"></span><button id="undo" type="button"></button><button id="redo" type="button"></button><button id="show-cells" type="button" aria-pressed="true"></button>
<div class="col"><section class="panel board-panel"><div id="board"></div><div id="placing-bar" class="placing-bar" role="toolbar" aria-label="Insert widget" hidden></div><p id="board-note"></p><p id="preview-error" hidden></p></section></div><div id="display-switch"><a href="#" data-display="e1001" class="active">e1001<span class="variant-mark" hidden></span></a><a href="#" data-display="e1003">e1003<span class="variant-mark" hidden></span></a></div><button id="variant-toggle" type="button" aria-pressed="false"></button><section id="layout-card"></section><section id="inspector"></section>`;

  const open = async (url, body, data, routes = {}) => {
    const html = `<!doctype html><html><body>${body}
<script id="editor-data" type="application/json">${JSON.stringify(data)}</script></body></html>`;
    const editorDom = new JSDOM(html, { url, runScripts: "outside-only", pretendToBeVisual: true });
    const { window } = editorDom;
    const failures = [];
    window.addEventListener("error", (event) => failures.push(event.error || event.message));
    window.addEventListener("unhandledrejection", (event) => failures.push(event.reason));
    window.URL.createObjectURL = () => "blob:preview";
    window.URL.revokeObjectURL = () => {};
    window.fetch = async (target) => {
      const path = String(target);
      const answer = { ok: true, status: 200, headers: { get: () => "image/png" }, blob: async () => ({}), text: async () => "" };
      if (path.startsWith("/api/plugins")) return { ...answer, json: async () => plugins };
      if (path.startsWith("/api/pages/")) {
        if (routes.page) return { ...answer, json: async () => routes.page };
        return { ...answer, status: 404, ok: false, json: async () => ({}) };
      }
      if (path.includes("/fit?")) {
        const url = new URL(path, "http://localhost");
        const axis = url.searchParams.get("axis");
        if (routes.fitCalls) routes.fitCalls.push(url);
        let data = { min: axis === "height" ? 40 : 80, preferred: axis === "height" ? 60 : 120 };
        if (typeof routes.fit === "function") data = routes.fit(url, axis);
        else if (routes.fit) data = routes.fit[axis];
        return { ...answer, json: async () => data || {} };
      }
      return { ...answer, json: async () => ({}) };
    };
    window.eval(argsScript);
    window.eval(script);
    await sleep(30);
    return { editorDom, window, failures };
  };
  const entry = (window, name) => Array.from(window.document.querySelectorAll("#palette button.widget"))
    .find((button) => button.querySelector("strong").textContent === name);
  const section = (window, name) => Array.from(window.document.querySelectorAll("#palette .plugin"))
    .find((group) => {
      const label = Array.from(group.querySelector(".plugin-head").children).find((child) => !child.className);
      return label && label.textContent.startsWith(name);
    });
  const entriesOf = (window, name) => {
    const group = section(window, name);
    return group ? Array.from(group.querySelectorAll("button.widget")) : [];
  };
  const mockBoard = (window) => {
    const grid = window.document.getElementById("board-grid");
    const rect = () => ({ left: 0, top: 0, width: 800, height: 480, right: 800, bottom: 480 });
    if (grid) grid.getBoundingClientRect = rect;
    window.document.getElementById("board").getBoundingClientRect = rect;
    for (const cell of window.document.querySelectorAll("#board .cell.image")) {
      const left = parseFloat(cell.style.left) || 0;
      const top = parseFloat(cell.style.top) || 0;
      const width = (parseFloat(cell.style.width) || 100) / 100 * 800;
      const height = (parseFloat(cell.style.height) || 100) / 100 * 480;
      cell.getBoundingClientRect = () => ({ left, top, width, height, right: left + width, bottom: top + height });
    }
  };
  const smallCell = (window, cell) => {
    cell.getBoundingClientRect = () => ({ left: 0, top: 0, width: 60, height: 50, right: 60, bottom: 50 });
  };
  const pointer = (window, type, x, y) => new window.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y });
  const touchPointer = (window, type, x, y) => {
    const e = pointer(window, type, x, y);
    Object.defineProperty(e, "pointerType", { value: "touch" });
    return e;
  };
  const captureSave = (window) => {
    let last = null;
    window.fetch = async (target, options = {}) => {
      if (options.method === "PUT") {
        last = JSON.parse(options.body);
        const doc = { hash: "h2", file: "", template: last.template };
        return { ok: true, status: 200, text: async () => JSON.stringify(doc), json: async () => doc };
      }
      return { ok: true, status: 200, json: async () => ({}), text: async () => "" };
    };
    return () => last;
  };
  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };

  // Playground: palette, preview size in pixels, URL and pins.
  {
    const { editorDom, window, failures } = await open("http://localhost/ui/playground?display=e1001", playground, { ...start, widgets_page: true });
    check(window.document.querySelectorAll("#palette button.widget").length === 2, "the Playground palette does not list the widgets");
    check(window.document.getElementById("inspector").textContent.includes("demo/clock"), "the Playground did not select its widget on open");
    entry(window, "chart").click();
    await sleep(10);
    const params = new URLSearchParams(window.location.search);
    check(params.get("widget") === "demo/chart", "a click in the Playground names " + params.get("widget"));
    check(params.get("width") === "800" && params.get("height") === "480", "the Playground link lost its pixel size: " + window.location.search);
    entry(window, "clock").querySelector(".pin").click();
    check(window.localStorage.getItem("pb-pinned-widgets") === '["demo/clock"]', "the pinned list holds " + window.localStorage.getItem("pb-pinned-widgets"));
    const extraHead = section(window, "extra").querySelector(".plugin-head");
    extraHead.click();
    check(entriesOf(window, "demo").length === 0 && entriesOf(window, "extra").length === 1, "a head click does not swap the open plugin group");
    const filter = window.document.getElementById("palette-filter");
    filter.value = "gauge";
    filter.dispatchEvent(new window.Event("input"));
    check(entriesOf(window, "extra").length === 1 && !section(window, "demo"), "a filter does not list only the matches");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Playground: the display switch is live, keeps the widget and args, and the
  // size fields resize the full device canvas.
  {
    const swStart = { ...start, display: "e1001", displays: [
      { name: "e1001", kind: "image", width: 800, height: 480, text_scale: 1 },
      { name: "e1003", kind: "image", width: 400, height: 300, text_scale: 2 },
    ] };
    const { editorDom, window, failures } = await open("http://localhost/ui/playground?display=e1001&widget=demo/clock", playground,
      { ...swStart, widgets_page: true });
    window.document.querySelector('#display-switch a[data-display="e1003"]').click();
    await sleep(30);
    const params = new URLSearchParams(window.location.search);
    check(params.get("display") === "e1003" && params.get("widget") === "demo/clock",
      "the Playground display switch lost the widget or display: " + window.location.search);
    check(window.document.getElementById("preview-where").textContent.includes("400×300 px") &&
      window.document.getElementById("preview-where").textContent.includes("e1003 display"),
      "the Playground preview did not follow the display type: " + window.document.getElementById("preview-where").textContent);
    const w = window.document.getElementById("preview-width");
    const h = window.document.getElementById("preview-height");
    w.value = "200";
    h.value = "100";
    h.dispatchEvent(new window.Event("change"));
    await sleep(30);
    const sized = new URLSearchParams(window.location.search);
    check(sized.get("width") === "200" && sized.get("height") === "100",
      "the Playground size fields did not update the link: " + window.location.search);
    check(window.document.getElementById("preview-where").textContent.includes("200×100 px"),
      "the Playground size fields did not resize the preview");
    const cellChip = () => window.document.querySelector('#inspector [data-size-hint="cell"]');
    check(!!cellChip() && cellChip().textContent.includes("200 × 100 px"),
      "the Playground inspector cell chip did not follow the size fields: " + (cellChip() && cellChip().textContent));
    check(!window.document.querySelector('#inspector [data-size-hint="min"]'),
      "the Playground inspector offers a split-axis size without a split");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // The palette carries no static size hints; the Widget inspector shows the
  // cell size and measures min/preferred along the parent split axis (ADR 0280).
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const scaled = {
      ...start, display: "sticky", width: 500, height: 400, text_scale: 2,
      displays: [{ name: "sticky", kind: "image", width: 500, height: 400, text_scale: 2 }],
    };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=sticky", editor,
      { ...scaled, page_exists: true, page_hash: "h" }, { page });
    const clock = entry(window, "clock");
    const notes = Array.from(clock.querySelectorAll(".note")).map((n) => n.textContent);
    check(!notes.some((text) => text.startsWith("min ") || text.startsWith("preferred ")),
      "the palette still carries the size hints: " + notes.join(", "));
    check(!window.document.querySelector("#palette button.widget.nofit"),
      "the palette still fades a widget by a minimum hint");
    const inspector = window.document.getElementById("inspector");
    const chip = (name) => inspector.querySelector('[data-size-hint="' + name + '"]');
    check(!!chip("cell") && chip("cell").textContent.includes("cell") && chip("cell").textContent.includes("px"),
      "the Widget inspector does not show the current cell size");
    check(!chip("min") && !chip("preferred"), "the root widget shows split-axis size chips");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // The sizing probe finds min and preferred along the parent split axis and a
  // click writes the fixed base-pixel size (ADR 0280).
  {
    const openSplit = async (split, fit, fitCalls) => {
      const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
        split: split, children: [{ widget: "demo/clock", args: { step: 1 }, aspect: 1.5 }, { widget: "demo/chart", args: {} }],
      } } };
      const opened = await open("http://localhost/ui/pages/demo?display=e1001", editor,
        { ...start, page_exists: true, page_hash: "h" }, { page, fit: fit, fitCalls: fitCalls });
      await sleep(20);
      return opened;
    };
    {
      const calls = [];
      const { editorDom, window, failures } = await openSplit("row", (url, axis) => {
        const step = Number(url.searchParams.get("arg.step"));
        if (axis === "height") return { min: 40, preferred: 60 };
        return step === 2 ? { min: 60, preferred: 90 } : { min: 80, preferred: 120 };
      }, calls);
      mockBoard(window);
      const minimum = window.document.querySelector('#inspector [data-size-hint="min"]');
      const preferred = window.document.querySelector('#inspector [data-size-hint="preferred"]');
      check(!!minimum && minimum.textContent.includes("width 80 base px") && !minimum.disabled,
        "the row split does not offer the measured minimum width: " + (minimum && minimum.textContent));
      check(!!preferred && preferred.tagName === "BUTTON" && !preferred.disabled &&
        preferred.textContent.includes("width 120 base px") && preferred.title.includes("width"),
        "the row split does not offer the measured preferred width: " + (preferred && preferred.textContent));
      check(calls.length > 0 && calls[0].searchParams.get("axis") === "width" &&
        calls[0].searchParams.get("arg.step") === "1",
        "the sizing probe query lacks the display size, axis or arguments");
      // Re-selecting a split child hits the client cache and still fills its chips.
      const leafButton = (path) => Array.from(window.document.querySelectorAll("#layout-card .tree-node"))
        .find((b) => b.dataset.path === path);
      leafButton("[1]").click();
      await sleep(10);
      leafButton("[0]").click();
      await sleep(10);
      const again = window.document.querySelector('#inspector [data-size-hint="preferred"]');
      check(!!again && !again.disabled && again.textContent.includes("width 120 base px"),
        "a cached probe left the chips measuring: " + (again && again.textContent));
      // Changing an argument probes again with the new value.
      const argInput = Array.from(window.document.querySelectorAll("#inspector .arg input"))
        .find((input) => input.value === "1");
      if (argInput) {
        argInput.value = "2";
        argInput.dispatchEvent(new window.Event("input"));
        await sleep(20);
      }
      const reprobed = window.document.querySelector('#inspector [data-size-hint="preferred"]');
      check(!!argInput && calls.some((url) => url.searchParams.get("arg.step") === "2"),
        "an argument change did not probe again with the new arguments");
      check(!!reprobed && reprobed.textContent.includes("width 90 base px"),
        "an argument change left the old measured size: " + (reprobed && reprobed.textContent));
      const preferredNow = window.document.querySelector('#inspector [data-size-hint="preferred"]');
      if (preferredNow) preferredNow.click();
      const getSave = captureSave(window);
      window.document.getElementById("save").click();
      await sleep(20);
      const saved = getSave();
      const child = saved && saved.template.layout.children[0];
      check(!!child && child.size === 90 && !("aspect" in child),
        "the row preferred size did not set the fixed width: " + JSON.stringify(child));
      window.document.getElementById("undo").click();
      await sleep(10);
      window.document.getElementById("save").click();
      await sleep(20);
      const undone = getSave();
      const undoneChild = undone && undone.template.layout.children[0];
      check(!!undoneChild && undoneChild.aspect === 1.5 && !("size" in undoneChild),
        "undo did not restore the fixed aspect: " + JSON.stringify(undoneChild));
      for (const failure of failures) problems.push(failure);
      editorDom.window.close();
    }
    {
      const { editorDom, window, failures } = await openSplit("column", {
        width: { min: 80, preferred: 120 }, height: { min: 40, preferred: 60 },
      });
      mockBoard(window);
      const minimum = window.document.querySelector('#inspector [data-size-hint="min"]');
      check(!!minimum && minimum.textContent.includes("height 40 base px") &&
        minimum.tagName === "BUTTON" && !minimum.disabled && minimum.title.includes("height"),
        "the column split does not offer the measured minimum height: " + (minimum && minimum.textContent));
      if (minimum) minimum.click();
      const getSave = captureSave(window);
      window.document.getElementById("save").click();
      await sleep(20);
      const saved = getSave();
      const child = saved && saved.template.layout.children[0];
      check(!!child && child.size === 40 && !("aspect" in child),
        "the column minimum size did not set the fixed height: " + JSON.stringify(child));
      for (const failure of failures) problems.push(failure);
      editorDom.window.close();
    }
  }

  // Image page: one leaf, palette replace, split buttons, divider and fields.
  {
    const withLine = { height: 24, temperature: true };
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h", status_bar: withLine }, { page });
    mockBoard(window);
    check(window.document.querySelectorAll("#board .cell.image").length === 1, "a single-leaf page did not draw one cell");
    check(window.document.getElementById("board-note").textContent.includes("px on e1001"), "the board note does not name the display type");
    check(window.document.getElementById("board-grid").style.top !== "", "the board ignores the status bar height");
    check(window.document.getElementById("inspector").textContent.includes("demo/clock"), "the inspector did not follow the first leaf");
    // A palette click then a cell click replaces the cell's widget.
    entry(window, "chart").click();
    const cell = window.document.querySelector("#board .cell.image");
    cell.dispatchEvent(pointer(window, "pointerdown", 400, 240));
    window.dispatchEvent(pointer(window, "pointerup", 400, 240));
    check(window.document.querySelector("#board .cell.image .w").textContent === "demo/chart", "the cell click did not replace the widget");
    // Split row, the second half starts blank and receives a palette pick.
    const splitBtn = window.document.querySelector('#layout-card [data-action="split-row"]');
    check(!!splitBtn && splitBtn.classList.contains("icon-button") && splitBtn.getAttribute("aria-label") === "Split row (side by side)" && !!splitBtn.querySelector("svg use"),
      "the layout card offers no icon-only Split row button");
    const splitColumnBtn = window.document.querySelector('#layout-card [data-action="split-column"]');
    check(!!splitColumnBtn && splitColumnBtn.title === "Split column (stacked)" && !!splitColumnBtn.querySelector("svg use"),
      "the layout card offers no icon-only Split column button");
    check(!window.document.querySelector("#inspector [data-action]"), "the widget card still holds the split actions");
    check(!window.document.getElementById("layout-card").textContent.includes("One cell fills the page"),
      "the single-cell layout card still shows the explanatory hint");
    splitBtn.click();
    mockBoard(window);
    check(window.document.querySelectorAll("#board .cell.image").length === 2, "Split row did not create two cells");
    check(!!window.document.querySelector("#board .divider.vertical"), "Split row did not draw a vertical divider");
    entry(window, "clock").click();
    const cells = Array.from(window.document.querySelectorAll("#board .cell.image"));
    cells[1].dispatchEvent(pointer(window, "pointerdown", 600, 240));
    window.dispatchEvent(pointer(window, "pointerup", 600, 240));
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    check(saved && saved.template.layout && saved.template.layout.split === "row", "the saved layout is not a row split");
    const savedChildren = (saved.template.layout.children || []).map((c) => c.widget).join(",");
    check(savedChildren === "demo/chart,demo/clock", "the saved split tree is wrong: " + JSON.stringify(saved && saved.template.layout));
    check(!("grid" in saved.template) && !("cells" in saved.template), "the saved image page still carries grid or cells");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // An armed palette widget shows four insert icons and a replace icon on a
  // large cell. A tap on one inserts at that edge without starting the cell
  // drag (issue #1032).
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    check(!window.document.querySelector("#board .insert"), "insert buttons show without a pending palette widget");
    entry(window, "chart").click();
    const buttons = Array.from(window.document.querySelectorAll("#board .cell.image .insert"));
    check(buttons.length === 4 && ["left", "right", "top", "bottom"].every((zone) => buttons.some((b) => b.dataset.zone === zone)),
      "a pending palette widget does not offer four edge insert buttons: " + buttons.map((b) => b.dataset.zone).join(","));
    const replace = window.document.querySelector('#board .cell.image .replace[data-zone="center"]');
    check(!!replace && replace.getAttribute("aria-label") === "Replace widget" && replace.title === "Replace widget" &&
      !replace.textContent.trim() && replace.querySelector('svg use') &&
      replace.querySelector('svg use').getAttribute("href") === "#i-replace",
      "the cell has no center replace icon");
    const left = window.document.querySelector('#board .cell.image .insert[data-zone="left"]');
    check(!!left && left.getAttribute("aria-label") === "Insert left" && left.title === "Insert left" &&
      left.querySelector('svg use') && left.querySelector('svg use').getAttribute("href") === "#i-insert-left",
      "the left insert button lacks its icon or label");
    left.dispatchEvent(pointer(window, "pointerdown", 20, 240));
    window.dispatchEvent(pointer(window, "pointerup", 20, 240));
    left.click();
    mockBoard(window);
    let names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/chart,demo/clock", "the left insert button did not insert before the cell: " + names.join(","));
    check(!!window.document.querySelector("#board .divider.vertical"), "the left insert button did not make a row split");
    check(!window.document.querySelector("#board .insert") && !window.document.querySelector("#board .replace"),
      "the placing buttons stay after inserting");
    check(!entry(window, "chart").classList.contains("active"), "the palette keeps the widget armed after inserting");
    entry(window, "chart").click();
    const clockCell = Array.from(window.document.querySelectorAll("#board .cell.image"))
      .find((cell) => cell.querySelector(".w").textContent === "demo/clock");
    const top = clockCell && clockCell.querySelector('.insert[data-zone="top"]');
    check(!!top, "the cell has no top insert button");
    top.dispatchEvent(pointer(window, "pointerdown", 600, 20));
    window.dispatchEvent(pointer(window, "pointerup", 600, 20));
    top.click();
    mockBoard(window);
    names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/chart,demo/chart,demo/clock", "the top insert button did not insert above the cell: " + names.join(","));
    entry(window, "clock").click();
    const firstCell = window.document.querySelector("#board .cell.image");
    const center = firstCell && firstCell.querySelector('.replace[data-zone="center"]');
    check(!!center, "the nested cell has no center replace icon");
    center.dispatchEvent(pointer(window, "pointerdown", 50, 50));
    window.dispatchEvent(pointer(window, "pointerup", 50, 50));
    center.click();
    mockBoard(window);
    names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/clock,demo/chart,demo/clock", "the replace icon did not replace the cell widget: " + names.join(","));
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    const layout = saved && saved.template.layout;
    check(layout && layout.split === "row" && layout.children.length === 2 &&
      layout.children[0].widget === "demo/clock" &&
      layout.children[1].split === "column" &&
      layout.children[1].children[0].widget === "demo/chart" &&
      layout.children[1].children[1].widget === "demo/clock",
      "the placing buttons did not build the nested split tree: " + JSON.stringify(layout));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // A small cell opens the action bar below the board instead of replacing on
  // the first tap. Its icon buttons insert at an edge or replace the widget.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const bar = window.document.getElementById("placing-bar");
    check(!!bar && bar.hidden, "the action bar starts open or missing");
    smallCell(window, window.document.querySelector("#board .cell.image"));
    entry(window, "chart").click();
    let cell = window.document.querySelector("#board .cell.image");
    smallCell(window, cell);
    cell.dispatchEvent(pointer(window, "pointerdown", 20, 20));
    window.dispatchEvent(pointer(window, "pointerup", 20, 20));
    check(window.document.querySelector("#board .cell.image .w").textContent === "demo/clock",
      "a tap on a small cell replaced it instead of selecting it");
    check(!bar.hidden && bar.getAttribute("role") === "toolbar", "a small cell tap did not open the action bar");
    const actions = Array.from(bar.querySelectorAll("button[data-zone]"));
    check(actions.length === 5 && ["left", "right", "top", "bottom", "center"].every((zone) => actions.some((a) => a.dataset.zone === zone)),
      "the action bar does not offer the five placing actions: " + actions.map((a) => a.dataset.zone).join(","));
    check(actions.every((a) => a.getAttribute("aria-label") && a.title && a.querySelector('svg use')),
      "an action bar button lacks an icon or label");
    const left = bar.querySelector('[data-zone="left"]');
    check(left && left.querySelector('svg use').getAttribute("href") === "#i-insert-left" &&
      bar.querySelector('[data-zone="center"] svg use').getAttribute("href") === "#i-replace",
      "the action bar buttons carry the wrong icons");
    left.dispatchEvent(pointer(window, "pointerdown", 20, 20));
    window.dispatchEvent(pointer(window, "pointerup", 20, 20));
    left.click();
    mockBoard(window);
    let names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/chart,demo/clock", "the action bar insert did not insert at the left edge: " + names.join(","));
    check(bar.hidden, "the action bar stays open after inserting");
    entry(window, "chart").click();
    cell = Array.from(window.document.querySelectorAll("#board .cell.image"))
      .find((c) => c.querySelector(".w").textContent === "demo/clock");
    smallCell(window, cell);
    cell.dispatchEvent(pointer(window, "pointerdown", 20, 20));
    window.dispatchEvent(pointer(window, "pointerup", 20, 20));
    const center = bar.querySelector('[data-zone="center"]');
    check(!bar.hidden && !!center, "the action bar did not open for the second small cell");
    center.dispatchEvent(pointer(window, "pointerdown", 20, 20));
    window.dispatchEvent(pointer(window, "pointerup", 20, 20));
    center.click();
    mockBoard(window);
    names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/chart,demo/chart", "the action bar replace did not replace the cell widget: " + names.join(","));
    check(bar.hidden, "the action bar stays open after replacing");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // A portrait display type fits the editor column's height without scrolling.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const portrait = {
      ...start, display: "sticky", width: 480, height: 800,
      displays: [{ name: "sticky", kind: "image", width: 480, height: 800, text_scale: 3 }],
    };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=sticky", editor,
      { ...portrait, page_exists: true, page_hash: "h" }, { page });
    const board = window.document.getElementById("board");
    const panel = board.closest(".board-panel");
    const col = panel && panel.closest(".col");
    check(!!panel && !!col, "the editor test page lacks the board panel or column");
    if (panel && col) {
      Object.defineProperty(col, "clientHeight", { value: 760, configurable: true });
      const fullH = 1000 * 800 / 480;
      board.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: fullH, right: 1000, bottom: fullH });
      panel.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: fullH + 120, right: 1000, bottom: fullH + 120 });
      window.dispatchEvent(new window.Event("resize"));
      const expected = Math.floor((760 - 120) * 480 / 800);
      check(board.style.maxWidth === expected + "px",
        "a portrait board did not cap its width to the available column height: " + board.style.maxWidth);
    }
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Pointer drag from the palette onto an edge splits; the center replaces.
  // On touch the drag starts on the thumbnail, not on the label.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const board = window.document.getElementById("board");
    const dragButton = entry(window, "chart");
    check(dragButton.draggable !== true, "a palette widget still uses HTML drag and drop");
    // Touch from the label does not start a drag.
    dragButton.dispatchEvent(touchPointer(window, "pointerdown", 10, 10));
    window.dispatchEvent(touchPointer(window, "pointermove", 40, 240));
    check(!window.document.querySelector(".drop-marker.cell-drop"), "a touch drag from the label started");
    window.dispatchEvent(touchPointer(window, "pointerup", 40, 240));
    // Touch from the thumbnail drags the widget.
    dragButton.querySelector(".thumb").dispatchEvent(touchPointer(window, "pointerdown", 10, 10));
    window.dispatchEvent(touchPointer(window, "pointermove", 40, 240));
    check(!!window.document.querySelector(".drop-marker.cell-drop"), "the edge drag has no preview marker");
    window.dispatchEvent(touchPointer(window, "pointerup", 40, 240));
    mockBoard(window);
    check(window.document.querySelectorAll("#board .cell.image").length === 2, "an edge drop did not split the cell");
    check(!!window.document.querySelector("#board .divider.vertical"), "a left edge drop did not make a row split");
    const names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names[0] === "demo/chart" && names[1] === "demo/clock", "the new widget is not in the dropped half: " + names.join(","));
    // Drop on the center of the first cell replaces it.
    const clock = entry(window, "clock");
    clock.dispatchEvent(pointer(window, "pointerdown", 10, 10));
    window.dispatchEvent(pointer(window, "pointermove", 200, 240));
    window.dispatchEvent(pointer(window, "pointerup", 200, 240));
    mockBoard(window);
    check(window.document.querySelectorAll("#board .cell.image").length === 2, "a center drop split the cell");
    const names2 = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names2[0] === "demo/clock" && names2[1] === "demo/clock", "a center drop did not replace the cell widget: " + names2.join(","));
    // A drop outside the board after leaving the board must not use the old target.
    const chart2 = entry(window, "chart");
    chart2.dispatchEvent(pointer(window, "pointerdown", 10, 10));
    window.dispatchEvent(pointer(window, "pointermove", 200, 240));
    window.dispatchEvent(pointer(window, "pointermove", 1200, 100));
    window.dispatchEvent(pointer(window, "pointerup", 1200, 100));
    mockBoard(window);
    const names3 = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names3.join(",") === "demo/clock,demo/clock", "a drop outside the board changed the layout: " + names3.join(","));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Dragging a placed cell onto another swaps the two widgets.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "row",
      children: [
        { widget: "demo/clock", args: { marks: true } },
        { widget: "demo/chart", args: {} },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const cells = Array.from(window.document.querySelectorAll("#board .cell.image"));
    cells[0].dispatchEvent(pointer(window, "pointerdown", 100, 240));
    window.dispatchEvent(pointer(window, "pointermove", 600, 240));
    window.dispatchEvent(pointer(window, "pointerup", 600, 240));
    mockBoard(window);
    const names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/chart,demo/clock", "dragging a cell did not swap the widgets: " + names.join(","));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Dragging a placed cell onto another cell edge moves it into a new split
  // and keeps its args.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "row",
      children: [
        { widget: "demo/clock", args: { marks: true } },
        { widget: "demo/chart", args: {} },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const cells = Array.from(window.document.querySelectorAll("#board .cell.image"));
    cells[0].dispatchEvent(pointer(window, "pointerdown", 100, 240));
    window.dispatchEvent(pointer(window, "pointermove", 600, 20));
    const dropMarker = window.document.querySelector("#board .drop-marker.cell-drop");
    check(!!dropMarker && dropMarker.style.left === "50%" && dropMarker.style.width === "50%" && dropMarker.style.height === "50%",
      "dragging a cell onto an edge does not show the split marker");
    window.dispatchEvent(pointer(window, "pointerup", 600, 20));
    mockBoard(window);
    const names = Array.from(window.document.querySelectorAll("#board .cell.image .w")).map((n) => n.textContent);
    check(names.join(",") === "demo/clock,demo/chart", "the edge drop lost or reordered the cells: " + names.join(","));
    check(!!window.document.querySelector("#board .divider.horizontal"), "dropping a cell on the top edge did not create a column split");
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    check(saved && saved.template.layout.split === "column" &&
      saved.template.layout.children.length === 2 &&
      saved.template.layout.children[0].widget === "demo/clock" &&
      saved.template.layout.children[0].args.marks === true &&
      saved.template.layout.children[1].widget === "demo/chart",
      "the edge drop did not move the cell with its args: " + JSON.stringify(saved && saved.template.layout));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Divider: drag with 1 % snapping, keyboard, double-click, ratio field,
  // split type field, undo and redo.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "row",
      children: [
        { weight: 0.4, widget: "demo/clock", args: {} },
        { weight: 0.6, widget: "demo/chart", args: {} },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    let divider = window.document.querySelector("#board .divider");
    check(!!divider && divider.getAttribute("aria-valuetext") === "40 % / 60 %", "the divider does not show 40 % / 60 %");
    // Drag from 40 % to 63 % (500 of 800 px).
    divider.dispatchEvent(pointer(window, "pointerdown", 320, 240));
    window.dispatchEvent(pointer(window, "pointermove", 500, 240));
    window.dispatchEvent(pointer(window, "pointerup", 500, 240));
    mockBoard(window);
    divider = window.document.querySelector("#board .divider");
    check(divider.getAttribute("aria-valuenow") === "63", "divider drag did not snap to 1 % steps: " + divider.getAttribute("aria-valuenow"));
    // Keyboard arrow moves by 1 %.
    divider.focus();
    divider.dispatchEvent(new window.KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
    mockBoard(window);
    divider = window.document.querySelector("#board .divider");
    check(divider.getAttribute("aria-valuenow") === "62", "arrow key did not move the split by 1 %");
    // Double-click resets to 50/50.
    divider.dispatchEvent(new window.MouseEvent("dblclick", { bubbles: true, cancelable: true }));
    mockBoard(window);
    divider = window.document.querySelector("#board .divider");
    check(divider.getAttribute("aria-valuenow") === "50", "double click did not reset the split to 50/50");
    // Layout card weight fields: invalid leaves the model unchanged, valid updates.
    const weightInput = (n) => window.document.querySelector('#layout-card input[aria-label="Weight ' + n + '"]');
    const layoutCard = window.document.getElementById("layout-card");
    let w1 = weightInput(1);
    check(!!w1 && w1.value === "0.5" && weightInput(2).value === "0.5", "the layout card lacks the weight fields");
    w1.value = "0";
    w1.dispatchEvent(new window.Event("change"));
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const savedAfterBad = getSave();
    check(savedAfterBad && savedAfterBad.template.layout.children[0].weight === 0.5 &&
      savedAfterBad.template.layout.children[1].weight === 0.5, "an invalid weight changed the model");
    w1 = weightInput(1);
    w1.value = "0.75";
    w1.dispatchEvent(new window.Event("change"));
    let w2 = weightInput(2);
    w2.value = "0.25";
    w2.dispatchEvent(new window.Event("change"));
    check(window.document.getElementById("status").textContent === "unsaved changes", "a valid weight did not apply");
    check(Array.from(layoutCard.querySelectorAll(".weight-share")).map((n) => n.textContent).join(",") === "75 %,25 %",
      "the weight shares did not follow the fields");
    // The split direction is a header icon toggle, not a select.
    const type = window.document.querySelector('#layout-card .panel-actions [data-split="row"]');
    check(!!type && type.getAttribute("aria-pressed") === "true", "the layout card does not show the row split as active");
    const column = window.document.querySelector('#layout-card .panel-actions [data-split="column"]');
    check(!!column && !!column.querySelector("svg use"), "the split direction has no column icon");
    column.click();
    mockBoard(window);
    check(!!window.document.querySelector("#board .divider.horizontal"), "changing Split to column did not rotate the divider");
    // Selecting a cell shows its split actions, the parent split direction and
    // its own sizing row directly; the full child list stays on the split line.
    const firstCell = window.document.querySelector("#board .cell.image");
    firstCell.dispatchEvent(pointer(window, "pointerdown", 100, 240));
    window.dispatchEvent(pointer(window, "pointerup", 100, 240));
    const ownWeight = window.document.querySelector('#layout-card input[aria-label="Weight 1"]');
    check(!!ownWeight && ownWeight.value === "0.75" && !window.document.querySelector('#layout-card input[aria-label="Weight 2"]'),
      "the selected cell does not directly edit its own sizing row");
    check(!window.document.querySelector('#layout-card [data-split]'),
      "the selected cell duplicates the split direction buttons");
    check(!!window.document.querySelector('#layout-card .tree-node.selected[data-path="[0]"]'),
      "the layout tree does not mark the selected cell");
    check(!!window.document.querySelector('#layout-card [data-action="split-row"]'), "a selected cell has no split actions");
    check(window.document.getElementById("inspector").textContent.includes("demo/clock"), "the widget card lost the selected cell's widget");
    // Click the divider again to continue with undo and redo.
    divider = window.document.querySelector("#board .divider");
    divider.dispatchEvent(pointer(window, "pointerdown", 400, 240));
    window.dispatchEvent(pointer(window, "pointerup", 400, 240));
    // Undo the orientation and redo it.
    window.document.getElementById("undo").click();
    mockBoard(window);
    divider = window.document.querySelector("#board .divider");
    check(divider && divider.getAttribute("aria-valuetext") === "75 % / 25 %" && divider.classList.contains("vertical"), "undo did not restore the split");
    window.document.getElementById("redo").click();
    check(window.document.getElementById("status").textContent === "unsaved changes", "redo did not mark the page dirty");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // The layout tree lists splits and cells, marks the selection and selects
  // nodes on the board when clicked.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "column",
      children: [
        { split: "row", children: [
          { widget: "demo/clock", args: {}, aspect: 1 },
          { widget: "demo/chart", args: {} },
        ] },
        { widget: "extra/gauge", args: {}, size: 40 },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    let card = window.document.getElementById("layout-card");
    let nodes = Array.from(card.querySelectorAll(".tree-node"));
    check(nodes.length === 5, "the layout tree does not list every split and cell: " + nodes.length);
    check(!!card.querySelector('.tree-node.selected[data-path="[0,0]"]'),
      "the layout tree does not mark the first cell");
    check(!!card.querySelector('.tree-node[data-path="[0,0]"] use[href="#i-aspect"]') &&
      !!card.querySelector('.tree-node[data-path="[0,1]"] use[href="#i-fill"]') &&
      !!card.querySelector('.tree-node[data-path="[1]"] use[href="#i-size"]'),
      "the layout tree does not show fill, aspect and size icons");
    const chartNode = nodes.find((n) => n.textContent.includes("demo/chart"));
    chartNode.focus();
    chartNode.click();
    card = window.document.getElementById("layout-card");
    check(!!card.querySelector('.tree-node.selected[data-path="[0,1]"]'),
      "clicking a tree cell does not select it");
    check(!!window.document.activeElement && window.document.activeElement.dataset.path === "[0,1]",
      "selecting a tree node lost the keyboard focus");
    check(!window.document.querySelector("#board .split-selection"),
      "a selected cell still shows a split outline");
    check(!!card.querySelector('#layout-card input[aria-label="Weight 2"]') && !card.querySelector("[data-split]"),
      "the tree-selected cell does not show its own sizing row");
    const selectedCell = window.document.querySelector("#board .cell.image.selected");
    check(!!selectedCell && selectedCell.dataset.path === "[0,1]", "the board did not follow the tree selection");
    const rootNode = card.querySelector('.tree-node[data-path="[]"]');
    rootNode.click();
    card = window.document.getElementById("layout-card");
    check(!!card.querySelector('.tree-node.selected[data-path="[]"]'),
      "clicking the root split in the tree does not select it");
    check(!!window.document.querySelector("#board .split-selection"),
      "the selected split has no visible outline");
    check(!!card.querySelector('.panel-actions [data-split="column"][aria-pressed="true"]') &&
      !!card.querySelector('input[aria-label="Weight 1"]') && !!card.querySelector('input[aria-label="Size 2"]'),
      "the tree-selected split does not show its direction and all children");
    const rowNode = card.querySelector('.tree-node[data-path="[0]"]');
    rowNode.click();
    card = window.document.getElementById("layout-card");
    check(!!card.querySelector('.tree-node.selected[data-path="[0]"]') &&
      !!card.querySelector('.panel-actions [data-split="row"][aria-pressed="true"]'),
      "clicking a nested split in the tree does not select it");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // N-ary rows: a second split row on a child of a row adds a sibling instead
  // of nesting, and clicking a cell edits its own row in the Layout card.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const cellsToggle = window.document.getElementById("show-cells");
    cellsToggle.click();
    check(cellsToggle.getAttribute("aria-pressed") === "false" && window.document.getElementById("board").classList.contains("hide-cells"),
      "the Cells toggle did not hide the board overlay");
    check(window.document.getElementById("board-note").textContent.includes("overlay hidden"),
      "the board note did not name the hidden overlay");
    cellsToggle.click();
    check(cellsToggle.getAttribute("aria-pressed") === "true" && !window.document.getElementById("board").classList.contains("hide-cells"),
      "the Cells toggle did not show the board overlay again");
    check(!window.document.getElementById("board-note").textContent.includes("overlay hidden"),
      "the board note kept the hidden overlay text");
    window.document.querySelector('#layout-card [data-action="split-row"]').click();
    mockBoard(window);
    window.document.querySelector('#layout-card [data-action="split-row"]').click();
    mockBoard(window);
    check(window.document.querySelectorAll("#board .cell.image").length === 3, "a row split did not add a third sibling");
    check(window.document.querySelectorAll("#board .divider.vertical").length === 2, "a row of three does not draw two dividers");
    const layoutCard = window.document.getElementById("layout-card");
    const treeNames = Array.from(layoutCard.querySelectorAll(".tree-node .tree-name")).map((n) => n.textContent);
    check(treeNames.join(",") === "row,demo/clock,paperboy/blank,paperboy/blank",
      "the layout tree does not name the three children: " + treeNames.join(","));
    const cells = Array.from(window.document.querySelectorAll("#board .cell.image"));
    cells[2].dispatchEvent(pointer(window, "pointerdown", 700, 240));
    window.dispatchEvent(pointer(window, "pointerup", 700, 240));
    const own = window.document.querySelector('#layout-card .weight-row.own input[aria-label="Weight 3"]');
    check(!!own && own.value === "1" && !window.document.querySelector('#layout-card input[aria-label="Weight 1"]'),
      "clicking the third cell does not show its own sizing row");
    own.value = "2";
    own.dispatchEvent(new window.Event("change"));
    mockBoard(window);
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    check(saved && saved.template.layout.split === "row" && saved.template.layout.children.length === 3 &&
      saved.template.layout.children[2].weight === 2,
      "the edited child weight was not saved: " + JSON.stringify(saved && saved.template.layout));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // The board switch previews the same unsaved draft on another display type
  // of the page's kind, without a save or reload.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: { divider: true }, layout: {
      split: "row",
      children: [
        { weight: 0.5, widget: "demo/clock", args: {} },
        { weight: 0.5, widget: "demo/chart", args: {} },
      ],
    } } };
    const swStart = { ...start, display: "e1001", displays: [
      { name: "e1001", kind: "image", width: 800, height: 480, text_scale: 1 },
      { name: "e1003", kind: "image", width: 400, height: 300, text_scale: 2, status_bar: { height: 24 } },
    ] };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...swStart, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    const title = window.document.getElementById("title");
    title.value = "Draft";
    title.dispatchEvent(new window.Event("input"));
    const seen = [];
    const baseFetch = window.fetch;
    window.fetch = async (target, options) => {
      seen.push(String(target));
      return baseFetch(target, options);
    };
    window.document.querySelector('#display-switch a[data-display="e1003"]').click();
    await sleep(420);
    check(new URLSearchParams(window.location.search).get("display") === "e1003", "the display switch did not update ?display=");
    check(window.document.getElementById("board-note").textContent.includes("400 × 300 px on e1003"),
      "the board note did not follow the display type: " + window.document.getElementById("board-note").textContent);
    check(window.document.getElementById("status").textContent === "unsaved changes",
      "switching the preview display type lost the unsaved state");
    check(title.value === "Draft", "switching the preview display type lost the draft");
    check(window.document.querySelector('#display-switch a[data-display="e1003"]').classList.contains("active"),
      "the display switch did not mark the new type");
    check(seen.includes("/api/preview/e1003"), "the switch did not preview the draft on the new type: " + seen.join(","));
    check(!seen.some((path) => path.startsWith("/api/pages/")), "switching the display type wrote the page");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Variants: toggle next to the display switch, mark the type in the switch,
  // keep one type on the base, ask only when the variant differs and undo the
  // change (ADR 0264).
  {
    const varStart = { ...start, display: "e1001", new: true, displays: [
      { name: "e1001", kind: "image", width: 800, height: 480, text_scale: 1 },
      { name: "e1003", kind: "image", width: 400, height: 300, text_scale: 2 },
    ] };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor, varStart);
    const toggle = window.document.getElementById("variant-toggle");
    let confirmAnswer = false;
    const asks = [];
    window.pbAsk = { confirm: async (options) => { asks.push(options); return confirmAnswer; } };
    check(!toggle.hidden && toggle.getAttribute("aria-pressed") === "false" && !toggle.disabled,
      "a new page with two display types does not offer the variant toggle");
    const markOf = (name) => window.document.querySelector('#display-switch a[data-display="' + name + '"] .variant-mark');
    check(markOf("e1001").hasAttribute("hidden") && markOf("e1003").hasAttribute("hidden"),
      "the display switch marks a type without a variant");
    const getSave = captureSave(window);
    toggle.click();
    await sleep(20);
    check(toggle.getAttribute("aria-pressed") === "true", "the toggle did not become active for a new variant");
    check(!markOf("e1001").hasAttribute("hidden") && markOf("e1003").hasAttribute("hidden"),
      "the display switch did not mark the new variant");
    check(window.document.getElementById("status").textContent === "unsaved changes", "creating a variant did not dirty the page");
    // A fresh copy of the base removes without a question.
    const beforeSame = asks.length;
    toggle.click();
    await sleep(20);
    check(asks.length === beforeSame && toggle.getAttribute("aria-pressed") === "false" && !toggle.disabled,
      "an unchanged variant asked before removal");
    toggle.click();
    await sleep(20);
    check(toggle.getAttribute("aria-pressed") === "true", "the toggle did not create the variant again");
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    check(saved && saved.template.variants && saved.template.variants.e1001 &&
      saved.template.variants.e1003 === undefined,
      "Save did not write the display type keyed variant: " + JSON.stringify(saved && saved.template));
    window.document.querySelector('#display-switch a[data-display="e1003"]').click();
    await sleep(20);
    check(toggle.getAttribute("aria-pressed") === "false" && toggle.disabled,
      "the last base display type still offers the variant toggle");
    window.document.querySelector('#display-switch a[data-display="e1001"]').click();
    await sleep(20);
    check(toggle.getAttribute("aria-pressed") === "true", "switching back did not open the variant again");
    const divider = window.document.getElementById("divider");
    divider.checked = true;
    divider.dispatchEvent(new window.Event("change"));
    const beforeCancel = asks.length;
    confirmAnswer = false;
    toggle.click();
    await sleep(20);
    check(asks.length === beforeCancel + 1 && asks[asks.length - 1].title === "Remove variant for e1001?" &&
      toggle.getAttribute("aria-pressed") === "true",
      "a cancelled removal of a changed variant changed the variant or skipped the question");
    confirmAnswer = true;
    toggle.click();
    await sleep(20);
    check(toggle.getAttribute("aria-pressed") === "false" && !toggle.disabled,
      "confirmed removal did not return to the base");
    check(markOf("e1001").hasAttribute("hidden"), "the display switch kept the removed variant mark");
    check(divider.checked === false, "the base kept the variant's divider setting");
    window.document.getElementById("undo").click();
    check(toggle.getAttribute("aria-pressed") === "true" && !markOf("e1001").hasAttribute("hidden"),
      "undo did not restore the removed variant");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Per-child sizing: aspect and base pixel sizes are fixed; the remaining
  // fill child takes the rest, and dragging the divider edits the fixed size.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "row",
      children: [
        { widget: "demo/clock", args: {} },
        { widget: "demo/chart", args: {} },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    mockBoard(window);
    let divider = window.document.querySelector("#board .divider");
    divider.dispatchEvent(pointer(window, "pointerdown", 400, 240));
    window.dispatchEvent(pointer(window, "pointerup", 400, 240));
    const sizing = (n) => window.document.querySelector('#layout-card select[aria-label="Sizing ' + n + '"]');
    const shareTexts = () => Array.from(window.document.querySelectorAll("#layout-card .weight-share")).map((n) => n.textContent).join(",");
    check(!!sizing(1) && sizing(1).value === "fill" && sizing(1).options.length === 3, "the layout card lacks the sizing modes");
    sizing(1).value = "aspect";
    sizing(1).dispatchEvent(new window.Event("change"));
    mockBoard(window);
    let aspectInput = window.document.querySelector('#layout-card input[aria-label="Aspect 1"]');
    check(!!aspectInput, "choosing aspect did not show the aspect field");
    aspectInput.value = "1";
    aspectInput.dispatchEvent(new window.Event("change"));
    mockBoard(window);
    check(shareTexts() === "60 %,40 %", "aspect sizing did not fix the width: " + shareTexts());
    check(!!window.document.querySelector('#layout-card .tree-node[data-path="[0]"] use[href="#i-aspect"]'),
      "the tree icon did not follow the aspect sizing select");
    sizing(1).value = "size";
    sizing(1).dispatchEvent(new window.Event("change"));
    mockBoard(window);
    let sizeInput = window.document.querySelector('#layout-card input[aria-label="Size 1"]');
    check(!!sizeInput, "choosing size did not show the size field");
    sizeInput.value = "200";
    sizeInput.dispatchEvent(new window.Event("change"));
    mockBoard(window);
    check(shareTexts() === "25 %,75 %", "base pixel sizing did not fix the width: " + shareTexts());
    check(!!window.document.querySelector('#layout-card .tree-node[data-path="[0]"] use[href="#i-size"]'),
      "the tree icon did not follow the size sizing select");
    divider = window.document.querySelector("#board .divider");
    divider.dispatchEvent(pointer(window, "pointerdown", 200, 240));
    window.dispatchEvent(pointer(window, "pointermove", 300, 240));
    window.dispatchEvent(pointer(window, "pointerup", 300, 240));
    mockBoard(window);
    const fillWeight = window.document.querySelector('#layout-card input[aria-label="Weight 2"]');
    check(!!fillWeight && fillWeight.value === "1",
      "dragging the fixed boundary changed the fill weight: " + (fillWeight && fillWeight.value));
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    const saved = getSave();
    check(saved && saved.template.layout.children[0].size === 300 &&
      saved.template.layout.children[1].size === undefined && saved.template.layout.children[1].aspect === undefined &&
      saved.template.layout.children[1].weight === undefined,
      "the fixed size or fill child was not saved: " + JSON.stringify(saved && saved.template.layout));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // A page edit made while a save is in flight survives the response (issue #854).
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    const title = window.document.getElementById("title");
    title.value = "First";
    title.dispatchEvent(new window.Event("input"));
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const puts = [];
    const reply = (doc) => ({ ok: true, status: 200, text: async () => JSON.stringify(doc), json: async () => doc });
    window.fetch = async (target, options = {}) => {
      if (options.method === "PUT") {
        puts.push(JSON.parse(options.body));
        if (puts.length === 1) return pending;
        return reply({ hash: "h" + (puts.length + 1), file: "", template: puts[puts.length - 1].template });
      }
      return { ok: true, status: 200, text: async () => "", json: async () => ({}) };
    };
    window.document.getElementById("save").click();
    await sleep(10);
    title.value = "Second";
    title.dispatchEvent(new window.Event("input"));
    release(reply({ hash: "h2", file: "", template: puts[0].template }));
    await sleep(30);
    check(title.value === "Second" && window.document.getElementById("status").textContent.includes("not saved"),
      "an in-flight save lost the newer title");
    window.document.getElementById("save").click();
    await sleep(30);
    check(puts.length === 2 && puts[1].hash === "h2" && puts[1].template.title === "Second",
      "the next save lost the newer edit or hash");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Stale arguments stay until removed; the layout leaf keeps them on save.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      widget: "demo/clock", args: { marks: true, legacy: "yes" },
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    const inspector = window.document.getElementById("inspector");
    const argOf = (name) => Array.from(inspector.querySelectorAll(".arg"))
      .find((arg) => arg.querySelector(".name").textContent.replace(/\s*\*$/, "") === name);
    check(!!argOf("marks") && !!argOf("legacy"), "the inspector hid a stale argument");
    check(inspector.textContent.includes("Not offered by the plugin"), "the inspector did not name the stale arguments");
    const getSave = captureSave(window);
    window.document.getElementById("save").click();
    await sleep(20);
    let saved = getSave();
    check(saved && saved.template.layout.args.marks === true && saved.template.layout.args.legacy === "yes",
      "Save dropped a stale argument: " + JSON.stringify(saved && saved.template.layout.args));
    const remove = Array.from(argOf("marks").querySelectorAll("button")).find((button) => button.textContent === "Remove");
    check(!!remove, "the stale argument has no Remove button");
    remove.click();
    window.document.getElementById("save").click();
    await sleep(20);
    saved = getSave();
    check(saved && !("marks" in saved.template.layout.args) && saved.template.layout.args.legacy === "yes",
      "Save kept the removed argument: " + JSON.stringify(saved && saved.template.layout.args));
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // Copy and paste move a cell widget; a text page keeps its own boxes.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: {
      split: "row",
      children: [
        { widget: "demo/clock", args: { marks: true } },
        { widget: "demo/chart", args: {} },
      ],
    } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    let text = "";
    const clipboardEvent = (win, type) => {
      const event = new win.Event(type, { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", { value: {
        setData: (kind, value) => { if (kind === "text/plain") text = value; },
        getData: (kind) => (kind === "text/plain" ? text : ""),
      } });
      return event;
    };
    const copy = clipboardEvent(window, "copy");
    window.document.dispatchEvent(copy);
    check(copy.defaultPrevented, "the copy shortcut did not take the cell");
    const payload = JSON.parse(text);
    check(payload["paperboy.cell"] === 1 && payload.kind === "image" && payload.cell.widget === "demo/clock",
      "the copy payload lost the cell: " + text);
    const cells = Array.from(window.document.querySelectorAll("#board .cell.image"));
    cells[1].dispatchEvent(pointer(window, "pointerdown", 600, 240));
    window.dispatchEvent(pointer(window, "pointerup", 600, 240));
    const paste = clipboardEvent(window, "paste");
    window.document.dispatchEvent(paste);
    check(paste.defaultPrevented, "the paste shortcut did not take the cell");
    check(window.document.getElementById("inspector").textContent.includes("demo/clock"), "the paste did not replace the selected cell");
    // A text page still copies and pastes its boxes.
    const textPage = { file: "", hash: "h", template: { kind: "text", overflow: "strip", style: {}, cells: [
      { at: [0, 0], span: [6, 1], text: "Hello" },
    ] } };
    const textStart = { ...start, kind: "text", display: "lcd", width: 20, height: 4 };
    const textOpen = await open("http://localhost/ui/pages/notes?display=lcd", editor, textStart, { page: textPage });
    const textWindow = textOpen.window;
    check(textWindow.document.querySelectorAll("#board .cell.text").length === 1, "the text page did not draw its cell");
    const textCopy = clipboardEvent(textWindow, "copy");
    textWindow.document.dispatchEvent(textCopy);
    const textPayload = JSON.parse(text);
    check(textPayload.kind === "text" && textPayload.cell.text === "Hello", "the text page copied no text cell");
    const textPaste = clipboardEvent(textWindow, "paste");
    textWindow.document.dispatchEvent(textPaste);
    check(textWindow.document.querySelectorAll("#board .cell.text").length === 2, "the text page did not paste its cell");
    for (const failure of failures.concat(textOpen.failures)) problems.push(failure);
    editorDom.window.close();
    textOpen.editorDom.window.close();
  }

  // Copy page is offered for a page file, not a variant; a dirty draft asks
  // for a save first (ADR 0185).
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: {}, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h", copy: { url: "/api/pages/demo/copy" } }, { page });
    const button = window.document.getElementById("copy");
    check(!button.hidden, "the page file does not show Copy page…");
    const title = window.document.getElementById("title");
    title.value = "Neu";
    title.dispatchEvent(new window.Event("input"));
    button.click();
    check(window.document.getElementById("status").textContent.includes("save the page first"), "Copy page… copies an unsaved draft");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  // The page editor writes the divider switch (ADR 0208) and keeps the layout.
  {
    const page = { file: "", hash: "h", template: { kind: "image", style: { divider: true }, layout: { widget: "demo/clock", args: {} } } };
    const { editorDom, window, failures } = await open("http://localhost/ui/pages/demo?display=e1001", editor,
      { ...start, page_exists: true, page_hash: "h" }, { page });
    const input = window.document.getElementById("divider");
    check(input.checked, "the page editor does not show divider: true");
    const getSave = captureSave(window);
    input.checked = false;
    input.dispatchEvent(new window.Event("change"));
    window.document.getElementById("save").click();
    await sleep(20);
    let saved = getSave();
    check(saved && saved.template.style.divider === undefined && saved.template.layout.widget === "demo/clock",
      "clearing the divider lost the layout or kept the divider");
    input.checked = true;
    input.dispatchEvent(new window.Event("change"));
    window.document.getElementById("save").click();
    await sleep(20);
    saved = getSave();
    check(saved && saved.template.style.divider === true, "divider: true does not save");
    for (const failure of failures) problems.push(failure);
    editorDom.window.close();
  }

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("editor.js drove the split layout, fields, drags, undo and clipboard");
  }
}

// display-editor.js edits the fixed status bar of a display type: title on
// the left, readings in the middle, clock and battery on the right, with a
// server-rendered preview (ADR 0168).
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/display-editor.js"), "utf8");
  const display = {
    kind: "image", size: [800, 480], ppi: 125, gray_levels: 4, text_scale: 1.0,
    row_density: 4, column_density: 6,
    status_bar: { height: 24, temperature: true, humidity: false, clock: "time", battery: false },
  };
  const body = `<span id="status"></span><span id="where"></span>
<select id="kind"></select><input id="width"><input id="height"><select id="gray"></select><input id="ppi">
<p id="ppi-note"></p><button id="ppi-calculator" type="button"></button>
<input id="text-scale"><p id="text-scale-note"></p><button id="text-scale-calculator" type="button"></button>
<input id="row-density"><input id="column-density">
<input id="charset"><input id="min_refresh"><select id="power"></select><select id="rotation"></select>
<p id="size-note"></p>
<label id="width-label">width <input readonly></label><label id="height-label">height <input readonly></label>
<input id="status-bar-height">
<div id="status-bar-preview"><img id="status-bar-preview-img" hidden><p id="status-bar-preview-note"></p></div>
<input id="status-bar-page-indicator" type="checkbox"><input id="status-bar-temperature" type="checkbox"><input id="status-bar-humidity" type="checkbox">
<select id="status-bar-clock"><option value="none"></option><option value="time"></option><option value="date"></option><option value="datetime"></option></select>
<input id="status-bar-battery" type="checkbox">
<p id="status-bar-hint"></p>
<button id="save" type="button"></button><button id="delete" type="button"></button><button id="rename" type="button"></button><button id="reload" type="button"></button>
<dialog id="ppi-dialog"><form id="ppi-form" novalidate>
<select id="ppi-measure"><option value="diagonal"></option><option value="width"></option><option value="height"></option></select>
<input id="ppi-value"><p id="ppi-result"></p><p id="ppi-error" hidden></p>
<button type="button" data-close></button><button id="ppi-apply" type="submit"></button>
</form></dialog>
<dialog id="text-scale-dialog"><form id="text-scale-form" novalidate>
<p id="text-scale-facts"></p><input id="text-scale-value"><p id="text-scale-error" hidden></p>
<button type="button" data-close></button><button id="text-scale-apply" type="submit"></button>
</form></dialog>
<script id="display-data" type="application/json">${JSON.stringify({ name: "e1001", new: false })}</script>`;
  const dom = new JSDOM(`<!doctype html><html><body>${body}</body></html>`,
    { url: "http://localhost/ui/display-types/e1001", runScripts: "outside-only", pretendToBeVisual: true });
  const { window } = dom;
  const failures = [];
  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  window.addEventListener("error", (event) => failures.push(event.error || event.message));
  window.addEventListener("unhandledrejection", (event) => failures.push(event.reason));
  window.URL.createObjectURL = () => "blob:status-bar";
  window.URL.revokeObjectURL = () => {};
  // jsdom has no modal dialog, so the check provides the two methods the
  // editor calls and closes the element itself (issue #632).
  window.HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  window.HTMLDialogElement.prototype.close = function (value) {
    this.returnValue = value;
    this.open = false;
    this.dispatchEvent(new window.Event("close"));
  };
  let previews = 0;
  let lastSave = null;
  let saves = 0;
  window.fetch = async (target, options = {}) => {
    const path = String(target);
    const answer = { ok: true, status: 200, json: async () => ({}), text: async () => "", blob: async () => ({}) };
    if (path.includes("/status-bar-preview")) {
      previews++;
      return answer;
    }
    if (path.startsWith("/api/displays/")) {
      if (options.method === "PUT") {
        saves++;
        lastSave = JSON.parse(options.body);
        const doc = { hash: "h2", yaml: "", display: lastSave.display };
        const text = JSON.stringify(doc);
        return { ...answer, json: async () => doc, text: async () => text };
      }
      return { ...answer, json: async () => ({ hash: "h", yaml: "", display }) };
    }
    return answer;
  };
  window.eval(script);
  await sleep(400);

  check(window.document.getElementById("status-bar-page-indicator").checked, "the editor does not show the page indicator switch");
  check(window.document.getElementById("status-bar-temperature").checked, "the editor does not show the temperature switch");
  check(!window.document.getElementById("status-bar-humidity").checked, "the editor invents a humidity switch value");
  check(window.document.getElementById("status-bar-clock").value === "time", "the editor does not show the clock choice");
  check(!window.document.getElementById("status-bar-battery").checked, "the editor invents a battery switch value");
  const img = window.document.getElementById("status-bar-preview-img");
  check(!img.hidden && img.src === "blob:status-bar", "the status bar has no preview image");
  check(previews > 0, "the display editor never asks for a status bar preview");
  const scaleInput = window.document.getElementById("text-scale");
  const note = window.document.getElementById("text-scale-note");
  check(scaleInput.value === "100", "the editor does not show the default text_scale: " + scaleInput.value);
  check(note.textContent.includes("Base text 16 px") && note.textContent.includes("status bar 24 px"),
    "the text scale note does not name the base text and the bar: " + note.textContent);
  const textDialog = window.document.getElementById("text-scale-dialog");
  const textValue = window.document.getElementById("text-scale-value");
  const textFacts = window.document.getElementById("text-scale-facts");
  const textError = window.document.getElementById("text-scale-error");
  const textApply = window.document.getElementById("text-scale-apply");
  const textCancel = textDialog.querySelector("button[data-close]");
  window.document.getElementById("text-scale-calculator").click();
  check(textDialog.open, "the text scale calculator does not open its dialog");
  check(textValue.value === "174", "the text scale dialog does not offer the ppi / 72 suggestion: " + textValue.value);
  check(textFacts.textContent.includes("ppi 125") && textFacts.textContent.includes("suggested 174 %") &&
    textFacts.textContent.includes("base text 27.8 px") && textFacts.textContent.includes("status bar 42 px"),
    "the text scale facts are incomplete: " + textFacts.textContent);
  // Invalid input stays in the dialog and leaves the form alone.
  textValue.value = "1001";
  textValue.dispatchEvent(new window.Event("input"));
  textApply.click();
  check(textDialog.open, "an invalid text_scale closes the dialog");
  check(scaleInput.value === "100", "an invalid text_scale changes the form");
  check(!textError.hidden && textError.textContent.includes("50") && textError.textContent.includes("1000"),
    "an invalid text_scale has no message: " + textError.textContent);
  // Cancel discards the entered value.
  textCancel.click();
  check(!textDialog.open && scaleInput.value === "100", "Cancel does not leave text_scale alone");
  // Escape closes the native dialog; the form keeps its value.
  window.document.getElementById("text-scale-calculator").click();
  textDialog.close();
  check(scaleInput.value === "100", "Escape does not leave text_scale alone");
  // Enter submits the form and takes the suggestion over.
  window.document.getElementById("text-scale-calculator").click();
  window.document.getElementById("text-scale-form").dispatchEvent(new window.Event("submit", { cancelable: true }));
  check(!textDialog.open && scaleInput.value === "174", "Enter does not apply the text scale: " + scaleInput.value);
  check(note.textContent.includes("27.8 px") && note.textContent.includes("42 px"),
    "the suggestion does not move the base text and the bar: " + note.textContent);
  window.document.getElementById("save").click();
  await sleep(30);
  check(!!lastSave && Math.abs(lastSave.display.text_scale - 1.74) < 0.0001,
    "Save does not write the suggested text_scale: " + JSON.stringify(lastSave));
  // The row and column densities start at 4 and 6 and are saved with the type.
  const densityRows = window.document.getElementById("row-density");
  const densityColumns = window.document.getElementById("column-density");
  check(densityRows.value === "4" && densityColumns.value === "6",
    "the editor does not show the default densities: " + densityRows.value + "/" + densityColumns.value);
  check(!!lastSave && lastSave.display.row_density === 4 && lastSave.display.column_density === 6,
    "Save does not write the default densities: " + JSON.stringify(lastSave));
  densityRows.value = "5";
  densityRows.dispatchEvent(new window.Event("input"));
  densityColumns.value = "7";
  densityColumns.dispatchEvent(new window.Event("input"));
  window.document.getElementById("save").click();
  await sleep(30);
  check(!!lastSave && lastSave.display.row_density === 5 && lastSave.display.column_density === 7,
    "Save does not write the densities: " + JSON.stringify(lastSave));
  // The ppi dialog previews the chosen measurement and writes it only on Apply.
  const ppiDialog = window.document.getElementById("ppi-dialog");
  const ppiInput = window.document.getElementById("ppi");
  const ppiMeasure = window.document.getElementById("ppi-measure");
  const ppiValue = window.document.getElementById("ppi-value");
  const ppiResult = window.document.getElementById("ppi-result");
  const ppiError = window.document.getElementById("ppi-error");
  const ppiApply = window.document.getElementById("ppi-apply");
  const ppiCancel = ppiDialog.querySelector("button[data-close]");
  window.document.getElementById("ppi-calculator").click();
  check(ppiDialog.open, "the ppi calculator does not open its dialog");
  ppiMeasure.value = "width";
  ppiMeasure.dispatchEvent(new window.Event("change"));
  ppiValue.value = "163";
  ppiValue.dispatchEvent(new window.Event("input"));
  check(ppiResult.textContent.includes("124.7"), "the ppi dialog does not show the calculated ppi: " + ppiResult.textContent);
  ppiCancel.click();
  check(!ppiDialog.open && ppiInput.value === "125", "Cancel does not leave ppi alone");
  // Invalid input stays in the dialog.
  window.document.getElementById("ppi-calculator").click();
  ppiMeasure.value = "width";
  ppiMeasure.dispatchEvent(new window.Event("change"));
  ppiValue.value = "1";
  ppiValue.dispatchEvent(new window.Event("input"));
  ppiApply.click();
  check(ppiDialog.open, "an impossible ppi closes the dialog");
  check(ppiInput.value === "125", "an impossible ppi changes the form");
  check(!ppiError.hidden && ppiError.textContent.includes("20–1000"),
    "an impossible ppi has no message: " + ppiError.textContent);
  // Escape closes without a change.
  ppiDialog.close();
  check(ppiInput.value === "125", "Escape does not leave ppi alone");
  // Enter applies the diagonal.
  window.document.getElementById("ppi-calculator").click();
  ppiMeasure.value = "diagonal";
  ppiMeasure.dispatchEvent(new window.Event("change"));
  ppiValue.value = "3.7";
  ppiValue.dispatchEvent(new window.Event("input"));
  window.document.getElementById("ppi-form").dispatchEvent(new window.Event("submit", { cancelable: true }));
  check(!ppiDialog.open && ppiInput.value === "252.1", "Enter does not apply the ppi: " + ppiInput.value);
  check(note.textContent.includes("Base text 27.8 px"), "the ppi change does not update the text note: " + note.textContent);
  window.document.getElementById("save").click();
  await sleep(30);
  check(!!lastSave && lastSave.display.ppi === 252.1,
    "Save does not write the calculated ppi: " + JSON.stringify(lastSave));
  const accepted = saves;
  scaleInput.value = "1000";
  scaleInput.dispatchEvent(new window.Event("input"));
  window.document.getElementById("save").click();
  await sleep(30);
  check(saves === accepted + 1 && lastSave && Math.abs(lastSave.display.text_scale - 10) < 0.0001,
    "10.0 is not accepted at the text_scale boundary: " + JSON.stringify(lastSave));
  const rejected = saves;
  scaleInput.value = "1001";
  scaleInput.dispatchEvent(new window.Event("input"));
  check(note.classList.contains("warn") && note.textContent.includes("max 10"),
    "a text_scale above 10 does not warn: " + note.textContent);
  window.document.getElementById("save").click();
  await sleep(30);
  check(saves === rejected, "the display editor writes text_scale above 10");
  check(window.document.getElementById("status").textContent.includes("text_scale"),
    "the display editor does not name the rejected text_scale: " + window.document.getElementById("status").textContent);
  // A ppi that suggests a scale outside 50–1000 clamps the prefill, so Apply works.
  ppiInput.value = "800";
  ppiInput.dispatchEvent(new window.Event("input"));
  window.document.getElementById("text-scale-calculator").click();
  check(textValue.value === "1000", "the text scale dialog does not clamp the suggestion: " + textValue.value);
  textCancel.click();
  check(scaleInput.value === "1001", "Cancel does not leave the text_scale alone");
  // An edit made while a display save is in flight survives the response and
  // keeps the editor dirty (issue #854).
  scaleInput.value = "100";
  scaleInput.dispatchEvent(new window.Event("input"));
  {
    const rows = window.document.getElementById("row-density");
    rows.value = "6";
    rows.dispatchEvent(new window.Event("input"));
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const puts = [];
    const reply = (doc) => ({ ok: true, status: 200, json: async () => doc, text: async () => JSON.stringify(doc) });
    const plain = { ok: true, status: 200, blob: async () => ({}), text: async () => "", json: async () => ({}) };
    window.fetch = async (target, options = {}) => {
      if (String(target).startsWith("/api/displays/") && options.method === "PUT") {
        puts.push(JSON.parse(options.body));
        if (puts.length === 1) return pending;
        return reply({ hash: "h" + (puts.length + 1), yaml: "", display: puts[puts.length - 1].display });
      }
      return plain;
    };
    window.document.getElementById("save").click();
    await sleep(10);
    rows.value = "7";
    rows.dispatchEvent(new window.Event("input"));
    release(reply({ hash: "h2", yaml: "", display: puts[0].display }));
    await sleep(30);
    check(rows.value === "7", "an in-flight display save replaced the newer row density with " + rows.value);
    check(window.document.getElementById("status").textContent.includes("not saved"),
      "an in-flight display save cleared the newer edits' unsaved state: " + window.document.getElementById("status").textContent);
    check(window.document.getElementById("where").textContent.includes("unsaved changes"),
      "an in-flight display save cleared the unsaved mark");
    window.document.getElementById("save").click();
    await sleep(30);
    check(puts.length === 2 && puts[1].hash === "h2" && puts[1].display.row_density === 7,
      "the next display save did not write the newer edit with the saved hash: " + JSON.stringify(puts[1]));
  }
  for (const failure of failures) problems.push(failure);
  if (problems.length === 0) console.log("display-editor.js switched the status bar parts and drew the preview");
  dom.window.close();
}


// device-editor.js offers the firmware images on disk in its select, keeps a
// stored pin that has no image visible and normalizes "1.2.3" to "v1.2.3"
// (ADR 0188).
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/device-editor.js"), "utf8");
  const body = `<span id="status"></span><span id="where"></span>
<select id="display"></select><select id="status_bar"></select><input id="mac"><select id="plan"></select><input id="refresh">
<select id="alert_methods"></select><input id="touch" type="checkbox">
<select id="power"></select><select id="rotation"></select><select id="firmware"></select>
<div id="device-settings" hidden><h3 id="device-settings-title"></h3>
<div id="panel-settings"></div><div id="touch-settings"></div><div id="motion-setting"></div></div>
<select id="panel_invert"></select><select id="panel_gray4_waveform"></select>
<select id="panel_mono_waveform"></select><select id="touch_wake"></select><select id="motion_wake"></select>
<input id="warn"><input id="critical"><input id="hysteresis"><p id="refresh-note"></p>
<div id="links"></div><pre id="yaml"></pre>
<button id="save" type="button"></button><button id="delete" type="button"></button>
<button id="rename" type="button"></button><button id="reload" type="button"></button><button id="pair" type="button"></button>
<button type="button" data-queue>Next page…</button>
<dialog id="queue"><button type="button" data-close>Cancel</button></dialog>
<script id="device-data" type="application/json">${JSON.stringify({ id: "a", new: false, displays: ["small", "lcd"], display_kinds: { small: "image", lcd: "text" }, plans: ["zimmer"], refresh: "5m" })}</script>`;
  const dom = new JSDOM(`<!doctype html><html><body>${body}</body></html>`,
    { url: "http://localhost/ui/devices/a", runScripts: "outside-only", pretendToBeVisual: true });
  const { window } = dom;
  window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
  window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
  const problems = [];
  const check = (condition, message) => { if (!condition) problems.push(message); };
  const failures = [];
  window.addEventListener("error", (event) => failures.push(event.error || event.message));
  window.addEventListener("unhandledrejection", (event) => failures.push(event.reason));
  const device = {
    display_type: "small", protocol: "paperboy", mac: "AA:BB:CC:DD:EE:0A", firmware: "1.2.3", hardware: "e1001",
    panel_invert: false, panel_gray4_waveform: "otp", panel_mono_waveform: "register", touch_wake: true,
  };
  window.fetch = async (target) => {
    const path = String(target);
    const answer = { ok: true, status: 200, json: async () => ({}), text: async () => "" };
    if (path.startsWith("/api/devices/")) {
      return { ...answer, json: async () => ({
        hash: "h", yaml: "", device, hardware: device.hardware,
        firmware_versions: [{ version: "1.2.0", image: true }, { version: "1.0.0", image: false }],
      }) };
    }
    return answer;
  };
  window.eval(script);
  await sleep(400);

  const statusBar = window.document.getElementById("status_bar");
  check(Array.from(statusBar.options).some((o) => o.value === "footer"), "the device editor offers no footer status bar");
  check(statusBar.value === "", "the device editor does not start with the header position");
  const displaySelect = window.document.getElementById("display");
  displaySelect.value = "lcd";
  displaySelect.dispatchEvent(new window.Event("change"));
  check(statusBar.disabled && statusBar.value === "", "a text display does not disable the status bar position");
  displaySelect.value = "small";
  displaySelect.dispatchEvent(new window.Event("change"));
  const select = window.document.getElementById("firmware");
  const values = Array.from(select.options).map((o) => o.value);
  check(values.includes("v1.2.0"), "the firmware select misses an image on disk");
  check(values.includes("v1.0.0"), "the firmware select misses a version without an image");
  check(select.value === "v1.2.3", "the stored pin is not selected");
  const pin = Array.from(select.options).find((o) => o.value === "v1.2.3");
  check(!!pin && pin.textContent.includes("no image on disk"), "a stored pin without an image has no note");
  const missing = Array.from(select.options).find((o) => o.value === "v1.0.0");
  check(!!missing && missing.textContent.includes("no image for this hardware"), "a version for another hardware has no note");
  // Panel and touch overrides keep an explicit false apart from an unset field
  // and offer the stored device setting (ADR 0241).
  const panelInvert = window.document.getElementById("panel_invert");
  const gray4 = window.document.getElementById("panel_gray4_waveform");
  const mono = window.document.getElementById("panel_mono_waveform");
  const touchWake = window.document.getElementById("touch_wake");
  const motionWake = window.document.getElementById("motion_wake");
  check(panelInvert.value === "false", "the device editor drops an explicit false panel_invert");
  check(gray4.value === "otp" && mono.value === "register", "the device editor drops the stored waveforms");
  check(touchWake.value === "true", "the device editor drops touch_wake");
  check(Array.from(panelInvert.options).some((o) => o.value === ""), "panel_invert misses the stored-setting choice");
  check(Array.from(touchWake.options).some((o) => o.value === ""), "touch_wake misses the stored-setting choice");
  check(Array.from(motionWake.options).some((o) => o.value === ""), "motion_wake misses the stored-setting choice");
  // The section names the hardware and hides the settings of other boards.
  check(window.document.getElementById("device-settings-title").textContent === "E1001 panel settings",
    "the E1001 settings section has no hardware title");
  check(!window.document.getElementById("device-settings").hidden, "the E1001 settings section is hidden");
  check(!window.document.getElementById("panel-settings").hidden, "the E1001 panel fields are hidden");
  check(window.document.getElementById("touch-settings").hidden, "the E1001 shows touch wake fields");
  check(window.document.getElementById("motion-setting").hidden, "the E1001 shows motion wake fields");
  // The page picker opens from the card and closes without a reload (ADR 0214).
  const queue = window.document.getElementById("queue");
  window.document.querySelector("button[data-queue]").click();
  check(queue.hasAttribute("open"), "the page picker did not open");
  queue.querySelector("[data-close]").click();
  check(!queue.hasAttribute("open"), "the page picker did not close");
  // An edit made while a device save is in flight survives the response and
  // keeps the editor dirty (issue #854).
  {
    const refreshInput = window.document.getElementById("refresh");
    refreshInput.value = "10m";
    refreshInput.dispatchEvent(new window.Event("change"));
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const puts = [];
    const reply = (doc) => ({ ok: true, status: 200, json: async () => doc, text: async () => JSON.stringify(doc) });
    const firmwareVersions = [{ version: "1.2.0", image: true }, { version: "1.0.0", image: false }];
    window.fetch = async (target, options = {}) => {
      if (String(target).startsWith("/api/devices/") && options.method === "PUT") {
        puts.push(JSON.parse(options.body));
        if (puts.length === 1) return pending;
        return reply({ hash: "h" + (puts.length + 1), yaml: "", device: puts[puts.length - 1].device,
          hardware: device.hardware, firmware_versions: firmwareVersions });
      }
      return { ok: true, status: 200, json: async () => ({}), text: async () => "" };
    };
    window.document.getElementById("save").click();
    await sleep(10);
    refreshInput.value = "15m";
    refreshInput.dispatchEvent(new window.Event("change"));
    release(reply({ hash: "h2", yaml: "", device: puts[0].device, hardware: device.hardware,
      firmware_versions: firmwareVersions }));
    await sleep(30);
    check(refreshInput.value === "15m", "an in-flight device save replaced the newer refresh with " + refreshInput.value);
    check(window.document.getElementById("status").textContent.includes("not saved"),
      "an in-flight device save cleared the newer edits' unsaved state: " + window.document.getElementById("status").textContent);
    check(window.document.getElementById("where").textContent.includes("unsaved changes"),
      "an in-flight device save cleared the unsaved mark");
    window.document.getElementById("save").click();
    await sleep(30);
    check(puts.length === 2 && puts[1].hash === "h2" && puts[1].device.refresh === "15m",
      "the next device save did not write the newer edit with the saved hash: " + JSON.stringify(puts[1]));
  }
  for (const failure of failures) problems.push(failure);
  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("device-editor.js offered the firmware images, kept the stored pin and opened the page picker");
  }
  dom.window.close();
}

// plan-editor.js reorders the page rows by pointer drag and keeps the ↑/↓
// buttons as the keyboard path (issue #527). jsdom has no layout, so the check
// gives the rows a fixed height and drives pointerdown/move/up.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/plan-editor.js"), "utf8");
  const data = {
    name: "tour",
    new: false,
    devices: [],
    displays: [],
    pages: [{ name: "a" }, { name: "b" }, { name: "c" }],
  };
  const html = `<!doctype html><html><body>
<span id="where"></span><span id="status"></span>
<button id="rename" type="button" hidden></button><button id="delete" type="button" hidden></button>
<button id="reload" type="button"></button><button id="save" type="button"></button>
<div id="pages"></div><select id="add-page-select"></select><button id="add-page" type="button"></button><div id="page-warnings"></div>
<button id="add-window" type="button"></button><input id="refresh-default"><select id="on-refresh"><option value="current">current</option></select>
<div id="refresh-windows-list"></div><div id="refresh-warnings"></div>
<button id="add-window-def" type="button"></button><div id="window-list"></div><div id="window-warnings"></div>
<div id="plan-note"></div>
<button id="add-trigger" type="button"></button><div id="triggers"></div><div id="trigger-warnings"></div>
<div id="devices"></div>
<script id="plan-data" type="application/json">${JSON.stringify(data)}</script>
</body></html>`;
  const dom = new JSDOM(html, { url: "http://localhost/ui/plans/tour", runScripts: "outside-only", pretendToBeVisual: true });
  const { window } = dom;
  const failures = [];
  window.addEventListener("error", (event) => failures.push(event.error || event.message));
  window.addEventListener("unhandledrejection", (event) => failures.push(event.reason));
  const plan = {
    hash: "h",
    plan: {
      pages: ["a", "b", "c"],
      refresh: { default: "30m", windows: [{ window: "day", interval: "10m", on_refresh: "cycle" }] },
      triggers: [{ when: { value: "weekday", is: ["mon"] }, page: "a", alert: "" }],
    },
  };
  let lastPut = null;
  window.fetch = async (target, options = {}) => {
    const path = String(target);
    if (path.startsWith("/api/plans/")) {
      if (options.method === "PUT") {
        lastPut = JSON.parse(options.body);
        const doc = { hash: "h2", plan: lastPut.plan };
        const text = JSON.stringify(doc);
        return { ok: true, status: 200, json: async () => doc, text: async () => text };
      }
      return { ok: true, status: 200, json: async () => plan, text: async () => "" };
    }
    return { ok: true, status: 200, json: async () => ({ plugins: [] }), text: async () => "" };
  };
  window.eval(script);
  await sleep(30);

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const order = () => Array.from(window.document.querySelectorAll("#pages .page-row .name")).map((name) => name.textContent);
  const rows = () => Array.from(window.document.querySelectorAll("#pages .page-row"));
  const layOut = () => {
    const box = window.document.getElementById("pages");
    const list = rows();
    box.getBoundingClientRect = () => ({ left: 0, right: 400, top: 0, bottom: list.length * 40, width: 400, height: list.length * 40 });
    list.forEach((row, i) => {
      row.getBoundingClientRect = () => ({ left: 0, right: 400, top: i * 40, bottom: i * 40 + 32, width: 400, height: 32 });
    });
  };
  const pointer = (target, type, x, y, buttons, pointerId) => {
    const event = new window.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, buttons: buttons || 0, clientX: x, clientY: y });
    if (pointerId !== undefined) Object.defineProperty(event, "pointerId", { value: pointerId });
    target.dispatchEvent(event);
  };
  const press = (index, y, pointerId) => {
    layOut();
    pointer(rows()[index].querySelector(".drag-handle"), "pointerdown", 40, y === undefined ? index * 40 + 16 : y, 1, pointerId);
  };
  const move = (y, buttons, pointerId) => pointer(window, "pointermove", 40, y, buttons === undefined ? 1 : buttons, pointerId);
  const drop = (pointerId) => pointer(window, "pointerup", 40, 0, 0, pointerId);
  const cancel = (pointerId) => pointer(window, "pointercancel", 40, 0, 0, pointerId);
  const marker = () => {
    const list = rows();
    for (let i = 0; i < list.length; i++) {
      if (list[i].classList.contains("drop-before")) return i + ":before";
      if (list[i].classList.contains("drop-after")) return i + ":after";
    }
    return "";
  };
  const checkMarker = (expected, message) => check(marker() === expected, message + " (marker: " + (marker() || "none") + ")");
  const checkClean = (label) => {
    check(!window.document.body.classList.contains("page-dragging"), label + ": body kept page-dragging");
    check(!rows().some((row) => row.classList.contains("dragging")), label + ": a row kept dragging");
    check(marker() === "", label + ": a drop marker stayed");
  };
  const triggerPages = () => {
    const select = window.document.querySelector("#triggers .trigger-grid select");
    return select ? Array.from(select.options).slice(1).map((option) => option.value) : [];
  };

  check(order().join(",") === "a,b,c", "the editor did not list the plan pages: " + order().join(","));
  check(!!rows()[0].querySelector(".drag-handle"), "a page row has no drag handle");

  // A refresh row carries its own mode with a default choice (ADR 0193).
  const refreshMode = Array.from(window.document.querySelectorAll("#refresh-windows-list select")).pop();
  check(!!refreshMode && refreshMode.value === "cycle", "the refresh row lost its mode");
  check(!!refreshMode && refreshMode.options.length === 4, "the refresh row has no default choice");

  // Drag the first row into the gap between the second and the third. A second
  // pointer must not move the active drag.
  press(0, 16, 7);
  move(110, 1, 8);
  check(order().join(",") === "a,b,c", "a second pointer reordered the pages: " + order().join(","));
  checkMarker("", "a second pointer marked a gap");
  move(70, 1, 7);
  checkMarker("2:before", "a middle drag marked the wrong gap");
  check(rows()[0].classList.contains("dragging"), "the dragged row is not marked");
  drop(7);
  check(order().join(",") === "b,a,c", "a middle drop gave " + order().join(","));
  check(window.document.getElementById("status").textContent === "unsaved changes", "a drop did not mark the plan dirty");
  check(triggerPages().join(",") === "b,a,c", "the trigger page select kept the old page order: " + triggerPages().join(","));

  // Drops above and below the source row, outside the list and without movement
  // change nothing and clean up the drag state.
  press(0, 16);
  move(10);
  checkMarker("", "a drop above the source marked a gap");
  drop();
  check(order().join(",") === "b,a,c", "a drop above the source gave " + order().join(","));
  checkClean("a drop above the source");
  press(0, 16);
  move(30);
  checkMarker("", "a drop below the source marked a gap");
  drop();
  check(order().join(",") === "b,a,c", "a drop below the source gave " + order().join(","));
  checkClean("a drop below the source");
  press(0, 16);
  move(160);
  checkMarker("", "a drop outside the list marked a gap");
  drop();
  check(order().join(",") === "b,a,c", "a drop outside the list gave " + order().join(","));
  checkClean("a drop outside the list");
  press(0, 16);
  drop();
  check(order().join(",") === "b,a,c", "a click on the handle gave " + order().join(","));
  checkClean("a click on the handle");

  // A cancelled drag keeps the order, cleans up and does not block the next drag.
  press(0, 16);
  move(110);
  checkMarker("2:after", "a cancelled drag marked the wrong gap");
  cancel();
  check(order().join(",") === "b,a,c", "a cancelled drag gave " + order().join(","));
  checkClean("a cancelled drag");
  press(2, 96);
  move(5);
  checkMarker("0:before", "a drag above the first row marked the wrong gap");
  drop();
  check(order().join(",") === "c,b,a", "a drag to the front gave " + order().join(","));

  // A lost pointerup ends the drag instead of blocking the next one.
  press(0, 16);
  move(30, 0);
  checkClean("a lost pointerup");
  press(0, 16);
  move(70);
  checkMarker("2:before", "a drag after a lost pointerup marked the wrong gap");
  drop();
  check(order().join(",") === "b,c,a", "a drag after a lost pointerup gave " + order().join(","));

  // The ↑ and ↓ buttons still move a page after a drag.
  const down = Array.from(rows()[0].querySelectorAll("button")).find((button) => button.textContent === "↓");
  check(!!down && !down.disabled, "the first row lost its ↓ button");
  if (down) down.click();
  check(order().join(",") === "c,b,a", "a ↓ click after a drag gave " + order().join(","));

  // Save writes the new order and clears the unsaved state.
  const saveButton = window.document.getElementById("save");
  check(!saveButton.disabled, "Save is disabled after a drag");
  saveButton.click();
  await sleep(30);
  check(!!lastPut, "Save sent no PUT request");
  if (lastPut) {
    check(lastPut.plan.pages.join(",") === "c,b,a", "Save sent the pages as " + lastPut.plan.pages.join(","));
    check(!!lastPut.plan.refresh && lastPut.plan.refresh.windows[0].on_refresh === "cycle", "Save lost the refresh mode: " + JSON.stringify(lastPut.plan.refresh));
  }
  check(window.document.getElementById("status").textContent.startsWith("saved "), "Save did not report success: " + window.document.getElementById("status").textContent);
  check(!window.document.getElementById("where").textContent.includes("unsaved changes"), "Save kept the unsaved state");
  check(order().join(",") === "c,b,a", "Save changed the page order");
  check(triggerPages().join(",") === "c,b,a", "Save kept the old trigger page order: " + triggerPages().join(","));

  // A lost pointerup with a marked gap is a cancel, not a drop.
  press(0, 16);
  move(70);
  checkMarker("2:before", "a lost pointerup over a gap marked the wrong gap");
  move(70, 0);
  check(order().join(",") === "c,b,a", "a lost pointerup over a gap reordered the pages: " + order().join(","));
  checkClean("a lost pointerup over a gap");
  check(!window.document.getElementById("where").textContent.includes("unsaved changes"), "a lost pointerup over a gap marked the plan dirty");
  press(0, 16);
  move(70);
  checkMarker("2:before", "a drag after a lost pointerup over a gap marked the wrong gap");
  drop();
  check(order().join(",") === "b,c,a", "a drag after a lost pointerup over a gap gave " + order().join(","));

  // A window definition, a rename and a page visibility reach the file
  // (ADR 0192). The rename must move the page chips with it.
  window.document.getElementById("add-window-def").click();
  await sleep(10);
  const windowName = window.document.querySelector("#window-list input[type=text]");
  check(!!windowName && windowName.value === "window-1", "the window panel did not add a window");
  if (windowName) {
    windowName.value = "hell";
    windowName.dispatchEvent(new window.Event("change"));
    await sleep(10);
  }
  const chips = Array.from(rows()[2].querySelectorAll(".vis label")).map((label) => label.textContent);
  check(chips.includes("hell"), "the page row lost the renamed window: " + chips.join(","));
  const never = Array.from(rows()[2].querySelectorAll(".vis label")).find((label) => label.textContent === "never");
  check(!!never, "the page row has no never choice");
  if (never) never.querySelector("input").click();
  await sleep(10);
  window.document.getElementById("save").click();
  await sleep(30);
  const saved = lastPut ? JSON.stringify(lastPut.plan) : "";
  check(saved.includes('"visible":"never"'), "the save lost the page visibility: " + saved);
  check(!!lastPut && lastPut.plan.windows && lastPut.plan.windows.hell !== undefined, "the save lost the window: " + saved);

  // Removing the window drops it from the page chips and the saved plan.
  const chip = Array.from(rows()[2].querySelectorAll(".vis label")).find((label) => label.textContent === "hell");
  check(!!chip, "the page row lost the renamed window");
  if (chip) chip.querySelector("input").click();
  await sleep(10);
  const remove = window.document.querySelector("#window-list .entry-head button");
  check(!!remove, "the window row has no remove button");
  if (remove) remove.click();
  await sleep(10);
  const after = Array.from(rows()[2].querySelectorAll(".vis label")).map((label) => label.textContent);
  check(!after.includes("hell"), "a removed window stayed on the page: " + after.join(","));
  check(!!window.document.querySelector("#window-list .hint"), "the window panel kept a row after the removal");
  window.document.getElementById("save").click();
  await sleep(30);
  const savedDeleted = lastPut ? JSON.stringify(lastPut.plan) : "";
  check(!savedDeleted.includes("hell"), "the save kept the removed window: " + savedDeleted);

  // An edit made while a plan save is in flight survives the response and
  // keeps the editor dirty (issue #854).
  {
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const puts = [];
    const reply = (doc) => ({ ok: true, status: 200, json: async () => doc, text: async () => JSON.stringify(doc) });
    window.fetch = async (target, options = {}) => {
      if (String(target).startsWith("/api/plans/") && options.method === "PUT") {
        puts.push(JSON.parse(options.body));
        if (puts.length === 1) return pending;
        return reply({ hash: "h" + (puts.length + 1), plan: puts[puts.length - 1].plan });
      }
      return { ok: true, status: 200, json: async () => ({ plugins: [] }), text: async () => "" };
    };
    saveButton.click();
    await sleep(10);
    window.document.getElementById("add-window-def").click();
    await sleep(10);
    check(!!window.document.querySelector("#window-list input[type=text]"),
      "the plan editor added no window during the pending save");
    release(reply({ hash: "h2", plan: puts[0].plan }));
    await sleep(30);
    check(!!window.document.querySelector("#window-list input[type=text]"),
      "an in-flight plan save dropped the newer window");
    check(window.document.getElementById("where").textContent.includes("unsaved changes"),
      "an in-flight plan save cleared the unsaved mark");
    check(window.document.getElementById("status").textContent.includes("not saved"),
      "an in-flight plan save cleared the newer edits' unsaved state: " + window.document.getElementById("status").textContent);
    saveButton.click();
    await sleep(30);
    const savedWindows = puts.length === 2 && puts[1].plan.windows ? Object.keys(puts[1].plan.windows) : [];
    check(puts.length === 2 && puts[1].hash === "h2" && savedWindows.length === 1,
      "the next plan save did not write the newer window with the saved hash: " + JSON.stringify(puts[1]));
  }

  for (const failure of failures) problems.push(failure);
  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("plan-editor.js reordered pages by drag, renamed a window and saved the visibility");
  }
  dom.window.close();
}

// command.js names the shortcut of the platform in the Search link at the foot
// of the rail (ADR 0152). A hardcoded key in the template told every Windows
// operator to press Cmd, so the check runs both platforms.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/command.js"), "utf8");
  const body = `<button class="rail-search" id="cmd-open" type="button"><span>Search</span><kbd></kbd></button>`;

  const label = async (platform) => {
    const dom = new JSDOM(`<!doctype html><html><body>${body}</body></html>`, { url: "http://localhost/ui", runScripts: "outside-only" });
    const { window } = dom;
    Object.defineProperty(window.navigator, "userAgentData", { value: { platform } });
    window.eval(script);
    const trigger = window.document.getElementById("cmd-open");
    const answer = { key: trigger.querySelector("kbd").textContent, title: trigger.title };
    dom.window.close();
    return answer;
  };

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };

  const windows = await label("Windows");
  check(windows.key === "Ctrl+K", "Windows shows " + JSON.stringify(windows.key));
  check(windows.title === "Search (Ctrl+K)", "Windows titles the button " + JSON.stringify(windows.title));
  const mac = await label("macOS");
  check(mac.key === "⌘K", "macOS shows " + JSON.stringify(mac.key));

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("command.js named Ctrl+K on Windows and ⌘K on macOS");
  }
}

// command.js names the shortcut of the platform in the Search link at the foot
// of the rail (ADR 0152). A hardcoded key in the template told every Windows
// operator to press Cmd, so the check runs both platforms.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/command.js"), "utf8");
  const body = `<button class="rail-search" id="cmd-open" type="button"><span>Search</span><kbd></kbd></button>`;

  const label = async (platform) => {
    const dom = new JSDOM(`<!doctype html><html><body>${body}</body></html>`, { url: "http://localhost/ui", runScripts: "outside-only" });
    const { window } = dom;
    Object.defineProperty(window.navigator, "userAgentData", { value: { platform } });
    window.eval(script);
    const trigger = window.document.getElementById("cmd-open");
    const answer = { key: trigger.querySelector("kbd").textContent, title: trigger.title };
    dom.window.close();
    return answer;
  };

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };

  const windows = await label("Windows");
  check(windows.key === "Ctrl+K", "Windows shows " + JSON.stringify(windows.key));
  check(windows.title === "Search (Ctrl+K)", "Windows titles the button " + JSON.stringify(windows.title));
  const mac = await label("macOS");
  check(mac.key === "⌘K", "macOS shows " + JSON.stringify(mac.key));

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("command.js named Ctrl+K on Windows and ⌘K on macOS");
  }
}

// command.js names the shortcut of the platform in the Search link at the foot
// of the rail (ADR 0152). A hardcoded key in the template told every Windows
// operator to press Cmd, so the check runs both platforms.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/command.js"), "utf8");
  const body = `<button class="rail-search" id="cmd-open" type="button"><span>Search</span><kbd></kbd></button>`;

  const label = async (platform) => {
    const dom = new JSDOM(`<!doctype html><html><body>${body}</body></html>`, { url: "http://localhost/ui", runScripts: "outside-only" });
    const { window } = dom;
    Object.defineProperty(window.navigator, "userAgentData", { value: { platform } });
    window.eval(script);
    const trigger = window.document.getElementById("cmd-open");
    const answer = { key: trigger.querySelector("kbd").textContent, title: trigger.title };
    dom.window.close();
    return answer;
  };

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };

  const windows = await label("Windows");
  check(windows.key === "Ctrl+K", "Windows shows " + JSON.stringify(windows.key));
  check(windows.title === "Search (Ctrl+K)", "Windows titles the button " + JSON.stringify(windows.title));
  const mac = await label("macOS");
  check(mac.key === "⌘K", "macOS shows " + JSON.stringify(mac.key));

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("command.js named Ctrl+K on Windows and ⌘K on macOS");
  }
}

// zoom.js opens the dashboard preview in the dialog outside the polled region
// (issue #398). jsdom has no modal dialog, so the check shims showModal/close.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/zoom.js"), "utf8");
  const html = `<!doctype html><html><body>
<button type="button" data-zoom data-kind="image" data-device="flur" data-page="uebersicht" data-page-url="/ui/pages/uebersicht" data-served="2 min ago"><img src="/image.png"></button>
<button type="button" data-zoom data-kind="text" data-device="lcd" data-page="hinweise"><pre>eins
zwei</pre></button>
<dialog id="zoom"><button data-close></button><figure><img><pre hidden></pre><figcaption><p><strong class="zoom-device"></strong> · <a class="zoom-page"></a></p><p class="zoom-served" hidden></p></figcaption></figure></dialog>
</body></html>`;
  const dom = new JSDOM(html, { url: "http://localhost/ui", runScripts: "outside-only" });
  const { window } = dom;
  const failures = [];
  window.addEventListener("error", (event) => failures.push(event.error || event.message));
  window.HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  window.HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  window.eval(script);

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const buttons = window.document.querySelectorAll("button[data-zoom]");
  const dialog = window.document.getElementById("zoom");

  buttons[0].click();
  check(dialog.open, "the image preview did not open the dialog");
  check(dialog.querySelector("img").src.endsWith("/image.png"), "the dialog lost the preview source");
  check(!dialog.querySelector("img").hidden && dialog.querySelector("pre").hidden, "the dialog shows the wrong cell");
  check(dialog.querySelector(".zoom-device").textContent === "flur", "the dialog lost the device");
  check(dialog.querySelector(".zoom-page").getAttribute("href") === "/ui/pages/uebersicht", "the dialog lost the page link");
  check(dialog.querySelector(".zoom-served").textContent === "Served 2 min ago", "the dialog lost the served time");

  dialog.querySelector("[data-close]").click();
  check(!dialog.open, "the close button did not close the dialog");

  buttons[1].click();
  check(dialog.querySelector("pre").textContent === "eins\nzwei", "the dialog lost the text");
  check(dialog.querySelector("img").hidden && !dialog.querySelector("pre").hidden, "the text cell is hidden");
  check(!dialog.querySelector(".zoom-page").hasAttribute("href"), "a page without a URL kept a link");

  for (const failure of failures) problems.push(failure);
  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("zoom.js opened the image and the text preview");
  }
  dom.window.close();
}

// titlebar.js keeps one primary action and moves the rest into the overflow
// menu on a narrow screen (issue #397). Moving nodes keeps their listeners.
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/titlebar.js"), "utf8");
  const html = `<!doctype html><html><body>
<div class="topbar-end"><div class="title-actions">
<div id="view-switch" class="view-switch" role="group" aria-label="Pages view"><a href="/ui/pages?view=list" aria-label="List"></a><a href="/ui/pages?view=cards" aria-label="Cards"></a></div>
<button id="copy" type="button">Copy page…</button>
<button id="rename" type="button" hidden>Rename</button>
<button id="delete" type="button" class="danger">Delete</button>
<button id="reload" type="button">Reload</button>
<button id="save" type="button" class="primary">Save</button>
</div><div class="action-overflow"><button id="action-more" type="button" aria-expanded="false" hidden>⋯</button><div id="action-menu" role="menu" hidden></div></div></div>
</body></html>`;
  const dom = new JSDOM(html, { url: "http://localhost/ui", runScripts: "outside-only" });
  const { window } = dom;
  const listeners = [];
  const media = {
    matches: true,
    addEventListener: (type, fn) => type === "change" && listeners.push(fn),
  };
  window.matchMedia = () => media;
  window.eval(script);

  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const actions = window.document.querySelector(".title-actions");
  const menu = window.document.getElementById("action-menu");
  const more = window.document.getElementById("action-more");
  const byId = (id) => window.document.getElementById(id);

  check(!more.hidden, "the narrow title bar has no overflow button");
  check(actions.contains(byId("save")), "the primary action left the title bar");
  check(actions.contains(byId("view-switch")), "the icon view switch left the title bar");
  check(menu.contains(byId("rename")) && menu.contains(byId("delete")) && menu.contains(byId("reload")), "the secondary actions are not in the menu");
  check(menu.contains(byId("copy")), "Copy page… did not move into the overflow menu");
  check(!actions.contains(byId("reload")), "a secondary action stayed in the title bar");

  more.click();
  check(!menu.hidden && more.getAttribute("aria-expanded") === "true", "the overflow menu did not open");
  menu.click();
  check(menu.hidden && more.getAttribute("aria-expanded") === "false", "an action click did not close the menu");

  media.matches = false;
  for (const fn of listeners) fn();
  check(more.hidden, "the wide title bar still shows the overflow button");
  check(["view-switch", "copy", "rename", "delete", "reload", "save"].every((id) => actions.contains(byId(id))), "the wide title bar lost an action");
  check(byId("view-switch").nextElementSibling === byId("copy"), "the wide title bar moved the view switch");
  check(byId("copy").nextElementSibling === byId("rename"), "the wide title bar moved Copy page… behind Rename");
  check(byId("save").nextElementSibling === null, "the wide title bar changed the action order");

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("titlebar.js collapsed and restored the actions");
  }
  dom.window.close();
}

// config-value.js edits declared plugin config lists, maps and objects from
// their schema and writes JSON back into the fallback YAML textarea (ADR 0269).
{
  const script = await readFile(join(root, "server/internal/paperboy/ui/config-value.js"), "utf8");
  const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost/ui", runScripts: "outside-only" });
  const { window } = dom;
  window.eval(script);
  const problems = [];
  const check = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const fire = (el, type) => el.dispatchEvent(new window.Event(type, { bubbles: true }));
  const addRoot = (id, schema, value, yaml) => {
    const root = window.document.createElement("div");
    root.id = id;
    root.className = "value-editor";
    root.dataset.schema = JSON.stringify(schema);
    root.dataset.value = JSON.stringify(value);
    const ta = window.document.createElement("textarea");
    ta.value = yaml || "";
    root.appendChild(ta);
    window.document.body.appendChild(root);
    window.pbConfigValue.enhance(root);
    return { root, ta };
  };
  const parse = (ta) => JSON.parse(ta.value);

  const feedSchema = {
    type: "list",
    items: {
      type: "one_of",
      one_of: [
        { type: "string", title: "URL" },
        { type: "object", title: "Named entry", fields: {
          name: { type: "string" },
          url: { type: "string", required: true },
        } },
      ],
    },
  };
  const feeds = addRoot("feeds", feedSchema, ["https://a", { name: "b", url: "https://b" }], "- https://a\n");
  check(feeds.ta.hidden, "the YAML fallback textarea is still visible");
  check(feeds.root.querySelectorAll(".cv-editor > .cv-list > .value-list > .value-card").length === 2, "the list did not render its two entries");
  check(feeds.root.querySelector(".cv-editor > .cv-list > .value-list > .value-card > .value-card-row").lastElementChild.classList.contains("row-tools"),
    "the entry buttons are not after the value");
  const feedCards = () => feeds.root.querySelectorAll(".cv-editor > .cv-list > .value-list > .value-card");
  check(feedCards()[0].querySelector("select.cv-kind").value === "0" && feedCards()[1].querySelector("select.cv-kind").value === "1",
    "the one_of choice did not follow the stored value");
  const urlInputs = feedCards()[1].querySelectorAll('input[type="text"]');
  check(urlInputs.length === 2 && urlInputs[1].value === "https://b", "the object fields did not show the stored entry");

  const addEntry = feeds.root.querySelector(".cv-editor > .cv-list > .add-btn");
  check(addEntry.textContent === "+" && addEntry.title === "Add entry", "the add button is not a + with a tooltip");
  const removeEntry = feedCards()[0].querySelector('button[title="Remove entry"]');
  check(removeEntry && removeEntry.textContent === "" && removeEntry.querySelector("use").getAttribute("href") === "#i-trash",
    "the remove button is not the trash icon");
  addEntry.click();
  check(feedCards().length === 3, "Add entry did not append an entry");
  const newInput = feedCards()[2].querySelector('input[type="text"]');
  newInput.value = "https://c";
  fire(newInput, "input");
  let saved = parse(feeds.ta);
  check(Array.isArray(saved) && saved.length === 3 && saved[2] === "https://c", "a scalar entry did not serialize: " + feeds.ta.value);

  const firstKind = feedCards()[0].querySelector("select.cv-kind");
  firstKind.value = "1";
  fire(firstKind, "change");
  const firstInputs = feedCards()[0].querySelectorAll('input[type="text"]');
  check(firstInputs.length === 2, "switching the entry kind did not show the object fields");
  firstInputs[1].value = "https://x";
  fire(firstInputs[1], "input");
  saved = parse(feeds.ta);
  check(saved[0] && saved[0].url === "https://x", "an object entry did not serialize: " + feeds.ta.value);

  const groupSchema = {
    type: "map",
    values: {
      type: "object",
      fields: {
        items: { type: "list", items: { type: "string" } },
        enabled: { type: "bool", default: true },
      },
    },
  };
  const groups = addRoot("groups", groupSchema, { anna: { items: ["a"], enabled: false } }, "anna:\n  items: [a]\n");
  const groupCard = groups.root.querySelector(".value-card");
  check(groupCard.querySelector(".cv-key").value === "anna", "the map key did not render");
  const groupInputs = groupCard.querySelectorAll('input[type="text"]');
  check(groupInputs.length === 2 && groupInputs[1].value === "a", "the nested list did not show its entry");
  const enabled = groupCard.querySelector("select.cv-control");
  check(enabled && enabled.value === "false", "the nested bool did not show false");
  const addGroup = groups.root.querySelector(".cv-editor > .cv-map > .add-btn");
  addGroup.click();
  const cards = groups.root.querySelectorAll(".cv-editor > .cv-map > .value-list > .value-card");
  check(cards.length === 2, "Add entry did not append a map entry");
  const key = cards[1].querySelector(".cv-key");
  key.value = "ben";
  fire(key, "input");
  const itemsAdd = cards[1].querySelector(".cv-list .add-btn");
  itemsAdd.click();
  const itemInput = cards[1].querySelector('.cv-list input[type="text"]');
  itemInput.value = "x";
  fire(itemInput, "input");
  const bool = cards[1].querySelector("select.cv-control");
  bool.value = "true";
  fire(bool, "change");
  saved = parse(groups.ta);
  check(saved && saved.ben && saved.ben.items && saved.ben.items[0] === "x" && saved.ben.enabled === true,
    "the nested map value did not serialize: " + groups.ta.value);

  // A schema-less legacy list is a freeform value with a kind choice.
  const free = addRoot("free", { type: "list" }, "one");
  const kind = free.root.querySelector(".cv-any-head select.cv-kind");
  check(kind && kind.value === "string", "a freeform value did not start from its stored type");
  kind.value = "number";
  fire(kind, "change");
  check(parse(free.ta) === 0, "switching a freeform value to a number did not update the fallback: " + free.ta.value);

  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("config-value.js edited nested lists, maps, objects and choices");
  }
  dom.window.close();
}
