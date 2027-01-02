// The faults of a release candidate (ADR 0008): the issues and comments the
// dispatcher writes for them, with the code of faultwriting.go, and the read of
// those issues.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventFaultRecorded records which issue belongs to a fault of a release, once
// per fault; its payload is a faultRecord.
const EventFaultRecorded = "release.fault_recorded"

// faultRelease is what the writing and reading of fault issues need of a
// release.
type faultRelease struct {
	policy  flow.Policy
	state   flow.ReleaseState
	log     []store.Event
	stopped bool
}

func (r *Reactor) faultRelease(ctx context.Context, held store.Held, ref store.ItemRef) (faultRelease, error) {
	var out faultRelease
	if r.releaseHost == nil {
		return out, errNoCodeHost
	}
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(item.Policy, &out.policy); err != nil {
			return err
		}
		if err := json.Unmarshal(item.State, &out.state); err != nil {
			return err
		}
		out.log, err = r.store.EventsAfterTx(ctx, tx, ref, 0)
		// A stop that no flow has decided yet counts as well.
		out.stopped = slices.Contains(flow.ReleaseEndSteps(), item.Step) || slices.ContainsFunc(out.log, func(e store.Event) bool {
			return e.Source == store.SourceDispatcher && e.Type == flow.EventReleaseStop
		})
		return err
	})
	return out, err
}

// merges counts the merges of items that stand. The log knows those the source
// or the dispatcher saw; the base knows one the source has not read yet.
type merges struct {
	r     *Reactor
	ref   store.ItemRef
	base  string
	read  bool
	items []flow.ReleaseCommit
}

// of returns the merges of the item of an issue, and whether it is handed over.
// For an issue that is closed without a merge in the log, the base is asked.
func (m *merges) of(ctx context.Context, issue int, open bool, baseline int) (int, bool, error) {
	ref := store.ItemRef{Repo: m.ref.Repo, Number: issue, Kind: store.KindIssue}
	history, err := m.r.store.EventsAfter(ctx, ref, 0)
	if err != nil {
		return 0, false, err
	}
	pulls := map[int]bool{}
	reverted := false
	for _, e := range history {
		switch {
		case e.Source == store.SourceDispatcher && e.Type == events.ItemReverted:
			clear(pulls)
			reverted = true
		case e.Source == events.SourceGitHub && e.Type == events.PullMerged,
			e.Source == store.SourceDispatcher && e.Type == flow.EventMergeDone:
			var p struct {
				Pull int `json:"pull"`
			}
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return 0, false, fmt.Errorf("event %d: %w", e.Position, err)
			}
			pulls[p.Pull] = true
		}
	}
	handedOver := false
	item, err := m.r.store.GetItem(ctx, ref)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return 0, false, err
	default:
		handedOver = item.Step == flow.StepHandover
	}
	n := len(pulls)
	// The commit of a merge that was taken back stays on the base.
	if open || n > baseline || reverted {
		return n, handedOver, nil
	}
	if !m.read {
		if m.items, err = releaseCommits(ctx, m.r.store, m.r.releaseHost, m.ref.Repo, m.base); err != nil {
			return 0, false, err
		}
		m.read = true
	}
	found := 0
	for _, c := range m.items {
		if c.Item == issue {
			found++
		}
	}
	return max(n, found), handedOver, nil
}

// readFaults reads how far the fault issues of a release are.
func (r *Reactor) readFaults(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.FaultsRead {
	answer := flow.FaultsRead{Request: q.Request, Issues: []flow.FaultState{}}
	err := func() error {
		release, err := r.faultRelease(ctx, held, ref)
		if err != nil {
			return err
		}
		known := make([]int, len(release.state.Faults))
		for i, f := range release.state.Faults {
			known[i] = f.Issue
		}
		found, err := r.releaseHost.FaultIssues(ctx, ref.Repo, events.FaultMark{Release: ref.Number}, time.Time{}, known)
		if err != nil {
			return err
		}
		m := &merges{r: r, ref: ref, base: release.policy.Base}
		for _, f := range release.state.Faults {
			open := isOpen(found, f.Issue)
			n, handedOver, err := m.of(ctx, f.Issue, open, f.Merges)
			if err != nil {
				return err
			}
			answer.Issues = append(answer.Issues, flow.FaultState{Issue: f.Issue, Open: open, Merges: n, HandedOver: handedOver})
		}
		return nil
	}()
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// errNoFaultsAnyMore says that the release was stopped or went on.
var errNoFaultsAnyMore = errors.New("the release does not write faults any more")

// writeFaults writes each fault of the report that has no record yet as an
// issue or a comment.
func (r *Reactor) writeFaults(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.FaultsWritten {
	answer := flow.FaultsWritten{Request: q.Request, Faults: []flow.WrittenFault{}}
	err := func() error {
		release, err := r.faultRelease(ctx, held, ref)
		if err != nil {
			return err
		}
		st := release.state
		if release.stopped || st.Report == nil {
			return errNoFaultsAnyMore
		}
		list, err := r.releaseFaults(ctx, held, ref, release)
		if err != nil {
			return err
		}
		if answer.Faults, err = r.writeFaultList(ctx, held, list); err != nil {
			return err
		}
		// The faults may end in the question to a person, who approves this
		// candidate without another one.
		answer.Left, err = r.notInCandidate(ctx, ref.Repo, release.policy.Base, st.Milestone, st.Commit)
		return err
	}()
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// releaseFaults are the faults of the report of the current candidate as the
// dispatcher writes them.
func (r *Reactor) releaseFaults(ctx context.Context, held store.Held, ref store.ItemRef, release faultRelease) (faultList, error) {
	st := release.state
	candidate := st.Earlier + 1
	said := fmt.Sprintf("The test of candidate %d of release %d", candidate, ref.Number)
	list := faultList{
		ref: ref, mark: events.FaultMark{Release: ref.Number, Candidate: candidate}, event: EventFaultRecorded,
		found: said + " found this, and the partition dispatcher wrote it. It is not released: a person reads it and " +
			"marks it ready, or closes it to set the fault aside for this release.",
		seen: said + " saw this fault.", criterion: "The steps above give what was expected.",
	}
	var err error
	if list.records, err = faultRecords(release.log, list); err != nil {
		return list, err
	}
	// The issues of the release and those the faults name.
	var known []int
	for _, f := range st.Faults {
		known = append(known, f.Issue)
	}
	for _, f := range st.Report.Faults {
		if f.Issue > 0 && !slices.Contains(known, f.Issue) {
			known = append(known, f.Issue)
		}
		list.faults = append(list.faults, candidateFault(f))
	}
	since := time.Time{}
	if len(release.log) > 0 {
		since = release.log[0].Time.Add(-runSearchMargin)
	}
	if list.issues, err = r.releaseHost.FaultIssues(ctx, ref.Repo, list.mark, since, known); err != nil {
		return list, err
	}
	list.ready = func(ctx context.Context) error {
		now, err := r.faultRelease(ctx, held, ref)
		if err == nil && now.stopped {
			err = errNoFaultsAnyMore
		}
		return err
	}
	m := &merges{r: r, ref: ref, base: release.policy.Base}
	list.place = func(ctx context.Context, fault reportedFault, _ []flow.WrittenFault) (placedFault, error) {
		return placeReleaseFault(ctx, st, fault, list.issues, m)
	}
	return list, nil
}

// placeReleaseFault says what becomes of a fault: a comment on the open issue
// it names, nothing for one that is set aside, else a new issue.
func placeReleaseFault(ctx context.Context, st flow.ReleaseState, fault reportedFault, found []events.FaultIssue, m *merges) (placedFault, error) {
	if fault.named > 0 {
		own := slices.IndexFunc(st.Faults, func(f flow.FaultIssue) bool { return f.Issue == fault.named })
		open := isOpen(found, fault.named)
		n, _, err := m.of(ctx, fault.named, open, baselineOf(st, own))
		if err != nil {
			return placedFault{}, err
		}
		standing := flow.IssueSetAside
		if own >= 0 {
			standing = st.Faults[own].Standing(flow.FaultState{Issue: fault.named, Open: open, Merges: n})
		} else if open {
			standing = flow.IssueOpen
		}
		switch {
		case standing == flow.IssueOpen:
			return placedFault{result: flow.FaultCommented, issue: fault.named, merges: n}, nil
		case standing == flow.IssueSetAside && own >= 0:
			return placedFault{result: flow.FaultSetAside, issue: fault.named, merges: n}, nil
		}
		// Fixed by a merge, or an issue nobody can work on: a new fault.
	}
	// One that may be a fault set aside is proposed with a link to it.
	placed := placedFault{result: flow.FaultCreated}
	for _, f := range st.Faults {
		if !f.SetAside || fault.item <= 0 || fault.criterion <= 0 || f.Item != fault.item || f.Criterion != fault.criterion {
			continue
		}
		// It may have been opened again since it was read last.
		open := isOpen(found, f.Issue)
		n, _, err := m.of(ctx, f.Issue, open, f.Merges)
		if err != nil {
			return placedFault{}, err
		}
		if f.Standing(flow.FaultState{Issue: f.Issue, Open: open, Merges: n}) == flow.IssueSetAside {
			placed.like = f.Issue
		}
	}
	return placed, nil
}

func baselineOf(st flow.ReleaseState, i int) int {
	if i < 0 {
		return 0
	}
	return st.Faults[i].Merges
}

// candidateFault is a fault of the test of a candidate with its sections.
func candidateFault(f protocol.CandidateFault) reportedFault {
	return reportedFault{
		title: f.Title, item: f.Item, criterion: f.Criterion, named: f.Issue,
		sections: []faultSection{
			{"Steps", f.Steps, faultSteps}, {"Expected", f.Expected, faultText}, {"Observed", f.Observed, faultText},
		},
	}
}
