package flow

import (
	"bytes"
	"encoding/json"

	"github.com/GravionLabs/partition/internal/protocol"
)

// RepeatReviewChanges is the value of Policy.RepeatReview that narrows the
// review after a fix to the findings and what changed since.
const RepeatReviewChanges = "changes"

// PolicyRepeatReview is implemented by a flow a policy may ask to narrow the
// review after a fix, see Policy.RepeatReview. A flow without it does not know
// the key.
type PolicyRepeatReview interface {
	PolicyRepeatReview()
}

// DefaultV11 is the flow "default" v11. It decides like v10, unless the policy
// narrows the review after a fix: then the review that follows a verdict
// changes is told the commit that verdict was about and its findings, and looks
// at these findings and at what the branch changed since. It needs the same
// evidence, and only the commit it approves is merged.
type DefaultV11 struct{ DefaultV10 }

// Version implements Flow.
func (DefaultV11) Version() int { return 11 }

// Decide implements Flow.
func (f DefaultV11) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// PolicyRepeatReview implements PolicyRepeatReview.
func (DefaultV11) PolicyRepeatReview() {}

// sentBack is what the latest review with the verdict changes left behind.
type sentBack struct {
	// Commit is the commit the review looked at.
	Commit   string             `json:"commit,omitempty"`
	Findings []protocol.Finding `json:"findings,omitempty"`
}

// narrows says whether this item has its reviews after a fix narrowed.
func (d *decider) narrows() bool {
	return d.version >= 11 && d.policy.RepeatReview == RepeatReviewChanges
}

// keepSentBack keeps what the review after the fix is told.
func (d *decider) keepSentBack(r sessionResult) {
	d.st.SentBack = nil
	if d.narrows() {
		d.st.SentBack = &sentBack{Commit: r.Commit, Findings: r.Findings}
	}
}

// repeatScope tells the review after a fix what the one before looked at and
// found. Without both it says nothing, and the review is a full one. The
// findings are quoted as JSON, so none of them ends the block or starts a line
// of its own.
func (d *decider) repeatScope(job *Job) string {
	s := d.st.SentBack
	if !d.narrows() || s == nil || s.Commit == "" || len(s.Findings) == 0 {
		return ""
	}
	text := d.part(job, partRepeatReview, "{commit}", s.Commit)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false) // findings quote code
	enc.SetIndent("", "  ")
	if err := enc.Encode(s.Findings); err != nil {
		panic(err) // findings always marshal
	}
	return "\n" + text + "\n\n```json\n" + data.String() + "```\n"
}
