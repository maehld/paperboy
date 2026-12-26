# 0274: Preferred widget sizes are editor hints

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels and the display scale), [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout and pixel minimums), [ADR 0263](0263-scale-the-palette-minimums-with-the-text-scale.md) (scaled palette minimums), [ADR 0075](0075-plugin-versions.md) (plugin versions), [ADR 0107](0107-plugin-builds-reach-installations.md) (shared SDK changes raise every plugin version)
- Answers: issue #983

## Context

The palette warns when a cell is smaller than a widget minimum. It gives no
hint for a cell where the widget reads well. The operator still guesses cell
sizes while editing a page.

Widgets draw from their actual cell and scale with it. A preferred size is not
a hard limit. It names the cell where the widget shows its content without
dropping optional lines at text scale 100 %.

## Decision

1. **Protocol 19 adds `preferred_width` and `preferred_height` to a widget
   description.** Both fields are optional integers in base pixels at text
   scale 100 %. Zero or a missing field means no preference. The fields are
   additive; the protocol minimum stays 13. A widget result carries neither
   field.
2. **A preferred size is an editor hint, not a layout constraint.** The layout
   solver ignores it. The widget still draws from the actual cell and still
   answers `ErrTooSmall` below its minimums.
3. **The palette scales and shows the preference.** The editor multiplies both
   fields by the display type's `text_scale`, as it does for the minimums
   ([ADR 0263](0263-scale-the-palette-minimums-with-the-text-scale.md)). It
   shows `preferred <width>×<height> px` below the minimum note. The fit check
   and the fade of a misfit use only the minimums.
4. **`weather/current` and `departures/next` declare their preferred cells.**
   `current` declares 320 × 160 px, where its icon, value, condition, details
   and precipitation note fit at 100 %. `next` declares 360 × 180 px, where
   its badge, destination, caption, route detail, delay and direction fit, with
   room for an optional header. Other widgets declare no preference until they
   define one.
5. **Every plugin raises its version.** `sdk/plugin` changes with the new
   fields, so every plugin program changes ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## Alternatives

- **Let the widget measure its content at runtime.** Rejected: layout would
  follow changing data and pages would jump between syncs. The preview, editor
  and device would also need the same measurement.
- **Add `max_width` and `max_height` to cap cells.** Rejected: widgets such as
  lists and charts use more space well. A cap would state a false limit.
- **Use one preference for every argument set.** Accepted as a limit of the
  first version: the fields are static. A widget whose arguments change its
  content keeps one conservative preference.
- **Show a preference as a fit warning or fade.** Rejected: larger cells stay
  valid and often useful.

## Consequences

- The palette shows a size hint from the widget minimum to the preferred cell.
  A cell above the preference stays valid.
- The plugin protocol rises to 19. Every shipped plugin carries a new version.
- `weather/current` and `departures/next` show the first preferred sizes. The
  values scale with the display type's `text_scale`.
- A plugin that ignores the fields keeps working, and older Paperboy versions
  ignore the fields.
