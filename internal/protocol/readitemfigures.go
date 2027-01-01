package protocol

import "time"

// PathItemFigures is GET /v1/item-figures.
const PathItemFigures = "/v1/item-figures"

// ReadItemFigures is the answer of GET /v1/item-figures: the figures of every
// item the reader may see that partition ever had, by repository and number.
type ReadItemFigures struct {
	Version int `json:"version"`
	// ReadAt is when the figures were worked out.
	ReadAt time.Time        `json:"read_at"`
	Items  []ReadItemFigure `json:"items"`
}

// ReadItemFigure are the figures of one item over its whole time.
type ReadItemFigure struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// StartedAt is the start of the first session, null without one.
	StartedAt *time.Time `json:"started_at"`
	// FinishedAt is when the item was last merged, handed over or closed, null
	// while partition has it.
	FinishedAt *time.Time `json:"finished_at"`
	// WaitSeconds is from an acceptance to the first session after it,
	// WorkedSeconds the time a session ran, LaterWaitsSeconds the rest of the
	// time partition had the item.
	WaitSeconds       int64 `json:"wait_seconds"`
	WorkedSeconds     int64 `json:"worked_seconds"`
	LaterWaitsSeconds int64 `json:"later_waits_seconds"`
	ReviewRounds      int   `json:"review_rounds"`
	// CostUSD is the sum of the known costs, null when none is known.
	CostUSD             *float64 `json:"cost_usd"`
	SessionsWithoutCost int      `json:"sessions_without_cost"`
}

// ValidateReadItemFigures checks the figures of the items against their schema.
func ValidateReadItemFigures(data []byte) error {
	_, err := check("read-item-figures.schema.json", data)
	return err
}
