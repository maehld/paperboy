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
| `children.<name>.periods` | Required: start times of the lessons as `HH:MM`, ascending and without overlap |
| `children.<name>.duration` | Length of one lesson, default `45m`, 20m to 3h; it decides which lessons merge and the scale of the break bars |
| `children.<name>.week` | Required: at least one day from `mon` to `sun`, each a list of subjects |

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

A list entry is a subject. An empty entry, `-`, `–` or `—` is a free lesson. A
list may be shorter than `periods`; the missing entries are free. A list that is
longer than `periods` is an error. The parser rejects an unknown key, an unknown
day, an unsorted time and overlapping lessons with a hint.

A subject may contain `\n` where a new line starts in the week grid, for example
`mon: ["Sach-\nunterricht", Mathe]`. The day list and the values show a space
instead. The widgets use the first child in name order when `child` is omitted.

`duration` decides which lesson is current, whether two lessons merge and the
height of a break bar. Lessons do not need to be contiguous. The last lesson
also lasts `duration`.

## Refresh

Paperboy caches the widgets until the next lesson boundary or local midnight.
The current lesson and the day headings then change. The plugin is static: it
needs no schedule event and keeps no state.

## Widget `day`

One heading per day, then one line per lesson with the start time and the
subject. A day without a subject shows „Kein Unterricht“/"No school"; Saturday
and Sunday show „Wochenende“/"Weekend". Adjacent lessons with the same subject
share one line with the lesson count (`2× Mathe`). A break between two lessons
is a gray bar; a longer break draws a taller bar. The line of the current
lesson is bold.

| Arg | Description |
|---|---|
| `child` | The configured child; default the first child in name order |
| `days` | Days from today, 1 to 3 (clamped), default 1 |

```yaml
cells:
  - { at: [0, 0], span: [3, 8], widget: timetable/day, args: { child: anna, days: 2 } }
```

## Widget `week`

The grid starts on Monday by default. `start` selects another weekday of the
current week or `today`. `days` continues past Sunday into the next week. The
heading shows the weekday and the date; the heading of today is inverted.
Adjacent lessons with the same subject and no break share one cell that spans
the rows. The cell of the current lesson is bold and carries a bar on its left.

The gutter shows the start time by default. `times: range` adds the end time of
each lesson. With ranges the gaps are readable, so `breaks: false` removes the
gray break bars and `end: false` removes the footer. The example page uses this
form. Without the range the gutter stays narrow; the bars show the breaks and
the footer the end of school. The footer shows `–` for a day without a lesson.

| Arg | Description |
|---|---|
| `child` | The configured child; default the first child in name order |
| `days` | Day columns from 1 to 7 (clamped), default 5 |
| `start` | First column: `mon`..`sun` or `today`, default `mon`; `days` wraps into the next week |
| `times` | `start` (default) or `range`: the gutter shows the start time, or start and end |
| `breaks` | Gray bars between lessons, default true; `false` removes them |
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
| `today` | text | one line per lesson with the start time and the subject; a double lesson shows `2× Mathe` |
| `tomorrow` | text | the same for the next day |

Both take `child`; without it they use the first child in name order:

```yaml
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
  - { at: [0, 1], span: [20, 3], value: timetable/today, args: { child: anna }, overflow: scroll }
```

A day without a subject answers „Kein Unterricht“/"No school" or
„Wochenende“/"Weekend". The page's box decides how many lines it shows.
