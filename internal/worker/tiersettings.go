package worker

// The model and effort of a tier (docs/worker.md): those of the store, for one
// release those worker.yaml still sets, else the built-in ones of the harness.

import (
	"cmp"
	"iter"
	"maps"
	"slices"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// maxTierRefusals keeps the refused settings within what a registration takes
// (register.schema.json).
const maxTierRefusals = 16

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
	if !ok {
		const reason = "worker.yaml has no such harness"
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
	case !config.CheckModel(v.Model):
		model = "the model is not one plain name"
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

// tune returns h with the models and efforts of in and, for a tier without a
// model, the built-in one. The built-in effort goes with the built-in model. h is
// not changed: a session keeps what was in force at its start.
func (w *Worker) tune(h Harness, in inForce) Harness {
	agent := w.agents[h.Harness]
	builtIn, values := agent.tiers(), in.tiers[h.Harness]
	tiers := map[string]Tier{}
	for _, names := range []iter.Seq[string]{maps.Keys(builtIn), maps.Keys(h.Tiers), maps.Keys(values)} {
		for name := range names {
			tier, v := h.Tiers[name], values[name]
			tier.Model, tier.Effort = cmp.Or(v.Model, tier.Model), cmp.Or(v.Effort, tier.Effort)
			// What the arguments name is not named a second time.
			fixedModel, fixedEffort := agent.fixes(h, name)
			if tier.Model == "" && !fixedModel {
				tier.Model = builtIn[name].Model
				if !fixedEffort {
					tier.Effort = cmp.Or(tier.Effort, builtIn[name].Effort)
				}
			}
			tiers[name] = tier
		}
	}
	h.Tiers = tiers
	return h
}

// announced is what a registration says about a harness: the tiers it has with
// in and the efforts the store may choose from.
func (w *Worker) announced(h Harness, in inForce) protocol.Harness {
	agent := w.agents[h.Harness]
	out := protocol.Harness{Harness: h.Harness, Accounts: h.Accounts, Efforts: agent.efforts()}
	_, out.NoTools = agent.(toollessAgent)
	for _, name := range slices.Sorted(maps.Keys(w.tune(h, in).Tiers)) {
		if config.CheckName(name, config.MaxTierNameLength) {
			out.Tiers = append(out.Tiers, name)
		}
	}
	return out
}
