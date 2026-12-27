// The issues of the faults of a release candidate (ADR 0008) and of those a
// repair session reports: the line of their body and of their comments by which
// the dispatcher finds them again.

package events

import (
	"fmt"
	"regexp"
	"strconv"
)

// FaultMark is what the dispatcher records in the body of the issue of a fault
// and in a comment about one: the number of the fault in its report, and whose
// report it is.
type FaultMark struct {
	// Release and Candidate are those of the report of a candidate.
	Release, Candidate int
	// Item is the issue whose repair session reported, Write the position of the
	// event that asks for the writes.
	Item  int
	Write int64
	// Fault counts from 1; it is 0 for the comment on the item.
	Fault int
}

// The mark is the first line, so a text further down can not pose as it.
var faultMark = regexp.MustCompile(`^<!-- partition:fault (release|item)=([1-9][0-9]*) fault=([1-9][0-9]*)/([0-9]+) -->(?:\r?\n|$)`)

// String is the line of the mark.
func (m FaultMark) String() string {
	if m.Item > 0 {
		return fmt.Sprintf("<!-- partition:fault item=%d fault=%d/%d -->", m.Item, m.Write, m.Fault)
	}
	return fmt.Sprintf("<!-- partition:fault release=%d fault=%d/%d -->", m.Release, m.Candidate, m.Fault)
}

// SameSource says whether both marks are of one release or one item.
func (m FaultMark) SameSource(of FaultMark) bool {
	return m.Release == of.Release && m.Item == of.Item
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
		if n[i], err = strconv.Atoi(found[i+2]); err != nil {
			return FaultMark{}, false
		}
	}
	if found[1] == "item" {
		return FaultMark{Item: n[0], Write: int64(n[1]), Fault: n[2]}, true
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
