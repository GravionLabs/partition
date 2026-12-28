package report

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// Base is the base branch of a repository that was red in the period.
type Base struct {
	Repo string `json:"repo"`
	// Times counts the times it was red in the period, also one that began
	// before it.
	Times int `json:"red_times"`
	// Red is how long it was red in the period, from when the reader saw it
	// turn red to when it saw it green.
	Red      Seconds `json:"red_seconds"`
	RedAtEnd bool    `json:"red_at_end"`
}

// Flaky is a check that failed and later passed on the same commit in the
// period.
type Flaky struct {
	Repo  string `json:"repo"`
	Check string `json:"check"`
	// Commits are those it did so on, in order.
	Commits []string `json:"commits"`
	// FixSessions are the fix sessions of the period that started for an item
	// while its head, which later passed unchanged, was red.
	FixSessions int `json:"fix_sessions"`
}

// buildBases follows the base of each repository from red to green, in order.
func buildBases(evs []store.Event, period span) ([]Base, error) {
	since := map[string]time.Time{}
	bases := map[string]*Base{}
	// red counts the time from, to as far as it is in the period.
	red := func(repo string, from, to time.Time) *Base {
		c := span{from, to}.clip(period)
		if c.length() <= 0 {
			return nil
		}
		b := bases[repo]
		if b == nil {
			b = &Base{Repo: repo}
			bases[repo] = b
		}
		b.Times++
		b.Red += Seconds(c.length())
		return b
	}
	for _, ev := range evs {
		var p struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		from, isRed := since[p.Repo]
		switch {
		case ev.Type == events.BaseRed && !isRed:
			since[p.Repo] = ev.Time.UTC()
		case ev.Type == events.BaseGreen && isRed:
			red(p.Repo, from, ev.Time.UTC())
			delete(since, p.Repo)
		}
	}
	for repo, from := range since {
		if b := red(repo, from, period.to); b != nil {
			b.RedAtEnd = true
		}
	}
	out := []Base{}
	for _, repo := range slices.Sorted(maps.Keys(bases)) {
		out = append(out, *bases[repo])
	}
	return out, nil
}
