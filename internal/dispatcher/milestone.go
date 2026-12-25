// The start of a release by a done milestone (ADR 0008). The milestones of
// every repository with a release section are read, what holds them is written
// to the log for partition release status, and in a repository that asks for it
// a done one starts a release. Nothing is written to GitHub.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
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

// MilestoneEvery is the time between two reads of the milestones of a
// repository.
const MilestoneEvery = 5 * time.Minute

// MilestonesJudged is the payload of EventMilestonesJudged: the open milestones
// that hold a Feature or could not be read.
type MilestonesJudged struct {
	Repo       string            `json:"repo"`
	Milestones []JudgedMilestone `json:"milestones"`
}

// JudgedMilestone is one of them; without an error and a holding issue it is
// done.
type JudgedMilestone struct {
	Number  int            `json:"number"`
	Title   string         `json:"title"`
	Holding []flow.Holding `json:"holding,omitempty"`
	Error   string         `json:"error,omitempty"`
}

// releaseCause is the payload of the request of a release a milestone started.
type releaseCause struct {
	Cause     string                `json:"cause"`
	Milestone flow.ReleaseMilestone `json:"milestone"`
}

// startMilestones reads the milestones that are due. A read of GitHub that
// fails is logged and tried again later; it starts nothing.
func (r *Reactor) startMilestones(ctx context.Context) error {
	if r.releaseHost == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	var failed error
	for _, repo := range set.ReleaseRepositories() {
		now := r.now()
		if now.Before(r.milestoneNext[repo]) {
			continue
		}
		r.milestoneNext[repo] = now.Add(MilestoneEvery)
		failed = errors.Join(failed, r.judgeMilestones(ctx, set, repo))
	}
	return failed
}

func (r *Reactor) judgeMilestones(ctx context.Context, set ReactorRepositories, repo string) error {
	policy, err := set.ReleasePolicy(repo)
	if err != nil {
		r.log.Warn("the milestones cannot be read", "repo", repo, "error", err)
		return nil
	}
	read, err := r.releaseHost.Milestones(ctx, repo, policy.Base)
	if err != nil {
		r.log.Warn("the milestones cannot be read", "repo", repo, "error", err)
		return nil
	}
	slices.SortFunc(read, func(a, b flow.Milestone) int { return a.Number - b.Number })
	if err := r.noteMilestones(ctx, repo, read); err != nil {
		return err
	}
	if !set.StartsByMilestone(repo) {
		return nil
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(pauses, func(p store.Pause) bool { return p.Repo == "" || strings.EqualFold(p.Repo, repo) }) {
		return nil
	}
	// Before GitHub is asked about the default branch: while a release is open
	// its merge may still move it.
	latest, err := r.store.LatestRelease(ctx, repo)
	if err == nil && !slices.Contains(flow.ReleaseEndSteps(), latest.Step) {
		return nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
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

// startByMilestone starts the release of a done milestone, unless its merges
// are on the default branch already or the base holds nothing new.
func (r *Reactor) startByMilestone(ctx context.Context, repo, base string, m flow.Milestone) (bool, error) {
	warn := func(err error) (bool, error) {
		r.log.Warn("a done milestone cannot be checked", "repo", repo, "milestone", m.Number, "error", err)
		return false, nil
	}
	merges := m.Merges(repo)
	// Those the default branch does not have yet: only they can be waited for.
	var lacking []string
	unknown := slices.DeleteFunc(slices.Clone(merges), func(c string) bool { return r.onDefault[repo+"@"+c] })
	if len(merges) > 0 {
		if len(unknown) > 0 {
			var err error
			if lacking, err = r.releaseHost.Lacking(ctx, repo, "", unknown); err != nil {
				return warn(err)
			}
		}
		for _, c := range unknown {
			if !slices.Contains(lacking, c) {
				r.onDefault[repo+"@"+c] = true
			}
		}
		if len(lacking) == 0 {
			return false, nil
		}
	}
	commits, err := r.releaseCommits(ctx, repo, base)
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

// noteMilestones writes what holds the milestones, when it changed.
func (r *Reactor) noteMilestones(ctx context.Context, repo string, read []flow.Milestone) error {
	note := MilestonesJudged{Repo: repo, Milestones: []JudgedMilestone{}}
	for _, m := range read {
		switch {
		case m.Error != "":
			note.Milestones = append(note.Milestones, JudgedMilestone{Number: m.Number, Title: m.Title, Error: m.Error})
		case m.HasFeature():
			note.Milestones = append(note.Milestones, JudgedMilestone{Number: m.Number, Title: m.Title, Holding: m.Holding()})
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
