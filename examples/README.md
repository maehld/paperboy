# Example pages, plans and devices

The pages under `pages/` are split layouts of widgets from the shipped plugins
([ADR 0049](../docs/adr/0049-plugin-widgets.md), [ADR 0261](../docs/adr/0261-a-split-layout-for-image-pages.md)): `weather`, `calendar`, `evcc`, `departures`, `pokedex`, `xkcd`,
`myskoda`, `vicare`, `countdown`, `qr`, `rss`, `github`, `dexcom`, `prusalink`, `unifi`, `flight`, `armory`, `timetable` and the built-in `paperboy` plugin. Copy the
files you need into the `config/pages/` directory of your instance and adapt the
cells, weights and the arguments. A text page's value cells read the same
`args` as the widget, so a page picks its stop, loadpoint, calendar window or
date ([ADR 0120](../docs/adr/0120-arguments-for-values.md)).

- `uebersicht.yaml` - weather, energy flow from evcc, agenda and a three-day
  forecast. The display type adds the status bar with the page title and the
  date (ADR 0168). The Sticky page `uebersicht-sticky.yaml` gives the agenda
  a compact cell; the display type sets the row size of its list.
- `status.yaml` - the status of this device and of two devices from the device
  files, and two batteries as large gauges with the clock beside them. The
  display type adds the status bar with the page title, the room temperature,
  the battery of this device and the clock. Image displays only: a text page
  shows plugin values (ADR 0111).
- `kalender.yaml` - agenda next to a month grid.
- `woche.yaml` - the next seven days as calendar columns.
- `stundenplan.yaml` - the week of one child as a timetable grid;
  `stundenplan-tag.yaml` shows today and tomorrow for two children side by side,
  and `stundenplan-text.yaml` shows today's periods on 20×4.
- `wetter.yaml` - current weather, five days and today's temperature curve.
- `himmel.yaml` - the sun, the moon and today's temperature curve.
- `spritpreise.yaml` - the cheapest station, the nearest stations and the price
  history of the day from Tankerkönig; `spritpreise-text.yaml` shows two
  prices, the cheapest station, the time of the fetch and a list on 20×4.
- `flug.yaml` - live aircraft from adsb.fi: the nearest aircraft as a list and
  a radar view around the configured location; `flug-text.yaml` shows the
  nearest aircraft, altitude, distance and count on 20×4.
- `laden.yaml` - evcc: energy flow, the charging point and the forecast;
  `laden-text.yaml` shows PV, home and the first charging point from the
  evcc values on 20×4.
- `auto.yaml` - myskoda: the vehicle overview with image, values and charging
  plans; `auto-text.yaml` shows battery, charging and climate from the
  myskoda values on 20×4.
- `heizung.yaml` - vicare: the heating circuit, the hot water, the compressor
  and the heating curve; `heizung-text.yaml` shows outside, room, hot water,
  flow, the burner and the program on 20×4.
- `energie.yaml` - evcc energy flow with site values and the charging point.
- `energie-woche.yaml` - evcc: the energy flow and the balance of this week in
  kWh, with the page status bar naming the period.
- `ertrag.yaml` - evcc energy history: PV yield, battery discharge and the
  first loadpoint for today, yesterday, the week, the month and the year.
- `werte.yaml` - evcc values: today's energy, meter readings and charging
  statistics as lists, without a graph.
- `werte-kurz.yaml` - weather and evcc values as tiles: two wide cells of four
  values each, with a heading per source.
- `abfahrten.yaml` - real-time departures with the route detail and arrival;
  `abfahrten-text.yaml` lists the stop and the departures with clock times
  on 20×4.
- `glukose.yaml` - the glucose reading next to the day with the numbers of the
  day below; `glukose-text.yaml` puts the reading, the trend, the change,
  the age and the labelled state on 20×4.
- `glukose-profil.yaml` - the ambulatory glucose profile over 14 days beside
  the tight range, CV, GMI and the readings of the day. It needs several days
  of stored readings.
- `glukose-kinder.yaml` - a glucose page for a child: the dexcom smiley shows the
  state beside the reading, the numbers of the day follow.
- `nachrichten.yaml` - two RSS feeds: headlines with summaries and a mixed
  list of all sources.
- `github.yaml` - the state of one repository: counts and the newest commit,
  open issues and pull requests, workflow runs and commits; `github-text.yaml`
  shows the counts and the state on 20×4.
- `drucker.yaml` - a Prusa printer from PrusaLink: the progress as a ring, the
  temperatures and the state card; `drucker-text.yaml` shows the state, the
  file, the progress and the temperatures on 20×4.
- `netzwerk.yaml` - the home network from unifi: the clients and the devices as
  large values in 2x2, 3x2 and 6x1, with the most important fact below;
  `netzwerk-text.yaml` shows the state, the counts and the fact on 20×4.
- `unterwegs.yaml` - current weather and the next departures, for leaving the
  house.
- `pokemon.yaml` - a full-screen Pokédex card; it hides the display type's
  status bar.
- `comic.yaml` - a full-screen xkcd comic with title and alt text; it hides the
  display type's status bar.
- `magic.yaml` - the printed scan and the drawn panel of one Magic card side by
  side; it hides the display type's status bar.
- `wow.yaml` - a World of Warcraft character from Blizzard's profile API and
  Raider.IO: the render with level, class and item level, beside the Mythic+
  score and the raid progress; it hides the display type's status bar.
- `wow-ausruestung.yaml` - the same character's equipped items with slot,
  rarity, origin and item level, in two columns.
- `countdown.yaml` - countdowns to Christmas and New Year as tally marks and a
  ring. Two fixed dates use seven-segment digits, the last as a launch
  countdown with a time and a bar.
  `countdown-text.yaml` shows the countdown values with their dates on 20×4.
- `qr.yaml` - four QR codes: a guest Wi-Fi network, a URL, a contact and a
  short text, each with a caption.
- `geburtstage.yaml` - the next birthdays with the age next to a short agenda
  limited to the private calendar; `geburtstage-text.yaml` scrolls through
  the birthday lines of the next 30 days on 20×4.
- `geburtstag.yaml` - a full-screen birthday banner with the `paperboy/banner`
  widget: a large emoji, a title and a subtitle. It hides the status bar.
- `uebersicht-text.yaml` - boxes on a 20×4 character display with the
  built-in title and the values of weather, evcc and calendar
  ([ADR 0118](../docs/adr/0118-text-boxes-and-overflow.md)).
- `hinweise.yaml` - a text page with literal text and boxes of built-in values.

A page file `<page>.yaml` serves every display type of its kind, so
`uebersicht.yaml` works on 800×480 and on 400×300 panels alike: the plugins draw
every widget in the size of its cell. A page may add a variant for one display
type inside its `variants` map when the panel needs another arrangement. Text
pages have their own files and names, and the LCD uses its own plan
`standard-text`. A text page carries boxes of values or literal text, and every
box must fit the character grid of the display. A layout child with `size` or
`aspect` keeps a fixed length or shape; the filling cell takes the rest.

The image display types under `displays/` carry a status bar with the page
title, the room temperature, the battery and the clock (ADR 0168). A page
without it writes `status_bar: false`. The text display type has no status bar.

The example display types store no `text_scale`, so they use the default 100 %:
a 16 px base text and a 24 px status bar. The bar and the text follow the
scale ([ADR 0208](../docs/adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
The display editor suggests `ppi / 72` (174 % for 125 ppi) and shows the
resulting base text and bar height. Copy a type into `config/displays/` and set
its own scale there.

The plugin names in the pages are the file names under `config/plugins/`;
`server/cmd/paperboy/paperboy.example.yaml` declares all of them.

`plans/standard.yaml` pages through its pages and keeps the day fast and the
night quiet: the refresh is 30 minutes, with a 10-minute window from 07:00 to
22:00. Its `day` window also keeps `wetter` in the rotation only during that
time. Copy it into the `config/plans/` directory of your instance and point a device
at it with `plan: standard`. Its commented trigger shows a glucose page while
`dexcom/state` is low or urgent.

`plans/tour.yaml` rotates through every example page and so through all
shipped plugins: it shows the glucose page while `dexcom/state` is out of its
band, the network page while `unifi/state` is degraded, brings `unterwegs` to
the front on weekday mornings, refreshes every 10 minutes during the day and
every 30 minutes at night, and keeps three pages out of the rotation for a
trigger.

`displays/e1001.yaml`, `displays/sticky.yaml`, `displays/e1003.yaml` and
`displays/lcd2004.yaml` are four display types ([ADR 0071](../docs/adr/0071-display-types-in-files-of-their-own.md)): an 800 x 480 ePaper
panel, the Sticky's denser panel, the E1003's 1872 x 1404 16-level panel and a
20x4 text display. Copy them into the `config/displays/` directory of your instance;
the file name is what pages and devices use, and the editor at
`/ui/display-types` creates more.

`devices/wohnzimmer.yaml` and `devices/lcd.yaml` are two devices ([ADR 0070](../docs/adr/0070-devices-in-their-own-files.md)):
an ePaper display on the tour plan and a 20×4 text display on the standard-text plan.
Copy one into the `config/devices/` directory of your instance, set the MAC address and
the display type, or create the device in the editor at `/ui/devices`.

`plugins/demo.ics` is a small calendar for trying the calendar plugin without
an account: `config: { ics_files: [/path/to/demo.ics] }`.
