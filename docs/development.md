[← Paperboy](../README.md)

# Development

Requires Go 1.27 or newer.

```powershell
go test ./server/... ./plugins/... ./sdk/...
go vet ./server/... ./plugins/... ./sdk/...
.\scripts\build.ps1             # paperboy and the plugins for Linux amd64/arm64 and Windows into bin/
./scripts/package-plugins.sh dist  # the plugin zip for the host platform (GOOS/GOARCH select another)
```

The repository has three Go modules ([ADR 0146](adr/0146-server-plugins-and-firmware-in-their-own-directories.md)). `go.work` binds them, so commands from the repository root work. `go build ./...` at the root does not expand a workspace; name the modules instead.

The top bar shows version, commit and commit date. The commit and its date come from Go's VCS stamping, which works as long as the Git repository is present. The container image therefore keeps `.git` in the build context and installs the git binary in its build stage (the alpine Go image ships none).

The version name cannot come from VCS stamping. Go stamps any working-tree build with a pseudo-version derived from the commit (`v0.0.0-…`), even when the exact commit is tagged. Release builds therefore pass the tag in: `-ldflags "-X github.com/maehld/paperboy/server/internal/paperboy.version=v2.0.0"`. `release.yml`, the container image (`--build-arg VERSION=…`) and `scripts/build.ps1 -Version` do this. A build without it reports `dev` plus the short commit. A build without a repository or with `-buildvcs=false` reports `dev`. `go version -m <binary>` shows what was stamped.

The workflows build the three deliverables ([ADR 0056](adr/0056-repository-layout-and-release-trains.md), [ADR 0147](adr/0147-separate-server-plugin-and-firmware-releases.md)). *CI* runs formatting, vet, tests with the race detector on Linux and tests on Windows, and a cross-build on every change. *Plugins* and *Firmware* build their artifacts only for changes in their sources. *Firmware* builds the affected ESPHome types and IDF boards and their factory images; a release builds all and signs the own-family images ([ADR 0235](adr/0235-build-and-release-the-own-idf-firmware.md), [ADR 0237](adr/0237-factory-images-from-the-firmware-build.md)). *Docker* checks the image on pull requests. *Release* builds the train of the pushed tag, publishes the image for a server release and attaches the assets to one GitHub release ([ADR 0148](adr/0148-the-container-image-is-the-primary-server-artifact.md)).

## Repository layout

```text
go.work                          Workspace that binds the three Go modules (ADR 0146)
server/                          Go module github.com/maehld/paperboy/server
server/cmd/paperboy/             Startup, options and example configuration
server/cmd/ota-sign/             OTA manifest key generation, signing and verification (ADR 0234)
server/internal/paperboy/        YAML configuration, device API, plans, battery warning, dashboard
server/internal/page/            Pages: grid parsing and composition from widgets
server/internal/widget/          Plugin processes, widget cache and background refresh
server/internal/builtin/         Built-in plugin "paperboy": status bar, title, text, clock
server/internal/plan/            Display plans: time rules that select pages per device (ADR 0025)
server/internal/download/        Release downloads and the verification against SHA256SUMS
server/internal/otamanifest/     Signed OTA manifest format and Ed25519 helpers (ADR 0234)
server/internal/semver/          Version grammar for plugin and firmware names (ADR 0089)
plugins/                         Go module github.com/maehld/paperboy/plugins
plugins/cmd/weather/             Weather plugin: Open-Meteo (ADR 0049)
plugins/cmd/fuel/                Fuel plugin: Tankerkönig prices and their history
plugins/cmd/flight/              Flight plugin: live aircraft from adsb.fi (ADR 0263)
plugins/cmd/calendar/            Calendar plugin: CalDAV and iCalendar (ADR 0048, 0049)
plugins/cmd/evcc/                evcc plugin: energy flow, charging point, forecast, history, chart, values
plugins/cmd/xkcd/                xkcd plugin: comic with optional title and alt text
plugins/cmd/countdown/           Countdown plugin: days to a date with a bar, ring or tally marks
plugins/cmd/timetable/           Timetable plugin: a school week from static configuration
plugins/cmd/departures/          Departures plugin: EFA real-time departures (ADR 0053)
plugins/cmd/myskoda/             MyŠkoda plugin: vehicle state and commands
plugins/cmd/dexcom/              Dexcom plugin: glucose readings from the Share service
plugins/cmd/pokedex/             Pokédex plugin: a Pokémon card from PokéAPI
plugins/cmd/rss/                 RSS and Atom plugin: feed list and headline
plugins/cmd/github/              GitHub plugin: issues, pull requests, workflow runs and commits
plugins/cmd/vicare/              ViCare plugin: Viessmann heating system from the ViCare cloud
plugins/cmd/prusalink/           PrusaLink plugin: state, progress and temperatures of a Prusa printer
plugins/cmd/unifi/               UniFi plugin: devices, clients and the WAN summary of a controller
plugins/internal/imagelimit/     Pixel budget for an image from an untrusted source
sdk/                             Go module github.com/maehld/paperboy/sdk
sdk/plugin/                      Plugin protocol and Go helper (public API)
sdk/render/                      Fonts, palettes and drawing shared by Paperboy and plugins (public API)
firmware/esphome/                Paperboy firmware on ESPHome for Sticky, E1001, E1003 and the legacy LCD2004 (ADR 0041)
firmware/idf/                    Own ESP-IDF firmware family for Sticky, E1001, E1003 and esp32-lcd2004 (ADR 0232, 0234, 0235, 0242, 0283)
docs/design/                     How the system works today, one document per area
docs/glossary.md                 The terms that all documents use
docs/adr/                        Architecture decisions
```

## Working with coding agents

A coding agent implements a change, and an independent review agent checks it. The operator decides before work starts whether the change needs a review and how deep the review goes. The mandatory rules are in [AGENTS.md](../AGENTS.md). This section gives the order of the work.

0. **Assess.** The operator states whether the change needs a review and whether the review is light or full. Work does not start without this decision. The decision stays in the conversation, and the operator repeats it to a later agent. The basis is risk in behavior, API, data and security, not the size of the diff. A docs, format or examples change needs no review by default.
1. **Start.** Pick or create the issue and assign it. Run `git fetch origin` before you create the worktree: a new worktree starts at the local checkout's `HEAD`, not at the remote ref. Create one worktree per issue, on its own branch.
2. **Implement.** The coding agent reads `AGENTS.md`, the issue and the design document that owns the behavior. It implements, tests, updates the docs and commits.
3. **Review.** The review agent reads the diff, the tests, the docs and the rules. A light review checks the diff and the affected checks; a full review runs the complete check set. The review agent changes nothing.
4. **Report.** The review agent reports a verdict: ready for the PR, or the blocking findings. It lists non-blocking findings separately.
5. **Fix.** The coding agent fixes the blocking findings, and the review agent checks the delta. Three review rounds are the limit; after that the operator decides.
6. **Deliver.** Rebase onto `origin/main`, run the checks, push and open the PR. The operator merges.
7. **Keep the worktree** until the PR is merged or closed.

The review focuses on behavior, tests, docs, a new dependency or a build step, and the commit format. Two agents and up to three rounds can be slower than one agent for a small change.

## Writing documentation

English documents follow the rules of ASD-STE100 as the house style. This does not claim formal conformance to the standard. A sentence has at most 25 words, and the active voice and the present tense carry the text. Steps are imperative, one term stands for one concept, and a noun cluster has at most three words. The [glossary](glossary.md) fixes the terms; a new word for a known thing is a bug.

`./scripts/check-docs.sh` checks the part that needs no dictionary: sentence length and filler words. It covers the design documents, the glossary and this page by default, and takes other files as arguments.

`./scripts/design-preview.sh` renders the gallery of the shared design language into `docs/images/design/`. It shows the type scale, tiles, a hero, a list row, meters, arrows and trend charts in four gray levels and in one bit. The design document embeds `components.png` ([Design language](design/07-design-language.md)).

`./scripts/status-bar-shots.sh` renders the stale and low battery messages into `docs/images/status-bar/` with the real renderer. `./scripts/screenshots.sh` renders the pictures of the plugin pages into `docs/images/plugins/`. It builds Paperboy and the plugins, and copies the examples into a temporary instance. It starts a mock of every upstream service, so it needs no network and no credentials. `-only <plugin>` renders one plugin, `-keep` keeps the temporary instance and its log, and `-bin <dir>` reuses built programs. The xkcd page and the Pokémon card show drawn placeholder art, because the repository ships neither the comic nor the sprites.

`go run ./scripts/shopicons/main.go` regenerates the shared Shopicons paths from the pinned Shopicons tarball. The generated file is committed, so a normal build needs no network.

`python3 scripts/flighticons/main.py` regenerates the flattened aircraft contours in `plugins/cmd/flight/icons_gen.go` from the SVGs in `plugins/cmd/flight/icons/`. The generated file is committed, so a normal build needs no network.

`cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ed25519.cpp firmware/idf/test/test_ed25519.c -o /tmp/test_ed25519 && /tmp/test_ed25519` runs the host check of the firmware Ed25519 verification against RFC 8032 vectors (ADR 0234). `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ota_rules.cpp firmware/idf/test/test_ota_rules.c -o /tmp/test_ota_rules && /tmp/test_ota_rules` checks the manifest field rules against the Go parser. `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ota_confirm.cpp firmware/idf/test/test_ota_confirm.c -o /tmp/test_ota_confirm && /tmp/test_ota_confirm` checks the bounded OTA confirmation state (ADR 0249). `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/sleep_wake.cpp firmware/idf/test/test_sleep_wake.c -o /tmp/test_sleep_wake && /tmp/test_sleep_wake` checks the bounded button-wake wait with a stuck pin. `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/wifi_credentials.cpp firmware/idf/test/test_wifi_credentials.c -o /tmp/test_wifi_credentials && /tmp/test_wifi_credentials` checks full-length Wi-Fi credentials. `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/web_auth.cpp firmware/idf/test/test_web_auth.c -o /tmp/test_web_auth && /tmp/test_web_auth` checks the device web UI token, admin code and Basic authentication helpers (ADR 0254). `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/reset_policy.cpp firmware/idf/test/test_reset_policy.c -o /tmp/test_reset_policy && /tmp/test_reset_policy` checks the reset classification and crash-loop rules (ADR 0250). `cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/retry_policy.cpp firmware/idf/test/test_retry_policy.c -o /tmp/test_retry_policy && /tmp/test_retry_policy` checks the failed-sync sleep backoff (ADR 0251). The *Firmware* workflow runs all eight checks. The own firmware version is `firmware/idf/VERSION`; `firmware/idf/extra_env.py` injects it into the PlatformIO build (ADR 0235).

`python3 scripts/gen-idf-fonts.py` regenerates the four status-screen font headers under `firmware/idf/src/core/` from Go Mono Bold and Inter (ADR 0098). The files are `font_go_mono_bold.h`, `font_inter_medium.h` and their E1003 2.5x sets `font_go_mono_bold_e1003.h` and `font_inter_medium_e1003.h`. It needs `freetype-py`; `firmware/idf/fonts/README.md` names the pinned sources.

`./scripts/build-idf-factory.sh [env]` merges the PlatformIO bootloader, partition table, OTA data and app into one factory image for USB or browser flashing. It writes `firmware/idf/.pio/build/<env>/<hardware>-idf-v<version>-factory.bin`; `--no-build` reuses the build and `-o <file>` chooses the output. The script reads the MCU and partition file of the selected environment and supports ESP32-S3 and classic ESP32. The *Firmware* workflow uses `--no-build` after its compile and ships the results in the separate `paperboy-factory-firmware.zip` ([ADR 0237](adr/0237-factory-images-from-the-firmware-build.md), [ADR 0243](adr/0243-port-lcd2004-to-the-own-idf-firmware.md)).

`./scripts/ui-shots.mjs` takes a picture of every operator page, so a UI change has a before and an after. It starts the same mock instance as the screenshot tool with `-serve` and drives a headless browser. Run `npm install --no-save playwright` once. `--out <dir>` moves the PNGs, `--only <page>` takes one, `--theme dark` emulates a dark system, and `--bin <dir>` reuses built programs. The pictures land in `bin/ui-shots/` by default.

Each fact lives in exactly one place. The [design documents](design/README.md) keep the structure and the reason; the topic pages keep the steps; the [ADRs](adr/README.md) keep the history and are not rewritten.
