# 0231: Argument choices can depend on another argument

- Status: Accepted, implemented
- Date: 2026-12-19
- Builds on: [0055](0055-allowed-arg-values-and-gallery-form.md) (argument values and their enum), [0120](0120-arguments-for-values.md) (arguments for values), [0230](0230-departures-select-direction-and-locality-format.md) (departures direction and locality format)
- Answers: issue #761

## Context

The departures plugin offers a `direction` multi-select. Its choices are the direction labels of platform groups ([ADR 0230](0230-departures-select-direction-and-locality-format.md)). A plugin has several configured stops and each stop has its own directions.

`describe` has no widget arguments. The plugin could only report one flat `enum` with the union of the directions of every stop. The editor therefore offered directions of other stops, and only rendering rejected them.

## Decision

1. `plugin.Arg` gains two optional fields. `depends_on` names a scalar sibling argument. `enum_by` maps each value of that sibling, keyed by `fmt.Sprint`, to the allowed values of this argument. A `list` argument maps to the allowed elements.
2. `enum_by` takes precedence over `enum`. When the dependency is absent, its declared default selects the entry. An absent or empty entry allows no value except an empty list. A non-nil empty map is constrained the same way and a nil map falls back to `enum`. A plugin may still fill `enum` with the union as a fallback for older clients.
3. `Values.CheckEnums` validates an argument with `enum_by` against the choices of the sibling value, using the sibling default when it is absent.
4. The argument editor renders the choices for the current sibling value. A change of the sibling rerenders the fields. The dependency field sorts before its dependent fields. Stored values outside the current choices stay visible and marked as not available (ADR 0123).
5. The protocol rises additively to version 14. The minimum stays version 13. Older hosts ignore the new fields; newer hosts still accept older plugins.
6. In departures, `direction` uses `stop` as `depends_on` and `enum_by` with one list per configured stop. This applies to both widgets and the values. The `next` widget has no direction choices while `stop` is empty, and a direction without a stop fails.
7. The plugin version of every plugin rises because `sdk/plugin` changed.

## Consequences

- Editors offer only the choices that belong to the selected stop.
- A stored direction from another stop remains visible and fails the render until the operator removes it or chooses another direction.
- The editor field order can differ from alphabetical order when an argument depends on another.
- Older hosts still show the union fallback, and the plugin rejects a direction outside the selected stop when it renders.
