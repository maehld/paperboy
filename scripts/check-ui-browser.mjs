// Browser checks for editor behavior that jsdom cannot see: CSS container
// queries of the placing icons, real pointer sequences and the action bar for
// small cells (issue #1032). The fixture serves the real editor stylesheet and
// script with a mocked page API, so the check needs no Go build or instance.
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
let chromium;
try {
  ({ chromium } = require("playwright"));
} catch {
  console.error("playwright is not installed; run `npm install --no-save playwright` or set NODE_PATH.");
  process.exit(1);
}

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const ui = join(root, "server/internal/paperboy/ui");

const editorPage = await readFile(join(ui, "editor-page.html"), "utf8");
const style = /<style>([\s\S]*?)<\/style>/.exec(editorPage);
if (!style) throw new Error("editor-page.html has no style block");

const palette = `<input id="palette-filter" type="search"><div id="palette"></div>`;
const editorBody = `<h2><span id="file-label"></span></h2><span id="preview-where"></span><span id="status"></span>
<button id="copy" type="button" hidden></button><button id="rename" type="button"></button><button id="delete" type="button"></button><button id="save" type="button"></button>
<input id="title">
<label class="field"><span>Status bar</span><span><input id="show-status-bar" type="checkbox"> show</span></label>
<input id="divider" type="checkbox">
${palette}<span id="render-hint"></span><button id="undo" type="button"></button><button id="redo" type="button"></button><button id="show-cells" type="button" aria-pressed="true"></button>
<div class="col"><section class="panel board-panel"><div id="board"></div><div id="placing-bar" class="placing-bar" role="toolbar" aria-label="Insert widget" hidden></div><p id="board-note"></p><p id="preview-error" hidden></p></section></div>
<div id="display-switch"><a href="#" data-display="e1001" class="active">e1001<span class="variant-mark" hidden></span></a><a href="#" data-display="e1003">e1003<span class="variant-mark" hidden></span></a></div>
<button id="variant-toggle" type="button" aria-pressed="false"></button><section id="layout-card"></section><section id="inspector"></section>`;

const plugins = {
  plugins: [{
    name: "demo",
    description: {
      title: "Demo",
      widgets: [
        { widget: "clock", title: "Clock" },
        { widget: "chart", title: "Chart" },
      ],
    },
  }],
};

const leaf = () => ({ widget: "demo/clock", args: {} });
const gridLayout = (columns, rows) => ({
  split: "column",
  children: Array.from({ length: rows }, () => ({
    split: "row",
    children: Array.from({ length: columns }, leaf),
  })),
});

// The board widths put the cell content boxes near the 96 x 88 px limits.
const pages = {
  wide: { width: 840, layout: leaf() },
  dense: { width: 857, layout: gridLayout(8, 4) },
  short: { width: 840, layout: gridLayout(4, 6) },
};

const start = {
  name: "demo", display: "e1001", kind: "image", width: 800, height: 480,
  displays: [{ name: "e1001", kind: "image", width: 800, height: 480 }],
  page_exists: true, page_hash: "h",
};

// A valid 1 x 1 transparent PNG for previews and widget thumbnails.
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");

const server = createServer(async (req, res) => {
  const url = new URL(req.url, "http://localhost");
  const path = url.pathname;
  try {
    if (path.startsWith("/ui/pages/")) {
      const name = path.slice("/ui/pages/".length);
      const page = pages[name];
      if (!page) {
        res.writeHead(404);
        res.end("not found");
        return;
      }
      const data = { ...start, name };
      const html = `<!doctype html><html lang="en" data-theme="light"><head><meta charset="utf-8">
<title>${name} · Configuration · Paperboy</title>
<link rel="stylesheet" href="/ui/tokens.css"><link rel="stylesheet" href="/ui/ui.css">
<style>${style[1]}</style>
<style>#board { width: ${page.width}px !important; max-width: none !important; }</style>
</head><body class="editor">${editorBody}
<script id="editor-data" type="application/json">${JSON.stringify(data)}</script>
<script src="/ui/dialog.js"></script><script src="/ui/args.js"></script><script src="/ui/editor.js"></script>
</body></html>`;
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      res.end(html);
      return;
    }
    if (path.startsWith("/ui/")) {
      const file = join(ui, path.slice("/ui/".length));
      if (!file.startsWith(ui)) {
        res.writeHead(404);
        res.end("not found");
        return;
      }
      const body = await readFile(file);
      const type = path.endsWith(".css") ? "text/css" : path.endsWith(".js") ? "text/javascript" : "application/octet-stream";
      res.writeHead(200, { "Content-Type": type });
      res.end(body);
      return;
    }
    if (path === "/api/plugins") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(plugins));
      return;
    }
    if (path.startsWith("/api/pages/")) {
      const name = path.slice("/api/pages/".length).split("/")[0];
      const page = pages[name];
      res.writeHead(page ? 200 : 404, { "Content-Type": "application/json" });
      res.end(JSON.stringify(page ? { file: "", hash: "h", template: { kind: "image", style: {}, layout: page.layout } } : {}));
      return;
    }
    if (path.startsWith("/api/preview") || path.startsWith("/api/widget")) {
      res.writeHead(200, { "Content-Type": "image/png" });
      res.end(png);
      return;
    }
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end("{}");
  } catch (err) {
    res.writeHead(500);
    res.end(String(err));
  }
});

await new Promise((done) => server.listen(0, "127.0.0.1", done));
const base = "http://127.0.0.1:" + server.address().port;

const problems = [];
const check = (condition, message) => {
  if (!condition) problems.push(message);
};

const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1000, height: 900 }, colorScheme: "light" });
  const errors = [];
  page.on("pageerror", (err) => errors.push(err.message));
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  const open = async (name) => {
    await page.goto(`${base}/ui/pages/${name}`, { waitUntil: "networkidle" });
    await page.waitForSelector("#palette button.widget");
  };
  const pick = async (name) => {
    await page.locator("#palette button.widget", { hasText: name }).click();
    await page.waitForTimeout(100);
  };
  const names = async () => page.locator("#board .cell.image .w").allTextContents();

  // A large cell shows all five icon buttons and the real click inserts at the
  // left edge without starting a cell drag. Undo restores the leaf; the center
  // icon replaces the widget.
  await open("wide");
  await pick("chart");
  const inline = page.locator("#board .cell.image .insert, #board .cell.image .replace");
  check(await inline.count() === 5, "a large cell does not show five inline icons");
  check(await page.locator("#board .cell.image .insert:visible").count() === 4 &&
    await page.locator("#board .cell.image .replace:visible").count() === 1,
    "the inline icons are not visible on a large cell");
  const box = await page.locator("#board .cell.image .insert.left").boundingBox();
  check(!!box && Math.round(box.width) === 24 && Math.round(box.height) === 24,
    "an inline icon is not 24 x 24 px: " + JSON.stringify(box));
  await page.locator("#board .cell.image .insert.left").click();
  check((await names()).join(",") === "demo/chart,demo/clock",
    "the real left icon click did not insert before the cell: " + (await names()).join(","));
  check(await inline.count() === 0, "the inline icons stay after inserting");
  await page.locator("#undo").click();
  check((await names()).join(",") === "demo/clock", "undo did not restore the single leaf");
  await pick("chart");
  await page.locator("#board .cell.image .replace").click();
  check((await names()).join(",") === "demo/chart", "the center icon did not replace the widget");
  check(await inline.count() === 0, "the inline icons stay after replacing");

  // A cell whose content box is just under 96 px wide (95.3 px) hides the inline
  // icons and opens the action bar on a real tap. This is the case where a
  // border-box check and a 95 px max-width query disagree.
  await open("dense");
  const small = await page.evaluate(() => {
    const cell = document.querySelector("#board .cell.image");
    const r = cell.getBoundingClientRect();
    const s = getComputedStyle(cell);
    const px = (name) => parseFloat(s[name]) || 0;
    return {
      width: r.width - px("paddingLeft") - px("paddingRight") - px("borderLeftWidth") - px("borderRightWidth"),
      height: r.height - px("paddingTop") - px("paddingBottom") - px("borderTopWidth") - px("borderBottomWidth"),
      cells: document.querySelectorAll("#board .cell.image").length,
    };
  });
  check(small.width > 95 && small.width < 96, "the width threshold fixture missed the 95–96 px range: " + small.width);
  await pick("chart");
  check(!(await page.locator("#board .cell.image .insert").first().isVisible()),
    "a cell under 96 px content width still shows inline icons");
  const before = small.cells;
  await page.locator("#board .cell.image").first().click();
  check((await names())[0] === "demo/clock", "a tap on a small cell replaced it instead of selecting it");
  check(await page.locator("#placing-bar").isVisible(), "a small cell tap did not open the action bar");
  const firstBarButton = page.locator('#placing-bar [data-zone="left"]');
  check(await firstBarButton.isVisible(), "the action bar lacks the left insert icon");
  const barBox = await firstBarButton.boundingBox();
  check(!!barBox && Math.round(barBox.width) === 40 && Math.round(barBox.height) === 40,
    "an action bar button is not 40 x 40 px: " + JSON.stringify(barBox));
  await firstBarButton.click();
  check((await names()).length === before + 1 && (await names())[0] === "demo/chart",
    "the action bar left icon did not insert: " + (await names()).slice(0, 3).join(","));
  check(!(await page.locator("#placing-bar").isVisible()), "the action bar stays after inserting");

  // A cell whose height content is just under 88 px also uses the action bar.
  await open("short");
  const shortCell = await page.evaluate(() => {
    const cell = document.querySelector("#board .cell.image");
    const r = cell.getBoundingClientRect();
    const s = getComputedStyle(cell);
    const px = (name) => parseFloat(s[name]) || 0;
    return {
      width: r.width - px("paddingLeft") - px("paddingRight") - px("borderLeftWidth") - px("borderRightWidth"),
      height: r.height - px("paddingTop") - px("paddingBottom") - px("borderTopWidth") - px("borderBottomWidth"),
    };
  });
  check(shortCell.width > 96 && shortCell.height < 88,
    "the height threshold fixture is outside its range: " + JSON.stringify(shortCell));
  await pick("chart");
  check(!(await page.locator("#board .cell.image .insert").first().isVisible()),
    "a cell under 88 px content height still shows inline icons");
  await page.locator("#board .cell.image").first().click();
  check(await page.locator("#placing-bar").isVisible(), "a short cell tap did not open the action bar");

  // Cancelling a palette drag after selecting a small cell must remove the
  // action bar and leave no dead inline icons.
  const thumb = page.locator("#palette button.widget", { hasText: "chart" }).locator(".thumb");
  const thumbBox = await thumb.boundingBox();
  await page.mouse.move(thumbBox.x + thumbBox.width / 2, thumbBox.y + thumbBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(10, 10, { steps: 4 });
  await page.mouse.up();
  await page.waitForTimeout(100);
  check(!(await page.locator("#placing-bar").isVisible()), "a cancelled palette drag leaves the action bar open");
  check(await page.locator("#board .cell.image .insert, #board .cell.image .replace").count() === 0,
    "a cancelled palette drag leaves dead inline icons");

  for (const error of errors) problems.push("browser error: " + error);
  if (problems.length) {
    for (const problem of problems) console.error(problem);
    process.exitCode = 1;
  } else {
    console.log("browser UI check passed: inline icons, small-cell action bar, thresholds and drag cancel");
  }
} finally {
  await browser.close();
  server.close();
}
