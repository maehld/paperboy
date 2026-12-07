# Layout work: status and continuation

- Date: 2026-12-07
- Branch: `598-display-typography`
- Worktree: `/home/dominik/.local/share/opencode/worktree/4da7b9/598-display-typography`
- Status: implemented on the branch and ready for review. PR
  [#606](https://github.com/maehld/paperboy/pull/606) stays a draft until the
  operator reviews the branch. The operator merges it.
- Source of truth: [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md),
  [ADR 0209](../adr/0209-the-display-scale-calculator-uses-ppi.md) and the
  [display-scale spike](display-scale.md).

This page records the current decisions, the branch state and the next steps.
One future agent can continue from here.

## Decisions

1. The layout uses logical pixels. One logical pixel is one panel pixel. The
   base text is 16 px, so `text_px = 16 × text_scale`.
2. An image display type stores `text_scale` and shows it as a percentage.
   Default is 1.0 (100 %). The examples store no key, so they use 100 %.
   125 %, 250 % and 500 % are only calculator suggestions.
3. `ppi` is the hardware density. It converts pixels to millimetres and
   suggests the scale from 16 pt physical. It is not in the widget rendering
   path.
4. The display type owns the scale. A device override is a later option. A
   page does not override the scale.
5. The widget request gets a `layout` block instead of `style`:
   - `cell`: native width and height;
   - `body_px`: 16 × scale;
   - `padding_px`;
   - `rule_px`;
   - `units`: text budget in base-text cells.
   The block carries no `ppi`, no `scale` and no `text_px`.
6. Line widths come from the layout:
   `hairline = 1`, `rule = rule_px`, `frame = max(1, 2 × rule_px)`.
   `design.Pen` provides the three tokens. A graphic widget uses its own
   design-canvas scale, not `ppi`.
7. The status bar height, padding and rules follow the scale. Its text uses
   the base text role.
8. Format 5 migrates an instance once. An existing display keeps its text
   pixels:
   `text_scale_new = round((text_scale_old or 1) × ppi / 72, 2)`.
   The migration removes the point-based page style fields with a note. A
   numeric `style.divider` becomes `divider: true`. A new display type
   without the key uses 100 %.
9. The protocol rises to version 11 and the floor rises with it. `sdk/plugin`
   and `sdk/design` change, so every plugin version rises.

## Branch state

- PR #606 is a draft and closes #598, #599, #600, #601, #603, #604 and #607.
  Its body must add `Closes #608` before the review ends.
- Closed PR #602 was the first, PPI-based attempt.
- Implemented on the branch:
  - #598: display `text_scale` with the old point-based formula.
  - #599: `design.Values` and the four pilot `values` widgets.
  - #600: agenda/departures fill and detail drop.
  - #601: graphic scale for `evcc/flow`.
  - #603: hero and chart drop order.
  - #604: myskoda, prusalink and countdown fit.
  - #607: Sticky row and tile hierarchy.
  - #608: format 5, the logical layout, protocol 11 and `MinVersion` 11,
    `design.Pen`, logical `RowSize`, the scale-aware status bar, the display
    editor calculator and the migration.
- #605 is a separate, pre-existing `evcc/flow` panic without a home battery.
  It is not part of this branch.
- The branch contains the #608 docs commits, ADR 0208, ADR 0209, the
  display-scale spike and this page.

## Known findings and remaining work

- The Sticky keeps 7 agenda rows and 5 departures. The site tiles keep small
  labels and larger values. The weather hero keeps condition and rain.
- On e1001/e1003 the Übersicht shows fewer agenda rows than on `origin/main`.
  The text is larger. The operator decides whether to keep this tradeoff.
- Device override: later option. It would take precedence over the display
  type.
- Format 4 compatibility: the migration keeps text pixels. There is no
  compatibility branch.
- Status bar text role: the bar uses the base text role (`Body`). A smaller
  role stays an option for a later change.
- The point model in `display-scale.md` is historical. Format 5 removed it.

## Next steps

1. The checks below pass on the branch.
2. The screenshot sets are re-rendered for the 100 % default.
3. The operator reviews the branch. After the review, rebase on `origin/main`,
   run the checks, push and update the PR. Add `Closes #608` and the other
   issues.
4. The operator merges.

## Checks

```text
GOTOOLCHAIN=go1.27.0 go test ./server/... ./plugins/... ./sdk/...
GOTOOLCHAIN=go1.27.0 go vet ./server/... ./plugins/... ./sdk/...
"$(GOTOOLCHAIN=go1.27.0 go env GOROOT)/bin/gofmt" -l server plugins sdk
./scripts/check-docs.sh
./scripts/check-adr-refs.sh
./scripts/check-plugin-versions.sh origin/main
NODE_PATH="$PWD/node_modules" node scripts/check-ui.mjs
```

## Artifacts

- `docs/spikes/display-scale.md` and `docs/images/spikes/display-scale/`.
- Before/after sheets: `/tmp/opencode/before-after-all/` and
  `/tmp/opencode/before-after-all/gallery.html`. These are temporary.
- The ADR index: `docs/adr/README.md`, with ADR 0208 and ADR 0209.
