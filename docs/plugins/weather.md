# weather plugin

Weather from [Open-Meteo](https://open-meteo.com/), no API key needed.

## Screenshots

The example page `wetter` shows the current weather, the next five days and
today's temperature curve:

![The weather page](../images/plugins/weather/page-wetter.png)

The example page `himmel` shows the sun, the moon and today's temperature
curve:

![The sky page](../images/plugins/weather/page-himmel.png)

The example page `werte-kurz` shows weather and evcc values as tiles:

![The values page](../images/plugins/weather/page-werte-kurz.png)

| `current` | `days` | `hours` | `sun` | `moon` | `values` |
|---|---|---|---|---|---|
| ![current](../images/plugins/weather/current.png) | ![days](../images/plugins/weather/days.png) | ![hours](../images/plugins/weather/hours.png) | ![sun](../images/plugins/weather/sun.png) | ![moon](../images/plugins/weather/moon.png) | ![values](../images/plugins/weather/values.png) |

## Configuration

| Key | Description |
|---|---|
| `lat`, `lon` | Required |
| `refresh` | Default `15m` |
| `base` | Another Open-Meteo address |

**Demand:** Paperboy names the next moment a display needs the forecast and the plugin reads then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no display shows costs no request.

## Widgets

All widgets are for image displays.

- `current`: pictogram, temperature, condition, apparent temperature, wind force, today's range and the next precipitation of the day, e.g. `Rain from 14:00, about 2 h`, `Rain until 15:00` or `No rain today`. The details are ranks: the first line carries the apparent temperature and the wind, the second the range. The hero drops the range first; it shrinks the type to keep the first line instead of shortening the text. The condition and the next precipitation stay on a short cell; the hero shrinks below its usual floor to keep both, and the next precipitation stays the emphasized note ([ADR 0204](../adr/0204-the-hero-and-the-chart-yield-optional-chrome.md)).
- `days`: pictogram and range per day. Args: `days: 1..5`.
- `hours`: today's temperature as a line with the precipitation probability as bars. The fill names the type: rain shaded, snow hatched, a mixed hour solid. The heading names the fill patterns, the dashed line marks now. The chart keeps its title and value axis apart at every text scale. Args: `mark` (`none`, `min`, `max`, `both`) labels the lowest and the highest temperature; default `none`. `legend: false` drops the three fill entries, so a short cell keeps the room for the plot.
- `sun`: a half-ellipse arc from sunrise to sunset, the two glyphs and local times at its ends, and the day length above it. A dot marks now. Outside daylight the heading reads `Night`, `Polar night` or `Midnight sun`. The sun answers `ErrTooSmall` for an empty padded cell or when the arc has no drawable span or rise. In a short cell the times and the day length are capped at 0.18 of the cell height and floored at `render.MinSize`.
- `moon`: one of 28 phase glyphs beside the localised phase name and the illuminated share. The phase counts the synodic month from the new moon of 6 January 2000, 18:14 UTC.
- `values`: the selected values as tiles in a wide cell and as a list in a narrow or tall cell. More than eight values draw a list. Args: `title` names the heading; an empty title draws none. `values` is the ordered list of value keys; without it the widget shows temperature, condition, humidity and chance of rain. The order is the priority, so the last values drop first when the cell is too small. `forecast` and `condition-key` are not widget keys. Example: `{title: Wetter, values: [temperature, condition, humidity, precipitation-probability]}`.

An event is a contiguous run of hours with at least 0.1 mm. Open-Meteo gives precipitation as water equivalent, so snow counts too. An hour with rain and snow is mixed. The plugin decides about the event at render time, so an old forecast still says when a running event ends.

The pictograms are glyphs of [Weather Icons](https://erikflowers.github.io/weather-icons/),
embedded as `icons/weathericons.ttf`. The font is under
[SIL OFL 1.1](https://openfontlicense.org) (see
`plugins/cmd/weather/icons/OFL.txt`), the code under MIT. Each glyph is drawn
once and reduced to a mask, so one font works on 1-bit and 4-gray panels.

| WMO code | Pictogram, day | Pictogram, night |
|---|---|---|
| 0, 1 | `day-sunny` | `night-clear` |
| 2 | `day-cloudy` | `night-alt-partly-cloudy` |
| 3 | `cloudy` | `cloudy` |
| 45, 48 | `fog` | `fog` |
| 51, 53, 55 | `sprinkle` | `sprinkle` |
| 56, 57, 66, 67 | `sleet` | `sleet` |
| 61, 63, 65, 80, 81, 82 | `rain` | `rain` |
| 71, 73, 75, 77, 85, 86 | `snow` | `snow` |
| 95, 96, 99 | `thunderstorm` | `thunderstorm` |
| anything else | `cloudy` | `cloudy` |

Day and night apply only to the codes 0, 1 and 2. The `days` widget always
uses the day glyph.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). `forecast` reads the argument `days`, 1 to 5 (default 5):

| Value | Type | Unit | Precision | Meaning |
|---|---|---|---|---|
| `temperature` | number | °C | 1 | now |
| `apparent` | number | °C | 1 | feels like |
| `humidity` | number | % | 0 | relative humidity |
| `precipitation` | number | mm | 1 | now |
| `precipitation-probability` | number | % | 0 | now |
| `precipitation-today` | number | mm | 1 | today's sum |
| `precipitation-next` | text | | | the next event as in `current` |
| `wind` | number | km/h | 1 | now |
| `beaufort` | number | Bft | 0 | wind force |
| `condition` | text | | | condition in the global language |
| `condition-key` | enum | | | stable key for a plan condition, e.g. `clear`, `overcast` or `rain` |
| `min-today` | number | °C | 1 | lowest today |
| `max-today` | number | °C | 1 | highest today |
| `sunrise` | timestamp | | | today |
| `sunset` | timestamp | | | today |
| `daylight` | text | | | today's daylight, e.g. `10 h 30 min` |
| `moon-phase` | text | | | phase name in the global language |
| `moon-illumination` | number | % | 0 | illuminated share |
| `updated` | timestamp | | | time of the forecast |
| `forecast` | text | | | one line per day: label, condition and range |

`paperboy` formats the numbers and the timestamps; the plugin never pads or
aligns them.

A plan can show a page while `weather/condition-key` is one of `rain`, `snow`
or another stable key ([ADR 0127](../adr/0127-plan-conditions-are-values.md)).
The text value `condition` keeps the localized condition of a text page.
