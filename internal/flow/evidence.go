package flow

import (
	_ "embed" // for evidencePrompt
	"encoding/json"
	"fmt"
	"strings"
)

// evidencePrompt is added to the prompt of every review from v6 on. It is no
// part of the policy: a policy with a review prompt of its own gets it too, so
// the rule never judges a review that was not asked. It also holds the shape,
// for a worker that does not name the field yet.
//
//go:embed prompts/evidence.md
var evidencePrompt string

const (
	// maxCriterion and maxUnproven bound, in characters, what of a review goes
	// into the reason of a handover: one criterion, and all of them.
	maxCriterion = 120
	maxUnproven  = 1000
)

// DefaultV6 is the flow "default" v6. It decides like v5, except that a review
// has to show what it approves: its prompt asks for the evidence for every
// acceptance criterion, and an approval without it, or with a criterion that is
// not met, approves nothing. The review then runs once more; the second such
// approval without another verdict in between hands the item over.
//
// The verdict of a repair session has the same shape and needs no evidence: it
// approves no code.
type DefaultV6 struct{ DefaultV5 }

// Version implements Flow.
func (DefaultV6) Version() int { return 6 }

// Decide implements Flow.
func (f DefaultV6) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// evidenceScope asks a review of v6 for its evidence, and tells the second one
// why the first did not count.
func (d *decider) evidenceScope() string {
	text := "\n" + strings.TrimSpace(evidencePrompt) + "\n"
	if d.st.Unproven != "" {
		text += "\nA review approved this pull request before, and that did not count: " + d.st.Unproven +
			". Review it anew and do not rely on that approval. If yours does not count either, a person has to look.\n"
	}
	return text
}

// unproven follows an approval that does not show that every criterion is met.
// It approves nothing. A new head, a cancelled session, a lost lease or a repair
// in between does not start the count anew; only a verdict that counts does.
func (d *decider) unproven(why string) Decision {
	d.st.Approved = ""
	if first := d.st.Unproven; first != "" {
		return d.handover(CodeCriteriaUnproven, fmt.Sprintf("two reviews approved #%d without showing that every criterion is met; first: %s; then: %s",
			d.st.Pull, first, why))
	}
	d.st.Unproven = why
	return d.review()
}

// lacksEvidence says why the evidence of an approval does not show that every
// criterion is met, or nothing when it does. Evidence of another shape is
// missing evidence: the protocol does not refuse it, since the result would be
// lost with it. Whether the list names every criterion of the issue is not
// known here.
func lacksEvidence(raw json.RawMessage) string {
	var entries []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return "it gave no evidence for the criteria"
	}
	var lacks []string
	for i, entry := range entries {
		var e struct {
			Criterion string `json:"criterion"`
			Met       *bool  `json:"met"`
			Test      string `json:"test"`
			Path      string `json:"path"`
		}
		err := json.Unmarshal(entry, &e)
		name := cut(strings.Join(strings.Fields(e.Criterion), " "), maxCriterion)
		switch {
		case err != nil || name == "" || e.Met == nil:
			lacks = append(lacks, fmt.Sprintf("entry %d of its evidence cannot be read", i+1))
		case !*e.Met:
			lacks = append(lacks, fmt.Sprintf("criterion %q is not met", name))
		case strings.TrimSpace(e.Test) == "" && strings.TrimSpace(e.Path) == "":
			lacks = append(lacks, fmt.Sprintf("criterion %q names neither a test nor a file", name))
		}
	}
	return cut(strings.Join(lacks, ", "), maxUnproven)
}

// cut shortens a text to a number of characters.
func cut(text string, limit int) string {
	if all := []rune(text); len(all) > limit {
		return string(all[:limit]) + " …"
	}
	return text
}
