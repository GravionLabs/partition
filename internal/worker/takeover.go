package worker

// The way of the values of a worker.yaml into the store, and what is said about
// the keys that do nothing any more. Both go with the values themselves, one
// release after the store has them.

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// TakeOver returns own, the settings of one worker in the store, with the values
// of its file added. A key for which own or defaults has a value keeps it, since
// that value already counts before the file, and is named in kept.
func (c Config) TakeOver(defaults, own protocol.WorkerValues) (next protocol.WorkerValues, kept []string, err error) {
	next = own
	file := c.moved()
	next.Slots = take(&kept, keySlots, file.Slots, own.Slots, defaults.Slots)
	next.Shares = take(&kept, keyShares, file.Shares, own.Shares, defaults.Shares)
	next.Lend = take(&kept, keyLend, file.Lend, own.Lend, defaults.Lend)
	next.TimeLimit = take(&kept, keyTimeLimit, file.TimeLimit, own.TimeLimit, defaults.TimeLimit)
	next.Grace = take(&kept, keyGrace, file.Grace, own.Grace, defaults.Grace)
	next.Tiers = takeTiers(&kept, file.Tiers, own.Tiers, defaults.Tiers)
	if next.Shares != nil {
		// The slots may be those of the defaults.
		if err := config.CheckShares(*next.Shares, cmp.Or(next.Slots, defaults.Slots)); err != nil {
			return own, nil, err
		}
	}
	if err := config.CheckWorkerValues(next); err != nil {
		return own, nil, err
	}
	return next, kept, nil
}

// take returns what the store holds for one worker after the takeover of file.
func take[T any](kept *[]string, key string, file, own, defaults *T) *T {
	if file == nil {
		return own
	}
	if own != nil || defaults != nil {
		*kept = append(*kept, key)
		return own
	}
	return file
}

func takeTiers(kept *[]string, file, own, defaults map[string]map[string]protocol.TierValues) map[string]map[string]protocol.TierValues {
	next := map[string]map[string]protocol.TierValues{}
	for harness, tiers := range own {
		next[harness] = maps.Clone(tiers)
	}
	for _, harness := range slices.Sorted(maps.Keys(file)) {
		for _, tier := range slices.Sorted(maps.Keys(file[harness])) {
			v, held, fallback := file[harness][tier], own[harness][tier], defaults[harness][tier]
			for _, f := range []struct {
				key            string
				file, defaults string
				own            *string
			}{
				{"model", v.Model, fallback.Model, &held.Model},
				{"effort", v.Effort, fallback.Effort, &held.Effort},
			} {
				switch {
				case f.file == "":
				case *f.own != "" || f.defaults != "":
					*kept = append(*kept, strings.Join([]string{keyTiers, harness, tier, f.key}, "."))
				default:
					*f.own = f.file
				}
			}
			if held == (protocol.TierValues{}) {
				continue
			}
			if next[harness] == nil {
				next[harness] = map[string]protocol.TierValues{}
			}
			next[harness][tier] = held
		}
	}
	if len(next) == 0 {
		return nil
	}
	return next
}

// moved are the values of the file whose place is the store now.
func (c Config) moved() protocol.WorkerValues {
	var out protocol.WorkerValues
	if c.keys[keySlots] {
		out.Slots = &c.Slots
	}
	if c.keys[keyShares] {
		out.Shares = &c.Shares
	}
	if c.keys[keyLend] {
		out.Lend = c.Lend
	}
	if c.keys[keyTimeLimit] {
		out.TimeLimit = durationText(c.TimeLimit)
	}
	if c.keys[keyGrace] {
		out.Grace = durationText(c.Grace)
	}
	for _, h := range c.Harnesses {
		for name, tier := range h.Tiers {
			if tier.Model == "" && tier.Effort == "" {
				continue
			}
			if out.Tiers == nil {
				out.Tiers = map[string]map[string]protocol.TierValues{}
			}
			if out.Tiers[h.Harness] == nil {
				out.Tiers[h.Harness] = map[string]protocol.TierValues{}
			}
			out.Tiers[h.Harness][name] = protocol.TierValues{Model: tier.Model, Effort: tier.Effort}
		}
	}
	return out
}

// durationText writes d as a person does, 1h and not 1h0m0s.
func durationText(d Duration) *string {
	s := time.Duration(d).String()
	if short, ok := strings.CutSuffix(s, "m0s"); ok {
		s = short + "m"
	}
	if short, ok := strings.CutSuffix(s, "h0m"); ok {
		s = short + "h"
	}
	return &s
}

// logGone names the keys of the file that do nothing any more.
func (w *Worker) logGone() {
	var keys []string
	if w.config.MaxSlots {
		keys = append(keys, "max_slots")
	}
	if w.config.Root {
		keys = append(keys, "root")
	}
	for _, h := range w.config.Harnesses {
		if h.Models {
			keys = append(keys, "harnesses["+h.Harness+"].models")
		}
	}
	if len(keys) > 0 {
		w.log.Warn("keys of worker.yaml do nothing any more, delete them: the store takes no path and has the slots and models", "keys", strings.Join(keys, ", "))
	}
}
