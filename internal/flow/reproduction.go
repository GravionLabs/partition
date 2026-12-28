package flow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// ReproductionRequired is the value of Policy.Reproduction that asks for it.
const ReproductionRequired = "required"

// maxReproduction bounds, in characters, each value of a reproduction that goes
// into a prompt.
const maxReproduction = 500

// PolicyReproduction is implemented by a flow a policy may ask for a
// reproduction, see Policy.Reproduction. A flow without it does not know the key.
type PolicyReproduction interface {
	PolicyReproduction()
}

// DefaultV10 is the flow "default" v10. It decides like v9, unless the policy
// asks for a reproduction: then the implement session is asked to show that its
// test fails without the fix, a result that names neither that nor why there is
// no test starts one more session, the second such result in a row hands the
// item over, and every review is told what was named and to run the test
// without the fix.
type DefaultV10 struct{ DefaultV9 }

// Version implements Flow.
func (DefaultV10) Version() int { return 10 }

// Decide implements Flow.
func (f DefaultV10) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// PolicyReproduction implements PolicyReproduction.
func (DefaultV10) PolicyReproduction() {}

// reproduces says whether this item has to show a reproduction.
func (d *decider) reproduces() bool {
	return d.version >= 10 && d.policy.Reproduction == ReproductionRequired
}

// readReproduction reads the reproduction of a result, or says what is missing.
// A value of another shape is missing: the protocol does not refuse it, since
// the result would be lost with it.
func readReproduction(raw json.RawMessage) (*protocol.Reproduction, string) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, "its result has no field reproduction"
	}
	var r protocol.Reproduction
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, "its reproduction cannot be read"
	}
	if strings.TrimSpace(r.NoTest) != "" {
		return &protocol.Reproduction{NoTest: cut(r.NoTest, maxReproduction)}, ""
	}
	var lacks []string
	for _, v := range []struct{ name, value string }{{"test", r.Test}, {"command", r.Command}, {"failure", r.Failure}} {
		if strings.TrimSpace(v.value) == "" {
			lacks = append(lacks, v.name)
		}
	}
	if len(lacks) > 0 {
		return nil, fmt.Sprintf("its reproduction lacks %s, and says not why no test can show the bug", strings.Join(lacks, ", "))
	}
	return &protocol.Reproduction{Test: cut(r.Test, maxReproduction), Command: cut(r.Command, maxReproduction),
		Failure: cut(r.Failure, maxReproduction)}, ""
}

// implementReproduction asks an implement session for the reproduction, and
// tells the second one what the first one left out.
func (d *decider) implementReproduction(job *Job) string {
	text := "\n" + d.part(job, partReproduction) + "\n"
	if d.st.Unreproduced != "" {
		text += "\n" + d.part(job, partReproductionAgain, "{reason}", d.st.Unreproduced) + "\n"
	}
	return text
}

// reviewReproduction tells a review what the implement session named. The values
// are quoted as JSON, so none of them ends the block or starts a line of its own.
func (d *decider) reviewReproduction(job *Job) string {
	text := "\n" + d.part(job, partReproductionReview) + "\n"
	if d.st.Settled != "" {
		text += d.part(job, partReproductionAfterConflict) + "\n"
	}
	if d.st.Reproduction == nil {
		return text + "\n" + d.part(job, partReproductionMissing) + "\n"
	}
	data, err := json.MarshalIndent(d.st.Reproduction, "", "  ")
	if err != nil {
		panic(err) // a struct of strings always marshals
	}
	return text + "\n```json\n" + string(data) + "\n```\n"
}

// unreproduced follows an implement session that named no reproduction: one
// more session, told what is missing, and after the second in a row a person.
// Both count against the budget.
func (d *decider) unreproduced(missing string) Decision {
	if first := d.st.Unreproduced; first != "" {
		return d.handover(CodeNoReproduction, fmt.Sprintf("two implement sessions in a row named no reproduction of the bug for #%d; first: %s; then: %s",
			d.st.Pull, first, missing))
	}
	d.st.Unreproduced = missing
	dec := d.start(StepImplement, RoleImplement, d.st.Branch, resultPullRequest, "")
	// A budget that allows no second session is not all a person has to know.
	if h := dec.Handover(); h != nil {
		h.Reason += "; the implement session named no reproduction of the bug: " + missing
	}
	return dec
}
