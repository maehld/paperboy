# 0220: Inspect plugin state and traffic in Stats

- Status: Accepted, implemented
- Date: 2026-12-11
- Related: [ADR 0081](0081-plugin-state-over-the-protocol.md), [ADR 0090](0090-download-cache-and-inventory.md), [ADR 0104](0104-runtime-stats-in-the-web-ui.md), [ADR 0184](0184-a-config-editor.md), issue #704

## Context

The runtime page counts the requests of each plugin, and the Stats page names
the requests, errors and answer times. The operator cannot see what a plugin
stores, and cannot see what Paperboy and the plugin exchanged. A failing or
slow plugin forces the operator to read `state/plugins/` and the process on the
host. The Stats table is where the counters already live, so the detail belongs
next to it.

Plugin state may carry a session or a refresh token. A request may carry the
expanded configuration. An answer may carry megabytes of PNG data. Any view of
the traffic must respect that.

## Decision

1. **The runtime view belongs to Stats.** It answers at
   `/ui/system/stats/plugins/{name}`. The plugin name in the Stats table opens
   it, and the page links the plugin configuration. The plugin editor and the
   Plugin binaries page do not link it.
2. **State and blobs are read-only.** The page shows `state.json` formatted
   with its size and its modification time. It lists the blobs with name,
   size and time. A text blob appears as escaped text and a PNG previews
   inline. Every blob downloads. The page deletes nothing, because only
   Maintenance deletes files ([ADR 0090](0090-download-cache-and-inventory.md)).
3. **The counters run all the time.** Paperboy counts the requests, answers,
   errors, sent and received bytes, average and maximum duration per protocol
   action. The counters start with the first use, include `configure` and
   `state`, and survive a process restart.
4. **The payload capture is a switch per plugin.** It runs for 15 minutes and
   keeps the last 100 lines. It starts off. Starting it again drops the old
   frames; stopping it keeps them. The preview turns the configuration, state,
   blobs and PNG data into their sizes, so a secret does not land in a second
   place.
5. **The host owns the instrumentation.** The widget host records the traffic
   beside the process. The protocol does not change, and no plugin needs a new
   version.
6. **The page is protected like the editor.** It sits behind `ui.password`,
   answers `Cache-Control: no-store` and loads no foreign code. Only a PNG
   blob previews inline; every other blob downloads as
   `application/octet-stream`.

## Alternatives

- **A second tab of the plugin editor:** rejected. The editor edits one file.
  The detail reads the process, its state and its traffic, so it belongs to
  Stats.
- **Show the traffic in the Stats page itself:** rejected. The Stats page stays
  a summary, and the detail has room for the state and the frames.
- **Capture every payload all the time:** rejected. The memory cost is small
  but the secrets and the PNG data are not. A bounded window keeps the view
  honest.
- **Delete state and blobs here:** rejected. Two pages that delete would
  break the one place of [ADR 0090](0090-download-cache-and-inventory.md).

## Consequences

The operator can explain a plugin without shell access. The counters cost one
short lock per request. A capture costs at most 100 short lines per plugin and
ends by itself. The state view makes a stored token visible to everyone who
has the UI password, which is the same trust the config editor already
assumes. A plugin without a configuration file, including the built-in plugin,
has no runtime view.
