# 0184: A config editor

- Status: Accepted, implemented
- Date: 2026-11-30
- Amends: [ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) (the read-only decision); the write rules of [ADR-0066](0066-page-and-plan-api.md) and [ADR-0073](0073-edit-creates-and-deletes.md) now cover the manifest and the plugin files
- Builds on: [ADR-0026](0026-konfiguration-als-yaml.md), [ADR-0031](0031-everything-in-english.md), [ADR-0033](0033-global-language-and-timezone.md), [ADR-0047](0047-config-reload.md), [ADR-0049](0049-plugin-widgets.md), [ADR-0060](0060-download-from-releases.md), [ADR-0096](0096-a-password-for-the-operator-ui.md)
- Answers: issue #514

## Context

v4.0 ([ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)) split the
instance into `config/`, `state/`, `bin/` and `cache/` and gave every plugin
its own file. The editor still covers pages, plans, devices and display types
only. The manifest and the plugin files are hand-edited YAML.

Two problems follow:

- A typo in `config/paperboy.yaml` or in `config/plugins/<name>.yaml` shows up
  as a failed start or as a last-valid configuration that keeps running. The
  operator sees the error in the log, not at the field that caused it.
- The manifest holds the UI password and the release token. A hand edit can
  put a literal secret into the file. An editor can keep the `${VAR}`
  reference.

The page, plan, device and display type editors already define the write
rules: same parser as the runtime, hash check with `409`, atomic replace and a
version under `state/history/`. A config editor must use those rules, not a
second set.

## Decision

### 1. One form for the manifest and one for a plugin file

`GET /ui/config` edits `config/paperboy.yaml`:

- `format` is read-only. A change means a migration, not an edit.
- `language`, `timezone` and `defaults.refresh`. The timezone field suggests
  common IANA zones; any valid zone stays possible.
- `firmware.update`. The instance-wide `firmware.version` pin stays a hand-edit
  key; the form does not show it.
- `download.source`, `download.token`, `download.interval`,
  `download.plugin_channel` and `download.firmware_channel`. The section is
  enabled by one switch, because its presence is the opt-in ([ADR-0060](0060-download-from-releases.md)).
- `ui.password` and `ui.hosts`.

`GET /ui/config/plugins` lists `config/plugins/*.yaml`. Its *New plugin*
button opens a dialog with the programs that have no file yet. A name resolves
by the existing rule: `bin/plugins/<name>`, the pin, the highest
`<name>-v<version>` or `PATH` ([ADR-0060](0060-download-from-releases.md)).
The built-in plugin and every name with a file stay out of the list. Without a
program the dialog says so and disables Create.

`GET /ui/config/plugins/<name>` edits one file: `version`, `timeout`, `env` and
`config`. The file name is the plugin name and is not editable. An empty file
or one with comments only is valid and loads the plugin with its default
config ([ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)).
The `version` field is a select: *highest available*, the downloaded
`v<version>` values of that plugin, and a stored pin that no file offers.

Each page shows the relative path in the title line, like the other editors.
The rail groups the manifest and the plugin files under *Configuration*. Both
config entries read *Plugins* in the rail, and the rail marks its entry by a
key, so the release train under *System* never lights up with them.

### 2. Comments and `${VAR}` survive a form save

A form save changes the `yaml.Node` document of the file, not a rewritten
model. Comments stay where they are, and a field the operator did not touch
keeps its text, its spelling and its comment. A duration therefore keeps
`90s` when the form shows it as `1m30s`.

A `${VAR}` reference is never expanded for display or for a log. The form shows
a pure reference, and only the reference: the value stays in the environment.
A literal secret stays out of the form. An empty secret field keeps the stored
value; the operator clears a secret in the file by hand. An unset reference is
a save error, never an empty secret. `$$` stays a literal dollar sign, as the
loader reads it.

Plugin `env` and `config` values show what the file holds: a `${VAR}` reference
or a literal. A plugin knows its own secret keys; per-key secret metadata is
v4.2.

### 3. A read-only `config/` is a state, not an error

v4.0 decided against a read-only mode ([ADR-0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)).
v4.1 revisits that decision for the config editor. The editor probes the
directory with a real write. When the probe fails, the page says *Read-only*
and explains what to change. A save answers `403` with a clear message, never
`500`. The probe file is removed at once and no loader sees it.

A manifest form never leaves an instance without a display type: the manifest
check is separate from the rest of the instance. A broken device file blocks
its own editor, not a manifest save.

### 4. The write rules are the editor's rules

The save validates the staged bytes with the same reader the loader uses:

- `format` must be `4`. A missing or other value is refused with the loader's
  hint to `paperboy migrate`.
- A validation error names its field and leaves the file unchanged.
- A write carries the hash of the file it read and answers `409` when the file
  changed in between. The answer carries the current hash, like the page API.
- A file that does not exist reports no hash, so the form creates it. A new
  manifest starts with `format: 4`. The create page marks itself, and a file
  that appears before the save answers `409` instead of being overwritten.
- The write replaces the file atomically. A read-only tree or a missing
  permission answers `403`, never `500`.
- The content it overwrites goes to `state/history/` with source `ui` before
  the write. A version that cannot be written leaves the file unchanged.
- Identical content adds no version, and an untouched form save writes nothing.
- A failed save shows the submitted fields again, so the operator corrects the
  field the error names instead of retyping the form.

The JSON API sits next to the forms: `GET /api/config`, `PUT /api/config`,
`GET /api/config/plugins`, `GET /api/config/plugins/{name}` and
`PUT /api/config/plugins/{name}`. The forms are server-rendered and post to
`/ui/config` and `/ui/config/plugins/{name}`, so the editor works without
JavaScript.

### 5. No raw text and no history page here

The editor edits the fields it names. A file that does not parse is repaired
by hand, because a raw text editor would be a second write path with its own
secret handling. The history that v4.0 records stays in `state/history/` and
is not shown in this UI; a restore view is issue #525.

## Consequences

- The operator edits the manifest and a plugin file in the browser and sees
  the hint at the field. The files stay the source of truth.
- A form save keeps the comments, the order and every field the operator did
  not touch. The YAML encoder may re-indent the file, so a hand-written
  indentation can change without a change in meaning.
- The form covers the keys it names. A removed key (`plugins:`, a battery
  block) or a syntax error is repaired by hand; the editor cannot reach it.
- A literal secret is still a bad idea. The editor never shows it and keeps it
  when the field stays empty, but the file holds it. `${VAR}` stays the rule.
- A read-only `config/` is now a visible state. The rest of the editor still
  fails with its normal error.
- Plugin configuration keys that the plugin declares are still edited as one
  YAML block. The form from declared keys is v4.2.

## Alternatives rejected

1. **Rewrite the file from the model, like the page editor.** A page is
   written whole by its model. A hand-edited manifest carries comments and
   order that a model would lose, and the migration already edits
   `yaml.Node` for that reason.
2. **A second parser for the editor.** Two validators drift, and the editor
   would accept a file the loader rejects. The loader's checks moved into one
   reader that both use.
3. **A read-only key in `paperboy.yaml`.** A tree that cannot be written
   cannot record the key that says so. The permission is the truth.
4. **A raw text tab.** It duplicates the write path and the secret handling.
   The review removed it; a repaired file is a hand edit.
5. **Per-key secret metadata for plugin configs now.** A plugin declares its
   keys in v4.2; guessing which value is a secret would be wrong today.
