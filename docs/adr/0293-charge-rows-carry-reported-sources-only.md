# 0293: Charge rows carry reported sources only

- Status: Accepted, implemented
- Date: 2027-01-01
- Amends: point 5 of [ADR 0288](0288-a-daily-jsonl-metric-store.md) (stored charge row source)
- Related: [ADR 0203](0203-a-charge-without-a-gauge-shows-as-a-rise.md) (a charge without a gauge), [ADR 0288](0288-a-daily-jsonl-metric-store.md) (the daily metric store), issue #1026

## Context

ADR 0288 named `charger`, `gauge` or `series` as the source of a finished charge row. The sync opens an episode only from a charger state or a gauge current above the idle threshold. Hardware with neither (for example the E1001) has no such report. Its charge stays a rise of the hourly battery series. Only an old episode without a source that closed on a reading without both fields could write `series`, and that label was not a real reported episode.

The persisted charge history and the source contract must agree. Either the writer records inferred series charges or the stored rows cover reported episodes only.

## Decision

1. **A stored charge row names a reported source only.** The source is `charger` or `gauge`. When an old episode closes without either report, the source stays empty and the field is omitted. The writer never stores `series`.
2. **An inferred charge stays derived.** The reader infers it from the hourly battery samples as in [ADR 0203](0203-a-charge-without-a-gauge-shows-as-a-rise.md). It never appends to the charge stream.
3. **The reader and UI keep the distinction.** `chargeSource` and its `Inferred` flag stay in the reader and card. The stored source does not drive the inference. Old files are not rewritten; an existing row with the former `series` value stays readable.

## Consequences

- The charge stream gains one row per finished episode with a reported charger or gauge source. An old episode without a source can close with an empty source.
- Hardware without a charger state or gauge writes no charge row. Its card line stays an estimate with the series tooltip.
- The Battery view draws bands from stored charge rows. An inferred rise stays in the hourly curve and creates no row.
- The ADR 0288 list of charge sources is narrower; the rest of its store decisions stay.
