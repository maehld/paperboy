# 0187: A history view in Maintenance

- Status: Accepted
- Date: 2026-12-01
- Related: ADR 0183 (the role-based instance layout and the v3 migration), ADR 0184 (a config editor), ADR 0066 (the page and plan API), ADR 0047 (configuration reload), issue #525

## Context

Paperboy keeps up to ten versions of every file it writes, with content and metadata under `state/history/` ([ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)). No page shows them. The operator restores a version by reading the JSON and copying the YAML back by hand.

[ADR 0184](0184-a-config-editor.md) point 5 keeps the config editor form-only and names this issue for a restore view. A restore writes a config file, so it needs the rules of an editor save: the same parser, the hash check, the atomic write and a version of the replaced content ([ADR 0066](0066-page-and-plan-api.md)).

## Decision

1. The history view lives in Maintenance. `GET /ui/system/maintenance/history` lists every kind and object with its file, its version count and its newest version, and marks an object whose file is gone. `GET /ui/system/maintenance/history/<kind>/<label>` lists the versions newest first, and `?version=<stamp>` opens one read-only.
2. All six kinds are history objects: `config`, `plugins`, `pages`, `plans`, `devices` and `displays`. The manifest uses the label `paperboy`. Plugin state and the migration snapshots stay out.
3. A restore is a write under the editor rules. The parser of the kind validates the version before the write. The form carries the hash of the file the page showed, so a changed file answers `409`. The replaced content becomes a version with source `ui`, and the write is atomic. A read-only tree answers `403` before anything is written.
4. The check applies the rules of the editor, not only the parser. A display type must pass `validateProfile`, and a device must pass `validateDevice` with a MAC no other device uses. A restore of a device whose display type is gone is refused, like the editor refuses it.
5. A version that does not parse is refused with the parser hint and the file stays. A restore of a deleted object creates its file again, so a page, plan, device or display type comes back.
6. A restore needs no restart. The watcher applies the file like a hand edit ([ADR 0047](0047-config-reload.md)).
7. The cleanup card of Maintenance links an orphaned history directory to its versions, so it is one click from the preview to the restore.

## Consequences

- The operator undoes a save or a delete without a shell. A deleted object comes back from its last version.
- Only files Paperboy wrote have versions. A hand edit has no version, and Git stays the tool for it.
- The read-only view shows the stored file. A literal secret in a version of the manifest or a plugin file is visible there, as it is in the file. The UI password protects the page.
- A restored plugin file is not checked against a program. A file whose program is gone loads and reports the missing program.
- The view follows every parser change. A kind whose parser moves needs the check in `checkHistoryDocument` updated.
- The version stamp stays numeric. It names the file and orders the list.
- The history list reads the metadata of every object. A large instance pays a directory read per object on that page; the page does not poll.
