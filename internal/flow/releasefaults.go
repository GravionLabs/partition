// The faults of a release candidate (ADR 0008): the dispatcher writes them as
// issues, the release waits until those are merged or closed and takes the
// next candidate, up to a limit, after which it asks a person.

package flow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// MaxCandidates is the number of candidates with faults after which a release
// asks a person; a continue for those faults allows as many more.
const MaxCandidates = 3

// AsksFaults is the ReleaseState.Asks of a release that asks a person because
// of the faults of the last candidate the limit allows.
const AsksFaults = "faults"

// Results of writing a fault.
const (
	FaultCreated   = "created"
	FaultCommented = "commented"
	// FaultSetAside is a fault that names an issue set aside: nothing was
	// written.
	FaultSetAside = "set_aside"
	// FaultLeft is a fault of a repair session over the limit of its issues:
	// only a comment on the item names it.
	FaultLeft = "left"
)

// Standings of a fault issue.
const (
	IssueOpen     = "open"
	IssueMerged   = "merged"
	IssueSetAside = "set_aside"
)

// FaultState is what was read of a fault issue.
type FaultState struct {
	Issue int `json:"issue"`
	// Open is false for one that is closed or gone.
	Open bool `json:"open,omitempty"`
	// Merges is the number of merges of the item of the issue that stand.
	Merges     int  `json:"merges,omitempty"`
	HandedOver bool `json:"handed_over,omitempty"`
}

// Standing says what became of the issue: merged, when it has a merge since
// the fault was last reported, else open or set aside, that is closed without
// one.
func (f FaultIssue) Standing(s FaultState) string {
	switch {
	case s.Merges > f.Merges:
		return IssueMerged
	case s.Open:
		return IssueOpen
	}
	return IssueSetAside
}

// WrittenFault is what came of one fault of a report.
type WrittenFault struct {
	// Result is one of the Fault results.
	Result    string `json:"result"`
	Issue     int    `json:"issue"`
	Title     string `json:"title,omitempty"`
	Item      int    `json:"item,omitempty"`
	Criterion int    `json:"criterion,omitempty"`
	// Merges are the merges of the issue that stood when it was written.
	Merges int `json:"merges,omitempty"`
}

// FaultsWritten is the answer to ActionWriteFaults.
type FaultsWritten struct {
	Request int64          `json:"request"`
	Faults  []WrittenFault `json:"faults"`
	// Left are the issues of the milestone of the release that are not in the
	// candidate.
	Left []string `json:"left,omitempty"`
	// Error says why not every fault is written.
	Error string `json:"error,omitempty"`
}

// FaultsRead is the answer to ActionReadFaults.
type FaultsRead struct {
	Request int64        `json:"request"`
	Issues  []FaultState `json:"issues"`
	Error   string       `json:"error,omitempty"`
}

// writeFaults asks for the issues of the faults of the report.
func (r Release) writeFaults(item Item, ev Event, st ReleaseState) Decision {
	st.Writing = true
	st.Waiting = "the issues of the faults"
	return r.to(item, ev, st, StepTesting, "", Action{Kind: ActionWriteFaults})
}

// written follows the writing of the faults: a candidate whose only faults were
// set aside before has passed; else it counts, and the release waits for the
// issues or, at the limit, asks a person.
func (r Release) written(item Item, ev Event, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerFaults {
			return stay
		}
		return r.writeFaults(item, ev, st)
	case EventFaultsWritten:
		var written FaultsWritten
		if err := json.Unmarshal(ev.Payload, &written); err != nil || st.Report == nil {
			return stay
		}
		if written.Error != "" {
			st.Waiting = "a write of the issues of the faults that works; the last one failed: " + written.Error
			return r.to(item, ev, st, StepTesting, "", Action{Kind: ActionTimer, Name: TimerFaults, At: ev.Time.Add(ReleaseStartWait).UTC()})
		}
		st.Writing = false
		st.Left = written.Left
		candidate := st.Earlier + 1
		counts := false
		for _, w := range written.Faults {
			i := slices.IndexFunc(st.Faults, func(f FaultIssue) bool { return f.Issue == w.Issue })
			if w.Result == FaultSetAside {
				// The candidate has the fault, so it is waited for when its
				// issue is opened again; it does not count.
				if i >= 0 {
					st.Faults[i].SetAside = true
					st.Faults[i].Candidate, st.Faults[i].Merges = candidate, w.Merges
				}
				continue
			}
			counts = true
			f := FaultIssue{Issue: w.Issue, Title: w.Title, Item: w.Item, Criterion: w.Criterion,
				Open: true, Candidate: candidate, Merges: w.Merges}
			if i < 0 {
				st.Faults = append(st.Faults, f)
				continue
			}
			// The issue keeps what it was written for.
			st.Faults[i].Open, st.Faults[i].SetAside = true, false
			st.Faults[i].Candidate, st.Faults[i].Merges = candidate, w.Merges
		}
		if !counts {
			return r.pass(item, ev, st)
		}
		limit := max(st.Limit, MaxCandidates)
		st.Counted = min(st.Counted+1, limit)
		if st.Counted < limit {
			return r.fix(item, ev, st)
		}
		st.Asks = AsksFaults
		var open []string
		for _, f := range st.Faults {
			if f.Open && !f.SetAside {
				open = append(open, "#"+strconv.Itoa(f.Issue))
			}
		}
		st.Waiting = fmt.Sprintf("a person: the candidate %d has faults and is the last the limit allows; open: %s; "+
			"allow %d more candidates with partition release continue %s, release this one with its faults with "+
			"partition release approve %s %s %s, or end the release with partition release stop %s",
			candidate, strings.Join(open, ", "), MaxCandidates, item.Repo, item.Owner, item.Repo, st.Candidate.Name(), item.Repo)
		return r.to(item, ev, st, StepAsking, "the limit of candidates is reached")
	}
	return stay
}

// fix reads the fault issues the release waits for.
func (r Release) fix(item Item, ev Event, st ReleaseState) Decision {
	st.Waiting = "the read of the fault issues"
	return r.to(item, ev, st, StepFixing, "", Action{Kind: ActionReadFaults})
}

// fixing waits until every fault issue of the candidate is merged or closed.
// Then the next candidate takes a commit with those merges; when none was
// merged, this one goes on.
func (r Release) fixing(item Item, ev Event, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	again := Action{Kind: ActionTimer, Name: TimerFaults, At: ev.Time.Add(ReleaseFaultsWait).UTC()}
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerFaults {
			return stay
		}
		return r.to(item, ev, st, StepFixing, "", Action{Kind: ActionReadFaults})
	case EventFaultsRead:
		var read FaultsRead
		if err := json.Unmarshal(ev.Payload, &read); err != nil {
			return stay
		}
		if read.Error != "" {
			st.Waiting = "a read of the fault issues that works; the last one failed: " + read.Error
			return r.to(item, ev, st, StepFixing, "", again)
		}
		var waiting []string
		var fixed []int
		for i := range st.Faults {
			f := &st.Faults[i]
			state := FaultState{Issue: f.Issue}
			if n := slices.IndexFunc(read.Issues, func(s FaultState) bool { return s.Issue == f.Issue }); n >= 0 {
				state = read.Issues[n]
			}
			standing := f.Standing(state)
			// One that was set aside and is open again, or merged since and not
			// in this candidate, is a fault of this candidate.
			if f.SetAside && (standing == IssueOpen || standing == IssueMerged && !slices.Contains(st.Items, f.Issue)) {
				f.Candidate = st.Earlier + 1
			}
			f.Open, f.SetAside = standing == IssueOpen, standing == IssueSetAside
			switch {
			case f.Candidate != st.Earlier+1:
			case standing == IssueMerged:
				fixed = append(fixed, f.Issue)
			case standing == IssueOpen:
				name := "#" + strconv.Itoa(f.Issue)
				if state.HandedOver {
					name += " (handed over)"
				}
				waiting = append(waiting, name)
			}
		}
		switch {
		case len(waiting) > 0:
			st.Waiting = "the fault issues to be merged or closed: " + strings.Join(waiting, ", ")
			return r.to(item, ev, st, StepFixing, "", again)
		case len(fixed) == 0:
			return r.passed(item, ev, st)
		}
		st.Fixed = fixed
		st.Waiting = "the read of the base"
		return r.to(item, ev, st, StepChoosing, "", Action{Kind: ActionReadBase})
	}
	return stay
}

// pass lets a candidate pass. What was set aside may have been opened again
// since it was read last, so the fault issues are read before.
func (r Release) pass(item Item, ev Event, st ReleaseState) Decision {
	if slices.ContainsFunc(st.Faults, func(f FaultIssue) bool { return f.SetAside }) {
		return r.fix(item, ev, st)
	}
	return r.passed(item, ev, st)
}

// passed takes the candidate on to the preparation; the summary names the
// faults that are set aside, and those a person approved it with.
func (r Release) passed(item Item, ev Event, st ReleaseState) Decision {
	if st.Report != nil {
		st.Summary = summarize(*st.Report)
	}
	var aside, open []string
	for _, f := range st.Faults {
		switch {
		case f.SetAside:
			aside = append(aside, fmt.Sprintf("#%d %s", f.Issue, f.Title))
		case f.Open && st.Approved != "":
			open = append(open, fmt.Sprintf("#%d %s", f.Issue, f.Title))
		}
	}
	if len(open) > 0 {
		st.Summary = cut(st.Summary+" Approved with open faults: "+strings.Join(open, "; ")+".", maxSummary)
	}
	if len(aside) > 0 {
		st.Summary = cut(st.Summary+" Set aside: "+strings.Join(aside, "; ")+".", maxSummary)
	}
	return r.prepare(item, ev, st)
}
