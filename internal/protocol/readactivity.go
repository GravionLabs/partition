// GET /v1/activity (docs/read.md): the merges of a period with their time and
// the times of trouble as spans.

package protocol

import (
	"fmt"
	"time"
)

// PathActivity takes since, until and repo.
const PathActivity = "/v1/activity"

// MaxActivityDays is the longest period of a ReadActivity in days.
// MaxActivityPeriod is that in time, with the hour by which days of a time zone
// are longer when the clocks are set back within them.
const (
	MaxActivityDays   = 8
	MaxActivityPeriod = MaxActivityDays*24*time.Hour + time.Hour
)

// The kinds of a ReadSpan.
const (
	SpanBaseRed        = "base_red"
	SpanHandover       = "handover"
	SpanReleaseWaiting = "release_waiting"
	SpanIdle           = "idle"
)

// ReadActivity is the answer of GET /v1/activity.
type ReadActivity struct {
	Version int         `json:"version"`
	Since   time.Time   `json:"since"`
	Until   time.Time   `json:"until"`
	Repo    string      `json:"repo,omitempty"`
	ReadAt  time.Time   `json:"read_at"`
	Merges  []ReadMerge `json:"merges"`
	Spans   []ReadSpan  `json:"spans"`
}

// ReadMerge is one merge of the period, by partition or by hand.
type ReadMerge struct {
	Time   time.Time `json:"time"`
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	// Title is empty for an item accepted before the acceptance carried one.
	Title string `json:"title"`
}

// ReadSpan is a time of trouble. Which of Repo, Number and Title it has
// depends on its kind.
type ReadSpan struct {
	Kind   string `json:"kind"`
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	// Title is that of a handed-over item only.
	Title *string   `json:"title,omitempty"`
	From  time.Time `json:"from"`
	// To is nil while the span lasts.
	To *time.Time `json:"to"`
}

// ValidateReadActivity checks the activity of a period against its schema.
func ValidateReadActivity(data []byte) error {
	if _, err := check("read-activity.schema.json", data); err != nil {
		return fmt.Errorf("read activity: %w", err)
	}
	return nil
}
