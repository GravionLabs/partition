// The issues of the faults of a release candidate (ADR 0008): the line of their
// body and of their comments by which the dispatcher finds them again.

package events

import (
	"fmt"
	"regexp"
	"strconv"
)

// FaultMark is what the dispatcher records in the body of the issue of a fault
// and in a comment about one: the release, the candidate and the number of the
// fault in its report.
type FaultMark struct {
	Release, Candidate, Fault int
}

// The mark is the first line, so a text further down can not pose as it.
var faultMark = regexp.MustCompile(`^<!-- partition:fault release=([1-9][0-9]*) fault=([1-9][0-9]*)/([1-9][0-9]*) -->(?:\r?\n|$)`)

// String is the line of the mark.
func (m FaultMark) String() string {
	return fmt.Sprintf("<!-- partition:fault release=%d fault=%d/%d -->", m.Release, m.Candidate, m.Fault)
}

// ParseFaultMark reads the mark at the start of a text.
func ParseFaultMark(text string) (FaultMark, bool) {
	found := faultMark.FindStringSubmatch(text)
	if found == nil {
		return FaultMark{}, false
	}
	var n [3]int
	for i := range n {
		var err error
		if n[i], err = strconv.Atoi(found[i+1]); err != nil {
			return FaultMark{}, false
		}
	}
	return FaultMark{Release: n[0], Candidate: n[1], Fault: n[2]}, true
}

// FaultIssue is an issue as the tracker holds it.
type FaultIssue struct {
	Number int
	Open   bool
	// Mark is that of an issue the dispatcher wrote, zero for any other.
	Mark FaultMark
}
