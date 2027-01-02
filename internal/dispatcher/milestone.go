// The start of a release by a done milestone and the close of a released one
// (ADR 0008). The milestones of every repository with a release section are
// read and what holds them is written to the log for partition release status.
// In a repository that asks for it, a done one starts a release, and one whose
// merges a release brought out is closed on GitHub, the one thing written
// there.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventMilestonesJudged records what holds the open milestones of a repository;
// its payload is a MilestonesJudged. It is written when that changed.
const EventMilestonesJudged = "milestones.judged"

// EventMilestoneClosed records that the dispatcher closed a milestone after a
// release; its payload is a MilestoneClosed.
const EventMilestoneClosed = "milestone.closed"

// MilestoneEvery is the time between two reads of the milestones.
const MilestoneEvery = 5 * time.Minute

// MilestonesJudged is the payload of EventMilestonesJudged: the open milestones
// that hold a Feature or could not be read.
type MilestonesJudged struct {
	Repo       string            `json:"repo"`
	Milestones []JudgedMilestone `json:"milestones"`
}

// MilestoneClosed is the payload of EventMilestoneClosed.
type MilestoneClosed struct {
	Repo      string                `json:"repo"`
	Milestone flow.ReleaseMilestone `json:"milestone"`
	// Release is the number of the release after which it was closed.
	Release int `json:"release"`
}

// JudgedMilestone is one of them; without an error and a holding issue it is
// done. Unclosed says why a done one is still open after a release, in a
// repository whose released milestones are closed.
type JudgedMilestone struct {
	Number   int            `json:"number"`
	Title    string         `json:"title"`
	Holding  []flow.Holding `json:"holding,omitempty"`
	Error    string         `json:"error,omitempty"`
	Unclosed string         `json:"unclosed,omitempty"`
}

// releaseCause is the payload of the request of a release a milestone started.
type releaseCause struct {
	Cause     string                `json:"cause"`
	Milestone flow.ReleaseMilestone `json:"milestone"`
}

// milestoneStore is what the routine of the milestones needs of the store.
type milestoneStore interface {
	appendStore
	eventByKeyStore
	releaseMergeStore
	Pauses(ctx context.Context) (store.Pauses, error)
	// LatestRelease returns the newest release of the repository.
	LatestRelease(ctx context.Context, repo string) (store.Item, error)
	// MilestoneReleased says whether a release of the milestone was requested.
	MilestoneReleased(ctx context.Context, repo, requested string, milestone int) (bool, error)
	StartRelease(ctx context.Context, release store.NewRelease) (ref store.ItemRef, started bool, err error)
	// LastRepoNote returns the last event of the type about the repository.
	LastRepoNote(ctx context.Context, typ, repo string) (int64, json.RawMessage, error)
}

// milestoneHost is what it asks of the code host, as ReleaseHost says.
type milestoneHost interface {
	releaseCommitHost
	Milestones(ctx context.Context, repo, base string) ([]flow.Milestone, error)
	CloseMilestone(ctx context.Context, repo string, number int) error
	Lacking(ctx context.Context, repo, commit string, merges []string) ([]string, error)
}

// milestoneSettings are those of the repositories that it follows.
type milestoneSettings interface {
	ReleaseRepositories() []string
	ReleasePolicy(repo string) (flow.Policy, error)
	StartsByMilestone(repo string) bool
}

// milestoneReads is the routine of the milestones.
type milestoneReads struct {
	store    milestoneStore
	settings func() milestoneSettings
	// host is nil while the dispatcher does not read GitHub.
	host  milestoneHost
	flows *flow.Registry
	now   func() time.Time
	log   *slog.Logger
	// onDefault holds the merges seen on the default branch, which stay there.
	onDefault map[string]bool
}

func (r *milestoneReads) routine() routine {
	// A read of large milestones takes minutes.
	return routine{name: "milestones", every: MilestoneEvery, run: r.startMilestones}
}

// startMilestones reads the milestones of every repository
// with releases. A read of GitHub that fails is logged and tried again at the
// next run; it starts nothing.
func (r *milestoneReads) startMilestones(ctx context.Context) error {
	if r.host == nil {
		return nil
	}
	set := r.settings()
	var failed error
	for _, repo := range set.ReleaseRepositories() {
		if ctx.Err() != nil {
			return errors.Join(failed, ctx.Err())
		}
		now := r.now()
		failed = errors.Join(failed, r.judgeMilestones(ctx, set, repo))
		if took := r.now().Sub(now); took > slowAfter {
			r.log.Warn("a read of the milestones was slow", "repo", repo, "duration", took)
		}
	}
	return failed
}

func (r *milestoneReads) judgeMilestones(ctx context.Context, set milestoneSettings, repo string) error {
	policy, err := set.ReleasePolicy(repo)
	if err != nil {
		r.log.Warn("the milestones cannot be read", "repo", repo, "error", err)
		return nil
	}
	read, err := r.host.Milestones(ctx, repo, policy.Base)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		r.log.Warn("the milestones cannot be read", "repo", repo, "error", err)
		return nil
	}
	slices.SortFunc(read, func(a, b flow.Milestone) int { return a.Number - b.Number })
	if !set.StartsByMilestone(repo) {
		return r.noteMilestones(ctx, repo, read, nil)
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	_, paused := pauses.Covering(repo)
	// Before GitHub is asked about the default branch: while a release is open
	// its merge may still move it.
	var latest *store.Item
	switch item, err := r.store.LatestRelease(ctx, repo); {
	case err == nil:
		latest = &item
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	read, unclosed, err := r.closeMilestones(ctx, repo, read, latest, paused)
	if err != nil {
		return err
	}
	if err := r.noteMilestones(ctx, repo, read, unclosed); err != nil {
		return err
	}
	if paused || latest != nil && !slices.Contains(flow.ReleaseEndSteps(), latest.Step) {
		return nil
	}
	for _, m := range read {
		if !m.Done() {
			continue
		}
		released, err := r.store.MilestoneReleased(ctx, repo, flow.EventReleaseRequested, m.Number)
		if err != nil {
			return err
		}
		if released {
			continue
		}
		started, err := r.startByMilestone(ctx, repo, policy.Base, m)
		if err != nil || started {
			return err
		}
	}
	return nil
}

// closeMilestones closes the done milestones whose merges are all on the
// default branch, once no release is open and the last one ended as released.
// It returns those that are still open and, by number, why a done one is, when
// there was a release at all. A read or a close of GitHub that fails is tried
// again at the next read of the milestones.
func (r *milestoneReads) closeMilestones(ctx context.Context, repo string, read []flow.Milestone,
	latest *store.Item, paused bool) ([]flow.Milestone, map[int]string, error) {
	unclosed := map[int]string{}
	if latest == nil {
		return read, unclosed, nil
	}
	var open []flow.Milestone
	for _, m := range read {
		why, err := r.closeMilestone(ctx, repo, m, latest, paused)
		if err != nil {
			return nil, nil, err
		}
		if why == closedNow {
			continue
		}
		open = append(open, m)
		if why != "" {
			unclosed[m.Number] = why
		}
	}
	return open, unclosed, nil
}

// closedNow is what closeMilestone returns for a milestone that it closed.
const closedNow = "closed"

// closeMilestone closes the milestone if it is released, and returns closedNow
// then, else why a done one stays open.
func (r *milestoneReads) closeMilestone(ctx context.Context, repo string, m flow.Milestone,
	latest *store.Item, paused bool) (string, error) {
	if !m.Done() {
		return "", nil
	}
	if !slices.Contains(flow.ReleaseEndSteps(), latest.Step) {
		return "a release is open", nil
	}
	merges := m.Merges(repo)
	if len(merges) == 0 {
		return "it has no merge in this repository", nil
	}
	lacking, err := r.lackingOnDefault(ctx, repo, merges)
	if err != nil {
		r.log.Warn("a done milestone cannot be checked", "repo", repo, "milestone", m.Number, "error", err)
		return "the default branch cannot be read: " + err.Error(), nil
	}
	if len(lacking) > 0 {
		return "merges that are not released yet", nil
	}
	if latest.Step != flow.StepReleased {
		return "the last release ended as " + latest.Step, nil
	}
	// One close per milestone and release: a person who opens it again keeps it
	// open.
	key := "milestone-closed/" + strings.ToLower(repo) + "/" + strconv.Itoa(m.Number) + "/" + strconv.Itoa(latest.Ref.Number)
	before, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
	if err != nil {
		return "", err
	}
	if before != nil {
		return "it was closed after this release and opened again", nil
	}
	if paused {
		return "new work is paused", nil
	}
	payload, err := json.Marshal(MilestoneClosed{
		Repo: repo, Milestone: flow.ReleaseMilestone{Number: m.Number, Title: m.Title}, Release: latest.Ref.Number,
	})
	if err != nil {
		return "", err
	}
	// The close and its event are no transaction: after a stop between them the
	// milestone is closed and not read again.
	if err := r.host.CloseMilestone(ctx, repo, m.Number); err != nil {
		r.log.Warn("a released milestone cannot be closed", "repo", repo, "milestone", m.Number, "error", err)
		return "the close failed: " + err.Error(), nil
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: EventMilestoneClosed, Key: key, Payload: payload,
	})
	return closedNow, err
}

// lackingOnDefault returns those of the merges that the default branch does not
// hold. Those it holds are kept, as they stay there.
func (r *milestoneReads) lackingOnDefault(ctx context.Context, repo string, merges []string) ([]string, error) {
	unknown := slices.DeleteFunc(slices.Clone(merges), func(c string) bool { return r.onDefault[repo+"@"+c] })
	if len(unknown) == 0 {
		return nil, nil
	}
	lacking, err := r.host.Lacking(ctx, repo, "", unknown)
	if err != nil {
		return nil, err
	}
	for _, c := range unknown {
		if !slices.Contains(lacking, c) {
			r.onDefault[repo+"@"+c] = true
		}
	}
	return lacking, nil
}

// startByMilestone starts the release of a done milestone, unless its merges
// are on the default branch already or the base holds nothing new.
func (r *milestoneReads) startByMilestone(ctx context.Context, repo, base string, m flow.Milestone) (bool, error) {
	warn := func(err error) (bool, error) {
		r.log.Warn("a done milestone cannot be checked", "repo", repo, "milestone", m.Number, "error", err)
		return false, nil
	}
	merges := m.Merges(repo)
	// Those the default branch does not have yet: only they can be waited for.
	var lacking []string
	if len(merges) > 0 {
		var err error
		if lacking, err = r.lackingOnDefault(ctx, repo, merges); err != nil {
			return warn(err)
		}
		if len(lacking) == 0 {
			return false, nil
		}
	}
	commits, err := releaseCommits(ctx, r.store, r.host, repo, base)
	if err != nil {
		return warn(err)
	}
	if len(commits) == 0 {
		return false, nil
	}
	cause := flow.ReleaseMilestone{Number: m.Number, Title: m.Title}
	payload, err := json.Marshal(releaseCause{Cause: "milestone", Milestone: cause})
	if err != nil {
		return false, err
	}
	cause.Merges = lacking
	state, err := json.Marshal(flow.ReleaseState{Milestone: &cause})
	if err != nil {
		return false, err
	}
	release, err := newRelease(r.flows, repo)
	if err != nil {
		return false, err
	}
	release.Milestone, release.Payload, release.State = m.Number, payload, state
	_, started, err := r.store.StartRelease(ctx, release)
	return started, err
}

// noteMilestones writes what holds the milestones and why done ones are not
// closed, when that changed.
func (r *milestoneReads) noteMilestones(ctx context.Context, repo string, read []flow.Milestone, unclosed map[int]string) error {
	note := MilestonesJudged{Repo: repo, Milestones: []JudgedMilestone{}}
	for _, m := range read {
		switch {
		case m.Error != "":
			note.Milestones = append(note.Milestones, JudgedMilestone{Number: m.Number, Title: m.Title, Error: m.Error})
		case m.HasFeature():
			note.Milestones = append(note.Milestones, JudgedMilestone{Number: m.Number, Title: m.Title,
				Holding: m.Holding(), Unclosed: unclosed[m.Number]})
		}
	}
	payload, err := json.Marshal(note)
	if err != nil {
		return err
	}
	position, last, err := r.store.LastRepoNote(ctx, EventMilestonesJudged, repo)
	if err != nil {
		return err
	}
	if last == nil && len(note.Milestones) == 0 {
		return nil
	}
	if last != nil {
		// The store rewrites the JSON, so both are compared as written here.
		var before MilestonesJudged
		if err := json.Unmarshal(last, &before); err != nil {
			return err
		}
		again, err := json.Marshal(before)
		if err != nil {
			return err
		}
		if string(again) == string(payload) {
			return nil
		}
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: EventMilestonesJudged, Payload: payload,
		Key: "milestones/" + strings.ToLower(repo) + "/" + strconv.FormatInt(position, 10),
	})
	return err
}

// leftOfMilestone names the issues of the milestone that are not in the
// candidate at the commit: unfinished ones and those with a merge that neither
// the default branch nor the commit holds.
func (r *Reactor) leftOfMilestone(ctx context.Context, repo, base string, number int, commit string) ([]string, error) {
	m, err := r.releaseHost.Milestone(ctx, repo, base, number)
	if err != nil {
		return nil, err
	}
	if m.Error != "" {
		return nil, errors.New(m.Error)
	}
	var left []string
	add := func(issueRepo string, n int) {
		name := "#" + strconv.Itoa(n)
		if !strings.EqualFold(issueRepo, repo) {
			name = issueRepo + name
		}
		if !slices.Contains(left, name) {
			left = append(left, name)
		}
	}
	for _, h := range m.Holding() {
		add(h.Repo, h.Number)
	}
	var lacking []string
	if merges := m.Merges(repo); len(merges) > 0 {
		if lacking, err = r.releaseHost.Lacking(ctx, repo, "", merges); err != nil {
			return nil, err
		}
	}
	if len(lacking) > 0 {
		if lacking, err = r.releaseHost.Lacking(ctx, repo, commit, lacking); err != nil {
			return nil, err
		}
	}
	for _, i := range m.All() {
		if strings.EqualFold(i.Repo, repo) && !(i.Closed && !i.Completed) &&
			slices.ContainsFunc(i.Merges, func(c string) bool { return slices.Contains(lacking, c) }) {
			add(i.Repo, i.Number)
		}
	}
	return left, nil
}
