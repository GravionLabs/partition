package protocol

import "time"

// ReadItemWait is what an item in the step wait waits for, and until when.
type ReadItemWait struct {
	Until time.Time `json:"until"`
	Cause string    `json:"cause,omitempty"`
}
