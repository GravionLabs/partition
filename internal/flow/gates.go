package flow

import (
	"fmt"
	"slices"
	"strings"
)

// Names of the gates.
const (
	GateChecksGreen    = "checks-green"
	GateApprovedCommit = "approved-commit"
)

// Facts are what a gate judges: the head of the pull request, the conclusion
// of its checks ("" while they run) and the commit a review approved.
type Facts struct {
	Head     string `json:"head"`
	Checks   string `json:"checks,omitempty"`
	Approved string `json:"approved,omitempty"`
}

// Gate is a named condition. It returns whether it holds and, when not, why.
type Gate func(Facts) (ok bool, reason string)

// gates is the registry of the gates; flows and the policy refer to them by
// name.
var gates = map[string]Gate{
	GateChecksGreen: func(f Facts) (bool, string) {
		switch f.Checks {
		case "success":
			return true, ""
		case "":
			return false, "the checks of " + f.Head + " have not completed"
		default:
			return false, "the checks of " + f.Head + " ended " + f.Checks
		}
	},
	GateApprovedCommit: func(f Facts) (bool, string) {
		if f.Approved == "" {
			return false, "no review approved a commit"
		}
		if f.Approved != f.Head {
			return false, "the review approved " + f.Approved + ", the head is " + f.Head
		}
		return true, ""
	},
}

// GateNames returns the names of the registered gates, sorted.
func GateNames() []string {
	names := make([]string, 0, len(gates))
	for name := range gates {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// PolicyGates implements PolicyGates: a policy may add every registered gate
// to the merge of the default flow.
func (Default) PolicyGates() []string { return GateNames() }

// CheckGates judges the facts by the named gates in order. It returns the
// reasons of every gate that does not hold; an unknown name is an error.
func CheckGates(names []string, f Facts) (ok bool, reason string, err error) {
	var reasons []string
	for _, name := range names {
		gate, known := gates[name]
		if !known {
			return false, "", fmt.Errorf("flow: unknown gate %q", name)
		}
		if held, why := gate(f); !held {
			reasons = append(reasons, name+": "+why)
		}
	}
	return len(reasons) == 0, strings.Join(reasons, "; "), nil
}
