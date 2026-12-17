package paperboy

import "time"

// buttonHoldLong is the press duration from which a button counts as held
// (ADR 0067). The firmware reports the measured time and leaves the threshold
// to the server.
const buttonHoldLong = 700 * time.Millisecond

// roleFirst and roleLast are the page roles of a long press. They never reach
// the wire, which knows only the button roles of ADR 0042.
const (
	roleFirst = "first"
	roleLast  = "last"
)

// held reports whether a press lasted long enough to count as held.
func held(ms int) bool {
	return time.Duration(ms)*time.Millisecond >= buttonHoldLong
}
