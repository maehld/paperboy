# 0201: The week grid shows free days

- Status: Accepted, implemented
- Date: 2026-12-04
- Builds on: [ADR 0199](0199-a-timetable-from-static-configuration.md), [ADR 0200](0200-the-timetable-has-only-a-week-grid.md)
- Answers: issue #576

## Context

The week grid takes one column per calendar day. A day without a lesson took a
column and only showed `–` in the footer. One option was to drop that column
and continue with the next day that has a lesson. The grid would jump from
Friday to Monday, and the weekend would disappear. Since
[ADR 0200](0200-the-timetable-has-only-a-week-grid.md) the week grid is the
only image widget, so it must show the calendar clearly.

## Decision

1. **Every selected calendar day keeps its column.** `start` names the first
   column and `days` counts calendar days.
2. **A day without a lesson shows „Frei“/"Free" across the whole body.** The
   plugin whites out the period lines and the break bars in that column, then
   centers the word. The heading and the footer stay.
3. **The footer shows `–` for a free day.** The word in the body carries the
   message; the footer keeps the end-of-school column.
4. **A range without any lesson keeps the empty message.** The grid shows
   „Kein Unterricht“/"No school" when no selected day has a lesson.

## Consequences

- The date sequence stays visible. A Friday view shows Friday and Saturday
  instead of Friday and Monday.
- The weekend is visible on a page that spans it.
- A free day takes a column, so fewer days fit on a narrow display. The
  operator selects fewer `days` or a later `start`.
- Two children side by side show their own free days.
- The heading of today is inverted even when today is free.
