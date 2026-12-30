[← Paperboy](../README.md)

# Glossary

One term per thing. If a document needs a second word for the same thing, the word is wrong.

| Term | Meaning | Not called |
|---|---|---|
| **Paperboy** | The service: one binary, one instance directory, one listener | display service, displayd, server |
| **instance** | The directory that `-instance` selects, with `config/`, `state/`, `bin/` and `cache/` | data directory |
| **config directory** | `config/` inside the instance: the manifest, pages, plans, devices, display types and plugin configs; hand-editable and part of the backup | instance, data |
| **state directory** | `state/` inside the instance: device and plugin state, history and migration snapshots; written by Paperboy and part of the backup | data, runtime |
| **installation directory** | `bin/` inside the instance: plugin programs and firmware images; recreatable from a release or a build | programs, plugins |
| **cache directory** | `cache/` inside the instance: release lists, archives, saved page previews and download staging; never part of a backup | downloads, state |
| **saved preview** | The persisted render of one page for a display type under `cache/previews/`: a PNG for an image page or text lines for a text page; used by the expose view, the pages list, the Next page dialog and the plan preview ([ADR 0230](adr/0230-cache-expose-previews-on-disk.md), [0266](adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)) | expose preview, thumbnail, cache preview |
| **history** | `state/history/<kind>/<label>/`: the versions Paperboy wrote, with time, source, path and hash; the manifest keeps its versions in `state/history/config/` itself | backups, editor backups, undo |
| **restore** | writes one history version back to `config/` under the write rules of the editors; the replaced content becomes a new version | undo, history |
| **config editor** | `/ui/config` and `/ui/config/plugins/<name>`: the forms that write the manifest and one plugin file | manifest editor, settings page |
| **config form** | The plugin config fields built from `describe.Config`: lists, maps and objects use a recursive schema editor, a secret chooses an ENV or a password, and Paperboy and the plugin validate the candidate config before a save ([ADR 0267](adr/0267-a-plugin-config-form-and-a-validation-request.md), [ADR 0269](adr/0269-a-schema-for-plugin-config-arrays-and-maps.md), [ADR 0284](adr/0284-choose-an-env-or-a-password-for-a-config-secret.md)) | plugin form, config fields |
| **migration** | The operator UI page `/ui/migrate` or the command `paperboy migrate -instance <dir>` that converts an old instance to the current format and snapshots the old config | upgrade, conversion |
| **split layout** | An image page as a tree of `row` and `column` splits with any number of children sized by weight, base-pixel size or aspect and widget leaves; a blank leaf holds empty space ([ADR 0261](adr/0261-a-split-layout-for-image-pages.md), [0262](adr/0262-n-ary-layouts-and-no-variants.md)) | grid, tile layout, dashboard |
| **plugin** | A long-running program that draws widgets and answers values | provider, backend, service |
| **widget** | One drawing unit of a plugin, identified as `<plugin>/<widget>` | module, fragment, block |
| **cell** | One box of a page: a widget on an image page, a value or literal text on a text page | pane, tile, slot |
| **status bar** | The fixed strip above or below an image display type's page: the page title and indicator, optional readings, the clock, the battery and one message | status line, header band, top bar |
| **text cell** | A cell of a text page: a value or literal text with a column, span, alignment and overflow | row, line, label |
| **value** | One piece of data a plugin declares by name, for example `evcc/pv`; a text cell shows it | reading, datum, key |
| **reading** | One measured number a device reports in its sync, named by Paperboy's catalog, for example `temperature` | value, sensor, measurement |
| **wake** | One sync of a device, named by its reason: `timer`, `button`, `touch`, `powercycle` or the one-shot `expose`; old one-shot reasons stay accepted | wake-up, cycle |
| **expose** | The full-screen overview of the visible plan pages on an image device: short `home` opens and confirms it, a tap chooses a tile, a swipe moves between page windows, `next` and `previous` move the selection | overview, dashboard, menu |
| **redraw** | A wake of an image display whose served page differs from the hash the device reports as shown, so the panel paints | refresh, repaint |
| **battery history** | The hourly battery samples of the last 30 days and the daily averages of the last year; not the configuration history | history, chart |
| **enum value** | A value that answers one declared key, e.g. `dexcom/state` with `normal`, `low`, `high` and `urgent` | state, choice |
| **enum label** | The display text of one enum key on a text cell (`labels`); without it the key shows | key text, caption |
| **sign** | The dexcom face that shows the glucose state: happy in the range, sad above or below, surprised with an O-mouth when urgent, gray when stale; drawn as an outline or filled | smiley |
| **overflow** | A text box policy: `strip`, `wrap` or `scroll` | clip, fitting |
| **page** | An image split layout of widgets or a text grid of value and text boxes, with a size from its display type | screen, template, view |
| **page file** | `config/pages/<page>.yaml`: the base layout for its kind and its optional `variants` map. It serves every display type of its kind. | page, page template |
| **variant** | One display type's layout inside the `variants` map of a page file: it inherits the title and kind of the page and carries its own layout or cells, style, status bar switch and overflow ([ADR 0264](adr/0264-variants-inside-the-page-file.md)) | display version, layout copy |
| **display type** | The kind of panel that pages fit: kind, size, gray levels, ppi (hardware density) or charset, text scale, list density, power, rotation | display, panel, profile, device type |
| **ppi** | Pixels per inch of an image panel: the hardware density that converts pixels to millimetres and suggests the text scale; it is not a typography input | pixel density, resolution |
| **logical pixel** | One panel pixel in the layout; the base text is 16 logical pixels and `text_scale` multiplies it | point, device pixel |
| **text scale** | The factor of the 16 logical-pixel base text on an image display type, stored as `text_scale`; default 100 %, `ppi / 72` suggests 16 pt physical | font scale, text size, scale |
| **list density** | The list rows and characters of an image display type per 100 base pixels, stored as `row_density` and `column_density`; it sets the row role of every list on the type | row size, cell density |
| **device** | One panel with Paperboy's firmware, identified by MAC and one file under `config/devices/` | display, node, client, target |
| **plan** | The windows, the pages, the refresh schedule and the triggers of one device | playlist, schedule |
| **window** | A named part of the day in a plan: `from`, `to` and optional `weekdays`; pages and the refresh schedule name it | period, span, slot |
| **visible page** | A page of a plan that the rotation contains at the moment: `visible` gives it `always`, `never` or windows; a trigger shows a page that is not visible | shown page, hidden page |
| **on_refresh** | What a timed refresh shows: `cycle`, `first` or `current`; a refresh window may override the plan value inside its window, and the mode resolves a page that left the list | rotate, paging mode |
| **refresh window** | A refresh entry: a window, its `interval` and optionally its `on_refresh`; the next edge that changes either caps the sleep | slot, period |
| **trigger** | One entry of a plan: conditions in `when`, a target page, a `show` mode and an optional `alert`, in order | rule, alert rule |
| **show** | When a trigger brings its page to the front: `always` on every sync without a button role, `once` only on the sync that starts it; a once page stays in the extended list while the trigger holds | trigger mode, page mode |
| **alert** | A signal through the device: a trigger's `once` when it starts and `refresh` on every timed sync while it holds, or a manual request that waits for the next sync; the device decides between beep, LED and backlight | alarm, tone, beep |
| **alert_methods** | The methods a device may use for an alert: a list of `beep` and `blink`; omitted or empty = silent | outputs, signals |
| **queued page** | One page the operator requests for a device's next sync: Paperboy serves it once in place of the cursor page and keeps the rotation | next page, pending page |
| **condition** | One test of a trigger: an enum value with `is`, or the plan value `weekday`, `time` or `date` with its window or range | predicate, expression, data blocker |
| **plan value** | `weekday`, `time` or `date`: a value the plan reads from the local moment, so a condition needs no plugin | built-in value |
| **notice page** | A full-screen page that tells the device why it got no page | hint, error page, message page |
| **stale** | A widget result that is older than its `max_age` and therefore carries the warning bar | expired, outdated |
| **levels** | The number of gray levels a display type draws: 1, 4 or 16 | gray, grayscale, bpp |
| **device key** | The secret a device gets at registration and sends as bearer token | token, password |
| **operator UI** | The web pages for the operator, behind `ui.password` | admin UI, frontend |
| **overview** | `GET /ui`: the device cards and the cards that lead to the lists | dashboard (only for `GET /ui`), start page, home |
| **plugin host** | The part of Paperboy that starts plugins and caches their widgets and values | widget host, plugin manager |
| **playground** | `GET /ui/playground`: the page editor without a page, so one widget can be tried on a display type | gallery, widget preview |
| **release train** | One of the server, plugin or firmware line: `server-v<version>`, `plugins-<date>`, `firmware-<date>` | release channel |
| **release check** | One train's visit to its release list and its install; each train has its own check, interval and result | download run |
| **channel** | `stable` or `latest`: which releases an instance installs | train |
| **bundle** | `paperboy-firmware.zip`, the archive with the image of every hardware type | package |
| **pin** | A device file's `firmware: v<version>`: the image the sync offers for that device; a plugin file's `version:` is a plugin pin | hold |
| **inventory** | The programs in `bin/plugins/` and the images in `bin/firmware/` | cache, store |
| **OTA manifest** | The signed `<image>.manifest` next to an own-family firmware image: schema, hardware, family, version, image SHA-256, key id and Ed25519 signature ([ADR 0234](adr/0234-signed-ota-manifests.md)) | signed offer, signature file |
| **OTA signing key** | The Ed25519 private seed that signs OTA manifests; it stays outside the repository and the Paperboy server | server key, firmware key |

## Where the code differs

The code keeps two older names. A document uses the term of the table and names the old one where it matters:

- `{profile}` in `/pages/{profile}/{page}/{file}` and `GET /api/profiles` means the display type. The paths stay, because firmware in the field uses them.
- `hint` in `/hints/{file}`, `hintPage` and `hints` means the notice page.

## Language

English documents use the rules of ASD-STE100 as the house style. That means short sentences, active voice, imperative for steps and present tense. One term stands for one concept, and a noun cluster has at most three words. [`development.md`](development.md) lists the rules that a script checks.
