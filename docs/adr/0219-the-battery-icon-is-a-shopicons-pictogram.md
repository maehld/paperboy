# 0219: The battery icon is a Shopicons pictogram

- Status: Accepted
- Date: 2026-12-10
- Supersedes: [ADR 0166](0166-a-shared-battery-gauge.md), [ADR 0173](0173-a-charging-mark-over-an-empty-battery.md)
- Amends: point 5 of [ADR 0213](0213-the-evcc-icons-are-traced-shopicons-paths.md), point 7 of [ADR 0196](0196-the-status-bar-carries-the-messages.md)
- Related: [ADR 0121](0121-segmented-battery-gauge.md), [ADR 0107](0107-plugin-builds-reach-installations.md), issue #695

## Context

ADR 0166 made `DrawBattery` in `sdk/design` the one battery gauge. The
built-in plugin drew it in the status bar, the `battery` widget and the battery
notice. The evcc plugin drew it in the flow. ADR 0213 then moved the evcc
pictograms to the Shopicons set. The balance showed the Shopicons battery half
next to the gauge of the flow.

The operator prefers the Shopicons battery. The upright glyph is hard to read
in the status bar at 12 pixels. Turned 90 degrees it lies like the old gauge
and fits the text line. The two drawings also showed one charge in two shapes.

## Decision

1. **One shared icon package.** The Shopicons paths and the rasterizer move to
   `sdk/shopicons`. `scripts/shopicons` generates the paths. The evcc plugin
   and the server import the package.
2. **The design language has no battery.** `sdk/design` loses `Battery` and
   `DrawBattery`. The built-in plugin keeps no private gauge.
3. **Five levels.** `BatteryLevel` maps the charge to empty, quarter, half,
   three quarters and full at 12.5, 37.5, 62.5 and 87.5 %. The levels replace
   the four or five segments of the gauge.
4. **The status bar shows the level at the text size.** The icon turns 90
   degrees clockwise, so the terminal is on the right and the fill grows from
   the left. Its height is the text size, and it centres on the text middle.
   While the device charges below 99.5 % the bar draws `BatteryCharge`; at
   99.5 % and above it draws full.
5. **A missing reading draws no icon.** The status bar omits the battery icon.
   The `battery` widget keeps its value. The battery notice centres its text.
   No slash marks the missing reading.
6. **The battery widget follows the status bar.** It draws the same rotated
   icon and drops it without a reading.
7. **The battery notice draws a fixed quarter.** The notice appears below
   10 %, so the percentage is not the message. A quarter reads as "almost
   empty" and does not look dead. The notice keeps the old icon box.
8. **evcc keeps the upright icon.** The flow and the balance draw the five
   levels upright. A period keeps the neutral half icon. No charge or
   discharge pictogram; the arrows and the value show the direction.
9. **About names Shopicons for the built-in plugin.** The server embeds the
   paths, so the licence row covers the built-in plugin too.
10. **The plugin versions rise.** `sdk/shopicons` is optional; only its
    importers need a new version. `sdk/design` loses the component, so every
    plugin that imports `sdk/design` rises
    ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## Alternatives

- **Keep the gauge:** rejected. The operator chooses the evcc look, and the
  flow and the balance already show it.
- **Two levels only:** rejected. Five levels match the five segments of the
  old gauge.
- **The charge and discharge pictograms in evcc:** rejected. The value and the
  arrows show the direction; the level matters more.
- **Keep the gauge in the server:** rejected. One charge would keep two shapes.
- **An upright icon in the status bar:** rejected. At 12 pixels it reads as a
  small stamp.
- **A slash for a missing reading:** rejected. The operator wants no icon when
  there is no reading.

## Consequences

- The status bar, the battery widget and the battery notice draw the Shopicons
  battery. The gauge, its tests and its previews go.
- The battery notice always shows a quarter, also at 2 %.
- The status bar's `battery_warn` argument no longer changes the icon. The
  message itself highlights the low battery.
- The icon paths and the Apache-2.0 licence live in `sdk/shopicons`.
  `scripts/package-plugins.sh` ships the licence as
  `shopicons-Apache-2.0.txt`.
- The evcc screenshots, the paperboy battery screenshot and the status-bar
  previews change.
- A larger Shopicons source or another icon needs a new mapping entry and a
  regeneration.

## References

- Issue #695
- [ADR 0166](0166-a-shared-battery-gauge.md), [ADR 0173](0173-a-charging-mark-over-an-empty-battery.md), [ADR 0213](0213-the-evcc-icons-are-traced-shopicons-paths.md), [ADR 0107](0107-plugin-builds-reach-installations.md)
