# Architecture Decision Records

Every important decision is recorded here as a short ADR (format after Michael Nygard).

- File name: `NNNN-<short-title>.md`, numbered in sequence.
- Status: `Proposed`, `Accepted`, `Superseded by ADR-NNNN` or `Rejected`.
- Do not rewrite an existing ADR. A changed decision gets a new ADR, and the old one is marked as superseded.
- Template: [`0000-vorlage.md`](0000-vorlage.md)

An ADR records **why** a decision was made and what it replaced. It does not describe the system as it is today. For that, read the design documents under [`../design/`](../design/README.md); each section below names the document that carries its decisions.

**Origin:** Paperboy grew out of the display service of [SolarAI](https://github.com/maehld/solarai). ADRs 0012–0031 are copies from SolarAI under their original numbers, so that cross references stay valid; "SolarAI", `displayd` and "display service" in them mean the state of that time. [ADR 0030](0030-englisch-fuer-logs-kommentare-commits.md) and [0031](0031-everything-in-english.md) apply to both repositories. New Paperboy ADRs start at 0032 and are English ([ADR 0031](0031-everything-in-english.md)), while 0012–0030 stay German. The numbers 0021–0023 exist only in SolarAI; 0052 was never written.

## Origin and repository

Decisions about where the project lives and how it is organized. See [`01-system.md`](../design/01-system.md).

| Nr. | Title | Status |
|---|---|---|
| [0019](0019-epaper-aus-solarai-entfernen.md) | ePaper-Sender aus SolarAI entfernen | Akzeptiert |
| [0028](0028-paperboy-eigenes-repository.md) | Display-Service als „Paperboy" in eigenem Repository | Akzeptiert |
| [0029](0029-repository-trennung-umgesetzt.md) | Repository-Trennung SolarAI / Paperboy umgesetzt | Akzeptiert |
| [0030](0030-englisch-fuer-logs-kommentare-commits.md) | Englisch für Lognachrichten, Kommentare und Commits | Abgelöst durch [ADR-0031](0031-everything-in-english.md) |
| [0031](0031-everything-in-english.md) | Everything in the software is English | Accepted |

## Instance, configuration and files

Where the instance lives, how it is configured and how its files relate. See [`01-system.md`](../design/01-system.md).

| Nr. | Title | Status |
|---|---|---|
| [0026](0026-konfiguration-als-yaml.md) | Konfiguration als YAML mit Displayarten und Geräten | Akzeptiert, teilweise umgesetzt (Konfiguration wird noch nicht neu geladen); `directories` abgelöst durch [ADR-0037](0037-instance-directory-layout.md) |
| [0033](0033-global-language-and-timezone.md) | Global language and timezone in the configuration | Accepted |
| [0037](0037-instance-directory-layout.md) | One instance directory with a fixed layout | Accepted, implemented; `providers/` and `icons/` replaced by `plugins/` ([ADR-0049](0049-plugin-widgets.md)), devices moved to `devices/` by [ADR-0070](0070-devices-in-their-own-files.md), device state split per MAC by [ADR-0080](0080-device-state-per-mac.md); the flat root replaced by [ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) |
| [0047](0047-config-reload.md) | Reload the configuration on change | Accepted, implemented |
| [0070](0070-devices-in-their-own-files.md) | Devices in files of their own | Accepted, implemented; a missing display type no longer fails the load ([ADR-0079](0079-rename-config-items.md)) |
| [0071](0071-display-types-in-files-of-their-own.md) | Display types in files of their own | Accepted, implemented; renaming in the editor added by [ADR-0079](0079-rename-config-items.md) |
| [0079](0079-rename-config-items.md) | Renaming pages, plans, devices and display types | Accepted, implemented; supersedes the manual rename of [ADR-0071](0071-display-types-in-files-of-their-own.md) and the load failure of [ADR-0070](0070-devices-in-their-own-files.md); a device rename no longer moves state ([ADR-0080](0080-device-state-per-mac.md)) |
| [0139](0139-bound-the-page-caches.md) | Bound the in-memory page caches | Accepted, implemented; caps the rendered and notice pages and the refusal notes |
| [0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) | A role-based instance layout and the v3 migration | Accepted, implemented; replaces the flat root of [ADR-0037](0037-instance-directory-layout.md), moves the editor backups of [ADR-0073](0073-edit-creates-and-deletes.md) to `state/history/` and the battery thresholds of [ADR-0020](0020-akkuwarnung-trmnl.md) to code profiles; its read-only decision is amended by [ADR-0184](0184-a-config-editor.md) |
| [0184](0184-a-config-editor.md) | A config editor | Accepted, implemented; edits `config/paperboy.yaml` and one `config/plugins/<name>.yaml` with the write rules of [ADR-0066](0066-page-and-plan-api.md); the *New plugin* dialog and the create rule amended by [ADR-0197](0197-a-new-plugin-file-needs-no-program.md) |

## Pages, widgets and plans

The content model: what a page is, what draws in it and when it is shown. See [`02-content.md`](../design/02-content.md).

| Nr. | Title | Status |
|---|---|---|
| [0013](0013-truetype-schrift.md) | TrueType-Schrift über golang.org/x/image | Akzeptiert |
| [0024](0024-layouts-im-display-service.md) | Daten statt Bilder – Datendokument und YAML-Layouts im Display-Service | Abgelöst durch [ADR-0049](0049-plugin-widgets.md) |
| [0025](0025-plaene-je-display.md) | Pläne – regelbasierte Seitenauswahl je Display | Akzeptiert, umgesetzt für TRMNL-Geräte; Zeitzone abgelöst durch [ADR-0033](0033-global-language-and-timezone.md), `rotate` durch [ADR-0130](0130-what-a-plan-refresh-does.md) |
| [0032](0032-data-providers-and-regions.md) | Data providers with named regions instead of image fragments | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0034](0034-layout-primitives-and-typography.md) | Layout primitives and typography in page templates | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0035](0035-duration-format.md) | Duration format and explicit charge direction for derived values | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0036](0036-exec-providers.md) | Exec providers in the data directory | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0038](0038-icons.md) | Icons from the instance directory | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0046](0046-width-aware-value-formatting.md) | Width-aware value formatting for text displays | Superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0049](0049-plugin-widgets.md) | Paperboy v2 – pages composed from plugin widgets | Accepted, implemented |
| [0050](0050-physical-scaling-by-display-ppi.md) | Scale widget layout by display PPI | Accepted, implemented |
| [0202](0202-set-the-page-typography-from-the-display-text-scale.md) | Set the page typography from the display's text scale | Accepted, implemented; adds `text_scale` to an image display type, derives the default `text_size`, `padding` and `rule`, accepts `divider: true`, and deprecates the explicit point fields of [ADR-0050](0050-physical-scaling-by-display-ppi.md) |
| [0205](0205-fill-agenda-and-departures-from-the-cell.md) | Fill the agenda and the departures from the cell | Accepted, implemented; adds `design.FitRows` and `design.PlaceRows`, fills both widgets at the `Body` role, centers short blocks, keeps `lines` and `count` as advanced overrides, and drops detail before it shortens a title or a destination; its `Body` default is superseded by [ADR-0207](0207-compact-list-rows-and-value-first-tiles.md) |
| [0057](0057-plugin-actions-from-the-plan.md) | Plugin actions from the plan and the action menu | Superseded by [ADR-0161](0161-home-syncs-and-the-menu-goes.md) |
| [0067](0067-buttons-and-the-menu.md) | Buttons – home opens the menu, long presses page | Superseded by [ADR-0161](0161-home-syncs-and-the-menu-goes.md); its hold window is widened by [ADR-0172](0172-the-firmware-measures-a-press-for-five-seconds.md) |
| [0078](0078-the-menu-stays-open-while-it-is-used.md) | The menu stays open while it is used | Superseded by [ADR-0161](0161-home-syncs-and-the-menu-goes.md) |
| [0082](0082-menu-tap-controls-in-a-strip.md) | The menu's tap controls are their own strip | Superseded by [ADR-0161](0161-home-syncs-and-the-menu-goes.md) |
| [0092](0092-scrolling-text-lines.md) | Scrolling lines on text displays | Accepted, implemented |
| [0095](0095-the-logo-on-pages-and-devices.md) | The Paperboy logo on pages and on the device | Accepted, implemented |
| [0103](0103-plugin-conditions-in-plans.md) | Show a page while a plugin condition is active | Superseded by [ADR-0127](0127-plan-conditions-are-values.md); replaced the unimplemented `when.data` of [ADR-0025](0025-plaene-je-display.md) with conditions from plugins |
| [0110](0110-pages-serve-their-kind-and-name-variants.md) | Pages serve their kind and name their variants | Accepted, implemented; replaces the implicit variant/shared precedence of [ADR-0049](0049-plugin-widgets.md) and the file handling of [ADR-0068](0068-page-editor-ui.md), [ADR-0073](0073-edit-creates-and-deletes.md), [ADR-0079](0079-rename-config-items.md) (page part), [ADR-0093](0093-every-page-file-is-addressable.md) and [ADR-0094](0094-the-pages-list-is-a-list.md) with an explicit variant list; a page rename moves the variants ([ADR-0113](0113-a-page-rename-moves-its-variants.md)) |
| [0111](0111-text-pages-from-plugin-values.md) | Text pages from plugin values | Accepted, partly implemented (values, text boxes, overflow policies, editor and preview); plugin migrations open, lists (`for-each`) deferred to the first list plugin; builds on [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md), replaces the text widget of [ADR-0049](0049-plugin-widgets.md) in stages; the text action is removed by [ADR-0125](0125-remove-the-text-widget-path.md) |
| [0112](0112-a-missing-page-file.md) | A missing page file is created by hand | Accepted, implemented; removes the assign dialog and `POST /api/pages/{name}/assign` of [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md); a variant without a page file is read-only; a page rename moves its variants ([ADR-0113](0113-a-page-rename-moves-its-variants.md)) |
| [0113](0113-a-page-rename-moves-its-variants.md) | A page rename moves its variants | Accepted, implemented; amends the rename part of [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md) and the orphan case of [ADR-0112](0112-a-missing-page-file.md) |
| [0115](0115-device-status-in-a-widget.md) | Device status in a widget | Accepted, implemented; adds `server_status` to the built-in plugin request and the widgets `battery` and `device-status`; point 5 (a header icon and percentage) superseded by [ADR-0121](0121-segmented-battery-gauge.md) |
| [0117](0117-text-cells-name-their-column.md) | Text cells name their column | Accepted, implemented; amends the row model of [ADR-0111](0111-text-pages-from-plugin-values.md) with a free column per cell, like the `at` of [ADR-0085](0085-moving-and-resizing-widgets.md) |
| [0118](0118-text-boxes-and-overflow.md) | Text boxes and overflow | Accepted, implemented; replaces the row model of [ADR-0117](0117-text-cells-name-their-column.md) with boxes in a character grid, adds strip/wrap/scroll per cell and literal text cells |
| [0120](0120-arguments-for-values.md) | Arguments for values | Accepted, implemented; extends the values of [ADR-0111](0111-text-pages-from-plugin-values.md) with arguments per value, like widgets have them ([ADR-0055](0055-allowed-arg-values-and-gallery-form.md)) |
| [0121](0121-segmented-battery-gauge.md) | A segmented gauge for the battery | Accepted, implemented; replaces the drawing and the sizes of the `battery` widget of [ADR-0115](0115-device-status-in-a-widget.md) and supersedes its point 5 (the header shows an icon and a percentage); point 4 (the punched-out bolt) superseded by [ADR-0173](0173-a-charging-mark-over-an-empty-battery.md) |
| [0122](0122-hide-and-progress-a-unit.md) | Hide and progress a text value's unit | Accepted, implemented; extends the units of [ADR-0111](0111-text-pages-from-plugin-values.md) with `unit: none`, a declared progression and the cell key `scale` |
| [0155](0155-cgram-glyphs-on-hd44780-text-displays.md) | CGRAM glyphs on HD44780 text displays | Accepted, implemented; amends the `hd44780` charset of [ADR-0044](0044-text-displays-on-the-device-api.md) with five CGRAM glyphs |
| [0128](0128-a-default-grid-per-display-type.md) | A default grid per display type | Accepted, implemented; keeps the reference grid of [ADR-0049](0049-plugin-widgets.md) for declarations, adds `grid` to a display type as the start for new pages, and leaves the variant rule of [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md) alone |
| [0130](0130-what-a-plan-refresh-does.md) | What a plan refresh does | Accepted, implemented; replaces `rotate` of [ADR-0025](0025-plaene-je-display.md) with `on_refresh`, removes `defaults.page_timeout` and its extra wake; a rule change always starts at the first page |
| [0131](0131-a-plan-rule-alerts-the-device.md) | A plan rule alerts the device | Accepted, implemented; adds `alert: once` and `alert: refresh` to a rule and `beep`/`blink` to the sync answer, with one script per method in each hardware type |
| [0138](0138-resolve-plans-outside-the-state-lock.md) | Resolve plans and pages outside the state lock | Accepted, implemented; moves plan loading, rule selection and page reads before the state lock |
| [0192](0192-visible-windows-give-a-plan-its-rotation.md) | Visible windows give a plan its rotation | Accepted, implemented; supersedes points 1 and 7 of [ADR-0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the hidden page), amends its lost cursor, its refresh and sleep boundaries and the cursor of [ADR-0133](0133-the-page-cursor-holds-the-page.md), names windows once and keeps `hidden` readable for one release |
| [0193](0193-a-refresh-window-names-its-own-mode.md) | A refresh window names its own on_refresh | Accepted, implemented; amends point 2 of [ADR-0158](0158-plans-are-pages-refresh-windows-and-triggers.md) and point 9 of [ADR-0192](0192-visible-windows-give-a-plan-its-rotation.md), lets a refresh entry override the plan mode and wakes the device when only the mode changes |
| [0200](0200-a-trigger-shows-its-page-once-or-always.md) | A trigger shows its page once or always | Accepted, implemented; adds `show` to a trigger and `trigger_shown` to the device state, keeps `alert` independent and leaves the target page as the trigger identity |

## Devices and the device protocol

Registration, sync, state and what a device receives. See [`03-devices.md`](../design/03-devices.md).

| Nr. | Title | Status |
|---|---|---|
| [0017](0017-display-service-trmnl.md) | Eigener Display-Service mit TRMNL-Protokoll | Akzeptiert; TRMNL-Firmware und -Protokoll abgelöst durch [ADR-0041](0041-esphome-firmware.md) und [ADR-0042](0042-device-protocol.md) |
| [0020](0020-akkuwarnung-trmnl.md) | Akkuwarnung für TRMNL-Geräte | Akzeptiert; the warning texts of its points 2 and 3 amended by [ADR-0184](0184-the-battery-warning-names-the-remaining-runtime.md) |
| [0027](0027-textdisplays-und-http-geraete.md) | Textdisplays und einfache HTTP-Geräte | Akzeptiert; Textvorlagen umgesetzt mit [ADR-0044](0044-text-displays-on-the-device-api.md), `text-http` abgelöst durch [ADR-0044](0044-text-displays-on-the-device-api.md), `image-http` abgelöst durch [ADR-0042](0042-device-protocol.md) |
| [0039](0039-device-status.md) | Device status in the devices API | Accepted, implemented |
| [0042](0042-device-protocol.md) | Paperboy device protocol | Accepted, implemented |
| [0043](0043-firmware-distribution.md) | Firmware distribution through Paperboy | Accepted, implemented |
| [0044](0044-text-displays-on-the-device-api.md) | Text displays on the device API | Accepted, implemented (firmware not yet flashed); poll interval and 304 amended by [ADR-0045](0045-text-poll-interval-from-the-plan.md); text templates superseded by [ADR-0049](0049-plugin-widgets.md) |
| [0045](0045-text-poll-interval-from-the-plan.md) | Text display poll interval from the plan | Accepted, implemented |
| [0051](0051-power-source-refresh-policy.md) | Refresh policy by power source | Accepted, implemented (firmware not yet flashed) |
| [0064](0064-device-protocol-v4.md) | Device protocol v4 – event identities and explicit wake reasons | Accepted, implemented |
| [0072](0072-pages-as-qoi.md) | Pages as QOI for the firmware | Accepted, implemented |
| [0080](0080-device-state-per-mac.md) | Device state in a file per MAC | Accepted, implemented; supersedes the `devices.json` layout of [ADR-0037](0037-instance-directory-layout.md) and the state move of [ADR-0079](0079-rename-config-items.md) |
| [0083](0083-device-address.md) | The address of a device in its state | Accepted, implemented |
| [0088](0088-pages-that-do-not-fit-the-buffer.md) | Pages that do not fit the firmware's buffer | Accepted, implemented; amends the size limit of [ADR-0072](0072-pages-as-qoi.md) |
| [0097](0097-page-downloads-take-the-device-key.md) | Page downloads take the device key | Accepted, implemented; the dashboard reads the last image through a UI route ([ADR-0040](0040-operator-dashboard.md), [ADR-0096](0096-a-password-for-the-operator-ui.md)) |
| [0098](0098-the-device-shows-the-lockup-and-its-version.md) | The device shows the lockup and its firmware version | Accepted, implemented |
| [0102](0102-rotate-pages-onto-the-panel.md) | Rotate pages onto the panel | Accepted, implemented (firmware not yet flashed); amends the display types of [ADR-0071](0071-display-types-in-files-of-their-own.md), the device files of [ADR-0070](0070-devices-in-their-own-files.md) and the sync answer of [ADR-0042](0042-device-protocol.md) |
| [0109](0109-pair-a-display.md) | Pair a display instead of trusting its MAC address | Accepted, implemented (firmware not yet flashed); replaces the MAC rule of [ADR-0042](0042-device-protocol.md) and builds on the UI password of [ADR-0096](0096-a-password-for-the-operator-ui.md) |
| [0119](0119-remove-opendisplay.md) | Remove OpenDisplay from Paperboy | Accepted, implemented; removes `internal/opendisplay`, `cmd/odtest` and the device keys `address`/`buttons`; supersedes [ADR-0016](0016-opendisplay-bluetooth.md), the delivery of [ADR-0018](0018-opendisplay-im-display-service.md) and the rest of [ADR-0012](0012-epaper-opendisplay.md) |
| [0129](0129-align-timer-syncs.md) | Align timer syncs to the interval grid | Accepted, implemented; makes `refresh_s` the sleep until the next slot and keeps the caps of [ADR-0051](0051-power-source-refresh-policy.md) and the `wake` of [ADR-0064](0064-device-protocol-v4.md) untouched |
| [0132](0132-alert-methods-per-device.md) | Alert methods per device | Accepted, implemented; adds `alert_methods` to a device file and makes alerting opt-in: an omitted key stays silent, a list sets the `beep`/`blink` flags of [ADR-0131](0131-a-plan-rule-alerts-the-device.md) without a firmware change |
| [0133](0133-the-page-cursor-holds-the-page.md) | The page cursor holds the page | Accepted, implemented; adds `page_name` to the device state, so an edit of a plan keeps a device on its page and keeps the first-page rule of [ADR-0130](0130-what-a-plan-refresh-does.md) for a rule change |
| [0134](0134-readings-from-the-device.md) | Readings from the device | Accepted, implemented; adds the generic `readings` list to the sync body and the reading catalog, so the SHT4x of the Sticky, E1001 and E1003 reports the room on the dashboard; the plugin status and the page values follow with the widget ([ADR-0163](0163-the-readings-in-the-device-status-and-a-reading-widget.md)) |
| [0137](0137-bound-unclaimed-device-registration.md) | Bound unclaimed device registration | Accepted, implemented; caps the unclaimed state of [ADR-0080](0080-device-state-per-mac.md) |
| [0142](0142-a-manual-alert-waits-for-the-next-sync.md) | A manual alert waits for the next sync | Accepted, implemented; adds `pending_alert` to the device state and the `Signal` button on the dashboard, and reuses the `beep`/`blink` answer of [ADR-0131](0131-a-plan-rule-alerts-the-device.md) through the `alert_methods` of [ADR-0132](0132-alert-methods-per-device.md) without a firmware change |
| [0163](0163-the-readings-in-the-device-status-and-a-reading-widget.md) | The readings in the device status and a reading widget | Accepted, implemented; adds `readings` to `server_status` without a protocol version, the widget `paperboy/reading` and the values `paperboy/temperature` and `paperboy/humidity` of [ADR-0134](0134-readings-from-the-device.md), drawn with [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md) |
| [0170](0170-a-battery-runtime-follows-the-measurable-series.md) | A battery runtime follows the measurable series | Accepted, implemented; the estimate of issue #207 and #236 follows the first scale with a measurable discharge, judges the voltage against its fit's noise, shows `over a year` beyond `maxRuntime`, and averages the E1001's ADC samples |
| [0171](0172-the-firmware-measures-a-press-for-five-seconds.md) | The firmware measures a press for five seconds | Accepted, implemented; widens the hold window of [ADR-0067](0067-buttons-and-the-menu.md) so that `hold_ms` carries the real duration up to 5 s and the server threshold can move without a firmware release |
| [0184](0184-the-battery-warning-names-the-remaining-runtime.md) | The battery warning names the remaining runtime | Accepted, implemented; drops the voltage from the texts of [ADR-0020](0020-akkuwarnung-trmnl.md), appends the estimate of [ADR-0170](0170-a-battery-runtime-follows-the-measurable-series.md) to the bar, and draws the warning page with the gauge of [ADR-0166](0166-a-shared-battery-gauge.md); its wording amended by [ADR-0202](0202-the-weak-battery-carries-a-badge.md) |
| [0202](0202-the-weak-battery-carries-a-badge.md) | The weak battery carries a badge and says ca. | Accepted, implemented; adds `battery low`/`battery critical` to the device card of [ADR-0191](0191-the-device-card-lives-in-the-device-editor.md), gives a critical card an error border, and replaces the tilde and `bitte laden` of [ADR-0184](0184-the-battery-warning-names-the-remaining-runtime.md) with `ca.`/`about` |
| [0203](0203-a-charge-without-a-gauge-shows-as-a-rise.md) | A charge without a gauge shows as a rise | Accepted, implemented; opens and closes an episode from `battery.charging` when the hardware reports it, infers the newest rise of the hourly series otherwise, marks that line as estimated, and trims the runtime estimate of [ADR-0170](0170-a-battery-runtime-follows-the-measurable-series.md) at the same charge |

## Displays, panels and firmware

The hardware side: what a panel can do and how the firmware talks to it. See [`03-devices.md`](../design/03-devices.md).

| Nr. | Title | Status |
|---|---|---|
| [0012](0012-epaper-opendisplay.md) | ePaper-Anzeige über OpenDisplay im LAN | Teilweise abgelöst durch [ADR-0017](0017-display-service-trmnl.md) und [ADR-0018](0018-opendisplay-im-display-service.md); der Rest entfällt mit [ADR-0119](0119-remove-opendisplay.md) |
| [0014](0014-epaper-tastenbedienung.md) | Tastenbedienung der ePaper-Anzeigen | Teilweise abgelöst durch [ADR-0015](0015-tastenbedienung-per-schalter.md), [ADR-0017](0017-display-service-trmnl.md) und [ADR-0018](0018-opendisplay-im-display-service.md) |
| [0015](0015-tastenbedienung-per-schalter.md) | Tastenbedienung nur per Schalter | Teilweise abgelöst durch [ADR-0017](0017-display-service-trmnl.md) und [ADR-0018](0018-opendisplay-im-display-service.md) |
| [0016](0016-opendisplay-bluetooth.md) | OpenDisplay per Bluetooth über tinygo.org/x/bluetooth | Abgelöst durch [ADR-0119](0119-remove-opendisplay.md) |
| [0018](0018-opendisplay-im-display-service.md) | OpenDisplay im Display-Service | Abgelöst durch [ADR-0119](0119-remove-opendisplay.md) |
| [0041](0041-esphome-firmware.md) | Paperboy firmware built on ESPHome | Accepted, implemented (not yet flashed) |
| [0086](0086-four-gray-levels-on-the-e1001.md) | Four gray levels on the E1001 | Accepted, implemented; supersedes the dithered grays of [ADR-0041](0041-esphome-firmware.md) for that hardware; the panel settings moved to the device in [ADR-0087](0087-panel-settings-live-on-the-device.md) |
| [0087](0087-panel-settings-live-on-the-device.md) | Panel settings live on the device | Accepted, implemented; amends the substitution decision of [ADR-0086](0086-four-gray-levels-on-the-e1001.md) |
| [0105](0105-sixteen-gray-levels.md) | Sixteen gray levels on the panel | Accepted, implemented; replaces the `gray` bool of display types with `levels`, accepts `levels` 16 in the plugin protocol and keeps the 512 KiB QOI limit of [ADR-0088](0088-pages-that-do-not-fit-the-buffer.md), which follows the firmware buffer |
| [0108](0108-verify-the-tls-certificate.md) | Verify the TLS certificate in the firmware | Accepted, implemented (firmware not yet flashed); builds on the page key of [ADR-0097](0097-page-downloads-take-the-device-key.md) |

## Operator UI and editors

The web UI: what the operator sees and how content is edited. See [`04-operator-ui.md`](../design/04-operator-ui.md).

| Nr. | Title | Status |
|---|---|---|
| [0040](0040-operator-dashboard.md) | Operator dashboard as a Go template | Accepted, implemented; the device card superseded by [ADR-0191](0191-the-device-card-lives-in-the-device-editor.md) |
| [0054](0054-plan-preview-in-the-web-ui.md) | Plan preview per device in the web UI | Accepted, implemented |
| [0066](0066-page-and-plan-api.md) | A page and plan API for an editor | Accepted, implemented |
| [0068](0068-page-editor-ui.md) | A page editor in the web UI | Accepted, implemented |
| [0069](0069-plan-editor-ui.md) | A plan editor in the web UI | Accepted, implemented |
| [0073](0073-edit-creates-and-deletes.md) | Creating plans and deleting files in the editor | Accepted, implemented; the backup copy moved to `state/history/` by [ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) |
| [0074](0074-editor-board-shows-the-preview.md) | The editor board shows the page preview | Accepted, implemented |
| [0076](0076-one-stylesheet-and-one-navigation.md) | One stylesheet and one navigation | Accepted, implemented |
| [0077](0077-the-widgets-page-has-no-gallery.md) | The widgets page has no gallery | Accepted, implemented |
| [0084](0084-the-overview-links.md) | The overview links, the editors act | Accepted, implemented |
| [0085](0085-moving-and-resizing-widgets.md) | Moving and resizing widgets with the pointer | Accepted, implemented |
| [0091](0091-virtual-display.md) | A virtual display in the web UI | Accepted, implemented |
| [0093](0093-every-page-file-is-addressable.md) | Every page file is addressable | Accepted, implemented; amends the Delete rule of [ADR-0084](0084-the-overview-links.md) and the overview of [ADR-0068](0068-page-editor-ui.md); the chip links and the Delete in the list superseded by [ADR-0094](0094-the-pages-list-is-a-list.md) |
| [0094](0094-the-pages-list-is-a-list.md) | The pages list is a list | Accepted, implemented |
| [0096](0096-a-password-for-the-operator-ui.md) | A password for the operator UI | Accepted, implemented; supersedes the "no token" decision of [ADR-0040](0040-operator-dashboard.md) and [ADR-0049](0049-plugin-widgets.md) for the operator UI; the device API keeps its key ([ADR-0042](0042-device-protocol.md)) |
| [0104](0104-runtime-stats-in-the-web-ui.md) | Runtime stats in the web UI | Accepted, implemented |
| [0106](0106-self-updating-pages-with-htmx.md) | Self-updating operator pages with htmx | Accepted, implemented; replaces the `<meta http-equiv="refresh">` of [ADR-0040](0040-operator-dashboard.md) for the dashboard, the stats page and the downloads page, and polls the device card in the editor ([ADR-0191](0191-the-device-card-lives-in-the-device-editor.md)) |
| [0116](0116-a-pixel-font-for-text-previews.md) | A pixel font for text previews | Accepted, implemented; builds on the board of [ADR-0074](0074-editor-board-shows-the-preview.md), the one stylesheet of [ADR-0076](0076-one-stylesheet-and-one-navigation.md), the virtual display of [ADR-0091](0091-virtual-display.md) and the text pages of [ADR-0111](0111-text-pages-from-plugin-values.md) |
| [0123](0123-a-sample-device-in-previews.md) | A sample device in previews | Accepted, implemented; builds on the device status of [ADR-0115](0115-device-status-in-a-widget.md) and adds a computed `enum` to the argument values of [ADR-0055](0055-allowed-arg-values-and-gallery-form.md); its point 4 (the empty choice label) superseded by [ADR-0186](0186-the-empty-device-choice-reads-current.md) |
| [0124](0124-the-playground-shows-image-display-types.md) | The Playground shows image display types only | Accepted, implemented; supersedes the sentence about the LCD block in [ADR-0074](0074-editor-board-shows-the-preview.md); the `text` action it left in the protocol is removed by [ADR-0125](0125-remove-the-text-widget-path.md) |
| [0125](0125-remove-the-text-widget-path.md) | Remove the text widget path | Accepted, implemented; removes the text action, `Texter`, `Result.lines`, `WidgetRequest.scroll` and the `text` widget kind in protocol 8, and the built-in `Text` method; supersedes the "the text action stays" rule of [ADR-0111](0111-text-pages-from-plugin-values.md) and the widget part of [ADR-0092](0092-scrolling-text-lines.md) |
| [0136](0136-harden-the-operator-ui.md) | Harden the operator UI against framing and DNS rebinding | Accepted, implemented; amends the same-origin check of [ADR-0096](0096-a-password-for-the-operator-ui.md) with a host allowlist and response headers |
| [0140](0140-an-explicit-devices-api-answer.md) | An explicit answer for the devices API | Accepted, implemented; replaces the embedded device state with a fixed field set |
| [0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md) | A design system and a rail for the operator UI | Accepted; amends the one-file rule and the flat navigation of [ADR-0076](0076-one-stylesheet-and-one-navigation.md), the variant flow follows in issue #384, the shell amended by [ADR-0156](0156-a-title-line-for-the-operator-shell.md), the recent widgets dropped by [ADR-0157](0157-drop-the-recent-widgets.md) |
| [0153](0153-an-overview-page-and-a-grouped-rail.md) | An overview page and a grouped rail | Accepted, implemented; replaces the first rail entry and the sub-navigation of [ADR-0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md); the device card superseded by [ADR-0191](0191-the-device-card-lives-in-the-device-editor.md) |
| [0154](0154-split-the-release-trains-and-add-maintenance.md) | Split the release trains and add a maintenance page | Accepted, implemented; moves the cleanup of [ADR-0090](0090-download-cache-and-inventory.md) to its own page and adds the state and backup cleanup; its rail entry *Plugins* under *System* renamed by [ADR-0193](0193-plugin-binaries-names-the-plugin-train-page.md) |
| [0156](0156-a-title-line-for-the-operator-shell.md) | A title line for the operator shell | Accepted, implemented; amends the top bar, the editor action bars and the list heads of [ADR-0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md) |
| [0157](0157-drop-the-recent-widgets.md) | Drop the recent widgets from the palette | Accepted, implemented; keeps the pinned widgets of [ADR-0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md) and removes the recent ones |
| [0158](0158-plans-are-pages-refresh-windows-and-triggers.md) | A plan is pages, refresh windows and triggers | Accepted, implemented; supersedes [ADR-0025](0025-plaene-je-display.md) and amends the conditions of [ADR-0127](0127-plan-conditions-are-values.md), the refresh of [ADR-0130](0130-what-a-plan-refresh-does.md), the alert of [ADR-0131](0131-a-plan-rule-alerts-the-device.md) and the cursor of [ADR-0133](0133-the-page-cursor-holds-the-page.md) |
| [0161](0161-home-syncs-and-the-menu-goes.md) | Home syncs the page and the device menu goes | Accepted, implemented; supersedes [ADR-0057](0057-plugin-actions-from-the-plan.md), [ADR-0067](0067-buttons-and-the-menu.md), [ADR-0078](0078-the-menu-stays-open-while-it-is-used.md) and [ADR-0082](0082-menu-tap-controls-in-a-strip.md) |
| [0162](0162-widget-actions-and-the-plugins-choices.md) | A widget action and the plugin's choices | Accepted, implemented; arguments, title and inheritance amended by [ADR-0164](0164-a-widget-action-carries-its-own-arguments.md), point 8 and the option request amended by [ADR-0165](0165-a-plugin-describes-its-action-options.md) |
| [0163](0163-the-action-mode-works-with-the-keys.md) | The action mode works with the keys | Accepted, implemented; amends the long `home` of [ADR-0161](0161-home-syncs-and-the-menu-goes.md) and the touch requirement and key map of [ADR-0162](0162-widget-actions-and-the-plugins-choices.md) |
| [0164](0164-a-widget-action-carries-its-own-arguments.md) | A widget action carries its own arguments | Accepted, implemented; amends the arguments, title and inheritance of [ADR-0162](0162-widget-actions-and-the-plugins-choices.md) |
| [0165](0165-a-plugin-describes-its-action-options.md) | A plugin describes its action options | Accepted, implemented; protocol 10 adds `action_options` and the `active` flag, amends [ADR-0162](0162-widget-actions-and-the-plugins-choices.md) and builds on [ADR-0164](0164-a-widget-action-carries-its-own-arguments.md); the active tile closes the mode in [ADR-0171](0171-a-tap-on-the-active-option-closes-the-action-mode.md) |
| [0167](0167-a-header-band-outside-the-page-grid.md) | A header band outside the page grid | Accepted, implemented; amends the grid of [ADR-0049](0049-plugin-widgets.md), adds `paperboy/title` and `format: auto` to `paperboy/clock`, and keeps `paperboy/header` for existing pages; its three zones are superseded by [ADR-0168](0168-a-header-band-per-display-type.md) |
| [0168](0168-a-header-band-per-display-type.md) | A header band per display type | Accepted, implemented; replaces the zones and the free part list of [ADR-0167](0167-a-header-band-outside-the-page-grid.md) with one fixed band in the display type, switches for the page indicator, readings, clock and battery, `header: false` on a page, and removes the `paperboy/header` and `paperboy/title` widgets |
| [0171](0171-a-tap-on-the-active-option-closes-the-action-mode.md) | A tap on the active option closes the action mode | Accepted, implemented; amends point 7 of [ADR-0165](0165-a-plugin-describes-its-action-options.md) |
| [0185](0185-copying-a-page.md) | Copying a page and its variants | Accepted, implemented; adds `POST /api/pages/{name}/copy` and *Copy page…* to the page editor, builds on the page file of [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md) and the write rules of [ADR-0066](0066-page-and-plan-api.md) and [ADR-0113](0113-a-page-rename-moves-its-variants.md) |
| [0186](0186-the-empty-device-choice-reads-current.md) | The empty device choice reads "current" | Accepted, implemented; supersedes point 4 of [ADR-0123](0123-a-sample-device-in-previews.md) |
| [0187](0187-a-history-view-in-maintenance.md) | A history view in Maintenance | Accepted, implemented; shows the versions of [ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) and restores one under the write rules of [ADR-0066](0066-page-and-plan-api.md) and [ADR-0184](0184-a-config-editor.md) |
| [0189](0189-the-ui-style-lives-in-the-design-documents.md) | The UI style lives in the design documents | Accepted, implemented; supersedes the styleguide page of [ADR-0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md) with [`08-operator-ui.md`](../design/08-operator-ui.md) |
| [0191](0191-the-device-card-lives-in-the-device-editor.md) | The device card lives in the device editor | Accepted, implemented; supersedes the device-card part of [ADR-0040](0040-operator-dashboard.md) and [ADR-0153](0153-an-overview-page-and-a-grouped-rail.md), moves the alert redirect of [ADR-0142](0142-a-manual-alert-waits-for-the-next-sync.md) to the editor, and drops the battery and file panels of the device editor |
| [0193](0193-plugin-binaries-names-the-plugin-train-page.md) | *Plugin binaries* names the plugin train page | Accepted, implemented; supersedes the rail entry *Plugins* under *System* in [ADR-0154](0154-split-the-release-trains-and-add-maintenance.md) |
| [0197](0197-a-new-plugin-file-needs-no-program.md) | A new plugin file needs no program | Accepted, implemented; the dialog offers the release zip and a free name, amends the create rule of [ADR-0184](0184-a-config-editor.md) §1 |
| [0198](0198-the-device-editor-shows-a-month-of-battery-history.md) | The device editor shows a month of battery history | Accepted, implemented; extends the battery samples of [ADR-0170](0170-a-battery-runtime-follows-the-measurable-series.md) to 30 days, adds daily averages and the wake and redraw counters to the device state of [ADR-0080](0080-device-state-per-mac.md), and fills the side column of [ADR-0191](0191-the-device-card-lives-in-the-device-editor.md) |

## Plugins

How plugins are written, hosted and versioned. See [`05-plugins.md`](../design/05-plugins.md).

| Nr. | Title | Status |
|---|---|---|
| [0048](0048-calendar-provider-and-agenda.md) | Calendar provider over CalDAV and the agenda block | Accepted; provider and agenda block replaced by the calendar plugin ([ADR-0049](0049-plugin-widgets.md)); not yet run against iCloud |
| [0053](0053-departures-from-efa.md) | Real-time departures from an EFA installation | Accepted, implemented |
| [0055](0055-allowed-arg-values-and-gallery-form.md) | Allowed argument values and the gallery form | Accepted, implemented |
| [0058](0058-plugin-protocol-version-check.md) | Check the plugin protocol version at runtime | Accepted, implemented; the exact match became a floor in [ADR-0081](0081-plugin-state-over-the-protocol.md) |
| [0065](0065-plugin-state-directory.md) | A state directory per plugin | Superseded by [ADR-0081](0081-plugin-state-over-the-protocol.md) |
| [0075](0075-plugin-versions.md) | A version per plugin | Accepted, implemented |
| [0081](0081-plugin-state-over-the-protocol.md) | Plugin state and blobs over the protocol | Accepted, implemented; supersedes [ADR-0065](0065-plugin-state-directory.md), amends the exact version match of [ADR-0058](0058-plugin-protocol-version-check.md) (newer versions are accepted) |
| [0099](0099-glucose-readings-from-the-dexcom-share-service.md) | Glucose readings from the Dexcom Share service | Accepted, implemented |
| [0100](0100-one-stop-per-departures-widget.md) | One stop per departures widget | Accepted, implemented; replaces the single `stop` of [ADR-0053](0053-departures-from-efa.md) |
| [0126](0126-a-schedule-event-for-plugin-demand.md) | A schedule event for plugin demand | Accepted; protocol 9, the `Demand` helper, the host demand and the cache gate implemented; the plugin migrations follow |
| [0127](0127-plan-conditions-are-values.md) | Plan conditions are values | Accepted, implemented; supersedes the conditions of [ADR-0103](0103-plugin-conditions-in-plans.md), adds the `enum` value type to [ADR-0111](0111-text-pages-from-plugin-values.md) and the per-cell labels to those values; amends protocol 9 before it ships |
| [0135](0135-a-minimal-environment-for-plugins.md) | A minimal environment for plugins | Accepted, implemented |
| [0141](0141-keep-caldav-credentials-on-their-hosts.md) | Keep CalDAV credentials on their hosts | Accepted, implemented; limits the redirect handling of [ADR-0048](0048-calendar-provider-and-agenda.md) |
| [0143](0143-a-fuel-price-plugin-with-its-own-history.md) | A fuel price plugin with its own history | Accepted, implemented |
| [0144](0144-a-github-plugin-for-repository-status.md) | A GitHub plugin for repository status | Accepted, implemented |
| [0145](0145-a-period-and-a-balance-in-the-evcc-plugin.md) | A period and a balance in the evcc plugin | Accepted, implemented; adds `period` to the flow and the `balance` widget, and draws a link only while power or energy flows |
| [0149](0149-a-prusalink-plugin-for-printer-status.md) | A PrusaLink plugin for 3D printer status | Accepted, implemented |
| [0151](0151-a-shared-design-language-for-plugin-widgets.md) | A shared design language for plugin widgets | Accepted, implemented; adds `sdk/design` with the page-wide type scale and the tile, hero, trend, sparkline, meter, arrow, muted and notice components |
| [0152](0152-a-tiny-role-for-dense-lists.md) | A tiny role for dense lists | Accepted, implemented; adds `Tiny` at 0.55 of `text_px` to the scale of [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md) |
| [0203](0203-a-shared-values-widget.md) | A shared values widget | Accepted, implemented; adds `design.Values` to [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md), moves the `values` widgets of evcc, vicare and dexcom to it, and adds the weather `values` widget with the enum value `condition-key` |
| [0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) | The hero and the chart yield optional chrome | Accepted, implemented; reserves the top axis label in the trend, drops the legend, the ticks, the labels and the title to give the plot room, gives up below 20 × 20 px, drops wide hero details before an ellipsis, and shrinks below the floor to keep the condition and the note |
| [0206](0206-scale-a-diagram-with-a-graphic-scale.md) | Scale a diagram with a graphic scale | Accepted, implemented; adds `design.Graphic` and `design.Canvas`, scales the evcc flow from an 800 × 240 canvas, keeps its text on the type scale and lets a charger row pass the battery card |
| [0207](0207-compact-list-rows-and-value-first-tiles.md) | Keep list rows and tile values compact on a short cell | Accepted, implemented; adds `design.RowSize`, uses `Micro` rows below 120 pt, keeps the tile value above 1.1 times its label and shrinks the label to `Tiny` before dropping it, reduces the evcc site gap and pins the Sticky agenda rows in a page variant; supersedes the `Body` default of [ADR-0205](0205-fill-agenda-and-departures-from-the-cell.md) |
| [0156](0156-mark-the-extrema-in-a-trend-chart.md) | Mark the extrema in a trend chart | Accepted, implemented; adds labelled marks and the extrema helper to the trend of [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md), the label placement amended by [ADR-0160](0160-a-trend-chart-reads-in-a-short-cell.md) |
| [0159](0159-show-an-offline-printer-in-the-prusalink-widgets.md) | Show an offline printer in the prusalink widgets | Accepted, implemented; adds the `offline` state key and amends the failure handling of [ADR-0149](0149-a-prusalink-plugin-for-printer-status.md) |
| [0169](0169-the-glucose-chart-covers-24-hours.md) | The glucose chart covers 24 hours | Accepted, implemented; amends the day window of [ADR-0099](0099-glucose-readings-from-the-dexcom-share-service.md) |
| [0175](0175-keep-five-weeks-of-glucose-readings.md) | Keep five weeks of glucose readings | Accepted, implemented; adds a compact 35-day history to the state of [ADR-0081](0081-plugin-state-over-the-protocol.md), keeps the day values on 24 hours, and lets a profile fold several days |
| [0160](0160-a-trend-chart-reads-in-a-short-cell.md) | A trend chart reads in a short cell | Accepted, implemented; caps the title and axis of the trend of [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md) by the cell height and amends the mark labels of [ADR-0156](0156-mark-the-extrema-in-a-trend-chart.md) |
| [0166](0166-a-shared-battery-gauge.md) | A shared battery gauge | Accepted, implemented; adds `DrawBattery` to [ADR-0151](0151-a-shared-design-language-for-plugin-widgets.md) and uses it for the gauge of [ADR-0121](0121-segmented-battery-gauge.md) and the evcc flow; point 6 (the charging mark) amended by [ADR-0173](0173-a-charging-mark-over-an-empty-battery.md) |
| [0170](0170-a-long-page-key-jumps-to-the-end-of-the-list.md) | A long page key jumps to the end of the list | Accepted, implemented; amends point 3 of [ADR-0161](0161-home-syncs-and-the-menu-goes.md) so that a long `next` goes to the last page of the extended list |
| [0171](0171-a-ring-buffer-of-device-log-lines.md) | A ring buffer of device log lines | Accepted, implemented; keeps 24 lines in RTC memory, sends the unconfirmed ones with the sync and stores the newest 100 per device for the device editor (issue #475) |
| [0173](0173-a-charging-mark-over-an-empty-battery.md) | A charging mark over an empty battery | Accepted, implemented; supersedes point 4 of [ADR-0121](0121-segmented-battery-gauge.md) and amends point 6 of [ADR-0166](0166-a-shared-battery-gauge.md) |
| [0174](0174-the-glucose-profile-and-the-tight-range.md) | The glucose profile and the tight range | Accepted, implemented; adds the `agp` widget and moves the target range to the consensus, builds on [ADR-0099](0099-glucose-readings-from-the-dexcom-share-service.md) |
| [0176](0176-child-friendly-signs.md) | Child-friendly smileys in the dexcom plugin | Accepted, implemented; adds the happy, sad and surprised O-mouth faces and the `sign` style `outline` or `solid`; a stale reading loses the alarm box |
| [0177](0177-the-smiley-is-as-high-as-the-number.md) | The smiley is as high as the number | Accepted, implemented; sizes the face like the capitals of the reading (0.72/0.94 of the value), keeps the urgent O-mouth without a mark, and corrects the docs and the collage |
| [0178](0178-use-the-private-unifi-controller-api.md) | Use the private UniFi controller API for the WAN summary | Accepted, implemented; keeps the documented integration API for sites, devices and clients, adds the optional private `stat/health` call for the WAN line, and ignores per-WAN `uptime_stats` |
| [0179](0179-pictograms-from-weather-icons.md) | Pictograms from Weather Icons | Accepted, implemented; replaces the OpenMoji PNGs of the weather plugin and adds day and night glyphs |
| [0180](0180-the-moon-phase-is-computed-locally.md) | The moon phase is computed locally | Accepted, implemented; counts the synodic month from a known new moon, uses 28 phase glyphs and eight names, and shows no moonrise or moonset |
| [0181](0181-a-characters-picture-from-two-apis.md) | A World of Warcraft character from two APIs | Accepted, implemented; Blizzard answers profile, render and equipment, Raider.IO the score and the raid progress, the plugin works keyless without the render and without the gear list; the raid widget replaced by [ADR-0184](0184-the-armory-raid-widget-lists-every-running-raid.md), the character card by [ADR-0193](0193-the-armory-card-shows-the-full-body-render.md) |
| [0182](0182-vicare-authenticates-with-a-refresh-token-in-plugin-state.md) | ViCare authenticates with a refresh token in plugin state | Accepted, implemented; a login helper runs the OAuth2 flow with PKCE, an optional e-mail and password seed the chain, the plugin keeps the rotating tokens in its state ([ADR-0081](0081-plugin-state-over-the-protocol.md)) and reads on demand ([ADR-0126](0126-a-schedule-event-for-plugin-demand.md)) |
| [0184](0184-the-armory-raid-widget-lists-every-running-raid.md) | The armory raid widget lists every running raid | Accepted, implemented; one row per running raid with the highest difficulty that has a kill, the text value sums the running raids, names come from Raider.IO's static raid data |
| [0193](0193-the-armory-card-shows-the-full-body-render.md) | The armory card shows the full-body render | Accepted, implemented; prefers `main-raw`, cuts the transparent border, gives the picture up to 55 % of the width and starts the text after it; the layout is amended by [ADR-0194](0194-the-armory-card-splits-into-portrait-and-stats.md) |
| [0194](0194-the-armory-card-splits-into-portrait-and-stats.md) | The armory card splits into portrait and stats | Accepted, implemented; adds the `portrait` and `stats` widgets and stacks the combined card in a tall cell, amends the layout of [ADR-0193](0193-the-armory-card-shows-the-full-body-render.md) |
| [0199](0199-a-timetable-from-static-configuration.md) | A timetable from static configuration | Accepted, implemented; adds the `timetable` plugin with static children, periods and weeks, the `day` and `week` widgets and the `today` and `tomorrow` values; the `day` widget superseded by [ADR-0200](0200-the-timetable-has-only-a-week-grid.md) |
| [0200](0200-the-timetable-has-only-a-week-grid.md) | The timetable has only a week grid | Accepted, implemented; removes the `day` widget and supersedes decision 3 and the day-list parts of decision 4 of [ADR-0199](0199-a-timetable-from-static-configuration.md) |
| [0201](0201-the-week-grid-shows-free-days.md) | The week grid shows free days | Accepted, implemented; a day without a lesson keeps its column and shows „Frei“ across the body |

## Delivery and releases

Release trains, downloads and what an instance installs. See [`06-delivery.md`](../design/06-delivery.md).

| Nr. | Title | Status |
|---|---|---|
| [0056](0056-repository-layout-and-release-trains.md) | One repository with separate release trains | Accepted, implemented; firmware assets amended by [ADR-0059](0059-firmware-bundle.md), the one-module layout replaced by [ADR-0146](0146-server-plugins-and-firmware-in-their-own-directories.md), the tag table replaced by [ADR-0147](0147-separate-server-plugin-and-firmware-releases.md) |
| [0146](0146-server-plugins-and-firmware-in-their-own-directories.md) | Server, plugins and firmware in their own directories | Accepted, implemented; replaces the one-module layout of [ADR-0056](0056-repository-layout-and-release-trains.md) |
| [0147](0147-separate-server-plugin-and-firmware-releases.md) | Separate server, plugin and firmware releases | Accepted, implemented; replaces the tag table of [ADR-0056](0056-repository-layout-and-release-trains.md), the Docker part amended by [ADR-0148](0148-the-container-image-is-the-primary-server-artifact.md) |
| [0148](0148-the-container-image-is-the-primary-server-artifact.md) | The container image is the primary server artifact | Accepted, implemented; amends the Docker part of [ADR-0147](0147-separate-server-plugin-and-firmware-releases.md), the badge rule amended by [ADR-0149](0149-the-newest-final-server-release-is-githubs-latest.md) |
| [0149](0149-the-newest-final-server-release-is-githubs-latest.md) | The newest final server release is GitHub's latest | Accepted, implemented; amends the badge rule of [ADR-0148](0148-the-container-image-is-the-primary-server-artifact.md) |
| [0150](0150-start-a-release-from-the-actions-ui.md) | Start a release from the Actions UI | Accepted, implemented; starts a release from the release train of [ADR-0147](0147-separate-server-plugin-and-firmware-releases.md) |
| [0059](0059-firmware-bundle.md) | One firmware bundle per release | Accepted, implemented; bundle name amended by [ADR-0063](0063-constant-firmware-bundle-name.md) |
| [0060](0060-download-from-releases.md) | Downloading plugins and firmware from releases | Accepted, implemented; which firmware images are installed amended by [ADR-0061](0061-install-every-bundle-image.md), plugin updates, interval and on-demand check by [ADR-0062](0062-plugin-updates-and-download-control.md), bundle asset name by [ADR-0063](0063-constant-firmware-bundle-name.md); the instance-wide `firmware.version` pin superseded by [ADR-0188](0188-a-firmware-pin-per-device.md) |
| [0061](0061-install-every-bundle-image.md) | Install every image of a firmware bundle | Accepted, implemented |
| [0062](0062-plugin-updates-and-download-control.md) | Newer plugin downloads, a configurable interval and a check on demand | Accepted, implemented |
| [0063](0063-constant-firmware-bundle-name.md) | A constant name for the firmware bundle | Accepted, implemented |
| [0089](0089-release-channels.md) | Release channels and prerelease versions | Accepted, implemented; the cache layout and the ownership of `state/download` follow [ADR-0090](0090-download-cache-and-inventory.md) |
| [0090](0090-download-cache-and-inventory.md) | The download cache keeps one file, the inventory is pruned by hand | Accepted, implemented |
| [0101](0101-a-hint-about-a-newer-paperboy.md) | A hint about a newer Paperboy | Accepted, implemented; amends the release check of [ADR-0060](0060-download-from-releases.md) and [ADR-0062](0062-plugin-updates-and-download-control.md) (it names a release, it installs nothing) |
| [0107](0107-plugin-builds-reach-installations.md) | Plugin builds reach installations | Accepted, implemented; amends the version rule of [ADR-0075](0075-plugin-versions.md) (shared `pkg/plugin` and `pkg/render` raise every plugin version) and makes the `levels` value of [ADR-0105](0105-sixteen-gray-levels.md) tolerant |
| [0188](0188-a-firmware-pin-per-device.md) | A firmware pin per device | Accepted, implemented; supersedes the instance-wide `firmware.version` of [ADR-0060](0060-download-from-releases.md), amends [ADR-0061](0061-install-every-bundle-image.md) and [ADR-0089](0089-release-channels.md), keeps `hold` of [ADR-0043](0043-firmware-distribution.md) and moves the old key through the manifest editor or `paperboy migrate` |
| [0190](0190-check-the-release-trains-separately.md) | Check the release trains separately | Accepted, implemented; supersedes the one-check part of [ADR-0154](0154-split-the-release-trains-and-add-maintenance.md), amends the interval and on-demand check of [ADR-0062](0062-plugin-updates-and-download-control.md) |
| [0195](0195-a-status-bar-above-or-below-the-grid.md) | A status bar above or below the grid | Accepted, implemented; renames the header band to status bar, lets the device place it below the grid, keeps the old `header` and `status_line` keys readable, removes the page `notices` switch and the Playground snippet |
| [0196](0196-the-status-bar-carries-the-messages.md) | The status bar carries the messages | Accepted, implemented; replaces the stale, low battery and action-failure banners with a message in the status bar, activates a hidden bar, uses an inline chip when it fits and the whole bar otherwise |
