# Project knowledge and working rules

## Goal and communication

Paperboy is a display service for ePaper and text displays (own firmware with deep sleep, ADR 0041 and ADR 0232). Since v2 (ADR 0049) a page is a grid of widgets, and every widget comes from a plugin: a long-running program configured in `paperboy.yaml` that draws the widget in exactly the size of its cell. Paperboy composes the pages and delivers them according to a plan per device. Evolved from SolarAI's display service `displayd` (ADR 0028, 0029).

- Communicate with the user in German.
- Everything in the software is English: identifiers, comments, log messages, error messages, CLI help texts, commit messages and documentation (README, AGENTS.md, new ADRs) (ADR 0031). Paperboy must support multiple languages and number/date formats; the global `language` reaches the plugins with every request, and the built-in image texts (battery warning, status bar messages, notices) follow it. ADRs 0012–0030 stay German.
- Adapt changes in structure and naming to the existing code.
- **Read `docs/design/` before you change behavior** and change the document that owns it in the same commit. The documents describe the current state; the ADRs describe why it became that state.
- For larger requests (e.g. removing features or options, multiple files/ADRs affected), briefly summarize before implementation (what changes, what stays, risks) and carry them out only after confirmation by the user.
- Paperboy does not import any SolarAI packages. Data sources are reached only by plugins (a SolarAI plugin talks to SolarAI over HTTP itself); Paperboy talks only to plugins, over stdin/stdout.

## Documentation

Each fact lives in exactly one place. Update the page that owns a behavior, not every page that mentions it.

| Where | Owns |
|---|---|
| `README.md` | Overview, quick start, documentation index, licence |
| `docs/setup.md`, `docs/content.md`, `docs/runtime.md`, `docs/releases.md` | What the operator does: instance, configuration, pages, plans, web UI, device API, downloads |
| `docs/design/01-system.md` | Parts and processes, instance directory, configuration, reload, data flow, code map |
| `docs/design/02-content.md` | Pages, widgets, the grid, typography, text pages, plans, triggers, conditions |
| `docs/design/03-devices.md` | Display types, device files, device API, state, power, delivery, firmware, hardware findings |
| `docs/design/04-operator-ui.md` | Overview, stats, downloads, previews, virtual display, editors, page and plan API, password |
| `docs/design/05-plugins.md` | Protocol, plugin host, versions, state and blobs, value conditions, the shipped plugins |
| `docs/design/06-delivery.md` | Release trains, assets, workflows, the download client, cache, inventory |
| `docs/design/07-design-language.md` | The shared type scale, the layout line tokens and the components of plugin widgets |
| `docs/design/08-operator-ui.md` | The operator UI style: roles, type, space, components, a new page |
| `docs/glossary.md` | The terms. One term per thing; a second word for a known thing is a bug |
| `docs/plugins/<plugin>.md` | One shipped plugin: config, widgets, args, data source |
| `docs/adr/` | Why a decision was made. Never rewritten, superseded by a new ADR |

- English documents follow ASD-STE100 as the house style: at most 25 words per sentence, active voice, present tense, imperative for steps, no filler words. `./scripts/check-docs.sh` checks sentence length and filler words of the documents in its default set.
- A shipped plugin is documented in `docs/plugins/<plugin>.md`; `docs/plugins/README.md` lists them and the README links there. Update that file when a plugin changes.
- A new plugin also gets an example page in `examples/pages/`, is added to the tour plan `examples/plans/tour.yaml` and is listed in `examples/README.md`.
- Document significant decisions as ADRs under `docs/adr/` (template `0000-vorlage.md`, maintain the index `docs/adr/README.md`). ADRs 0012–0030 originate from SolarAI (0030 applies to both); new ADRs from 0032. Do not rewrite existing ADRs, supersede them with new ones.

## Versioning and decisions

- Git repository `github.com/maehld/paperboy`, branch `main`. After **every completed work step** create a commit with an **English** commit message in the imperative (ADR 0031). Run the appropriate checks before committing.
- **Work goes through issues and pull requests by default:** create (or reuse) an issue, work on a branch, open a PR and leave merging to the user. For small changes ask whether a direct commit to `main` is fine; without an explicit yes keep the default.
- **Work in a worktree, never in the main checkout:** create one for the issue (`worktree_create`), keep the checkout on `main` untouched and do not reuse another worktree's branch.
- **Rebase onto `main` right before opening the pull request** (`git fetch origin` then `git rebase origin/main`), so the PR starts from the current base and the conflict resolution happens in the branch, not on the base. A new worktree starts at the local checkout's `HEAD`, so fetch in the main checkout first or start the branch at `origin/main`.
- **Pull requests are always squash-merged**, so one PR becomes exactly one commit on `main` whose body keeps the PR commits as bullet points. The issue number goes at the end of the commit message: the subject ends with `[#<issue>]` and the message ends with `Closes #<issue>` before trailers such as `Co-authored-by`, e.g. `Reload configuration on change [#1]` (commit `8958866`).
- When work on an issue starts (also by a subagent), assign the issue to the user (`gh issue edit <n> --add-assignee @me`).
- **The steps of an issue are in [Working with coding agents](docs/development.md#working-with-coding-agents):** the operator assesses whether a review is needed, the coding agent implements, and an optional review agent checks the result.
- **Releases (ADR 0056, ADR 0147, ADR 0148, ADR 0150):** one repository, three release trains, one tag per release. `server-vX.Y.Z` carries the server binaries and their SemVer version. `plugins-YYYY.MM.DD[.N]` and `firmware-YYYY.MM.DD[.N]` carry the plugin zips and the firmware bundle, labelled by a date. Several tags may point to the same commit. A second release of a train on a day appends `.1`, `.2`; `-rc.N`/`-beta.N` marks a prerelease. `scripts/check-release-tag.sh` checks the tag. Only `release.yml` creates a release; *CI*, *Plugins* and *Firmware* build artifacts for changes and pull requests. Assets: `paperboy-<os>-<arch>[.exe]`, `paperboy-plugins-<os>-<arch>.zip`, `paperboy-firmware.zip` (one bundle with the images of every hardware type, unpacks to `firmware/`, ADR 0059, 0060, 0063), `paperboy-factory-firmware.zip` beside the bundle (flat zip with `<hardware>-idf-v<version>-factory.bin` for USB or browser flashing, no manifest, ADR 0237), and `SHA256SUMS`. The container image is the primary server artifact: the `server-v*` release run builds and pushes it and waits for it (final: `X.Y.Z`, `X.Y`, and `latest` for the newest final; prerelease: only the full version). *Docker* only checks the image on pull requests. The newest final server release carries GitHub's latest badge; an older final server release, a plugin/firmware release and a prerelease do not (ADR 0248). The server version comes from Go's VCS stamping, so release builds need full history (`fetch-depth: 0`). **Every plugin has its own version in `plugins/cmd/<plugin>/VERSION`** (embedded, ADR 0075): the zip names the programs `<plugin>-v<version>`, raise the version in the same commit as the change, and the *Plugins* workflow fails a pull request that changes `plugins/cmd/<plugin>` without raising it (`scripts/check-plugin-versions.sh`). A change to `sdk/plugin` or `sdk/render` raises every plugin's version, because every program contains them; `sdk/design`, `sdk/format` and `sdk/shopicons` are optional and a change there raises only the plugins that import them; other shared code under `sdk/` and the module files only warn (ADR 0107). **The own firmware version is `firmware/idf/VERSION`** (ADR 0235): `extra_env.py` injects it as `PAPERBOY_FW_VERSION`, images are named `<hardware>-idf-v<version>.bin`, the factory image adds `-factory` and stays outside the OTA bundle (ADR 0237), and a firmware release signs the images with the `OTA_SIGNING_KEY` secret in a separate protected signing job and bundles their manifests (ADR 0234, 0255). Do not split the repository: the firmware may move to its own repository only after it has run on real hardware, and plugins only behind an SDK for third parties (ADR 0056). Details in `docs/design/06-delivery.md`.
- **Layout (ADR 0146):** one repository, three Go modules. `server/` holds the service, `plugins/` the shipped plugin programs and `sdk/` the plugin protocol and the shared drawing. `go.work` binds the modules for local builds; each module also builds alone through its `replace` directive. The firmware stays in `firmware/`. Name the modules in tests and builds (`go test ./server/... ./plugins/... ./sdk/...`); `go build ./...` at the root does not expand a workspace.
- `config/`, `cache/`, `paperboy.yaml`, the local instance content (`displays/`, `pages/`, `plans/`, `devices/`, `plugins/`, the v1 leftovers `providers/` and `icons/`, `state/`), the old `paperboy.json`/`displayd.json`, `paperboy-data/`/`displayd-data/` and `.env` are excluded via `.gitignore` and must not be committed or deleted.

## Architecture rules

The structure is in `docs/design/`; these are the rules that a change must not break.

- **Go 1.27 or newer.** Dependencies: `golang.org/x/image` **v0.24.0** (ADR 0013) and `go.yaml.in/yaml/v3` **v3.0.5** (ADR 0024, 0026). Further dependencies only with their own ADR.
- **No data API and no token.** The operator UI has a password (`ui.password`, ADR 0096); the device API keeps its per-device key (ADR 0042). The two route tables `deviceRoutes` and `uiRoutes` in `Handler` keep them apart, and a test pins the prefix of the device routes.
- **A plan is pages, refresh windows and triggers.** A trigger names a page of the plan and shows it on every sync without button input or, with `show: once`, only on the sync that starts it (ADR 0158, 0200). Button input pages the extended list. `weekday`, `time` and `date` are plan values, not plugin values. Windows are named at the top level, a page is in the rotation only inside its `visible` windows, and the parser requires a visible page at every moment (ADR 0192). An operator can queue one page for a device's next sync; it is a one-sync overlay and never the cursor (ADR 0214).
- **A device never gets an error page.** Without a plan, with a missing or broken page or a broken plan it gets a notice page; a failing widget only marks its own cell. A broken configuration file keeps the last valid one.
- **A plugin request never runs under the state lock.** The configuration snapshot is taken before locking, the plan and its fitting pages are resolved before locking, the plan values are read before locking, page cursor selection happens under the lock, and composing, drawing and writing happen outside it. Interactions with `state/` are atomic, and state belongs to the MAC, not to a file name (ADR 0080).
- **The instance directory has four roles (ADR 0183).** `config/` holds the manifest and the hand-editable content, `state/` continuity, `bin/` programs and images, `cache/` time. `config/paperboy.yaml` starts with `format: 5`; each plugin has `config/plugins/<name>.yaml`. Files are parsed strictly with a hint for every rejected key, and the same parser validates the runtime and the editor API.
- **Release checks run per train (ADR 0190).** Plugins, firmware and the Paperboy hint each have their own interval, lock and result; a failing train never blocks or hides another, and a page's button checks only its own train.
- **A page is a grid of widgets on a 6 × 8 reference grid.** An image display type carries a fixed status bar: a height in base pixels at 100 %, the page title and its page indicator on the left, then temperature, humidity, clock and battery right-aligned (ADR 0167, 0168, 0195). The device places the bar above or below the grid; a page hides it with `status_bar: false`. The display type's `text_scale` is the factor of the 16 logical-pixel base text and sets the padding, the rule and the bar height (ADR 0208). Its `row_density` and `column_density` set one row role for its lists (ADR 0218). A page style carries only `divider`; a page and a cell cannot override the typography. A widget draws exactly its cell, the bar is internal chrome, and a widget that cannot draw there answers `ErrTooSmall` instead of leaving the cell empty.
- **The status bar carries the messages (ADR 0196).** A stale widget and low battery replace the bar content; there is no banner. The bar appears even when the page hides it. The message is inline after the title when it fits; otherwise the whole bar becomes the message. The message never runs under the state lock.
- **A text page is a character grid of boxes (ADR 0111, 0118, 0120).** It has no pixel `grid`; every box names `at`, `span` and either a declared plugin value with its `args` or literal text, and an `overflow` of strip, wrap or scroll. An enum value cell may carry `labels` per key. Paperboy formats, aligns and maps the content to the charset. The protocol has no text action; text pages read values (ADR 0125). The editor and the virtual display draw the text grid with the vendored pixel font (ADR 0116).
- **Every plugin is a separate program** with its own version in `plugins/cmd/<plugin>/VERSION`; the protocol is public in `sdk/plugin` and changes only with a version and an ADR (additive where possible; version 8 removed the text action, version 9 adds the schedule event and enum values and removes plan conditions, version 10 added the complete action options with an `active` flag, version 11 replaces the widget `style` block with `layout` and removes `page.ppi`, version 12 adds the display row size as `row_px`, version 13 removes plugin actions, version 14 adds argument choices that depend on another argument). Paperboy requires protocol 13 and rejects older plugins at the version check, so a protocol change rebuilds every plugin.
- **Battery thresholds are code.** The warning (20 %/10 %) and the firmware update gate (30 %) belong to a per-hardware profile, with a voltage fallback for old firmware and unknown hardware. `defaults.battery`, a device `battery` block and `firmware.min_battery_volts` are rejected.
- **A Go plugin draws with `sdk/render` and can use `sdk/design`** ([ADR 0151](docs/adr/0151-a-shared-design-language-for-plugin-widgets.md)). The design language owns the type scale built from the layout's `body_px`, the `design.Pen` line tokens and the shared tiles, hero, trend, sparkline, meter and arrow components; the display's `row_px` sets the list row role (ADR 0218). The battery icon is no design-language component; the built-in plugin and evcc draw it with `sdk/shopicons` ([ADR 0219](docs/adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)). A component takes a rectangle and plain data, returns whether it drew and never owns the cell; a plugin can still paint its own widget. Numbers come from `sdk/format.Number`, so one value never gets two spellings. The four pilot plugins `weather`, `evcc`, `vicare` and `dexcom` offer a `values` widget drawn with `design.Values`: an optional title and an ordered value list, with tiles in a wide cell and a list in a narrow cell ([ADR 0203](docs/adr/0203-a-shared-values-widget.md)); the other plugins follow later. The built-in plugin uses the hero for its `reading` widget.

## Essential rules for devices

- **No upload endpoints and no data API:** pages are composed from plugin widgets and selected by plans.
- **`home` syncs the served page** (ADR 0161, 0224). On an image device with a plan it opens the expose view and confirms the selected page ([ADR 0226](docs/adr/0226-an-expose-view.md)); a swipe moves between its page windows ([ADR 0227](docs/adr/0227-swipe-gestures-on-the-expose-view.md)). A long `home` does nothing. A long `next` or `previous` jumps to the first or last page of the plan.
- **Device API (ADR 0042):** plain HTTP status codes; `401` makes the firmware drop its key and register again by MAC, so a lost `state/devices/` only costs the page cursor and the battery level. A device with a `Problem` answers 503, never 401 (ADR 0079). Image paths are relative; the device keeps the Paperboy URL it was configured with. Page and notice downloads carry the device key and only reach the device's own display type (ADR 0097).
- **Firmware:** ESPHome remains the installed family during the transition and carries configurations for `sticky`, `e1001`, `e1003` and `lcd2004` with the pinned ESPHome. The CI and release build compiles only `lcd2004`; the ESPHome builds for Sticky, E1001 and E1003 are disabled until ESPHome is removed. No secrets; the only update path is `ota: http_request` with Paperboy's offer (no native ESPHome OTA, no web UI upload; rescue over USB). A device file pins its own image with `firmware: v1.2.3` or `hold`; there is no instance-wide pin (ADR 0188). ESPHome firmware sends `family: esphome` with register and sync; older ESPHome firmware omits it and Paperboy reads it as `esphome` (ADR 0233). ESPHome images are named `<hardware>-esphome-v<version>.bin`; legacy `<hardware>-v<version>.bin` images stay readable as ESPHome (ADR 0236). The own ESP-IDF family lives in `firmware/idf/` (ADR 0232, 0235, 0243): one source tree builds one image per board, Sticky, E1001, E1003 and LCD2004. Its shared core (`src/core/`) and image layer (`src/display.cpp`) or text layer (`src/text_display.cpp`) use a board layer (`src/boards/<board>/`) for pins, power, panel, touch and sensors. It sends `family: idf` with register and sync, reads `image.mode`, and accepts only firmware offers of its own family; its images carry a signed manifest and the version from `firmware/idf/VERSION` (ADR 0234, 0235). The LCD2004 text path polls on mains power and never sleeps; installed LCD2004 displays stay on ESPHome until a USB factory flash.
- **A device sends readings, not sensors.** The sync carries `readings` as `{name, value}`; the catalog in `server/internal/reading` owns unit, precision and range. Paperboy discards an unknown name or an implausible value with a log line instead of failing the sync (ADR 0134). A page shows a reading with `paperboy/reading`, or with the values `paperboy/temperature` and `paperboy/humidity` on a text page (ADR 0163).
- **Writes to the device web UI need HTTP Basic auth with the device web code, a CSRF token and a same-origin header (ADR 0254).** Every form carries the per-boot token in a hidden field. The setup screens and serial `show` show the code; read-only diagnostics stay open. A changed Paperboy URL clears the stored device key before the next sync.

## Planned work

Paperboy v2 (ADR 0049) replaced the data document (ADR 0024), the region model (ADR 0032), the block templates with their typography, formats and icons (ADR 0034, 0035, 0038, 0046), exec providers (ADR 0036) and text-line templates (ADR 0044) with plugins that provide widgets on a grid. The ADRs stay as history; the README describes only v2. The spike that led there is documented in `docs/spikes/plugin-fragments.md`. The v2 content migrated by hand; there was no migration code.

v4.0 (ADR 0183) replaced the flat instance root: `-instance`, `config/`, `state/history/`, `bin/`, `cache/`, one file per plugin and the battery code profiles. `paperboy migrate -instance <dir>` converts a v3 instance once; there is no automatic migration.

Format 5 (ADR 0208) replaced points and `ppi` in the layout with logical pixels and the display's `text_scale`. `paperboy migrate -instance <dir>` converts a v3 or format 4 instance once. It keeps the text pixels of old display types, clamps the converted `text_scale` to 0.5–10, removes the point-based page style fields and sets `format: 5`. The protocol rose to 11 for format 5. Protocol 12 adds the display row size (ADR 0218). Protocol 13 removes plugin actions (ADR 0224); Paperboy requires 13. Protocol 14 adds argument choices that depend on another argument (ADR 0231).

Still in place from v1: the device API (ADR 0042) with text displays (ADR 0044, 0045), plans (ADR 0158), configuration reload (ADR 0047), device status and dashboard (ADR 0039, 0040), firmware distribution (ADR 0043) and the battery warning (ADR 0020). The expose view on image devices ([ADR 0226](docs/adr/0226-an-expose-view.md)) uses `next` and `previous`; a tap chooses a tile on a device with `touch`. ADR 0041's firmware compiles for all four hardware types but is not yet flashed on every device; the rollback test with a deliberately broken image succeeded, so `firmware.update: auto` may be used on real devices. CalDAV against the real iCloud was tested on 2026-11-05 with the v1 provider; the plugin mode uses the same code but has not run against iCloud yet.

Open: value lists (`for-each`); a SolarAI plugin (it talks to SolarAI over HTTP; SolarAI knows nothing about Paperboy); push delivery to text displays.

## Startup and checks

```powershell
go run ./server/cmd/paperboy -instance . -listen :8090
go test ./server/... ./plugins/... ./sdk/...     # Go 1.27, see the gofmt note below
go vet ./server/... ./plugins/... ./sdk/...
.\scripts\build.ps1             # paperboy and the plugins into bin/<os>-<arch>/
./scripts/package-plugins.sh dist  # plugin zip for the host platform
./scripts/check-docs.sh         # sentence length and filler words of the checked documents
./scripts/check-adr-refs.sh     # ADR references and document links resolve
./scripts/screenshots.sh        # plugin page screenshots from a mocked instance into docs/images/plugins/
./scripts/status-bar-shots.sh   # stale and low battery previews into docs/images/status-bar/
./scripts/design-preview.sh     # the gallery of the design language into docs/images/design/
go run ./scripts/shopicons/main.go  # the shared Shopicons paths from the pinned tarball
pio run -d firmware/idf -e sticky   # own ESP-IDF firmware for the Sticky (ADR 0232)
pio run -d firmware/idf -e sticky-selftest  # own firmware Sticky panel selftest
pio run -d firmware/idf -e e1001    # own ESP-IDF firmware for the E1001
pio run -d firmware/idf -e e1001-selftest  # own firmware E1001 panel selftest
pio run -d firmware/idf -e e1003    # own ESP-IDF firmware for the E1003
pio run -d firmware/idf -e e1003-selftest  # own firmware E1003 panel selftest
pio run -d firmware/idf -e lcd2004  # own ESP-IDF firmware for the LCD2004
pio run -d firmware/idf -e lcd2004-selftest  # own firmware LCD2004 display selftest
python3 scripts/gen-idf-fonts.py  # regenerate the own-firmware status fonts (needs freetype-py)
./scripts/build-idf-factory.sh    # merged factory image for USB or browser flashing (env selects the board)
npm install --no-save jsdom && node scripts/check-ui.mjs  # smoke-runs virtual.js, dialog.js and editor.js in jsdom
npm install --no-save playwright jsdom && node scripts/ui-shots.mjs  # screenshots of every operator page
```

- Apply `gofmt` to changed Go files, and again after every later edit of them. The *Check formatting* job takes no prisoners: a stray blank line left by a scripted edit failed a pull request on 2026-11-22.
  Use the binary of the toolchain the module requires, because that is what CI runs: `"$(GOTOOLCHAIN=go1.27.0 go env GOROOT)/bin/gofmt" -w <files>`. `GOTOOLCHAIN` moves `go`, not the `gofmt` beside it.
  `"$(GOTOOLCHAIN=go1.27.0 go env GOROOT)/bin/gofmt" -l server plugins sdk scripts/shopicons` prints nothing before a commit.
- `node --check` only parses a script; `scripts/check-ui.mjs` also runs it, so an undefined identifier fails. It runs `virtual.js`, `dialog.js` and `editor.js`; `jsdom` has no modal dialog, so the check shims `showModal` and `close`. The editor run clicks a palette entry in the Playground and in the page editor, because a wrong widget name only fails on the click (issue #391).
- `scripts/ui-shots.mjs` needs `playwright` (browsers from `~/.cache/ms-playwright`) next to `jsdom`. Install both in one command, because `npm install --no-save` drops the package the other run added.
- **Windows Firewall blocks per binary path (confirmed 2026-10-22):** `go run` starts the server from a new `%LOCALAPPDATA%\go-build\<hash>\…\paperboy.exe` each time, so every build is a new program for the firewall. A dismissed prompt leaves a permanent **inbound Block** rule for exactly that build: displays on the LAN get "connection refused" or timeouts, while `127.0.0.1` (SolarAI) keeps working. Check with `Get-NetFirewallApplicationFilter | ? Program -like "*paperboy.exe"` and prefer a stable binary from `.\scripts\build.ps1` (`bin\<os>-<arch>\paperboy.exe`) that is allowed once, instead of `go run`.
- **UTF-8 on Windows:** Windows PowerShell 5 reads UTF-8 files as ANSI, so a `Get-Content … | Set-Content …` round-trip turns „Für“ into „FÃ¼r“. Edit files with the dedicated tools, or read and write them with `[System.IO.File]::ReadAllText`/`WriteAllText` and `UTF8Encoding($false)`; never pipe source files through `Get-Content`/`Set-Content`.
- Prefer tests for protocol behavior and state transitions.

Keep this document up to date with relevant architecture or behavior changes.
