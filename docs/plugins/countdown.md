# countdown plugin

Counts the days to a date and, with a reference date, shows how much of the
span has already passed. The dates and the label are widget arguments, so one
page may show several countdowns and the plugin has no configuration of its
own.

## Screenshots

The example page `countdown` shows two yearly dates as tally marks and a ring.
The lower row shows two fixed dates as seven-segment `digital` and `launch`
digits, with a progress bar:

![The countdown page](../images/plugins/countdown/page-countdown.png)

![The countdown widget](../images/plugins/countdown/countdown.png)

The `countdown` text page on a 20 × 4 display:

```text
Weihnachten 33 Tage 
     Ferien 231 Tage
Anteil 91 %         
Ziel 24.12.2026     
```

## Configuration

None. Declare the plugin with an empty section:

```yaml
plugins:
  countdown: {}
```

## Widget `countdown`

| Arg | Description |
|---|---|
| `date` | Required: the target as `YYYY-MM-DD`, `YYYY-MM-DDTHH:MM`, or `MM-DD` for a date that repeats every year |
| `label` | Text above the number, optional |
| `since` | Reference date for the progress bar or ring: `YYYY-MM-DD`, `YYYY-MM-DDTHH:MM` or `MM-DD` (the occurrence before `date`); without it the widget shows no bar and no ring |
| `style` | `text` (default), `marks` for tally marks, `ring` for the passed share as a circle, `digital` for seven-segment day or clock digits, or `launch` for a seven-segment console countdown with `T-`; `ring` needs `since` |

```yaml
layout:
  widget: countdown/countdown
  args: { label: Weihnachten, date: "12-24", since: "01-01", style: ring }
```

A `style: ring` without `since` is an error, because a ring has no fraction to
show. Countdown 1.2 used `marks: true`; 1.3 replaces it with `style: marks`. A
cell with the old key reports `unknown keys: marks`.

Days are calendar days in the configured `timezone`, not 24-hour spans, so a
DST change does not shift a count. On the target day the widget shows *heute* /
*today*. After a date that does not repeat, the text and marks styles show a
tick and *vorbei* / *passed*. The ring style shows *vorbei* / *passed* inside a
full ring. A target with a time of day counts hours and minutes once less than
a day is left (`6 Std 30 Min`).

`MM-DD` repeats every year: `12-24` is the next 24 December, today included.
A 29 February falls on 1 March in the other years, because the date is
normalized. `MM-DD` in `since` is the occurrence before `date`, so
`since: "01-01"` with a yearly target measures the current year.

## Layout

The label and the passed percentage share the first line, the main area fills
the middle, the bar and the target date follow. Sizes come from the page's base
text, so the widget scales with the cell. The main value starts at the hero
role and grows with the cell up to 42 % of the cell height (ADR 0210). The
label, bar and target date keep their role. The seven-segment digits and the
ring value follow the same cap. A cell too small for every row drops the
target date first, then the label, then the bar. A one-row cell puts the label
and the value side by side. The ring style has no inline layout. The target
date shows no year when `date` repeats every year.

With `style: marks` the middle holds one stroke per remaining day. Five days
form a group: four upright strokes and the fifth across them. A day removes
one stroke, so the mark count empties as the date approaches. The number
stays above 30 days, on the target day and in a cell too small for the
strokes. A target with less than a day left also keeps the number.

With `style: ring` the middle holds a circle for the passed share and the
remaining days inside it. The ring starts at the top and fills clockwise. The
label and percentage stay above, and the target date stays below when there is
room. The value and the unit keep a gap, so `25 Tage` never touches. The bar is
omitted, because the ring shows the same share. A ring needs a main area of at
least 3.5 × `Body` wide and high (56 px at a body of 16 px). A smaller cell
falls back to the number.

With `style: digital` the middle holds seven-segment digits.
It shows at least two day digits, such as `07` or `34`.
A date-only target shows `00` on the target day.
A target with a time counts `HH:MM` once less than 24 hours are left.
After the target, the widget falls back to the passed text.

With `style: launch` the digits look like a spaceship console.
The `T-` or `T+` prefix uses the same segments as the digits.
Both seven-segment styles draw with the embedded DSEG7 Classic Bold font
(SIL Open Font License 1.1).
A `T-` prefix precedes date-only day counts padded to four digits (`T-0034`).
A date-only target shows `T-0000` on the target day.
A target with a time counts `T-HH:MM` once less than 24 hours are left.
After the target, the count continues with `T+`.
It shows `T+HH:MM` for less than 24 hours.
Full 24-hour days after that use four digits (`T+0001`).
Date-only targets count calendar days after the target.
Both styles use whole minutes as the smallest unit.
The label, percentage, bar and target date stay around the digits.
Digits need a main area at least 1.25 × `Body` high (20 px at a body of 16 px).
A smaller cell falls back to the text value.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). They read the value arguments `date` (required) and, for `percent`, `since`. Without `date` the value fails, because a countdown has no target.

| Value | Type | Meaning |
|---|---|---|
| `value` | text | the main text: `34 Tage`, `6 Std 30 Min`, `heute` or `vorbei`, in the request's language |
| `target` | timestamp | the target date |
| `days` | number | calendar days to a date-only target, negative after it; 0 when the target is a time less than a day away |
| `percent` | number | the passed share of `since` to `date`, in percent; a dash without `since` |

The `value` text follows the widget's wording, so a page that wants the number alone uses `days`. The label is the cell's, not a value argument: `label: Weihnachten` in front of `countdown/value` writes the same line as the widget.

## Refresh

The plugin asks Paperboy to keep its results until the next local midnight,
when a day count changes. A target with a time of day that is less than a day
away requests a new result after 30 seconds. Then the minutes stay current.
A launch countdown keeps this 30-second refresh for 24 hours after its timed
target. After that, it refreshes at the next full 24-hour day boundary.
The digital and launch styles do not show seconds.
