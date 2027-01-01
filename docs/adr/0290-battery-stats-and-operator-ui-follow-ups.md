# 0290: Battery stats and operator UI follow-ups

- Status: Accepted, implemented
- Date: 2026-12-31
- Supersedes: [ADR 0198](0198-the-device-editor-shows-a-month-of-battery-history.md) (battery history in the device editor)
- Amends: [ADR 0287](0287-a-zoomable-wake-timeline.md) (timeline controls, timer source styling, phase battery use), [ADR 0288](0288-a-daily-jsonl-metric-store.md) (wake battery fields, log page, log level editor location), [ADR 0190](0190-check-the-release-trains-separately.md) (the check controls live in Maintenance)
- Related: [ADR 0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md), [ADR 0153](0153-an-overview-page-and-a-grouped-rail.md), [ADR 0154](0154-split-the-release-trains-and-add-maintenance.md), issue #1028

## Context

After the stats split, the wake timeline and the log pages the operator reviewed had several gaps. The timeline hid the timer source in tooltips only, Shift-drag changed nothing visible, and the help text was long. Battery history lived in the device editor and the wake timeline could not show how much battery a phase used. The server log showed raw lines, device logs were visible only in the device editor, and release checks were split across the two train pages.

## Decision

1. **Stats > Devices has a Wake and a Battery view.** One route `/ui/system/stats/devices` serves both. `?view=battery` selects the Battery view. A two-tab switch sits directly above the chart. Both views share the display filter. The Wake ranges stay 5 minutes to 24 hours. The Battery ranges are 24 hours, 7 days, 30 days and 1 year, with a custom cap of 366 days. Ranges up to 30 days read the hourly stream; longer ranges read the daily averages.

2. **The Battery view owns the battery curve.** One lane per display draws the state of charge, or voltage when the device has no gauge. Charge bands come from the finished charging rows. The start and end values sit at the left and right edges of the curve; the lane note names the delta. Tiles show displays, charges and the lowest SoC. A table lists the newest wake phases with their battery use. The device page no longer shows a Battery history panel.

3. **Wake rows carry the battery reading of their sync.** A new wake row carries `battery_volts`, `battery_percent`, `battery_mah`, `battery_ma` and `battery_charging`. They are optional additive fields; old rows lack them. The phase use is the fall difference between two consecutive wake rows when neither charges. The wake timeline shows it on the sleep bar and its tooltip; the Battery view lists it in the phase table. A charging phase shows no use.

4. **The wake timeline makes the timer source visible.** Sleep and unknown bars get a source class: the plan interval stays the sleep colour, the minimum uses the warm wake colour, and plan edge, plugin hint and notice share the green shortened class. The legend names plan interval, minimum and shortened. Timer marks carry the same source colour. Shift-drag draws a translucent shifted window with the time shift in a small label. The help line names the controls in short form: drag zoom, Shift-drag pan, range reset.

5. **The Logs page renders a table.** The server log table lists the newest lines first and parses every `slog` text line into time, level and message. Selecting a row opens a side panel with all attributes; on narrow screens the panel becomes a bottom sheet. A line that is not structured text becomes one message cell. The page shows the newest stored lines of one display in a second table, newest first. The chip filter of Device Stats switches the display at once, without All, None or Apply. On narrow screens a log row becomes a card; the source field shows the file and line. Both tables use one colour for every level word; warning rows are tinted yellow and error rows red. The device editor loses its Recent log block.

6. **Maintenance lists the release checks.** One row per train shows status, last check, interval, channel, last bundle and a Run Now button. `POST /ui/system/maintenance/check` starts one train and returns to Maintenance. The firmware and plugin pages keep their installed files and directory size, but no release check card and no check button. There are no separate prune jobs; the three cleanup previews stay on Maintenance.

7. **The rail and the manifest form are renamed.** Playground sits above Configuration. Configuration holds Server, Plugins, Devices and Display types. Stats sits above System. System holds Plugin binaries, Firmware, Maintenance, Logs and About, so About is at the bottom but outside Stats. The page at `/ui/config` is named Server; its Logging section owns `log.console` and `log.file`. The Server page of Stats no longer carries a logging card.

## Consequences

- The operator reads battery history and phase consumption in one place and the wake timeline stays focused on timing.
- Old wake rows have no battery fields. Phase consumption starts with new syncs and degrades to a dash or no row.
- The Battery view reads only the existing metric streams and adds no dependency.
- The log page parses text lines; a malformed line stays readable as a raw message.
- The release checks have one control surface. Old train-page links still show the installed versions.
- The manifest editor already stores the log block and applies it on the normal configuration reload.
