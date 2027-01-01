package main

import (
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// waitFor says what an item in the step wait waits for, and until when; empty
// for every other item.
func waitFor(w *protocol.ReadItemWait) string {
	if w == nil {
		return ""
	}
	return fmt.Sprintf("waits until %s for: %s", w.Until.UTC().Format(time.RFC3339), clean(w.Cause))
}
