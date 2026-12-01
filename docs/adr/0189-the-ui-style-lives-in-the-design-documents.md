# 0189: The UI style lives in the design documents

- Status: Accepted
- Date: 2026-12-01
- Supersedes: [ADR 0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md) (the styleguide page, not the system and the rail)
- Related: [ADR 0153](0153-an-overview-page-and-a-grouped-rail.md) (the grouped rail), [ADR 0156](0156-a-title-line-for-the-operator-shell.md) (the title line), issue #528

## Context

`GET /ui/system/styleguide` was a live page for contributors. It sat under *System* in the rail and in the command palette, added a route and a handler to the service, and repeated values that already live in `tokens.css` and `ui.css`. The operator never needs it.

The plugin design language has a document of its own ([07-design-language.md](../design/07-design-language.md)). The operator UI had none, so a contributor read the style on a running instance.

## Decision

1. The operator UI style is a document: `docs/design/08-operator-ui.md`. It holds the identity, the colour roles, the type scale, space and shape, the components and the rules for a new page.
2. `tokens.css` stays the only source of values. The document names the roles and links the files. It is not a second palette.
3. The styleguide page disappears: the route, the handler, the template, the rail entry, the command-palette entry and the `ui-shots` entry. No hidden developer route stays.
4. The document carries one light and one dark picture of the overview from the example instance.
5. `scripts/ui-shots.mjs` takes the pictures of the operator pages, so a look change still has a before and an after.

## Consequences

- The operator UI has one place for its rules, next to the plugin design language.
- A token change edits `tokens.css`. The document names roles, not values, so it rarely changes.
- A contributor loses the live page. The example instance and a local run show the components in every state.
- A look change makes the two pictures stale. Run `ui-shots.mjs` with `--theme light` and `--theme dark` for the overview.
- A new page adds itself to `ui-shots.mjs`, so the before and after stay complete.
