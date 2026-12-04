# 0199: A timetable from static configuration

- Status: Accepted, implemented; the `day` widget is superseded by [ADR 0200](0200-the-timetable-has-only-a-week-grid.md)
- Date: 2026-12-04
- Builds on: [ADR 0049](0049-plugin-widgets.md), [ADR 0111](0111-text-pages-from-plugin-values.md), [ADR 0120](0120-arguments-for-values.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)
- Answers: issue #569

## Context

A family wants the school timetable of each child on a display. The calendar
plugin already shows a week from CalDAV, so the timetable could be a calendar in
iCloud. That path needs no code. It also has costs:

- A timetable is a repeating pattern, not a list of appointments. One weekly
  entry per subject becomes many recurring events.
- Holidays, cancellations and substitutions become exceptions in the calendar.
  The exceptions are hard to review and easy to forget.
- iCloud needs an app-specific password, a network and a running service.

The alternative is a table in the plugin configuration. The operator edits one
file, the config editor keeps its history, and the display works offline. A
timetable has no rooms, teachers or exceptions in this first version.

## Decision

1. **A separate plugin `timetable` with static configuration.** One config file
   holds every child. A child has the start times of its lessons, an optional
   lesson length and a week from Monday to Sunday. The subjects are strings. A
   missing `child` selects the first child in name order.
2. **The config is strict.** An unknown key, an unknown day and a time that is
   not `HH:MM` are errors with a hint. The parser also rejects an unsorted
   time, an overlapping lesson and a day with more subjects than lessons. An
   empty subject, `-`, `–` or `—` is a free lesson. A list may be shorter than
   `periods`.
3. **Two widgets.** `day` lists today and up to two following days with the
   time and the subject. `week` draws the selected days as a grid with the
   lesson times in the left gutter. `start` selects a weekday or `today` as the
   first column; `days` continues into the next week. The heading of today is
   inverted. The gutter shows the start time by default; `times: range` adds the
   end time, and `breaks: false` and `end: false` drop the break bars and the
   footer. The example page uses this form.
4. **Adjacent lessons with the same subject merge when no break separates
   them.** The week grid spans one cell over the rows and shows only the
   subject. The day list and the values show the start time and the number of
   lessons; a double lesson reads `2× Mathe`. A break is a gray bar in both
   widgets by default, and its height follows the length of the break. A
   subject may contain `\n` for a new line in the week grid; the day list and
   the values flatten it. A free lesson ends a run.
5. **The current lesson is bold.** In the week grid it also carries a bar on
   its left. A lesson lasts `duration` (default 45 minutes). The last lesson
   uses the same length. A free lesson has no current lesson.

6. **Values for text pages.** `today` and `tomorrow` answer one line per lesson;
   adjacent equal lessons share a line with the count. The child is the value
   argument.
7. **The cache ends at a lesson boundary or at local midnight.** The current
   lesson and the day headings then change without a fixed refresh interval.

The first version has no A/B weeks, no substitutions, no holidays and no
rooms or teachers. A later version can add them to the same config.

## Consequences

- The timetable needs no credentials and no network. A failing upstream cannot
  hide it.
- The operator edits a table, not a series of events. A change costs one line.
- A holiday still shows the normal week. The operator removes the page from the
  plan, or deletes the subjects for that range when the plugin learns ranges.
- The plugin is static, so it has no schedule event and no state. Paperboy
  caches the widgets until the next lesson boundary.
- The example pages show one child as a week and two children as day lists.
