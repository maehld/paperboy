# 0202: A widget receives its layout context

- Status: Prototype, not merged; protocol 11 is implemented, the editor and the migration are not
- Date: 2026-12-05
- Issue: [#596](https://github.com/maehld/paperboy/issues/596)
- Design: the fixed-slot design in issue [#594](https://github.com/maehld/paperboy/issues/594)

## Context

A page names `at`, `span`, `text_size` and one file per display variant. The
widget sees a pixel rectangle, but not why it got that rectangle or how much
text fits in it. A cell of 3 × 4 has 7 × 3 text cells on a Sticky and 14 × 7 on
an e1001. The same image therefore truncates on one panel and leaves space on
the other.

The fixed-slot design in [#594](https://github.com/maehld/paperboy/issues/594)
keeps the fixed geometry and replaces the page coordinates with named slots in
a layout template. The server owns the slot, the padding and the text budget.
The widget owns the content inside the slot.

## Decision

We add protocol version 11. A page may name `layout: <name>`; the template under
`config/layouts/<name>.yaml` owns the grid, the style and the slots. A page cell
names `slot`, `widget`, `role`, `policy`, `level` and `optional`.

The server resolves the slot rectangle, applies the box model, computes the
inner text area in base-text cells (`units`), merges the page's role and policy
with the widget's defaults and chooses the highest content level that fits. It
sends this context in `WidgetRequest.layout`:

```go
type LayoutInfo struct {
    Slot   string
    Anchor string
    Edges  []string
    Role   string
    Policy string
    Level  string
    Units  SizeF
}
```

`WidgetInfo` declares `roles`, `default_role`, `default_policy` and `levels`
(name and minimum units). `Result.Fit` reports the level a widget drew, whether
its content was cut and the units it would need. A Go plugin implements the
optional `LayoutRenderer` interface to answer a fit.

The model is additive:

- An old plugin ignores `layout` and the new description fields.
- A page without `layout` sends no context and renders as before.
- The device API, the plans, the text pages and the firmware do not change.
- `weather/current`, `calendar/agenda` and `departures/departures` use levels.
- A change of `sdk/plugin` raises every plugin version ([ADR 0107](0107-plugin-builds-reach-installations.md)).

The parser, the `config/layouts` directory and the server context are a
prototype in the spike. The issue explicitly excludes the editor, the
production migration and auto packing.

## Consequences

One page can serve every image display type, and the template owns the
geometry. The widget adapts its content instead of guessing from pixels. A fit
report closes the loop in the log and the later editor.

The change adds a second page form, so the parser, the editor and the tests
must handle both until the migration. A silent level fallback can hide a
layout bug; the fit report and a log line expose it. A template change can
break pages that name a removed slot; the resolver fails a required slot
instead of drawing an empty cell. Widgets without levels keep their current
rendering and need their own content contract later.

The spike does not migrate an instance and does not change a shipped page or
the default behaviour.
