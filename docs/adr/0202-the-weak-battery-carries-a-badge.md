# 0202: The weak battery carries a badge and says ca.

- Status: Accepted, implemented
- Date: 2026-12-08
- Related: ADR 0184 (the battery warning names the remaining runtime), ADR 0191 (the device card), ADR 0196 (messages in the status bar)
- Amends: ADR 0184 (the wording of its points 1 and 2)
- Answers: issue #628

## Context

The overview showed a weak battery only as `low` in the power row. An
operator who scans the cards overlooks it. The card already carries a status
badge, so the same place can name the battery state.

The device warning read `Akku schwach – bitte laden – noch ~12 Tage`. The
tilde reads as a technical symbol. German uses `ca.`, English uses `about`.
The phrase `bitte laden` repeats what the badge and the percentage already
say, and it makes the bar longer than necessary.

## Decision

1. **The card header carries a battery badge.** A warning shows `battery low`
   in the warn colour, a critical level shows `battery critical` in the error
   colour. The badge follows the instance language of the operator UI, which
   is English.
2. **A critical card also carries an error border.** The border separates a
   critical level from a warning across the whole grid.
3. **The power row keeps its `low` and `critical` suffix.** The suffix names
   the state next to the percentage, where the operator reads the value.
4. **The warning drops the tilde and the charge request.** With an estimate
   it reads `Akku schwach – noch ca. 2 Tage` or `Battery low – about 2 d
   left`. Without one it reads `Akku schwach` or `Battery low`.
5. **One runtime formatter serves every text.** The warning, the built-in
   status widget and the device editor all name the estimate as `ca. 12 Tage`
   or `about 12 d`, so one duration never gets two spellings.

## Alternatives

- **An icon instead of a badge:** the UI has no icon set, and colour alone
  would not name the state.
- **Only the power row:** that is the present state, and the operator misses
  it while scanning.
- **Sort the cards by battery level:** the order would move under the
  operator, and the grid follows the device order of the configuration.
- **Keep the tilde:** it saves a character, but it reads as a symbol and not
  as the operator's word.
- **Keep `bitte laden`:** the badge and the percentage already carry the
  request, and the shorter bar fits a narrow display.

## Consequences

- A weak battery appears twice on the card: in the header and in the power
  row. That repetition is intended.
- A critical card has a wider left border, so its content moves two pixels.
- `ca.` needs more room than `~`. The composer shrinks the message to the bar
  width as before.
- The overview, the device editor and the battery screenshots change.
