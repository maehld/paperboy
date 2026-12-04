# timetable plugin

Shows the school timetable of one or more children from static configuration
([ADR 0199](../adr/0199-a-timetable-from-static-configuration.md)). A timetable
is a repeating weekly pattern, so the subjects live in the plugin's config, not
in a calendar. The plugin needs no network and no credentials.

## Screenshots

The example pages `stundenplan` and `stundenplan-tag`:

![The week grid](../images/plugins/timetable/page-stundenplan.png)

![Two day lists](../images/plugins/timetable/page-stundenplan-tag.png)

| `day` | `week` |
|---|---|
| ![day](../images/plugins/timetable/day.png) | ![week](../images/plugins/timetable/week.png) |

The `stundenplan` text page on a 20 × 4 display:

```text
Stundenplan         
08:00 Englisch      
08:45 Biologie      
09:45 Chemie        
```

## Configuration

| Key | Description |
|---|---|
| `children` | Required: one entry per child, keyed by the name the widgets use |
| `children.<name>.periods` | Required: start times of the periods as `HH:MM`, ascending |
| `children.<name>.duration` | Length of one period, default `45m`, 20m to 3h; it decides which periods count as one block and the scale of the break bars |
| `children.<name>.week` | Required: `mon` to `sun`, each a list of subjects |

```yaml
plugins:
  timetable:
    config:
      children:
        anna:
          periods: ["08:00", "08:45", "09:45", "10:30", "11:30", "12:15"]
          week:
            mon: [Mathe, Mathe, Deutsch, Englisch, Sport, Kunst]
            tue: [Bio, Chemie, Mathe, Mathe, Erdkunde, Musik]
            wed: [Deutsch, Deutsch, Englisch, Geschichte, Physik, ""]
            thu: [Mathe, Informatik, Informatik, Kunst, Sport, ""]
            fri: [Englisch, Biologie, Chemie, Religion, "-", ""]
        ben:
          periods: ["08:00", "08:50", "09:55", "10:45", "11:45"]
          duration: 50m
          week:
            mon: [Sachunterricht, Sachunterricht, Deutsch, Mathe, Sport]
            tue: [Mathe, Deutsch, Englisch, Kunst, Musik]
            wed: [Deutsch, Mathe, Sachunterricht, Sport, ""]
            thu: [Englisch, Mathe, Deutsch, Sachunterricht, Religion]
            fri: [Mathe, Englisch, Kunst, Musik, "-"]
```

A slot is a subject name. An empty slot, `-`, `–` or `—` is a free period. A
list may be shorter than `periods`; the missing entries are free. A list that is
longer than `periods` is an error. The parser rejects an unknown key, an unknown
day and an unsorted time with a hint.

`duration` decides which period is current, whether two periods form one
block and the height of a break bar. The periods do not need to be contiguous.
The last period also lasts `duration`.

## Widget `day`

One heading per day, then one line per period with the start time and the
subject. A day without a subject shows „Kein Unterricht“/"No school"; Saturday
and Sunday show „Wochenende“/"Weekend". Adjacent periods with the same subject
share one line with the period count (`2× Mathe`). A break between two lessons
is a gray bar; a longer break draws a taller bar. The line of the current
lesson is bold.

| Arg | Description |
|---|---|
| `child` | Required: the configured child |
| `days` | Days from today, 1 to 3, default 1 |

```yaml
cells:
  - { at: [0, 0], span: [3, 8], widget: timetable/day, args: { child: anna, days: 2 } }
```

## Widget `week`

The grid starts on Monday. The heading shows the weekday and the date; the
heading of today is inverted. Adjacent periods with the same subject and no
break share one cell that spans the rows. The cell of the current lesson is
bold and carries a bar on its left. A day without a lesson shows `–`.

The gutter shows the start time by default. `times: range` adds the end time of
each lesson. With ranges the gaps are readable, so `breaks: false` removes the
gray break bars and `end: false` removes the footer. The example page uses this
form. Without the range the gutter stays narrow; the bars show the breaks and
the footer the end of school.

| Arg | Description |
|---|---|
| `child` | Required: the configured child |
| `days` | Day columns from Monday, 1 to 7, default 5 |
| `times` | `start` (default) or `range`: the gutter shows the start time, or start and end |
| `breaks` | Gray bars between periods, default true; `false` removes them |
| `end` | Footer with the end of the last lesson per day, default true |

```yaml
cells:
  - { at: [0, 0], span: [6, 8], widget: timetable/week,
      args: { child: anna, days: 5, times: range, breaks: false, end: false } }
```

Both widgets use physical sizes from the page and the request's language. A
cell that cannot hold the timetable answers `ErrTooSmall`.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md),
[0120](../adr/0120-arguments-for-values.md)):

| Value | Type | Meaning |
|---|---|---|
| `today` | text | one line per run with the start time and the subject; a double period shows `2× Mathe` |
| `tomorrow` | text | the same for the next day |

Both take `child` as the value argument:

```yaml
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
  - { at: [0, 1], span: [20, 3], value: timetable/today, args: { child: anna }, overflow: scroll }
```

A day without a subject answers „Kein Unterricht“/"No school" or
„Wochenende“/"Weekend". The page's box decides how many lines it shows.
