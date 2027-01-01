package paperboy

import (
	"strconv"
	"time"
)

// idleMA is the current below which the fuel gauge counts as idle: it reports
// in 10 mA steps, so a few milliamps are noise, not charging.
const idleMA = 20

// copyFloat detaches a reading from the sync request, so the stored state never
// shares a pointer with it.
func copyFloat(p *float64) *float64 {
	if p == nil {
		return nil
	}
	value := *p
	return &value
}

// chargeReading is the battery state at one end of a charging episode: the
// state of charge when the hardware has a fuel gauge, else the voltage.
type chargeReading struct {
	Percent *float64 `json:"percent,omitempty"`
	Volts   string   `json:"volts,omitempty"`
}

// chargeEpisode is one stretch of charging (issue #205): Start is the sync that
// saw the charger charging or the gauge current above the idle threshold, End
// the first one that saw neither. A running episode has no End yet; the last
// finished one stays in the state.
type chargeEpisode struct {
	Start  time.Time      `json:"start"`
	From   *chargeReading `json:"from,omitempty"`
	End    time.Time      `json:"end,omitzero"`
	To     *chargeReading `json:"to,omitempty"`
	Source string         `json:"source,omitempty"` // charger or gauge
}

// chargeSource is one charge the card names: the episode the hardware reported
// or the rise the hourly series shows (issue #630).
type chargeSource struct {
	End      time.Time
	From, To *chargeReading
	Inferred bool // the series shows the charge, not a charger state or a gauge
}

// lastChargeOf answers the last finished charge of a device. The charger or
// fuel gauge reports it exactly. Hardware with neither (the E1001) shows a
// charge only as a rise of the hourly battery series, so its newest rise stands
// in without the ends.
func lastChargeOf(st deviceState) (chargeSource, bool) {
	return lastChargeOfFrom(st, st.BatteryHistory)
}

func lastChargeOfFrom(st deviceState, samples []batterySample) (chargeSource, bool) {
	if st.LastCharge != nil && !st.LastCharge.End.IsZero() {
		return chargeSource{End: st.LastCharge.End, From: st.LastCharge.From, To: st.LastCharge.To}, true
	}
	if rise, ok := lastRise(samples); ok {
		return chargeSource{End: rise.End, Inferred: true}, true
	}
	return chargeSource{}, false
}

// charging reports whether a sync's battery reading shows the cell taking
// charge: the charger's own state when the hardware reports one, else the fuel
// gauge current above the idle threshold. The charger state wins because a
// gauge without a percentage says nothing about how far the cell got. Hardware
// with neither shows a charge only as a rise of the series (lastRise).
func charging(b *syncBattery) bool {
	if b == nil {
		return false
	}
	if b.Charging != nil {
		return *b.Charging
	}
	return b.MA != nil && *b.MA > idleMA
}

// trackCharge folds one sync's battery reading into the state: it opens an
// episode when charging starts and closes it with the next reading below the
// threshold, keeping the charge and voltage of both ends. An episode that ends
// while Paperboy is down closes at the next sync, so its age is approximate.
func trackCharge(st *deviceState, b *syncBattery, now time.Time) *batteryChargeRow {
	if b == nil {
		return nil
	}
	reading := chargeReading{Percent: copyFloat(b.Percent), Volts: strconv.FormatFloat(b.Volts, 'f', 2, 64)}
	switch {
	case charging(b) && st.Charge == nil:
		st.Charge = &chargeEpisode{Start: now, From: &reading, Source: chargeSourceName(b)}
	case !charging(b) && st.Charge != nil:
		episode := *st.Charge
		episode.End, episode.To = now, &reading
		if episode.Source != "charger" && episode.Source != "gauge" {
			episode.Source = chargeSourceName(b)
		}
		st.LastCharge, st.Charge = &episode, nil
		return &batteryChargeRow{At: episode.End.UTC(), Start: episode.Start.UTC(), End: episode.End.UTC(),
			From: cloneChargeReading(episode.From), To: cloneChargeReading(episode.To), Source: episode.Source}
	}
	return nil
}

// chargeSourceName names the hardware report of a charge episode. A reading
// with neither a charger state nor a gauge current has no reported source;
// inferred series charges stay derived from the hourly samples (ADR 0293).
func chargeSourceName(b *syncBattery) string {
	if b != nil && b.Charging != nil {
		return "charger"
	}
	if b != nil && b.MA != nil {
		return "gauge"
	}
	return ""
}

// trackBattery folds one sync's battery reading into the state: the charging
// episode (issue #205), the hourly samples and the daily archive (issue #207,
// #236, #558). A charge stays in the series, so the curve shows it. The runtime
// estimate follows only the samples after the last charge (estimateBattery).
func trackBattery(st *deviceState, b *syncBattery, now time.Time, loc *time.Location) batteryPending {
	if b == nil {
		return batteryPending{}
	}
	pending := batteryPending{charge: trackCharge(st, b, now)}
	pending.sample, pending.closeDay = addSample(st, b, now, loc)
	return pending
}
