# 0269: A schema for plugin config arrays and maps

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0267](0267-a-plugin-config-form-and-a-validation-request.md) (plugin config form), [ADR 0184](0184-a-config-editor.md) (config editor), [ADR 0055](0055-allowed-arg-values-and-gallery-form.md) (argument values), [ADR 0075](0075-plugin-versions.md) (plugin versions), [ADR 0107](0107-plugin-builds-reach-installations.md) (shared SDK changes raise every plugin)
- Answers: issue #974

## Context

ADR 0267 built the plugin config form from `describe.Config`. Scalars and
enum lists became fields. Other lists and mappings stayed one YAML textarea.
An operator could not see fields such as `name` and `url` of a feed, or
`periods` and `week` of a timetable child. Validation checked the top-level
list only.

Plugins already parse these shapes themselves. A recursive declaration lets
Paperboy show the shape without teaching it every plugin. The plugin still
owns cross-field rules through `validate_config` ([ADR 0267](0267-a-plugin-config-form-and-a-validation-request.md)).

## Decision

1. **Protocol 18 extends `Arg` with a recursive element schema.**
   `Arg.items` describes each list element, `Arg.values` each map value and
   `Arg.fields` the fixed keys of an object. `Arg.one_of` lists alternatives
   and `Arg.title` labels a choice or field. `Arg.order` places a config key
   in the form order before unordered keys; equal or absent values keep the
   alphabetical order. The types `map`, `object` and `one_of` join the existing
   scalar types and `list`. A list with `items` validates every element; a
   map validates every value; an object validates its fields, required keys
   and unknown keys. A legacy list without `items` keeps the acceptance of a
   string, map or unchecked array. `CheckConfig` reports nested failures under
   the top-level key, with the nested path in the message.

2. **The plugin declares the shape of its structured keys.** The shipped
   plugins declare entries for feeds, stops, calendar sources, repositories,
   radar locations, timetable children, magic cards and armory characters.
   Each shipped plugin also numbers its config keys with `order` in its
   logical declaration order, so related keys stay together, such as `user`
   and `password` in `calendar`. Every plugin raises its version because
   `sdk/plugin` changes ([ADR 0107](0107-plugin-builds-reach-installations.md)).

3. **The form renders the schema as a recursive editor.** Lists add, remove
   and move entries. Maps edit key and value rows. Objects show their declared
   fields with required marks, defaults as placeholders, descriptions and
   enum choices. A `one_of` field picks its alternative. Freeform values pick
   their scalar or container kind, so existing files keep strings, numbers and
   booleans. The browser editor writes JSON into the existing form field; the
   server parses it as YAML and keeps its own write path.

4. **The YAML textarea stays the no-JavaScript fallback.** Without JavaScript
   the form shows the YAML block for a structured key and saves it as before.
   An untouched field keeps its file text. An empty top-level list or map
   removes its key, as an empty field did before. A changed key replaces its
   YAML node; changes are not merged into nested nodes.

5. **Validation and secret rules stay.** Paperboy checks the expanded
   candidate from the schema and the plugin before it writes. Nested errors
   stay bound to the top-level config key. `Arg.secret` still marks a
   top-level string config key; it does not describe a secret inside a
   structured value.

## Alternatives rejected

- **Only a generic recursive editor.** It cannot show declared field names,
  required marks, defaults or enum choices for `feeds` and `children`.
- **A schema for every scalar argument too.** Existing scalar fields work.
  A full schema language would duplicate `enum`, `depends_on` and `enum_by`.
- **A YAML textarea toggle in the browser.** [ADR 0184](0184-a-config-editor.md)
  rejected a second raw text path for declared keys. The no-JS fallback is
  enough for repair.
- **Server-rendered rows without JavaScript.** Adding and removing rows would
  still need JavaScript. The recursive editor and the fallback share one
  server write path.

## Consequences

- The operator edits nested plugin configuration as named fields, map rows
  and list entries. The schema is visible in `describe.Config` and `/api/plugins`.
  Related fields stay together in the order the plugin declares with `Arg.order`.
- Protocol 18 is additive. An older plugin keeps the generic YAML field for
  its lists and maps. A newer server accepts older plugins.
- Changing a structured key rewrites that key as a whole. Comments outside
  the key survive; comments inside the changed key do not.
- Nested validation errors name the path in the message but bind to the
  top-level config key. The form shows the message at that field.
