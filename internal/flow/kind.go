package flow

import (
	_ "embed" // for kindPrompt
	"strings"
)

// kindPrompt is added to the prompt of every review from v8 on. Like
// evidencePrompt it is no part of the policy, and it names the field for a
// worker whose shape does not.
//
//go:embed prompts/kind.md
var kindPrompt string

// DefaultV8 is the flow "default" v8. It decides like v7, except that a review
// is asked for the kind of each finding and a fix session is told it. No
// decision depends on the kind.
type DefaultV8 struct{ DefaultV7 }

// Version implements Flow.
func (DefaultV8) Version() int { return 8 }

// Decide implements Flow.
func (f DefaultV8) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// kindScope asks a review of v8 for the kind of its findings.
func kindScope() string { return "\n" + strings.TrimSpace(kindPrompt) + "\n" }
