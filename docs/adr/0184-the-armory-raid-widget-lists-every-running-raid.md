# 0184: The armory raid widget lists every running raid

- Status: Accepted, implemented
- Date: 2026-11-30
- Builds on: ADR 0181 (a World of Warcraft character from two APIs)
- Answers: issue #520

## Context

Raider.IO returns the current expansion's raids, one entry per slug, each with
its progress per difficulty. A character in Midnight has three running raids:
the main tier, a one-boss side raid and a one-boss lair. The widget showed one
tier with three difficulty rows. The other raids stayed invisible, and the
reader could not see where the character stands.

## Decision

The `raid` widget lists every running raid of the current expansion. One row
shows the raid's display name and the highest difficulty with at least one
kill; without a kill it shows the normal difficulty. The main tier, the raid
with the most bosses, comes first. An ended or not-started raid stays out. The
names and windows come from Raider.IO's static raid data, cached for a day. A
cell shows the rows that fit.

The text value `raid-progress` sums the kills and bosses of the running raids
on the highest difficulty with a kill, or on normal without one.

## Consequences

One cell shows all current content without a second widget. Rows grow shorter
with the number of raids. A raid that Raider.IO adds before the cached catalog
expires appears with its capitalized slug for up to a day. The plugin makes a
third request per expansion, cached for a day.
