package demo

import (
	"fmt"
	"time"
)

// EnvClock is the variable that fixes the clock of a demo, an RFC 3339 time: the
// data is loaded relative to it and the dispatcher of the demo stands at it, so
// that the pictures of two runs are the same. Without it a demo goes by the
// clock of the machine. A database that holds no demo never reads it.
const EnvClock = "PARTITION_DEMO_CLOCK"

// Clock returns the time the value of EnvClock names, zero for an empty one.
func Clock(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: not an RFC 3339 time: %q", EnvClock, value)
	}
	return at.UTC(), nil
}

// At sets the start of the demo to a fixed time, and the day of the person to
// the one that began at midnight UTC before it.
func (o Options) At(at time.Time) Options {
	if at.IsZero() {
		return o
	}
	o.Now = at
	o.SinceMidnight = at.Sub(at.Truncate(24 * time.Hour))
	return o
}
