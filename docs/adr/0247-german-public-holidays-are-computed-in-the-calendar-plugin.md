# 0247: German public holidays are computed in the calendar plugin

- Status: Accepted, implemented
- Date: 2026-12-21
- Builds on: ADR 0048 (calendar provider and agenda), ADR 0111 (text pages from plugin values)
- Answers: issue #833

## Context

Public holidays are useful entries on a wall display. An iCalendar feed works,
but it adds an external URL that can move, fail or change its data. The
calendar plugin already computes the window it shows. Public holidays of the
German states follow fixed dates and the Easter date, so the plugin can
generate them without a request. Some holidays apply only in parts of a state,
and school holidays are not public holidays.

## Decision

1. **Option `holidays`.** The value is `DE` for nationwide holidays or one or
   more `DE-<state>` codes (ISO 3166-2). A string and a list are accepted. The
   plugin computes Easter with the Gregorian computus and derives the movable
   holidays from it. It adds the state holidays and their start years:
   Reformation Day in HB, HH, NI and SH from 2018; Women's Day in BE from 2019
   and MV from 2023; World Children's Day in TH from 2019; Liberation Day in
   BE on 8 May 2020 and 2025.
2. **A computed calendar.** The occurrences are all-day events in the loaded
   window with the calendar name `Feiertage` or `Holidays`. The existing
   widgets and the `calendars` filter read them like any other event. With one
   region, titles are plain. With more than one region, a state-specific
   holiday appends its states in parentheses, e.g. `Heilige Drei Könige (BY)`.
   Nationwide holidays and the two eves keep plain titles.
3. **Non-statutory and partial days.** Heiligabend and Silvester are included
   although they are not statutory holidays. Mariä Himmelfahrt applies to all
   of Bavaria in the state-level model, and Fronleichnam omits the Saxon and
   Thuringian municipalities. The Augsburg Peace Festival and school holidays
   stay out and need an ICS feed.

## Consequences

- The option needs no network, no account and no dependency, and it works for
  any year.
- The model cannot express municipal exceptions. An operator in Augsburg or a
  Catholic municipality of Saxony needs an ICS feed for those days.
- The holiday titles and the calendar name follow the plugin language like
  the other built-in texts.
