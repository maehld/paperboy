# 0193: *Plugin binaries* names the plugin train page

- Status: Accepted
- Date: 2026-12-02
- Supersedes: the rail entry *Plugins* under *System* in [ADR 0154](0154-split-the-release-trains-and-add-maintenance.md)
- Related: [ADR 0153](0153-an-overview-page-and-a-grouped-rail.md) (the grouped rail), [ADR 0184](0184-a-config-editor.md) (the config editor and its two *Plugins* entries), [ADR 0190](0190-check-the-release-trains-separately.md) (the separate release checks)

## Context

The rail carries two entries that read *Plugins*. Under *Configuration* it
opens `GET /ui/config/plugins`, the files `config/plugins/<name>.yaml` with
their version pin, timeout, `env` and `config` ([ADR 0184](0184-a-config-editor.md)).
Under *System* it opens `GET /ui/system/plugins`, the plugin release check and
the installed programs with their version, download time and file name
([ADR 0154](0154-split-the-release-trains-and-add-maintenance.md)).

The two labels name different things. One page edits settings, the other lists
binaries. An operator who reads the same word twice cannot tell which page holds
what, and the rail gives no hint.

## Decision

1. The entry under *Configuration* keeps its label *Plugins*.
2. The entry under *System* reads *Plugin binaries*. Its page title, its
   breadcrumb, its document title and its entry in the command palette use the
   same name.
3. The rail keeps a key per entry, so exactly one entry lights up at a time. The
   key of the system entry becomes `Plugin binaries`.
4. The route stays `/ui/system/plugins`, and the train keeps the name `plugins`
   in the download form and the release tags.

## Consequences

- The rail, the breadcrumb and the command palette tell the config page from the
  page with the programs.
- No route, state key or release tag changes. Existing links keep working.
- The rail list in ADR 0154 reads *Plugin binaries* from now on. The two config
  entries of ADR 0184 still read *Plugins*.
