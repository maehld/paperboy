# 0200: The timetable has only a week grid

- Status: Accepted, implemented
- Date: 2026-12-04
- Builds on: [ADR 0049](0049-plugin-widgets.md), [ADR 0199](0199-a-timetable-from-static-configuration.md)
- Answers: issue #574

## Context

The timetable plugin shipped with a `day` list and a `week` grid
([ADR 0199](0199-a-timetable-from-static-configuration.md)). Issue #571 gave
the `week` grid the `start: today` option and the `days` argument. The grid now
shows today and tomorrow. The `day` list draws the same lessons in a second
layout. It owns its own drawing code, tests, a screenshot and example cells.

## Decision

1. **The timetable has one image widget: `week`.** Remove the `day` widget and
   its `days` argument.
2. **A day view is a week view.** `week` with `start: today` and `days: 2`
   shows today and tomorrow. Two children side by side are two `week` widgets.
3. **The values stay.** `today` and `tomorrow` keep the text view for character
   displays.
4. **The shared code stays.** The run, merge, break and current-lesson logic
   serves the `week` widget and the values.

## Consequences

- One widget and one layout need maintenance. A change to the grid cannot break
  a second list.
- An image display can no longer show a vertical list with a time column.
  The operator uses the grid with `start: today` instead.
- The example page `stundenplan-tag` shows two children with two `week`
  widgets.
- Decision 3 and the day-list parts of decision 4 of
  [ADR 0199](0199-a-timetable-from-static-configuration.md) are superseded.
