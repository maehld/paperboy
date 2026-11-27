# 0186: The empty device choice reads "current"

- Status: Accepted
- Date: 2026-11-27
- Supersedes: [ADR 0123](0123-a-sample-device-in-previews.md) (its point 4 and its "editor labels follow `language`" consequence)

## Context

ADR 0123 fills the `enum` of the built-in device arguments with the configured
device ids. It labels the empty value in the configured language: "das Gerät,
das die Seite zeigt" or "the device that shows the page". This label is the
only editor text that follows `language`. The rest of the editor and the enum
keys stay English ([ADR 0031](0031-everything-in-english.md)). One select then
mixes English keys, the operator's device ids and one translated sentence. The
operator reads that as inconsistent.

## Decision

The empty device choice reads a fixed English label, "current". It no longer
follows `language`. The argument description keeps the meaning: "default the
device that shows the page".

## Consequences

- The editor uses one language for its chrome, its keys and this label.
- The German sentence is gone. Nothing else uses `texts.deviceThatShows`.
- A German and an English instance show the same empty choice.
