# 0197: A new plugin file needs no program

- Status: Accepted, implemented
- Date: 2026-12-03
- Amends: [ADR-0184](0184-a-config-editor.md) §1 (the *New plugin* dialog and the create rule)
- Builds on: [ADR-0060](0060-download-from-releases.md), [ADR-0062](0062-plugin-updates-and-download-control.md), [ADR-0075](0075-plugin-versions.md), [ADR-0090](0090-download-cache-and-inventory.md), [ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)
- Answers: issue #560

## Context

The *New plugin* dialog of [ADR-0184](0184-a-config-editor.md) lists the programs
in `bin/plugins/` that have no file yet. The plugin train installs a program
only for a configured plugin ([ADR-0060](0060-download-from-releases.md) §2).
An instance that got its programs from the automatic download therefore has no
way to add a plugin through the UI: without a config file there is no program,
and without a program the dialog offers no name. The operator unpacks the
release zip by hand or writes the YAML file by hand.

An operator who runs a custom plugin has the same problem, because such a
program may arrive later or live on `PATH`.

## Decision

### 1. The dialog offers the release and a free name

The *New plugin* dialog has two fields:

- a select with the plugins that have no file yet: the programs in
  `bin/plugins/` and the names of the release zip that the plugin train read
  last. The cache holds the zip entries, so the list needs no request and no
  download ([ADR-0075](0075-plugin-versions.md),
  [ADR-0090](0090-download-cache-and-inventory.md)). An entry from the release
  names its version, for example `vicare · release v1.2.3`.
- a text field for any name. A typed name wins over the selection.

The built-in plugin stays out of the list. A name that the loader rejects stays
on the list with a hint, and so does a reserved name.

### 2. A create needs no program

A new file is written for a valid name also when no program resolves. The
editor says that the next plugin check installs a program which the release
ships, and that a custom plugin needs its program in `bin/plugins/` or on
`PATH`. The existing download rule then fills the gap: a configured plugin
without a program gets the newest one ([ADR-0060](0060-download-from-releases.md)
§2, [ADR-0062](0062-plugin-updates-and-download-control.md)).

The list marks a file whose program is missing as *not resolvable*. The plugin
draws its notice until a program arrives.

### 3. The file name stays the identity

The plugin name in the file name is the only identity. The release entry only
prefills the name, and the version select stays the pin of the editor
([ADR-0184](0184-a-config-editor.md) §1). A name that the release does not ship
gets no special state: it is a custom plugin, or a typo that the operator
deletes.

## Consequences

- An operator adds `vicare` on an instance with the automatic download. The
  name field creates the file at once, and the next check installs the
  program. From then on the selection also offers the other plugins of that
  zip. A check reads the zip only when it installs or updates a plugin, so a
  fresh instance without a plugin file sees an empty selection and uses the
  name field first.
- A typo becomes a file that draws a notice. The list shows it in red, and the
  editor names the missing program. Deleting the file removes it.
- The release names appear only after a plugin check has read the zip and while
  the cache keeps its entries. Without a `download` section the dialog stays
  local, and the free name field still works.
- No program of the zip is installed without a config file, so `bin/plugins/`
  keeps only the programs of configured plugins and of hand-unpacked zips.
- The create rule of [ADR-0184](0184-a-config-editor.md) §1 is relaxed. Its
  other write rules stay: the loader validates the staged bytes, a stale hash
  answers `409`, and the content it overwrites goes to `state/history/`.

## Alternatives rejected

1. **Install every program of the plugin zip.** The instance would carry every
   plugin, configured or not, and every check would unpack the whole zip. The
   list would grow with each release, and the operator still needs the file.
2. **Read the release list in the dialog.** A page request would wait for the
   source. The cache already answers the question after the first check.
3. **A second raw text create beside the editor.** [ADR-0184](0184-a-config-editor.md)
   refused a raw text path, and a second one would repeat its secret handling.
4. **A name field on the program search.** A name that resolves nowhere is the
   normal case for a plugin of the release, so the create must not depend on
   the resolution.
