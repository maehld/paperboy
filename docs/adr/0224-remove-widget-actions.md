# 0224: Remove widget actions

- Status: Accepted
- Date: 2026-12-16
- Supersedes: [ADR 0162](0162-widget-actions-and-the-plugins-choices.md), [ADR 0163](0163-the-action-mode-works-with-the-keys.md), [ADR 0164](0164-a-widget-action-carries-its-own-arguments.md), [ADR 0165](0165-a-plugin-describes-its-action-options.md), [ADR 0171](0171-a-tap-on-the-active-option-closes-the-action-mode.md)
- Amends: [ADR 0161](0161-home-syncs-and-the-menu-goes.md) point 6 (the two device settings)
- Answers: issue #721

## Context

Widget actions have no meaningful use today. The action mode is not intuitive.
An operator binds at most one action to a cell, opens a hidden mode with a
short `home` and picks a tile. The feature spans server, plugin protocol, SDK,
plugins, editor, virtual display, status bar and documentation.

The device setting `touch` marks a device with a digitiser. A later issue uses
it for an expose feature. It is independent of the action mode.

## Decision

1. **Remove widget actions completely.** Remove the action mode, the action
   view, its state, the deadline wake, the failed-action status message, the
   cell `action` block, the page editor action field, the `actions` device
   setting and the virtual display action path.
2. **Protocol 13 removes plugin actions.** Remove `describe.actions`, the
   `actions`, `action_options` and `action` requests, the
   `Actioner`/`ActionOptioner` interfaces and their types. Paperboy requires
   protocol 13. Every plugin version rises because `sdk/plugin` changes.
3. **Remove the shipped plugin actions.** evcc loses `mode`. MyŠkoda loses
   `charging` and `climate`. Their widgets and values stay.
4. **Removed keys fail with a hint.** A page cell `action`, a page `actions`
   key and a device `actions` key fail with an ADR reference. There is no
   migration.
5. **The device keeps `touch`.** It records whether the device has a
   digitiser. Paperboy stores it but does not use it yet.
6. **`home` stays a plain sync.** It keeps the served page and the trigger
   decision. `next` and `previous` page, and a long press jumps to the end of
   the list (ADR 0161, 0170). Alerts, status messages and queued pages stay.
7. **Old sync reasons stay accepted.** `menu`, `result` and `action` are still
   valid wake reasons for a pending one-shot wake of an old server. Nothing
   sends them. The sync answer carries no `wake` field.
8. **The firmware does not change.** It still reports a digitiser and sends
   touch events. Paperboy logs each touch.

## Alternatives

- **Keep the action mode and redesign it:** rejected. No use case needs it.
- **Keep the protocol and return an error:** rejected. The code would stay
  with no caller and keep a dead interface in the public SDK.
- **Remove `touch` with the other settings:** rejected. A later issue builds an
  expose feature on this property.

## Consequences

- An instance with `actions:` in a device file or `action:` in a page cell must
  remove the key before it loads. The error names ADR 0224.
- Every plugin needs a rebuild for protocol 13. Third-party plugins that
  implement actions lose that feature.
- An old state file may keep an unknown `action` key. The JSON decoder ignores
  it.
- evcc charge modes and MyŠkoda remote commands are no longer available from
  Paperboy.
- The `touch` property stays in the device file, the editor and the devices
  API.
