package worker

// The model and effort of a tier that the dispatcher sends (docs/worker.md):
// the worker takes a value only when its file allows it.

import (
	"cmp"
	"maps"
	"slices"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	// maxAllowedModels bounds the models of one harness.
	maxAllowedModels = 64
	// maxTierRefusals keeps the refused settings within what a registration
	// takes (register.schema.json).
	maxTierRefusals = 16
)

// decideTiers takes each sent model and effort on its own. A refused one keeps
// the value before.
func (w *Worker) decideTiers(sent map[string]map[string]protocol.TierValues, before inForce, next *inForce) {
	refused := 0
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		for _, tier := range slices.Sorted(maps.Keys(sent[name])) {
			v, held := sent[name][tier], before.tiers[name][tier]
			modelReason, effortReason := w.tierReasons(name, tier, v)
			out := v
			for _, r := range []struct {
				reason      string
				value, kept *string
			}{{modelReason, &out.Model, &held.Model}, {effortReason, &out.Effort, &held.Effort}} {
				if r.reason == "" {
					continue
				}
				*r.value = *r.kept
				if refused < maxTierRefusals {
					refused++
					next.refused = append(next.refused, protocol.RefusedSetting{
						Key: keyTiers, Reason: cut(name+", tier "+tier+": "+r.reason, protocol.MaxReasonLength),
					})
				}
			}
			if out == (protocol.TierValues{}) {
				continue
			}
			if next.tiers == nil {
				next.tiers = map[string]map[string]protocol.TierValues{}
			}
			if next.tiers[name] == nil {
				next.tiers[name] = map[string]protocol.TierValues{}
			}
			next.tiers[name][tier] = out
		}
	}
}

// tierReasons says why the model and the effort of v are not taken for a tier
// of a harness; empty takes one, also one that is not set.
func (w *Worker) tierReasons(name, tier string, v protocol.TierValues) (model, effort string) {
	h, ok := w.harness(name)
	reason := ""
	switch {
	case !ok:
		reason = "worker.yaml has no such harness"
	case len(h.Models) == 0:
		reason = "worker.yaml sets no models for this harness"
	}
	if reason != "" {
		if v.Model != "" {
			model = reason
		}
		if v.Effort != "" {
			effort = reason
		}
		return model, effort
	}
	agent := w.agents[h.Harness]
	fixedModel, fixedEffort := agent.fixes(h, tier)
	switch {
	case v.Model == "":
	case !slices.Contains(h.Models, v.Model):
		model = "the model is not in models of worker.yaml"
	case fixedModel:
		model = "args of worker.yaml name the model"
	}
	switch {
	case v.Effort == "":
	case !slices.Contains(agent.efforts(), v.Effort):
		effort = "the harness does not know the effort"
	case fixedEffort:
		effort = "args of worker.yaml name the effort"
	}
	return model, effort
}

// cut shortens s to at most limit characters.
func cut(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

// tune returns h with the models and efforts of in. h is not changed: a session
// keeps what was in force at its start.
func (in inForce) tune(h Harness) Harness {
	values := in.tiers[h.Harness]
	if len(values) == 0 {
		return h
	}
	tiers := maps.Clone(h.Tiers)
	if tiers == nil {
		tiers = map[string]Tier{}
	}
	for name, v := range values {
		tier := tiers[name]
		tier.Model, tier.Effort = cmp.Or(v.Model, tier.Model), cmp.Or(v.Effort, tier.Effort)
		tiers[name] = tier
	}
	h.Tiers = tiers
	return h
}

// announced is what a registration says about a harness: the tiers it has with
// in, and, only for one with models, what the store may set.
func (w *Worker) announced(h Harness, in inForce) protocol.Harness {
	out := protocol.Harness{Harness: h.Harness, Accounts: h.Accounts}
	_, out.NoTools = w.agents[h.Harness].(toollessAgent)
	for _, name := range slices.Sorted(maps.Keys(in.tune(h).Tiers)) {
		if config.CheckName(name, config.MaxTierNameLength) {
			out.Tiers = append(out.Tiers, name)
		}
	}
	if len(h.Models) > 0 {
		out.Models, out.Efforts = h.Models, w.agents[h.Harness].efforts()
	}
	return out
}
