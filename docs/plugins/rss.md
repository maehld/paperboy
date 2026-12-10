# rss plugin

RSS 2.0, RSS 1.0 (RDF) and Atom feeds as widgets. Every configured feed is fetched in the background, so the page never waits for a slow server. No API key, no account.

## Screenshots

The example page `nachrichten` with headlines and summaries of one feed,
followed by the newest entries of every feed:

![The news page](../images/plugins/rss/page-nachrichten.png)

| `feed` | `headline` |
|---|---|
| ![feed](../images/plugins/rss/feed.png) | ![headline](../images/plugins/rss/headline.png) |

## Configuration

| Key | Description |
|---|---|
| `feeds` | Required: a list of `{name, url}` entries. The name is what the widgets select; a plain URL uses its host as the name |
| `refresh` | How often every feed is fetched, default `15m`, at least `5m` |

**Demand:** Paperboy names the next moment a display needs the feeds and the plugin fetches then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no display shows costs no request.

```yaml
plugins:
  rss:
    command: [rss]
    config:
      refresh: 15m
      feeds:
        - { name: Tagesschau, url: "https://www.tagesschau.de/xml/rss2/" }
        - { name: heise, url: "https://www.heise.de/rss/heise-atom.xml" }
        - "https://netzpolitik.org/feed/"          # name: netzpolitik.org
```

Every feed is requested with a conditional GET (`ETag`, `If-Modified-Since`), a 20 s timeout and a 2 MB cap. A feed that fails keeps its last entries and does not affect the others; a feed that never loaded shows its error in the cell. One feed keeps at most 60 entries in memory.

Titles and summaries are plain text: HTML is stripped and entities decoded, and a summary is cut at 400 characters. Entries are sorted by date (newest first), and duplicates are dropped by GUID or link. Entries without a date keep the feed's order and come last.

## Widget `feed`

A list of one feed, or of all feeds mixed.

| Arg | Description |
|---|---|
| `feed` | A configured name, or `all` (default) for the newest entries of every feed |
| `limit` | Most entries, `0` (default) shows all that fit; it does not force a row count or a size; the former `items` is now `limit` |
| `summary` | One line of the entry's summary beneath its title |
| `header` | The feed's name above the list |
| `source` | The feed's name on every entry; on by default for `all` when more than one feed is configured, `source: false` hides it |
| `time` | `relative` (default), `clock` or `none` |

The list uses the shared list row ([ADR 0214](../adr/0214-one-shared-list-row.md)). All titles share the display type's row size ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). A title that does not fit ends with an ellipsis at that size. The age, the source and the summary use the `Tiny` role. The list fills the cell, so a taller cell shows more entries or the same entries with their summaries. The list draws no dividers between the entries; the bold title, the meta line and an optional summary separate them.

The widget is for image displays; the value `entries` gives a text page the same list.

## Widget `headline`

The newest entry of one feed, large: the feed's name and the age on top, the title over up to four lines, the summary beneath.

| Arg | Description |
|---|---|
| `feed` | A configured name, or `all` (default) for the newest entry of every feed |
| `summary` | The entry's summary, default `true` |
| `time` | `relative` (default), `clock` or `none` |

The widget is for image displays; the values `headline`, `source`, `summary` and `published` give a text page the newest entry.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). The argument `feed` picks one configured feed by name, or all feeds mixed (default `all`):

| Value | Type | Meaning |
|---|---|---|
| `headline` | text | title of the newest entry |
| `source` | text | feed of the newest entry |
| `summary` | text | summary of the newest entry |
| `published` | timestamp | date of the newest entry |
| `entries` | text | one line per entry: compact age, the feed name when several feeds are mixed, and the title |

## Times

`relative` says how old an entry is: `vor 12 Min`, `vor 5 Std`, `gestern`, the weekday within the last week, otherwise the date. The text follows the global `language`, and all times use the configured `timezone`. `clock` shows a time of day, `none` hides it.

See `examples/pages/nachrichten.yaml` for a page with two feeds and a mixed list.
