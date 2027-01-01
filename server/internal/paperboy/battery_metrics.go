package paperboy

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	batteryHoursRetention   = 30
	batteryDaysRetention    = 366
	batteryChargesRetention = 366
	batteryHoursStream      = "hours"
	batteryDaysStream       = "days"
	batteryChargesStream    = "charges"
)

// batteryMetricRow is one hourly battery sample in the daily store (ADR 0288).
type batteryMetricRow struct {
	At       time.Time `json:"at"`
	Volts    string    `json:"volts,omitempty"`
	Percent  *float64  `json:"percent,omitempty"`
	MAH      *float64  `json:"mah,omitempty"`
	MA       *float64  `json:"ma,omitempty"`
	Charging *bool     `json:"charging,omitempty"`
}

// batteryDayRow is one completed local day's average. At is the local midnight
// in UTC; Day is the local date label.
type batteryDayRow struct {
	At      time.Time `json:"at"`
	Day     string    `json:"day"`
	Percent *float64  `json:"percent,omitempty"`
	Volts   string    `json:"volts,omitempty"`
}

// batteryChargeRow is one finished charging episode reported by a charger
// state or gauge current. At is the end time. Inferred charges never append
// a row (ADR 0293).
type batteryChargeRow struct {
	At     time.Time      `json:"at"`
	Start  time.Time      `json:"start"`
	End    time.Time      `json:"end"`
	From   *chargeReading `json:"from,omitempty"`
	To     *chargeReading `json:"to,omitempty"`
	Source string         `json:"source,omitempty"` // charger or gauge; empty for an old episode without a source
}

// batteryPending carries the rows one sync wants to append after the state
// lock is released.
type batteryPending struct {
	sample   *batteryMetricRow
	charge   *batteryChargeRow
	closeDay string
}

func batteryRelDir(key, stream string) string {
	return filepath.Join(metricDeviceDir, strings.ToUpper(key), "battery", stream)
}

func batteryHourRowFromSample(sample batterySample) batteryMetricRow {
	return batteryMetricRow{At: sample.Time.UTC(), Volts: sample.Volts,
		Percent: copyFloat(sample.Percent), MAH: copyFloat(sample.MAH)}
}

func batterySampleFromRow(row batteryMetricRow) batterySample {
	return batterySample{Time: row.At.UTC(), Volts: row.Volts,
		Percent: copyFloat(row.Percent), MAH: copyFloat(row.MAH)}
}

func (s *Server) appendBatterySample(key string, row batteryMetricRow) {
	if s.metrics == nil {
		return
	}
	row.At = row.At.UTC()
	if err := s.metrics.append(batteryRelDir(key, batteryHoursStream), batteryHoursRetention, row.At, row); err != nil {
		slog.Error("failed to store battery sample", "device", key, "error", err)
	}
}

func (s *Server) appendBatteryDay(key string, row batteryDayRow) {
	if s.metrics == nil {
		return
	}
	row.At = row.At.UTC()
	if err := s.metrics.append(batteryRelDir(key, batteryDaysStream), batteryDaysRetention, row.At, row); err != nil {
		slog.Error("failed to store battery day", "device", key, "error", err)
	}
}

func (s *Server) appendBatteryCharge(key string, row batteryChargeRow) {
	if s.metrics == nil {
		return
	}
	row.At = row.At.UTC()
	if err := s.metrics.append(batteryRelDir(key, batteryChargesStream), batteryChargesRetention, row.At, row); err != nil {
		slog.Error("failed to store battery charge", "device", key, "error", err)
	}
}

// persistBattery appends the battery rows of one sync and writes the daily
// average once after a local day ended. It runs outside the state lock.
func (s *Server) persistBattery(key string, pending batteryPending, loc *time.Location) {
	if pending.sample != nil {
		s.appendBatterySample(key, *pending.sample)
	}
	if pending.charge != nil {
		s.appendBatteryCharge(key, *pending.charge)
	}
	if pending.closeDay == "" {
		return
	}
	if loc == nil {
		loc = time.UTC
	}
	start, err := time.ParseInLocation(metricDayLayout, pending.closeDay, loc)
	if err != nil {
		return
	}
	end := start.AddDate(0, 0, 1)
	samples := s.readBatterySamplesRange(key, start.UTC(), end.UTC())
	if row, ok := batteryDayRowFromSamples(pending.closeDay, samples, loc); ok {
		s.appendBatteryDay(key, row)
	}
}

func (s *Server) readBatterySamples(key string) []batterySample {
	if s.metrics == nil {
		return nil
	}
	var samples []batterySample
	s.metrics.readAll(batteryRelDir(key, batteryHoursStream), func(line []byte) {
		var row batteryMetricRow
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		samples = append(samples, batterySampleFromRow(row))
	})
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].Time.Before(samples[j].Time) })
	return samples
}

func (s *Server) readBatterySamplesRange(key string, from, to time.Time) []batterySample {
	if s.metrics == nil {
		return nil
	}
	var samples []batterySample
	s.metrics.readRange(batteryRelDir(key, batteryHoursStream), from, to, func(line []byte) {
		var row batteryMetricRow
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		samples = append(samples, batterySampleFromRow(row))
	})
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].Time.Before(samples[j].Time) })
	return samples
}

func (s *Server) readBatteryCharges(key string) []batteryChargeRow {
	if s.metrics == nil {
		return nil
	}
	var rows []batteryChargeRow
	s.metrics.readAll(batteryRelDir(key, batteryChargesStream), func(line []byte) {
		var row batteryChargeRow
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		rows = append(rows, row)
	})
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].End.Before(rows[j].End) })
	return rows
}

// readBatteryDays returns the stored daily rows plus any day covered by the
// hourly rows that has no stored row yet, including the current local day.
func (s *Server) readBatteryDays(key string, loc *time.Location, now time.Time) []batteryDay {
	if loc == nil {
		loc = time.UTC
	}
	if s.metrics == nil {
		return nil
	}
	byDay := map[string]batteryDay{}
	s.metrics.readAll(batteryRelDir(key, batteryDaysStream), func(line []byte) {
		var row batteryDayRow
		if err := json.Unmarshal(line, &row); err != nil || row.Day == "" {
			return
		}
		byDay[row.Day] = batteryDay{Day: row.Day, Percent: copyFloat(row.Percent), Volts: row.Volts}
	})
	today := now.In(loc).Format(metricDayLayout)
	delete(byDay, today)
	samples := s.readBatterySamples(key)
	covered := map[string]bool{today: true}
	for _, sample := range samples {
		covered[sample.Time.In(loc).Format(metricDayLayout)] = true
	}
	for day := range covered {
		if _, ok := byDay[day]; ok {
			continue
		}
		if row, ok := batteryDayFromSamples(day, samples, loc); ok {
			byDay[day] = row
		}
	}
	out := make([]batteryDay, 0, len(byDay))
	for _, day := range byDay {
		out = append(out, day)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// batteryDayFromSamples computes the average of one local day.
func batteryDayFromSamples(day string, samples []batterySample, loc *time.Location) (batteryDay, bool) {
	if loc == nil {
		loc = time.UTC
	}
	var percentSum, voltsSum float64
	percentN, voltsN := 0, 0
	for _, sample := range samples {
		if sample.Time.In(loc).Format(metricDayLayout) != day {
			continue
		}
		if sample.Percent != nil {
			percentSum += *sample.Percent
			percentN++
		}
		if volts, ok := parseVoltage(sample.Volts); ok {
			voltsSum += volts
			voltsN++
		}
	}
	if percentN == 0 && voltsN == 0 {
		return batteryDay{}, false
	}
	entry := batteryDay{Day: day}
	if percentN > 0 {
		mean := percentSum / float64(percentN)
		entry.Percent = &mean
	}
	if voltsN > 0 {
		entry.Volts = strconv.FormatFloat(voltsSum/float64(voltsN), 'f', 2, 64)
	}
	return entry, true
}

func batteryDayRowFromSamples(day string, samples []batterySample, loc *time.Location) (batteryDayRow, bool) {
	if loc == nil {
		loc = time.UTC
	}
	entry, ok := batteryDayFromSamples(day, samples, loc)
	if !ok {
		return batteryDayRow{}, false
	}
	dayTime, err := time.ParseInLocation(metricDayLayout, day, loc)
	if err != nil {
		return batteryDayRow{}, false
	}
	return batteryDayRow{At: dayTime.UTC(), Day: entry.Day, Percent: entry.Percent, Volts: entry.Volts}, true
}

// seedBatteryStreams replaces only the battery directory of one device, so
// existing wake rows survive the seed (ADR 0288).
func (m *metricStore) seedBatteryStreams(key string, hours []batteryMetricRow, days []batteryDayRow) error {
	deviceDir := filepath.Join(m.root, metricDeviceDir, strings.ToUpper(key))
	if err := os.MkdirAll(deviceDir, metricDirMode); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(deviceDir, ".battery-")
	if err != nil {
		return err
	}
	moved := false
	defer func() {
		if !moved {
			_ = os.RemoveAll(tmp)
		}
	}()
	if len(hours) > 0 {
		if err := writeMetricDayRows(filepath.Join(tmp, batteryHoursStream), hours,
			func(row batteryMetricRow) time.Time { return row.At }, func(row batteryMetricRow) []byte {
				row.At = row.At.UTC()
				data, _ := json.Marshal(row)
				return data
			}); err != nil {
			return err
		}
	}
	if len(days) > 0 {
		if err := writeMetricDayRows(filepath.Join(tmp, batteryDaysStream), days,
			func(row batteryDayRow) time.Time { return row.At }, func(row batteryDayRow) []byte {
				row.At = row.At.UTC()
				data, _ := json.Marshal(row)
				return data
			}); err != nil {
			return err
		}
	}
	target := filepath.Join(deviceDir, "battery")
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	moved = true
	return nil
}

func writeMetricDayRows[T any](dir string, rows []T, at func(T) time.Time, encode func(T) []byte) error {
	if err := os.MkdirAll(dir, metricDirMode); err != nil {
		return err
	}
	byDay := map[string][][]byte{}
	for _, row := range rows {
		day := at(row).UTC().Format(metricDayLayout)
		byDay[day] = append(byDay[day], encode(row))
	}
	days := make([]string, 0, len(byDay))
	for day := range byDay {
		days = append(days, day)
	}
	sort.Strings(days)
	for _, day := range days {
		path := filepath.Join(dir, day+metricFileSuffix)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, metricFileMode)
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			if err := f.Chmod(metricFileMode); err != nil {
				f.Close()
				return err
			}
		}
		for _, line := range byDay[day] {
			if _, err := f.Write(append(line, '\n')); err != nil {
				f.Close()
				return err
			}
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// migrateBatteryHistory seeds the battery streams from the legacy state fields
// and clears them after a successful seed (ADR 0288).
func (s *Server) migrateBatteryHistory() {
	if s.metrics == nil {
		return
	}
	cfg := s.config()
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	now := s.now()
	today := now.In(loc).Format(metricDayLayout)
	var keys []string
	s.mu.Lock()
	for key, st := range s.state {
		if len(st.BatteryHistory) > 0 || len(st.BatteryDays) > 0 {
			keys = append(keys, key)
		}
	}
	s.mu.Unlock()
	sort.Strings(keys)
	for _, key := range keys {
		s.mu.Lock()
		st := s.state[key]
		var history []batterySample
		var oldDays []batteryDay
		if st != nil {
			history = cloneBatterySamples(st.BatteryHistory)
			oldDays = cloneBatteryDays(st.BatteryDays)
		}
		s.mu.Unlock()
		var hours []batteryMetricRow
		newestSample := time.Time{}
		for _, sample := range history {
			row := batteryHourRowFromSample(sample)
			hours = append(hours, row)
			if row.At.After(newestSample) {
				newestSample = row.At
			}
		}
		sort.SliceStable(hours, func(i, j int) bool { return hours[i].At.Before(hours[j].At) })
		var days []batteryDayRow
		newestDay := ""
		for _, old := range oldDays {
			if old.Day == "" || old.Day == today {
				continue
			}
			dayTime, err := time.ParseInLocation(metricDayLayout, old.Day, loc)
			if err != nil {
				continue
			}
			days = append(days, batteryDayRow{At: dayTime.UTC(), Day: old.Day,
				Percent: copyFloat(old.Percent), Volts: old.Volts})
			if old.Day > newestDay {
				newestDay = old.Day
			}
		}
		sort.SliceStable(days, func(i, j int) bool { return days[i].Day < days[j].Day })
		if len(hours) > 0 || len(days) > 0 {
			if err := s.metrics.seedBatteryStreams(key, hours, days); err != nil {
				slog.Error("failed to seed battery history from state", "device", key, "error", err)
				continue
			}
		}
		s.mu.Lock()
		st = s.state[key]
		if st != nil {
			st.BatteryHistory = nil
			st.BatteryDays = nil
			if newestSample.After(st.BatterySampleAt) {
				st.BatterySampleAt = newestSample
			}
			if newestDay > st.BatteryClosedDay {
				st.BatteryClosedDay = newestDay
			}
		}
		data := s.stateSnapshotLocked(st)
		s.mu.Unlock()
		if err := writeStateFile(deviceStateFile(s.devicesDir, key), data); err != nil {
			slog.Error("failed to save state after battery seed", "device", key, "error", err)
		}
	}
}

// legacyBatterySamples returns the in-memory legacy history for tests that
// still seed the state directly before migration exists.
func legacyBatterySamples(st deviceState) []batterySample {
	if len(st.BatteryHistory) == 0 {
		return nil
	}
	return cloneBatterySamples(st.BatteryHistory)
}

// batterySamplesFor returns the stored samples, falling back to a legacy state
// slice only for callers that never migrated one.
func (s *Server) batterySamplesFor(key string, st deviceState) []batterySample {
	if s.metrics != nil {
		if samples := s.readBatterySamples(key); len(samples) > 0 {
			return samples
		}
	}
	return legacyBatterySamples(st)
}
