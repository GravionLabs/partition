// The figures of a period by a setting (GET /v1/setting-figures, docs/read.md,
// "Figures by a setting") and who set a key of the settings of workers.

package protocol

import (
	"fmt"
	"time"
)

// PathSettingFigures takes the query parameters setting, since, until and repo,
// on the web listener only.
const PathSettingFigures = "/v1/setting-figures"

// ReadSettingFigures is the answer of GET /v1/setting-figures: the groups of
// partition report --by <setting> of the period. A figure that is not known is
// null, never zero.
type ReadSettingFigures struct {
	Version  int                   `json:"version"`
	Setting  string                `json:"setting"`
	Since    time.Time             `json:"since"`
	Until    time.Time             `json:"until"`
	Repo     string                `json:"repo,omitempty"`
	ReadAt   time.Time             `json:"read_at"`
	Items    []ReadSettingItems    `json:"items"`
	Sessions []ReadSettingSessions `json:"sessions"`
}

// ReadSettingItems are the figures of the items for which the setting had one
// value.
type ReadSettingItems struct {
	Value               string       `json:"value"`
	Items               int          `json:"items"`
	Merged              int          `json:"merged_items"`
	ReviewRoundsPerItem *float64     `json:"review_rounds_per_item"`
	HandoverRate        *float64     `json:"handover_rate"`
	CostPerItemUSD      *float64     `json:"cost_usd_per_merged_item"`
	CostSessions        ReadCoverage `json:"cost_per_merged_item_coverage"`
	// SaysLittle marks a group with fewer than 10 merged items.
	SaysLittle bool `json:"says_little"`
}

// ReadSettingSessions are the ended sessions of one role for which the setting
// had one value: the means of those each figure is known for.
type ReadSettingSessions struct {
	Value            string   `json:"value"`
	Role             string   `json:"role"`
	Sessions         int      `json:"sessions"`
	CostUSD          *float64 `json:"mean_cost_usd"`
	InputTokens      *float64 `json:"mean_input_tokens"`
	OutputTokens     *float64 `json:"mean_output_tokens"`
	CacheReadTokens  *float64 `json:"mean_cache_read_tokens"`
	CacheWriteTokens *float64 `json:"mean_cache_write_tokens"`
	StartTokens      *float64 `json:"mean_start_tokens"`

	WithoutCost             int `json:"sessions_without_cost"`
	WithoutInputTokens      int `json:"sessions_without_input_tokens"`
	WithoutOutputTokens     int `json:"sessions_without_output_tokens"`
	WithoutCacheReadTokens  int `json:"sessions_without_cache_read_tokens"`
	WithoutCacheWriteTokens int `json:"sessions_without_cache_write_tokens"`
	WithoutStartTokens      int `json:"sessions_without_start_tokens"`
}

// ValidateReadSettingFigures checks the figures by a setting against their
// schema.
func ValidateReadSettingFigures(data []byte) error {
	if _, err := check("read-setting-figures.schema.json", data); err != nil {
		return fmt.Errorf("read setting figures: %w", err)
	}
	return nil
}

// ListedSetting is a setting as GET /v1/settings lists it.
type ListedSetting struct {
	Setting
	// LeanSessionsSet is who set lean_sessions of the settings of a worker or
	// of the defaults, absent when it is not set.
	LeanSessionsSet *KeySet `json:"lean_sessions_set,omitempty"`
}

// KeySet is who set the value a key has, and when.
type KeySet struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}
