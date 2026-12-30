package paperboy

// batteryDay is the daily average of the hourly samples. The device editor
// draws a year of them after the hourly month (issue #558).
type batteryDay struct {
	Day     string   `json:"day"`               // local date, e.g. "2026-12-03"
	Percent *float64 `json:"percent,omitempty"` // mean state of charge, if the gauge reports one
	Volts   string   `json:"volts,omitempty"`   // mean cell voltage
}
