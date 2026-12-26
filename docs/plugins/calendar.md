# calendar plugin

Calendars from CalDAV and iCalendar, plus contact birthdays from CardDAV ([ADR 0048](../adr/0048-calendar-provider-and-agenda.md)). The plugin reads the sources in the background and reports changes.

## Screenshots

The example pages `kalender`, `woche` and `geburtstage`:

![The calendar page](../images/plugins/calendar/page-kalender.png)

![The week page](../images/plugins/calendar/page-woche.png)

![The birthday page](../images/plugins/calendar/page-geburtstage.png)

| `agenda` | `month` | `week` | `birthdays` |
|---|---|---|---|
| ![agenda](../images/plugins/calendar/agenda.png) | ![month](../images/plugins/calendar/month.png) | ![week](../images/plugins/calendar/week.png) | ![birthdays](../images/plugins/calendar/birthdays.png) |

The `geburtstage` text page on a 20 × 4 display:

```text
Geburtstage         
Di ganztägig Anna Be
Mo ganztägig Ben Web
Di ganztägig Clara S
```

## Configuration

| Key | Description |
|---|---|
| `caldav`, `user`, `password` | CalDAV access; set the password with `${VAR}` |
| `carddav` | CardDAV server for contact birthdays, e.g. `https://contacts.icloud.com`; uses the same `user` and `password` |
| `calendars` | CalDAV calendar names; default all. An unknown name fails and lists the available ones |
| `birthday_calendars` | Calendars whose yearly events are birthdays; see below. An unknown name fails like `calendars` |
| `ics` | Links; `webcal://` works. An entry is a URL or `{name, url}` |
| `ics_files` | Local iCalendar files. An entry is a path or `{name, file}` |
| `holidays` | Computed German public holidays: `DE` or `DE-<state>` (ISO 3166-2), one code or a list; see below |
| `days` | Default 14 |
| `max_events` | Maximum number of events |
| `refresh` | Default `15m` |
| `stale_after` | Maximum age of loaded data after a failed refresh before the plugin answers an error, default `3 × refresh` |

**Demand:** Paperboy names the next moment a display needs the calendars and the plugin reads then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no display shows costs no request.

After a failed refresh the plugin answers an error once its data is older than `stale_after`. Paperboy marks its widgets stale then.

Each widget reports a `next_change` hint from its own arguments ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). `agenda` and `birthdays` name the next event start, event end, or local midnight in their range. `month` adds the end of an event that ends before midnight. `week` names local midnight, because it marks no ended events. An unknown calendar gives no hint. CalDAV changes remain under the plan ceiling.

A link or file takes its name from `X-WR-CALNAME`, or else the host or path. The `name` of a `{name, url}` or `{name, file}` entry replaces that name. The calendar list and the `calendars` filter then select a feed without the property. A duplicate name is an error.

```yaml
      ics:
        - https://example.org/calendar.ics
        - {name: Feiertage, url: "https://example.org/feiertage-by.ics"}
```

`holidays` adds a computed calendar `Feiertage` (German) or `Holidays` (English) with all-day events. No request is needed. A single `DE-<state>` code shows nationwide and state holidays. A list combines the holidays of its states, and each state-specific title then names its states, such as `Heilige Drei Könige (BY)`. `DE` shows nationwide holidays only.

Heiligabend and Silvester appear although they are not statutory holidays. Mariä Himmelfahrt applies to all of Bavaria in the computation, and Fronleichnam omits the Saxon and Thuringian municipalities. The Augsburg Peace Festival and school holidays stay out; use an ICS feed for them.

```yaml
      holidays: DE-BY
      # or a list: [DE-BY, DE-BE]
```

`calendars` filters at load time and applies to every display. Each widget can narrow the loaded set further with its own `calendars` argument; an empty list shows all loaded calendars. The editors offer the loaded names as check boxes, and an unknown name is an error that lists the available calendars. Before the first successful load the configured names are offered instead; if those are empty too, the editors keep a comma-separated text field.

For iCloud, create an app-specific password at [account.apple.com](https://account.apple.com) and use your Apple ID as `user`. Nextcloud works with an address like `https://cloud.example.org/remote.php/dav`. The plugin follows redirects. It sends the app password only to CalDAV and CardDAV on the same host and to iCloud hosts; a redirect to another host drops it ([ADR 0141](../adr/0141-keep-caldav-credentials-on-their-hosts.md)). iCalendar links never receive the credentials.

The plugin expands recurring events itself. If an event uses a rule it does not support (hourly, `BYWEEKNO`, `BYYEARDAY`), it skips that event and logs a warning once per change.

## Birthdays

There are two sources, and both may be active at the same time.

**CardDAV contacts (iCloud).** iCloud's *Geburtstage* / *Birthdays* view is not a CalDAV calendar; it is generated from the contacts. Set `carddav` to the contacts server and the plugin reads the `BDAY` property of every vCard. The birthdays appear under `Kontakte` (German) or `Contacts` in the calendar list and the widget filter, with the age when the card carries a year:

```yaml
plugins:
  calendar:
    config:
      caldav: https://caldav.icloud.com
      carddav: https://contacts.icloud.com
      user: me@icloud.com
      password: ${PAPERBOY_CALDAV_PASSWORD}
      calendars: [Privat]
```

`BDAY` may be `19850412`, `1985-04-12` or a date-time; the time is ignored. A birthday without a year (`--04-12`, or Apple's `BDAY;X-APPLE-OMIT-YEAR=1604:1604-04-12`) still appears, but without an age. iCloud returns contacts in more than one addressbook ("All Contacts" and its groups); the plugin deduplicates them by `UID`. A malformed `BDAY` logs a warning that names the contact; a contact without a birthday is skipped silently.

**Published birthday calendar (Nextcloud and others).** Some servers publish a read-only calendar built from the contacts: a yearly all-day event per contact that starts on the date of birth (e.g. `DTSTART;VALUE=DATE:19850412` with `RRULE:FREQ=YEARLY`). Add that calendar to `calendars` and name it in `birthday_calendars`:

```yaml
      calendars: [Privat, Geburtstage]
      birthday_calendars: [Geburtstage]
```

The year counts from the first occurrence of the series, so it also works when the calendar only hands out the current year's instance. A missing or implausible year (before 1900, the day of birth itself, more than 130 years) leaves the title alone.

A birthday on 29 February falls on 28 February in a common year, so it does not vanish three years out of four; in a leap year it stays on the 29th.

## Widgets

- `agenda`: day headings, all-day events first, events running into the range from earlier days count, ended events disappear unless `past_today` is set, a timed event that runs now is bold, „+N weitere“ when there are more upcoming events than fit – behind the last event when it fits next to it, otherwise on a line of its own. A heading only takes a line when another one is left for the events it introduces, and a cell with events never claims that there are none. The list uses the shared list row ([ADR 0214](../adr/0214-one-shared-list-row.md)). All rows use the display type's row size ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). A narrow cell truncates a title. The day heading uses `Detail`, capped at the row role, bold; the „+N“ count and the past note use `Tiny`. A short block keeps its natural pitch and centers. The time and the title stay: the location and the age drop before the title is shortened. Args: `headings`, `more` (default true; `false` drops the count and gives its line to the agenda), `location` (multi-line locations such as Apple's name, street and city are joined with commas); `days` limits the range to today plus the following days, 1 to the configured `days` (values outside are clamped), e.g. `days: 2` for today and tomorrow; `empty` (default true when `days` is set) keeps days without events with „Keine Termine“/"No events"; `past_today` (default false) keeps the events of today that have ended in gray, or strikes them through on one-bit panels. A cell with room for both keeps them and cuts the list at the end. They give way only when the cell would otherwise show no upcoming event; the day heading then names them („Heute · +3 vergangene“/"Today · +3 past"), and „+N weitere“ counts only upcoming events. Without day headings the note is omitted; `age` appends the age of birthdays from `birthday_calendars` and the CardDAV contacts („Anna wird 34“/"Anna turns 34"); `calendars` narrows the events to the named calendars. On image displays, an all-day birthday shows 🎂 and an all-day holiday shows 📅 in the time column instead of „ganztägig“/"all day“. A weekday without day headings stays before the icon. Computed holidays and calendars named „Feiertage“ or „Holidays“ count as holidays. Text pages keep the short marker.
- `birthdays`: only the next birthdays from `birthday_calendars` and the CardDAV contacts, with the age while it fits. One line per birthday with the day heading; the image lead column shows 🎂. A narrow cell drops the age before it shortens the title. All rows use the display type's row size ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). Args: `headings`, `more` (default true, `false` drops the „+N weitere“ count); `days` limits the range to today plus the following days, 1 to the loaded window – the configured `days`, but at least the 42 days the month grid needs – and defaults to that window; `calendars` narrows the birthday sources further. A cell without a birthday in range says „Keine Geburtstage“/"No birthdays". Without either source it stays empty.
- `month`: month grid with titles or a row of blocks. A cell with room for one title line shows that title instead of the `+N` count. `titles: false` shows up to four blocks per day side by side, one per event; their number shows the count. Without room for titles a day gets the same blocks. Blocks of events that have ended are gray; two-level displays hatch them instead. Args: `titles` (default true); `more` (default true, `false` drops the `+N` count and fills the cells with titles); `calendars`.
- `week`: one column per day. Args: `days` 1-14 (default 7, e.g. 5 for a work week), `start` (`week` or `today`, default `week`), `more` (default true, `false` drops the „+N weitere“ count) and `calendars`; the week starts on Monday for German and on Sunday otherwise. Headings show the weekday and date, today inverted. All-day and multi-day events appear as bars across their days, timed events with their start time and an ellipsized title, and „+N weitere“ marks events that did not fit. A column with room for one event shows that event instead of only the count.

All widgets are for image displays.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)):

| Value | Type | Meaning |
|---|---|---|
| `agenda` | text | one line per record: day headings, times and titles, for all loaded calendars |
| `birthdays` | text | one line per birthday with its age, like the `birthdays` widget |
| `week` | text | one line per day of the next seven days |
| `next` | text | title of the first event that has not ended |
| `next-at` | timestamp | its start |

The values take the arguments of the widget they replace ([ADR 0120](../adr/0120-arguments-for-values.md)): `days`, `headings`, `start`, `age`, `location`, `empty`, `more` and `calendars`. Without them they take the widget defaults: every calendar, day headings, the configured number of days. They carry every record; the page's box decides how much of it fits. `past_today` and the bold mark are for image displays only. A text page cannot strike a line or draw bold. The `agenda` value therefore leaves the events of today that have ended out, and it shows a running event like an upcoming one.
