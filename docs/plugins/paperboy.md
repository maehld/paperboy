# paperboy plugin

The built-in plugin `paperboy` runs inside Paperboy and needs no configuration. Its widgets draw on image pages; its values feed text pages ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)).

## Screenshots

The example page `status` with the title and the room temperature in the
status bar, the battery and clock at its right, two device-status rows, two
gauges and the room as large values:

![The status page](../images/plugins/paperboy/page-status.png)

The example page `geburtstag` with the banner filling the panel:

![The birthday page](../images/plugins/paperboy/page-geburtstag.png)

| `banner` |
|---|
| ![banner](../images/plugins/paperboy/banner.png) |

| `battery` | `device-status` | `reading` |
|---|---|---|
| ![battery](../images/plugins/paperboy/battery.png) | ![device-status](../images/plugins/paperboy/device-status.png) | ![reading](../images/plugins/paperboy/reading.png) |

| `text` | `clock` | `logo` |
|---|---|---|
| ![text](../images/plugins/paperboy/text.png) | ![clock](../images/plugins/paperboy/clock.png) | ![logo](../images/plugins/paperboy/logo.png) |

The `hinweise` text page on a 20 × 4 display:

```text
Hinweise            
Datum 21.11.2026    
          Zeit 00:19
Jetzt          00:19
```

## Values

A text page lays out values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)). The plugin declares:

| Value | Type | Content |
|---|---|---|
| `title` | text | the page title |
| `time` | timestamp | the current moment |
| `date` | timestamp | midnight of the current day, so Paperboy writes the date |
| `now` | timestamp | the current moment, for a layout test |
| `long` | text | a line wider than a 20-column display, for `overflow: scroll` |
| `block` | text | four lines, one with a very long word, for `overflow: wrap` |
| `temperature` | number, °C, one decimal | the room temperature the device measures |
| `humidity` | number, %, no decimal | the room humidity the device measures |

```yaml
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
  - { at: [0, 1], span: [20, 1], value: paperboy/date, label: Datum }
  - { at: [0, 2], span: [20, 1], value: paperboy/time, label: Zeit, align: right }
  - { at: [0, 3], span: [20, 1], value: paperboy/temperature, label: Raum }
```

The readings come from the device that renders the page, so two displays of the same text page show their own rooms. A device without a sensor has no value, and the cell shows its notice ([ADR 0134](../adr/0134-readings-from-the-device.md), [0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)).

## Status bar

Every image display type has a status bar outside the grid
([ADR 0167](../adr/0167-a-header-band-outside-the-page-grid.md),
[0168](../adr/0168-a-header-band-per-display-type.md),
[0195](../adr/0195-a-status-bar-above-or-below-the-grid.md)). The line is
fixed chrome, not a list of widgets:

```yaml
status_bar:
  height: 24             # base pixels at 100 %, scaled by text_scale
  page_indicator: true   # default true
  temperature: true
  humidity: true
  clock: time            # time, date, datetime or none
  battery: true
```

The bar and its parts follow the display type's `text_scale`: 24 base pixels
are 24 px at 100 % ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

The title and its page indicator sit on the left. The right group is
right-aligned and holds the room temperature, the humidity, the clock and the
battery, in that order from left to right. A pipe separates the temperature,
the humidity and the clock. The page indicator follows the title after one
space. All text uses one size; only the
title is bold. The battery shows the Shopicons icon without a percentage:
one of five levels, the charge icon while charging, and no icon without a
reading ([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)).
The grid
starts at `cells` row 0 outside the bar. A device puts the bar above or below
the grid with `status_bar: header` or `status_bar: footer`. A page hides the
bar with `status_bar: false`; a text display type has no status bar. The old
`header` and `status_line` keys stay readable. The bar is one internal widget;
a page does not place it. Paperboy injects `message` and `message_kind` to
replace the chrome: inline after the title when it fits, else the whole bar
([ADR 0196](../adr/0196-the-status-bar-carries-the-messages.md)). The
`battery_warn` argument stays for compatibility; it no longer changes the
icon, because the message carries the warning
([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)).

| Stale widget | Low battery |
|---|---|
| ![Stale message in the status bar](../images/status-bar/stale.png) | ![Low battery message in the status bar](../images/status-bar/battery.png) |

A narrow bar turns the whole bar into the message:

![Low battery in a narrow status bar](../images/status-bar/battery-narrow.png)

Regenerate the images with `./scripts/status-bar-shots.sh`.

## Widgets

- `battery`: the battery of one device as an icon with a label. Args: `device` (id; default the device that shows the page), `label` (`auto`, `percent`, `volts` or `none`, default `auto`: the percentage, otherwise the voltage) and `align` (`left`, `center` or `right`, default `center`). Spans: `1x1`, `2x1` and `3x1` put the value beside the icon, `2x2` puts it below the icon ([ADR 0121](../adr/0121-segmented-battery-gauge.md)). The icon follows the status bar: the Shopicons battery, turned 90 degrees, with five levels and the charge icon while the device charges below 100 %. A missing reading draws no icon and keeps the value `-`. The level does not change the icon; the status bar message carries the warning. The value shrinks to keep the icon, and it wins when the cell is too narrow for both ([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)).
- `device-status`: one row per device with battery, estimated runtime and the time since the last contact. Args: `devices` (ids; default the device that shows the page), `battery`, `runtime` and `seen` (each `bool`, default `true`). A device that is overdue carries `!`; a device that never contacted Paperboy or has no device file carries `?`. The stalest device comes first.
- `reading`: one measured value of a device, for example the room temperature. Args: `name` (`temperature` or `humidity`, default `temperature`; the keys of the reading catalog), `device` (id; default the device that shows the page), `label` (default `false`: the catalog title above the value, e.g. „Temperatur“), `unit` (default `true`), `age` (default `true`: the time since the measurement in the caption once it is older than an hour) and `align` (`left`, `center` or `right`, default `center`). Spans: `1x1`, `2x1`, `3x1` and `3x2`; a short cell drops the label before the value. The number and the label follow the page language, so a German page writes „21,5 °C“. A device without the reading shows „keine Messung“ in its cell ([ADR 0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)).
- `text`: fixed text. Args: `text` (with `\n` for line breaks; a real line break works too, and one trailing line break adds no empty line), `align` (`left`, `center` or `right`, default `center`), `size`, `bold`.
- `banner`: a full-cell banner with an optional large `emoji`, a required `title` and an optional `subtitle`. Each text takes `\n` for line breaks. The title uses the `Hero` role and the subtitle the `Title` role of the display scale. Both shrink when the cell is too narrow or short. The emoji is cleaned like every text and fits its ink to the room above the text. An unsupported emoji disappears. `invert` (`bool`, default `false`) draws white ink on a black cell ([ADR 0227](../adr/0227-a-banner-widget-for-large-emoji.md)). Image displays only.
- `clock`: the current time. Args: `format` (`time`, `date`, `datetime` or `auto`, default `time`) and `align` (`left`, `center` or `right`, default `center`). `auto` takes the longest date form that fits and adds the time; it fits the status bar.
- `logo`: the Paperboy mark — the page of four by three cells with one cell drawn and the top-right corner turned down ([docs/logo](../logo/README.md)) — centered in the cell and as large as the cell allows. Arg `wordmark` (default `false`) adds the wordmark in Go Mono Bold, so the cell shows the lockup. Image displays only.

```yaml
- { at: [0, 0], span: [6, 8], widget: paperboy/banner, args: { emoji: "🎂", title: "Happy Birthday", subtitle: "Anna" } }
- { at: [0, 0], span: [4, 3], widget: paperboy/logo, args: { wordmark: true } }
- { at: [0, 1], span: [6, 2], widget: paperboy/device-status }
- { at: [0, 3], span: [6, 2], widget: paperboy/device-status, args: { devices: [wohnzimmer, flur] } }
- { at: [0, 5], span: [2, 2], widget: paperboy/battery }
- { at: [2, 5], span: [2, 1], widget: paperboy/reading, args: { label: true } }
- { at: [4, 5], span: [2, 1], widget: paperboy/reading, args: { name: humidity } }
```

Arguments with a fixed set of values reject anything else ([ADR 0055](../adr/0055-allowed-arg-values-and-gallery-form.md)); the Playground offers them as choices. The page editor offers the configured device ids for `battery.device`, `device-status.devices` and `reading.device`, and names the empty choice *current* ([ADR 0123](../adr/0123-a-sample-device-in-previews.md)).

The battery, `device-status`, `reading` and the status bar read `server_status` from the request (ADR 0115, 0167). Only the built-in plugin gets this object; Paperboy keeps no key, MAC or address in it. The page that shows its own device is rendered once per device, so two displays of the same type keep their own status. A preview without a device shows the sample device `preview` with fixed values, 78 %, 4.05 V, not charging, a runtime of about 12 days, 21.5 °C and 45 % ([ADR 0123](../adr/0123-a-sample-device-in-previews.md)).

A text page shows these values, not widgets ([ADR 0118](../adr/0118-text-boxes-and-overflow.md)). A box that scrolls takes its content from a value and moves it with the display type's `scroll.step`; a box that wraps or strips cuts it instead.
