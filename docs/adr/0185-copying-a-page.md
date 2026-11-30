# 0185: Copying a page and its variants

- Status: Accepted, implemented
- Date: 2026-11-30
- Builds on: [ADR-0066](0066-page-and-plan-api.md), [ADR-0068](0068-page-editor-ui.md), [ADR-0073](0073-edit-creates-and-deletes.md), [ADR-0079](0079-rename-config-items.md), [ADR-0110](0110-pages-serve-their-kind-and-name-variants.md), [ADR-0113](0113-a-page-rename-moves-its-variants.md), [ADR-0156](0156-a-title-line-for-the-operator-shell.md)
- Answers: issue #530

## Context

A new page starts empty. A page that is close to an existing one is rebuilt
cell by cell. A rename moves the page file and every variant as one set, but it
cannot keep the original ([ADR-0113](0113-a-page-rename-moves-its-variants.md)).
The operator wants a copy.

A page file owns its title and its `variants` map
([ADR-0110](0110-pages-serve-their-kind-and-name-variants.md)). A variant
carries neither. The editor writes with a hash check, an atomic replace and a
version under `state/history/` ([ADR-0066](0066-page-and-plan-api.md),
[ADR-0073](0073-edit-creates-and-deletes.md)).

## Decision

1. **Copy page… is an action of the page file.** It sits in the title bar before
   Rename. A new page, a variant and a file that does not parse have no copy
   action. A variant belongs to its page, and the page and its variants travel
   as one set ([ADR-0110](0110-pages-serve-their-kind-and-name-variants.md)).
   The action is secondary, so it moves into the overflow menu on a narrow
   screen ([ADR-0156](0156-a-title-line-for-the-operator-shell.md)).
2. **The copy writes a page file and every variant file.** The page file keeps
   its title and its `variants` map, and the variant files keep their labels.
   The copy serves the same display types as the source. A source variant that
   no display type names is copied too, because it is a file of the page.
3. **The endpoint is `POST /api/pages/{name}/copy`.** The body names the new page
   and the hash of the page file the editor read: `{"name": "<new>", "hash":
   "..."}`. The answer names the new page and every written file, like a rename
   ([ADR-0113](0113-a-page-rename-moves-its-variants.md)).
4. **The checks come before the first write.** The source page file must exist.
   The new name must pass `page.ValidName`. The hash must match the page file.
   No target file may exist. The preflight of a rename checks that every source
   is readable and every target directory is writable
   ([ADR-0113](0113-a-page-rename-moves-its-variants.md)). A failed check leaves
   every file in place.
5. **A failed write undoes the files it wrote.** The handler writes the page file
   and the variant files with the atomic write of the editor. A write that fails
   late removes the files of the copy again.
6. **The action copies the saved file, never the draft.** An editor with unsaved
   changes asks for a save first and copies nothing. The editor says so in the
   status line.
7. **A copy keeps no history version.** A copy writes new files and overwrites
   nothing, so no version exists to keep. The source stays unchanged.
8. **The copy is a new page and is in no plan.** No plan file and no device file
   changes. The editor opens the copy and names the source once. The operator
   adds the page in the plan editor.
9. **The editor shows the result.** After the copy the editor opens the new page
   and says that no plan uses it yet. An error shows the reason of the endpoint,
   for example a taken name.

## Alternatives

- **Save as… writes the draft.** The draft differs from the saved file, and the
  browser would send the model. The copy would mix a new file with an unsaved
  state. Rejected: the action copies files, and Save stays the one way to write
  a draft.
- **Copy only the page file and drop the variants map.** The copy would lose its
  text or portrait layouts, and the operator would build them again. Rejected.
- **Copy a variant as a page.** A variant has no title and no map
  ([ADR-0110](0110-pages-serve-their-kind-and-name-variants.md)). The new page
  file would need a guessed title. Rejected.
- **Keep a history version of the source.** The source does not change, and a
  version of the copy has no predecessor to restore. Rejected.
- **Copy from the pages list.** The list has no file open and no hash. The
  editor is the place where the operator sees the page and its variants.
  Deferred.

## Consequences

- The operator duplicates a page and its layouts in one step, and the original
  stays.
- The copy adds files under `config/pages/`. The pages list shows it as a new
  page with the same title.
- The title appears twice until the operator changes one copy. The editor edits
  the title, so the change is a normal save.
- The copy is in no plan. The plan editor adds it to a plan.
- `docs/design/04-operator-ui.md`, `docs/runtime.md` and the API table describe
  the action.
