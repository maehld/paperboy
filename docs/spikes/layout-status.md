# Layout work: status and continuation

- Date: 2026-12-07
- Branch: `598-display-typography`
- Worktree: `/home/dominik/.local/share/opencode/worktree/4da7b9/598-display-typography`
- Status: in progress. PR [#606](https://github.com/maehld/paperboy/pull/606) is a
  draft. Do not merge it before the scale rework.
- Source of truth: [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)
  and the [display-scale spike](display-scale.md).

This page records the current decisions, the branch state and the next steps.
One future agent can continue from here.

## Decisions

1. The layout uses logical pixels. One logical pixel is one panel pixel. The
   base text is 16 px, so `text_px = 16 × text_scale`.
2. An image display type stores `text_scale` and shows it as a percentage.
   Default is 1.0 (100 %).
   - Sticky: 1.25 (125 %), 20 px base text, about 22 rows.
   - e1001: 2.5 (250 %), 40 px, about 10 rows.
   - e1003: 5.0 (500 %), 80 px, about 16 rows.
3. `ppi` is the hardware density. It converts pixels to millimetres and
   suggests the scale from the viewing distance. It is not in the widget
   rendering path.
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
   `text_scale_new = (text_scale_old or 1) × ppi / 72`.
   The migration removes the point-based page style fields with a note. A
   numeric `style.divider` becomes `divider: true`. A new display type gets
   the suggested scale.
9. The protocol rises to version 11. `sdk/plugin` and `sdk/design` change, so
   the plugin versions rise.

## Branch state

- PR #606 is a draft and closes #598, #599, #600, #601, #603, #604 and #607.
  It must also close #608 after the rework.
- Closed PR #602 was the first, PPI-based attempt.
- Implemented on the branch:
  - #598: display `text_scale` with the old point-based formula.
  - #599: `design.Values` and the four pilot `values` widgets.
  - #600: agenda/departures fill and detail drop.
  - #601: graphic scale for `evcc/flow`.
  - #603: hero and chart drop order.
  - #604: myskoda, prusalink and countdown fit.
  - #607: Sticky row and tile hierarchy.
- #608: ADR 0208 and the display-scale spike. The production code still uses
  the old PPI formula. The design documents describe the old state.
- #605 is a separate, pre-existing `evcc/flow` panic without a home battery.
  It is not part of this branch.
- The branch contains the #608 docs commits, the ADR 0208, the display-scale
  spike and this page.

## Known findings and open decisions

- The Sticky now keeps 7 agenda rows and 5 departures. The site tiles keep
  small labels and larger values. The weather hero keeps condition and rain.
- On e1001/e1003 the Übersicht shows 4 or 6 agenda rows instead of 7 on
  `origin/main`. The text is larger. Decide whether to keep this tradeoff.
- Device override: later option. It would take precedence over the display
  type.
- Format 4 compatibility: the migration keeps text pixels. A compatibility
  branch for one release is not decided.
- Status bar text role: the ADR says base text. A smaller role is possible.
- The page style point fields are deprecated but still in the parser.
- The `docs/design/` pages still describe the old PPI model and must change
  with the code.

## Next steps

1. Rework #598 on this branch according to ADR 0208:
   - format 5 parser and migration;
   - display scale as a percentage, examples 1.25/2.5/5.0;
   - logical style, `layout` block, protocol 11;
   - remove `ppi` from the widget request and from plugin drawing;
   - `design.Pen`, logical `RowSize`, scale-aware status bar;
   - remove the point-based page style fields;
   - update the display editor suggestion.
2. Update `docs/design/02-content.md`, `03-devices.md`, `05-plugins.md`,
   `07-design-language.md` and `docs/plugins/protocol.md`.
3. Re-render the examples and the before/after sets at 125/250/500 %.
4. Run the full review over the combined branch. Fix blocking findings.
5. Rebase on `origin/main`, run the checks, push and update the PR. Add
   `Closes #608` and the other issues.
6. The operator merges.

## Checks

```text
GOTOOLCHAIN=go1.27.0 go test ./server/... ./plugins/... ./sdk/...
GOTOOLCHAIN=go1.27.0 go vet ./server/... ./plugins/... ./sdk/...
"$(GOTOOLCHAIN=go1.27.0 go env GOROOT)/bin/gofmt" -l server plugins sdk
./scripts/check-docs.sh
./scripts/check-adr-refs.sh
./scripts/check-plugin-versions.sh origin/main
NODE_PATH=/home/dominik/develop/paperboy/node_modules node scripts/check-ui.mjs
```

## Artifacts

- `docs/spikes/display-scale.md` and `docs/images/spikes/display-scale/`.
- Before/after sheets: `/tmp/opencode/before-after-all/` and
  `/tmp/opencode/before-after-all/gallery.html`. These are temporary; the
  images must be regenerated after the scale rework.
- The ADR index: `docs/adr/README.md`.
