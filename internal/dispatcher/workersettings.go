package dispatcher

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// workerSettings are the settings an answer to the worker carries. When they
// cannot be read it is nil and the log says why: an exchange does not fail for
// them.
func (s *storedSettings) workerSettings(r *http.Request, id store.Identity) *protocol.SentSettings {
	stored, err := s.store.WorkerSettings(r.Context(), id.User, id.Worker)
	var sent *protocol.SentSettings
	if err == nil {
		sent, err = holdingValues(stored)
	}
	if err != nil {
		recordOf(r.Context()).context(s.log).Error("settings of the worker are not sent", "exchange", exchange(r), "error", err)
		return nil
	}
	return sent
}

// holdingValues merges the settings of a worker and the defaults, key by key.
// A key this version does not know is left out. A value that does not pass the
// check is an error: an answer with it would be refused.
func holdingValues(stored store.WorkerSettings) (*protocol.SentSettings, error) {
	sent := &protocol.SentSettings{Revision: stored.Revision}
	for _, set := range []struct {
		name  string
		value json.RawMessage
	}{{protocol.SettingWorkerDefaults, stored.Defaults}, {protocol.SettingWorker, stored.Own}} {
		var v protocol.WorkerValues
		if set.value == nil {
			continue
		}
		if err := json.Unmarshal(set.value, &v); err != nil {
			return nil, fmt.Errorf("setting %s: %w", set.name, err)
		}
		// Each on its own: what holds together may not pass, such as shares
		// of the worker above the slots of the defaults, which the worker
		// checks.
		if err := config.CheckWorkerValues(v); err != nil {
			return nil, fmt.Errorf("setting %s: %w", set.name, err)
		}
		out := &sent.WorkerValues
		out.Slots = cmp.Or(v.Slots, out.Slots)
		out.Shares = cmp.Or(v.Shares, out.Shares)
		out.Lend = cmp.Or(v.Lend, out.Lend)
		out.LeanSessions = cmp.Or(v.LeanSessions, out.LeanSessions)
		out.TimeLimit = cmp.Or(v.TimeLimit, out.TimeLimit)
		out.Grace = cmp.Or(v.Grace, out.Grace)
		out.RemoveKeptAfter = cmp.Or(v.RemoveKeptAfter, out.RemoveKeptAfter)
		out.Tiers = mergeTiers(out.Tiers, v.Tiers)
	}
	return sent, nil
}

// mergeTiers puts the values of over on top of those of base, model and effort
// each on their own.
func mergeTiers(base, over map[string]map[string]protocol.TierValues) map[string]map[string]protocol.TierValues {
	for harness, tiers := range over {
		for tier, v := range tiers {
			if base == nil {
				base = map[string]map[string]protocol.TierValues{}
			}
			if base[harness] == nil {
				base[harness] = map[string]protocol.TierValues{}
			}
			held := base[harness][tier]
			base[harness][tier] = protocol.TierValues{Model: cmp.Or(v.Model, held.Model), Effort: cmp.Or(v.Effort, held.Effort)}
		}
	}
	return base
}

// knownWorkerValues is value without the keys that the version before kept in
// the store and this one does not, the paths; its schema refuses them.
func knownWorkerValues(value json.RawMessage) json.RawMessage {
	var v *protocol.WorkerValues
	if json.Unmarshal(value, &v) != nil {
		return value
	}
	known, err := json.Marshal(v)
	if err != nil {
		return value
	}
	return known
}
