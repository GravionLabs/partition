package flow

import (
	_ "embed" // for checkPrompt
	"strings"
)

// checkPrompt is added to the prompt of every implement session from v9 on,
// before the push (withAdded). Like evidencePrompt it is no part of the policy.
// Its points are kinds of findings (protocol.FindingKinds); tests and design are
// left to the skill that holds their rules.
//
//go:embed prompts/check.md
var checkPrompt string

// DefaultV9 is the flow "default" v9. It decides like v8, except that an
// implement session is asked to check its work before it ends: the criteria
// and what reviews find. No decision depends on the check.
type DefaultV9 struct{ DefaultV8 }

// Version implements Flow.
func (DefaultV9) Version() int { return 9 }

// Decide implements Flow.
func (f DefaultV9) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// checkScope asks an implement session of v9 to check its work.
func checkScope() string { return "\n" + strings.TrimSpace(checkPrompt) + "\n" }
