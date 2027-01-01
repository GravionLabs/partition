package protocol

import (
	"encoding/json"
	"time"
)

// EndTime is the time at which a cause ends by itself, as a session names it in
// RFC 3339, or empty.
type EndTime string

// UnmarshalJSON reads a time. Anything but a string is no time and no error:
// the result must not be lost.
func (e *EndTime) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) != nil {
		s = ""
	}
	*e = EndTime(s)
	return nil
}

// Time is the time, and whether there is one.
func (e EndTime) Time() (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, string(e))
	return t, err == nil
}
