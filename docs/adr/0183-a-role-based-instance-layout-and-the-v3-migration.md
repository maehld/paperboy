# 0183: A role-based instance layout and the v3 migration

- Status: Accepted, implemented
- Date: 2026-11-29
- Supersedes: the flat instance layout of [ADR-0037](0037-instance-directory-layout.md), the editor backups of [ADR-0073](0073-edit-creates-and-deletes.md), and the cache and inventory paths of [ADR-0060](0060-download-from-releases.md) and [ADR-0090](0090-download-cache-and-inventory.md)
- Amends: [ADR-0020](0020-akkuwarnung-trmnl.md) (the battery warning moves from config to code)
- Answers: issue #512

## Context

Paperboy v3 keeps four kinds of files in one flat directory. `paperboy.yaml`
holds both the instance manifest and one section per plugin. Downloads write
into `plugins/` and `firmware/`, which the docs call operator-owned. The editor
keeps its copies under `state/editor/`, which is config history, not runtime
state. The documentation says that only `state/` is written, but that is no
longer true.

The operator cannot see from a directory name what a loss costs:

- Whether Paperboy writes the file.
- Whether the operator can recreate it.
- Whether it belongs in a backup.

A flat directory also makes a config editor impossible: it would rewrite a
large, hand-edited file for one plugin. A battery threshold in YAML can lower a
safety gate, and a typo can brick a device during a firmware write.

## Decision

### 1. Four roles decide the tree

The test is what a loss means.

| Role | Loss means | Hand-editable | Backup |
|---|---|---|---|
| Config | a decision is gone | yes | yes |
| State | continuity is gone | no | yes |
| Installation | function is gone until a new download or build | no | only hand-built files |
| Cache | only time | no | never |

```text
<dir>/
  config/
    paperboy.yaml
    displays/<name>.yaml
    pages/<name>.yaml
    plans/<name>.yaml
    devices/<id>.yaml
    plugins/<name>.yaml
  state/
    devices/<MAC>.json
    plugins/<name>/state.json, blobs/
    history/<kind>/<label>/
    migrations/v3-<stamp>/
  bin/
    plugins/<name>[-v<version>]
    firmware/<hardware>-v<version>.bin
  cache/
    releases/<train>/cache.json + archive
    tmp/
```

The backup is `config/` and `state/`. Never `cache/`. `bin/` only when it
holds hand-built files. `cache/tmp/` stages downloads: the download client
writes there and renames the finished archive into `cache/releases/`. Other
atomic writes keep their temporary file in the target directory, so a rename
never crosses a filesystem.

### 2. `config/paperboy.yaml` is the manifest

The file holds singletons only and starts with `format: 4`.

- A missing `format` means a v3 instance. Paperboy prints a hint to run
  `paperboy migrate -instance <dir>`.
- A format above 4 means that the instance needs a newer Paperboy.
- A v3 binary rejects the unknown `format`. Both directions fail safe.

`plugins`, `devices`, `display_types`, `server`, `providers`,
`defaults.page_timeout` and `defaults.menu_show_duration` stay rejected with a
hint to the new place.

### 3. One plugin config file per plugin

`config/plugins/<name>.yaml` holds the old section of that plugin: `version`,
`timeout`, `env` and `config`. The file name is the plugin name (`a-z`, `0-9`,
`-`). An empty file or one with comments only loads the plugin with its
default config, like an empty `plugins:` entry in v3. A manifest that still has a `plugins` section fails the start with a hint.

Program resolution: `bin/plugins/<name>` wins, then the pin, then the highest
`<name>-v<version>`, then `PATH`. Downloads extract into `bin/plugins/` and keep
their archives in `cache/releases/plugins/`. Prune and inventory scan `bin/`
only. `config/`, `state/` and `cache/` are not inventories.

### 4. Battery profiles live in code

The warning and the firmware update gate are hardware safety behavior. They
live in code per hardware type, and no instance config can lower them.

| Hardware | Measurement | Warning | Critical | Update gate |
|---|---|---|---|---|
| `sticky` | BQ27220 fuel gauge | 20 % | 10 % | 30 % |
| `e1001` | ADC, percent from the firmware curve | 20 % | 10 % | 30 % |
| `e1003` | ADC, percent from the firmware curve | 20 % | 10 % | 30 % |
| `lcd2004` | mains | none | none | always |
| unknown | voltage, when reported | 3.45 V | 3.3 V | 3.6 V |

A percentage wins. Old firmware without a percentage falls back to the voltage
values of the profile. The hysteresis is 2 percentage points or 0.1 V. The
update gate is a code constant.

`defaults.battery`, every device `battery` block and
`firmware.min_battery_volts` are rejected with a hint. The device file keeps
identity and behavior only. It carries no voltage or SOC values.

The thresholds are not configurable: the firmware maps voltage to percent with
its own fixed curve. A wrong value in YAML is easy and invisible, and a too-low
threshold is dangerous. A different battery pack needs a firmware or profile
change.

### 5. `state/history/` replaces `state/editor/`

Kinds: `config`, `plugins`, `pages`, `plans`, `devices`, `displays`. One
content file and one metadata file per version: time, source (`ui`,
`migration`, `import`), relative path and hash. Retention is 10 versions per
object, one constant. Identical content adds no version. History records
Paperboy writes only; hand edits stay the operator's business. The migration
converts the old `state/editor/` copies into versions with metadata, and
records the files it wrote with the source `migration`. A rename keeps
a version of every file it moves. A restore UI is v4.1. The files are enough
for a manual restore.

### 6. The migration is a command, never automatic

```text
paperboy migrate -instance <dir> [--dry-run] [--with-state]
```

1. Detect the v3 layout.
2. Copy the old config content to `state/migrations/v3-<stamp>/`; with `--with-state` add `state/devices/` and `state/plugins/`.
3. Stage `config/` and `bin/` in a temporary tree below the instance, with
   `yaml.Node`, so comments and `${VAR}` survive.
4. Split `plugins:` into one file per plugin.
5. Remove the battery config from the manifest and from every device file.
6. Validate the staged tree with the v4 loader, without expanding `${VAR}`.
7. Set the `state/migrating` marker, swap the roots, convert the old editor
   copies to history and record the migration writes, then remove the marker.
8. Print a report: moved files, split plugins, battery devices with their
   hardware profile, skipped files, snapshot path.

The snapshot comes before the validation, so a validation failure keeps it.
Without `--with-state` it holds the config content. With `--with-state` it
also holds the two continuity directories. The migration does not touch
`state/devices/` or `state/plugins/`, so the flag is an extra safety copy.
`cache/` is never copied. `--dry-run` prints the plan and writes nothing. A second run says
"already format 4", and a remaining `state/migrating` marker fails both the
server and the command with the file to remove. The `state/migrating` marker
stops a server from starting on a half-moved instance.

### 7. The flag is `-instance`

`-instance <dir>` names the instance directory. `-config` stays as an alias for
one release and logs a deprecation. The container mounts `/instance` and sets
`WORKDIR /instance`. The container keeps the four volumes separate, so a
backup copies `config/` and `state/` and never `cache/`.

## Consequences

- A backup, a container mount and a support question name `config/` and
  `state/`.
- The manifest stays small and hand-editable, and a later config editor
  rewrites one plugin file at a time.
- A wrong battery value can no longer lower a safety gate.
- **Breaking change:** every v3 instance needs one migration run. The release
  notes name the steps.
- A read-only `config/` is not a supported mode in v4.0. The issue owner
  decided against a detection mode; an editor write fails with its normal
  error instead of a special read-only state.
- `bin/` already belongs to the build scripts, so an instance at the repository
  root shares that name. A development instance uses the same `.gitignore`
  entries as production.

## Alternatives rejected

1. **Keep the flat tree and add prefixes.** `plugins/` would still mix programs
   and plugin config, and a backup would still need a file list.
2. **Automatic migration at startup.** A server that moves files on start can
   leave a half-moved tree when it crashes. The operator must stop it anyway.
3. **Configurable battery thresholds with a clamp.** A clamp picks a magic
   lower bound per hardware, and the YAML still suggests that the value matters.
4. **A history of every file write.** Paperboy cannot see hand edits, and a
   watcher would record the operator's own work as if Paperboy did it.
5. **`install/` instead of `bin/`.** `bin/` is the common name and already the
   build output of this repository.
