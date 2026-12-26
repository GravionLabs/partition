package flow

import (
	"slices"
	"time"
)

const (
	// EventPathsAllowed is appended when an admin allows an issue every
	// protected path in the web app; the payload is a PathsAllowed. The
	// dispatcher reads it at the merge, for items of every version.
	EventPathsAllowed = "item.paths_allowed"
	// EventPathsDisallowed takes that back, with the same payload.
	EventPathsDisallowed = "item.paths_disallowed"
)

// PathsAllowed is the payload of EventPathsAllowed and EventPathsDisallowed.
type PathsAllowed struct {
	By  string `json:"by"`
	Via string `json:"via"`
	// BodySHA256 is that of the accepted text the permission is for: another
	// text ends it.
	BodySHA256 string `json:"body_sha256"`
	// At is when the person gave it.
	At time.Time `json:"at"`
}

// DefaultV14 is the flow "default" v14. It decides like v13, except that an
// item handed over because its pull request changes a protected path goes on
// with the merge when an admin allows its issue every path: without another
// review, as long as the head is the approved one.
type DefaultV14 struct{ DefaultV13 }

// Subscribes implements Flow.
func (f DefaultV14) Subscribes() []string {
	return append(slices.Clone(f.DefaultV13.Subscribes()), EventPathsAllowed)
}

// Version implements Flow.
func (DefaultV14) Version() int { return 14 }

// Decide implements Flow.
func (f DefaultV14) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// pathsAllowed asks again for the merge a protected path kept from happening.
// The dispatcher then judges the gates and the permission anew.
func (d *decider) pathsAllowed() Decision {
	if d.ev.Source != SourceDispatcher || d.st.Withdrawn || d.st.Running ||
		d.st.Protected == "" || d.st.Protected != d.st.Approved || d.st.Protected != d.st.Head {
		return d.stay()
	}
	d.st.Protected = ""
	d.leaveMerge()
	dec := d.requestMerge()
	if dec.Step != StepHandover {
		dec.Actions = append(dec.Actions, Action{Kind: ActionResume})
	}
	return dec
}
