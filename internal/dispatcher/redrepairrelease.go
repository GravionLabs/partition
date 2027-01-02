// The repair of a red base that the dispatcher releases itself (ADR 0017,
// docs/flow.md#the-dispatcher-releases-the-repair). Everything follows from the
// log: the base events, the task of the phase and the records below, so a
// restart repeats nothing.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// RedRepairTracker writes the issues of the repairs of red bases.
type RedRepairTracker interface {
	// CreateProposal creates an issue with the labels and returns its number.
	CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error)
	// FindRedRepair returns the issue of the app whose body starts with mark,
	// 0 when there is none, and whether it is open.
	FindRedRepair(ctx context.Context, repo, mark string) (number int, open bool, err error)
	// WithdrawRedRepair comments on the issue and closes it as not planned.
	WithdrawRedRepair(ctx context.Context, repo string, number int, comment string) error
}

const (
	// redRepairAgain is how long after a repair a check that turns red again
	// only gets a proposal.
	redRepairAgain = 7 * 24 * time.Hour
	// redRepairsTakenBack repairs taken back within redRepairWindow switch the
	// setting off.
	redRepairsTakenBack = 2
	redRepairWindow     = 30 * 24 * time.Hour
	// redRepairBy is who releases such a repair.
	redRepairBy = store.ByDispatcher
)

// redBaseTaskInput is the input of the task of a red base. Where the dispatcher
// releases the repair, the session writes no issue of its own.
func redBaseTaskInput(repairs bool, red events.RedBase) string {
	input := redBaseInput(red)
	if !repairs {
		return input
	}
	return input + "\nIn this repository partition writes and releases the repair issue itself. This replaces what you are " +
		"told about writing: open no issue, comment on none and set no `repair_issue`. Say what you found in the finding " +
		"and the summary, and set `red_cause` to \"flaky\" for a flaky check, \"runner\" for a broken runner, else \"merge\".\n"
}

// repairsDue switches the setting off where too many repairs were taken
// back, takes back the issues of phases that are over before their item
// started, and releases the repair of each current red phase.
func (r redBases) repairsDue(ctx context.Context, set redBaseSettings) error {
	if r.tracker == nil || r.releases.marks == nil {
		return nil
	}
	var failed error
	for _, repo := range set.RedBaseRepositories() {
		if err := r.repairOf(ctx, set, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the repair of the red base of %s: %w", repo, err))
		}
	}
	return failed
}

func (r redBases) repairOf(ctx context.Context, set redBaseSettings, repo string) error {
	latest, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	last := latest[0]
	records, err := r.redRepairRecords(ctx, repo)
	if err != nil {
		return err
	}
	next := nextRedRepair(last, set.Accepting(repo), records)
	// Also with the setting off: a base that is green again takes back what
	// has not started.
	for _, rec := range next.over {
		if err := r.withdrawRedRepair(ctx, rec); err != nil {
			return err
		}
	}
	if !set.RedBaseRepairs(repo) {
		return nil
	}
	if stopped, err := r.stopRedRepairs(ctx, repo, records); err != nil || stopped {
		return err
	}
	switch {
	case next.write:
		return r.writeRedRepair(ctx, set, repo, last, records)
	case next.release != nil:
		// A stop may have come between the record and the release.
		released, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseKey(repo, next.release.Issue, next.release.BodySHA256))
		if err != nil || released != nil {
			return err
		}
		return r.releaseRedRepair(ctx, *next.release)
	}
	return nil
}

// redRepairNext is what the repairs of a base need next.
type redRepairNext struct {
	// over are the repairs of phases that are over and not taken back.
	over []events.RedRepair
	// write says that the current red phase has no issue yet, release is the
	// repair of it that is to be released, unless it was.
	write   bool
	release *events.RedRepair
}

// nextRedRepair decides from the last event of a base and the repairs of all its
// phases. A phase gets one repair: what was proposed or taken back stays so.
func nextRedRepair(last store.Event, accepting bool, records []redRepairRecord) redRepairNext {
	var next redRepairNext
	red := last.Type == events.BaseRed
	var current *redRepairRecord
	for i, rec := range records {
		if red && rec.Phase == last.Key {
			if current == nil {
				current = &records[i]
			}
			continue
		}
		if !rec.Proposed && !rec.withdrawn {
			next.over = append(next.over, rec.RedRepair)
		}
	}
	switch {
	case !red || !accepting:
	case current == nil:
		next.write = true
	case !current.Proposed && !current.withdrawn:
		next.release = &current.RedRepair
	}
	return next
}

// checksToRepair are the failed checks a repair is for: none when the session
// found a flaky check or a broken runner, and none that is known as flaky.
func checksToRepair(cause string, failed []events.FailedCheck, flaky map[string]bool) []events.FailedCheck {
	if cause == "flaky" || cause == "runner" {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(failed), func(c events.FailedCheck) bool { return flaky[c.Name] })
}

// flakyChecks are the names of the checks known as flaky in the repository.
func (r redBases) flakyChecks(ctx context.Context, repo string) (map[string]bool, error) {
	flaky, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, events.CheckFlaky, r.now().Add(-flakyWindow))
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, ev := range flaky {
		var p events.FlakyCheck
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if strings.EqualFold(p.Repo, repo) {
			known[p.Check] = true
		}
	}
	return known, nil
}

type redRepairRecord struct {
	events.RedRepair
	at        time.Time
	withdrawn bool
}

func (r redBases) redRepairRecords(ctx context.Context, repo string) ([]redRepairRecord, error) {
	all, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, events.RedRepairReleased, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []redRepairRecord
	for _, ev := range all {
		rec := redRepairRecord{at: ev.Time}
		if err := json.Unmarshal(ev.Payload, &rec.RedRepair); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(rec.Repo, repo) {
			continue
		}
		withdrawn, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.RedRepairWithdrawnKey(rec.Phase))
		if err != nil {
			return nil, err
		}
		rec.withdrawn = withdrawn != nil
		out = append(out, rec)
	}
	return out, nil
}

func redRepairItem(rec events.RedRepair) store.ItemRef {
	return store.ItemRef{Repo: rec.Repo, Number: rec.Issue, Kind: store.KindIssue}
}

// withdrawRedRepair closes the issue of a phase that is over, unless its item
// has started.
func (r redBases) withdrawRedRepair(ctx context.Context, rec events.RedRepair) error {
	started, err := r.store.ItemStarted(ctx, redRepairItem(rec))
	if err != nil || started {
		return err
	}
	if err := r.tracker.WithdrawRedRepair(ctx, rec.Repo, rec.Issue,
		"The base is green again before the work on this repair started, so partition takes the issue back."); err != nil {
		return err
	}
	return r.appendRedRepair(ctx, events.RedRepairWithdrawn, events.RedRepairWithdrawnKey(rec.Phase), rec)
}

func (r redBases) appendRedRepair(ctx context.Context, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data})
	return err
}

// stopRedRepairs switches the setting off when redRepairsTakenBack repairs
// were taken back within redRepairWindow and since it was last switched off.
func (r redBases) stopRedRepairs(ctx context.Context, repo string, records []redRepairRecord) (bool, error) {
	stops, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, events.RedRepairStopped, time.Time{})
	if err != nil {
		return false, err
	}
	var after int64
	for _, ev := range stops {
		var p events.RedRepairStop
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return false, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if strings.EqualFold(p.Repo, repo) {
			after = ev.Position
		}
	}
	var taken []int
	var newest int64
	for _, rec := range records {
		if rec.Proposed {
			continue
		}
		all, err := r.store.EventsAfter(ctx, redRepairItem(rec.RedRepair), after)
		if err != nil {
			return false, err
		}
		for _, ev := range all {
			if ev.Type == events.ItemReverted && r.now().Sub(ev.Time) <= redRepairWindow {
				taken, newest = append(taken, rec.Issue), max(newest, ev.Position)
				break
			}
		}
	}
	if len(taken) < redRepairsTakenBack {
		return false, nil
	}
	// The setting first: a stop between the two switches it off again.
	if err := r.repairsOff(ctx, repo); err != nil {
		return false, err
	}
	r.log.Warn("repairs of a red base were taken back; the setting red_base_repairs is off until a person switches it on",
		"repo", repo, "issues", taken)
	return true, r.appendRedRepair(ctx, events.RedRepairStopped, repo+"#0/"+events.RedRepairStopped+"/"+strconv.FormatInt(newest, 10),
		events.RedRepairStop{Repo: repo, Issues: taken})
}

// writeRedRepair writes the issue of the current red phase once its task is
// done, and releases it or only proposes it.
func (r redBases) writeRedRepair(ctx context.Context, set redBaseSettings, repo string, red store.Event, records []redRepairRecord) error {
	var base events.RedBase
	if err := json.Unmarshal(red.Payload, &base); err != nil {
		return fmt.Errorf("event %d: %w", red.Position, err)
	}
	// A repair a person named stands.
	named, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventBaseRepair, time.Time{})
	if err != nil {
		return err
	}
	for _, ev := range named {
		var p events.BaseRepaired
		if json.Unmarshal(ev.Payload, &p) == nil && p.Phase == red.Key && p.Via == store.RepairByPerson {
			return nil
		}
	}
	found, done, err := r.redBaseFinding(ctx, set, repo, red, base)
	if err != nil || !done {
		return err
	}
	known, err := r.flakyChecks(ctx, repo)
	if err != nil {
		return err
	}
	failed := checksToRepair(found.cause, base.Failed, known)
	if len(failed) == 0 {
		return nil
	}
	checks := make([]string, len(failed))
	for i, c := range failed {
		checks[i] = c.Name
	}
	proposed, err := r.redAgain(ctx, records, checks, red.Time)
	if err != nil {
		return err
	}
	issue := events.RedRepairIssue(red.Key, base, failed, found.text)
	if proposed {
		issue.Labels = append(issue.Labels, config.ProposalLabel)
	}
	mark := events.RedRepairMark(red.Key)
	number, open, err := r.tracker.FindRedRepair(ctx, repo, mark)
	if err != nil {
		return err
	}
	if number == 0 {
		if number, err = r.tracker.CreateProposal(ctx, repo, issue); err != nil {
			return err
		}
		open = true
	}
	// The hash is that of the text written here: an issue someone edited since
	// gets no mark.
	sum := sha256.Sum256([]byte(issue.Body))
	rec := events.RedRepair{Repo: repo, Phase: red.Key, Issue: number, Checks: checks,
		BodySHA256: hex.EncodeToString(sum[:]), Proposed: proposed}
	if err := r.appendRedRepair(ctx, events.RedRepairReleased, events.RedRepairKey(red.Key), rec); err != nil {
		return err
	}
	r.log.Info("issue of the repair of a red base", "repo", repo, "issue", number, "proposed", proposed)
	if proposed {
		return nil
	}
	if !open {
		return r.appendRedRepair(ctx, events.RedRepairWithdrawn, events.RedRepairWithdrawnKey(red.Key), rec)
	}
	return r.releaseRedRepair(ctx, rec)
}

// releaseRedRepair names the issue as the repair of its phase, so its sessions
// run first, and releases it.
func (r redBases) releaseRedRepair(ctx context.Context, rec events.RedRepair) error {
	err := r.nameRepair(ctx, store.BaseRepairSpec{
		Repo: rec.Repo, Number: rec.Issue, Phase: rec.Phase, Via: events.ReleaseKindRedRepair, By: redRepairBy,
		Key: events.ReleaseKindRedRepair,
	})
	if err != nil {
		return err
	}
	err = r.releases.ReleaseIssue(ctx, events.Release{
		Repo: rec.Repo, Issue: rec.Issue, Kind: events.ReleaseKindRedRepair, BodySHA256: rec.BodySHA256, By: redRepairBy,
		Reason: "the repair of a red base (red_base_repairs)",
	})
	if errors.Is(err, events.ErrReleaseEnded) {
		return nil
	}
	return err
}

// redAgain says whether one of the checks had a repair within redRepairAgain
// before the base turned red at at: from its merge, or from its release when it
// was not merged.
func (r redBases) redAgain(ctx context.Context, records []redRepairRecord, checks []string, at time.Time) (bool, error) {
	for _, rec := range records {
		if rec.Proposed || rec.withdrawn ||
			!slices.ContainsFunc(rec.Checks, func(c string) bool { return slices.Contains(checks, c) }) {
			continue
		}
		since := rec.at
		all, err := r.store.EventsAfter(ctx, redRepairItem(rec.RedRepair), 0)
		if err != nil {
			return false, err
		}
		for _, ev := range all {
			if ev.Type == events.PullMerged || ev.Type == flow.EventMergeDone {
				since = ev.Time
			}
		}
		if at.Sub(since) < redRepairAgain {
			return true, nil
		}
	}
	return false, nil
}

type redFinding struct{ cause, text string }

// redBaseFinding is what the task of the red phase found; done says that it
// ended with a result.
func (r redBases) redBaseFinding(ctx context.Context, set redBaseSettings, repo string, red store.Event, base events.RedBase) (redFinding, bool, error) {
	// The start of a task finds that of the cause again and starts no second
	// one. It starts the task where base.red came after tasksDue of this run, so
	// the input is that of tasksOf.
	ref, _, err := r.startTask(ctx, TaskRequest{
		Kind: flow.KindRedBase, Repo: repo, Cause: red.Key, Input: redBaseTaskInput(set.RedBaseRepairs(repo), base),
	})
	if err != nil {
		return redFinding{}, false, err
	}
	item, err := r.store.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return redFinding{}, false, nil
	}
	if err != nil || item.Step != flow.StepDone {
		return redFinding{}, false, err
	}
	all, err := r.store.EventsAfter(ctx, ref, 0)
	if err != nil {
		return redFinding{}, false, err
	}
	var out redFinding
	for _, ev := range all {
		if ev.Type != flow.EventJobResult {
			continue
		}
		var p struct {
			Summary string `json:"summary"`
			Result  struct {
				Cause    any `json:"red_cause"`
				Findings []struct {
					Text string `json:"text"`
				} `json:"findings"`
			} `json:"result"`
		}
		if json.Unmarshal(ev.Payload, &p) != nil {
			continue
		}
		out.cause, _ = p.Result.Cause.(string)
		text := []string{p.Summary}
		for _, f := range p.Result.Findings {
			text = append(text, f.Text)
		}
		out.text = strings.Join(text, "\n")
	}
	return out, true, nil
}
