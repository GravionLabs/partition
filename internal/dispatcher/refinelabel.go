// The accepted label on a collecting issue (#1399): set by a person it means
// what the line `/release all` means in a comment written at that moment. It is
// judged as on any issue (acceptedlabel.go), and is then one more source of a
// release beside the comments: what follows is the one path of refinerelease.go.
// The label comes off once the release is dealt with.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// releaseSource is what releases issues of a run: a comment, or a setting of
// the accepted label. The zero one is a direct write, which releases nothing.
type releaseSource struct {
	// Comment is the id of the comment, 0 for a label.
	Comment int64 `json:"comment"`
	// LabelEvent is the id of the event that set the label Label.
	LabelEvent int64  `json:"label_event,omitempty"`
	Label      string `json:"label,omitempty"`
}

// id names the source in keys and marks. That of a label is no number, so no
// comment has it.
func (s releaseSource) id() string {
	if s.LabelEvent != 0 {
		return "label-" + strconv.FormatInt(s.LabelEvent, 10)
	}
	return strconv.FormatInt(s.Comment, 10)
}

// refineRelease is a release that is carried out: its source, who asked for it,
// in which collecting issue, and the position of its EventRefineReleaseAsked.
type refineRelease struct {
	releaseSource
	by         string
	collecting int
	asked      int64
}

// reason is why an issue is marked, in its release record.
func (r refineRelease) reason() string {
	out := "released in the collecting issue #" + strconv.Itoa(r.collecting)
	if r.LabelEvent != 0 {
		out += fmt.Sprintf(" by the label %s, label event %d", r.Label, r.LabelEvent)
	}
	return out
}

func (c releaseComment) source() releaseSource {
	return releaseSource{Comment: c.ID, LabelEvent: c.labelEvent, Label: c.label}
}

// moment is when the source asked, as a reason says it.
func (c releaseComment) moment() string {
	if c.labelEvent != 0 {
		return "the label was set"
	}
	return "the comment was written"
}

// refineLabels is the part of the refine runs that asks what the accepted label
// does on their collecting issues.
type refineLabels struct {
	store    refineLogStore
	pin      func(ctx context.Context) (context.Context, refineRunSettings)
	releases *IssueReleases
	// works says that the routine accept can work the label.
	works bool
}

// releaseAsks are the comments and the settings of the accepted label that
// release issues of the run. One whose release has begun comes first, so that
// no other one plans the same issue before its record says that it is released.
func (r refineLabels) releaseAsks(ctx context.Context, set refineRunSettings, run *refineRun, collecting int) ([]releaseComment, error) {
	asks, err := releaseComments(ctx, r.store, run.repo, collecting)
	if err != nil {
		return nil, err
	}
	begun, err := r.begunReleases(ctx, run)
	if err != nil {
		return nil, err
	}
	judged, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, EventAcceptedJudged, time.Time{})
	if err != nil {
		return nil, err
	}
	on := r.labelOn(set, run.repo)
	for _, ev := range judged {
		var j acceptedJudged
		if err := json.Unmarshal(ev.Payload, &j); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if j.Outcome != labelReleases || j.Issue != collecting || !strings.EqualFold(j.Repo, run.repo) {
			continue
		}
		// A label that is off now releases nothing, but what has begun is
		// finished.
		if !begun[releaseSource{LabelEvent: j.LabelEvent}.id()] && !strings.EqualFold(on, j.Label) {
			continue
		}
		ask, err := r.labelAsk(ctx, j)
		if err != nil {
			return nil, err
		}
		asks = append(asks, ask)
	}
	slices.SortStableFunc(asks, func(a, b releaseComment) int {
		if x, y := begun[a.source().id()], begun[b.source().id()]; x != y {
			if x {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.position, b.position)
	})
	return asks, nil
}

// labelAsk is a setting of the label that releases, as the comment it stands
// for.
func (r refineLabels) labelAsk(ctx context.Context, j acceptedJudged) (releaseComment, error) {
	ev, err := r.store.EventByKey(ctx, events.SourceGitHub, j.Request)
	if err != nil {
		return releaseComment{}, err
	}
	if ev == nil {
		return releaseComment{}, fmt.Errorf("the log does not hold the event %s", j.Request)
	}
	var p events.AcceptedLabel
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return releaseComment{}, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return releaseComment{RefineComment: events.RefineComment{Repo: p.Repo, Issue: p.Issue, Author: p.By, At: p.At},
		label: p.Label, labelEvent: p.LabelEvent, position: ev.Position, all: true}, nil
}

// begunReleases are the ids of the sources whose EventRefineReleaseAsked is
// recorded.
func (r refineLabels) begunReleases(ctx context.Context, run *refineRun) (map[string]bool, error) {
	all, err := r.store.RefineRunEvents(ctx, store.SourceDispatcher, run.repo, run.number, EventRefineReleaseAsked)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, ev := range all {
		var p refineReleaseRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		out[p.id()] = true
	}
	return out, nil
}

// collectingRun is the run with the collecting issue, also one that is over;
// nil when the log holds none.
func collectingRun(ctx context.Context, s repoEventStore, repo string, number int) (*refineRun, error) {
	listed, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventRefineListed, time.Time{})
	if err != nil {
		return nil, err
	}
	for _, ev := range listed {
		var p refineShowRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Collecting != number || !strings.EqualFold(p.Repo, repo) {
			continue
		}
		runs, err := refineRuns(ctx, s)
		if err != nil {
			return nil, err
		}
		for _, run := range runs {
			if run.number == p.Run && strings.EqualFold(run.repo, repo) {
				return run, nil
			}
		}
	}
	return nil, nil
}

// collectingLabelStore is what the accepted label on a collecting issue needs of the
// store.
type collectingLabelStore interface {
	repoEventStore
	eventByKeyStore
	settingHistoryStore
}

// collectingLabel is what the routine of the accepted label is given of the
// refine runs.
type collectingLabel struct {
	store collectingLabelStore
	reads *refineReads
}

// judge decides what a setting of the label does on a collecting
// issue, which it never accepts; collecting is false for another issue. The
// outcome is nil while the setting has to wait.
func (r collectingLabel) judge(ctx context.Context, p events.AcceptedLabel, issue github.RefineIssue, newest bool) (collecting bool, out *acceptedJudged, err error) {
	if issue.Pull {
		return false, nil, nil
	}
	run, err := collectingRun(ctx, r.store, p.Repo, p.Issue)
	if err != nil {
		return false, nil, err
	}
	if run == nil && !p.Collecting && !hasName(issue.Labels, config.RefinementLabel) {
		return false, nil, nil
	}
	if left := leftLabel(p, issue, newest); left != nil {
		return true, left, nil
	}
	setting, known, err := labelSetting(ctx, r.store, p)
	if err != nil || !known {
		return true, nil, err
	}
	switch {
	case run == nil:
		setting.Kind = flow.LabeledNoRun
	case !run.open():
		setting.Kind = flow.LabeledOver
	case issue.State != "open":
		// The close discards the run, and then the run is over.
		r.reads.clear(run)
		return true, nil, nil
	default:
		setting.Kind = flow.LabeledCollecting
	}
	if reason := flow.JudgeLabel(setting); reason != "" {
		return true, &acceptedJudged{Outcome: labelRefused, Reason: reason}, nil
	}
	return true, &acceptedJudged{Outcome: labelReleases}, nil
}

// over reports whether the release by the label still waits. When the
// run ended before it was dealt with, judged becomes what the comment says.
func (r collectingLabel) over(ctx context.Context, p events.AcceptedLabel, judged *acceptedJudged) (waits bool, err error) {
	run, err := collectingRun(ctx, r.store, p.Repo, p.Issue)
	if err != nil {
		return false, err
	}
	if run == nil {
		return false, fmt.Errorf("the log does not hold the run of %s#%d", p.Repo, p.Issue)
	}
	from := releaseSource{LabelEvent: p.LabelEvent}
	if done, err := anyLogged(ctx, r.store, releaseKey(run, EventRefineReleaseAnswered, from)); done || err != nil {
		return false, err
	}
	if run.open() {
		return true, nil
	}
	begun, err := anyLogged(ctx, r.store, releaseKey(run, EventRefineReleaseAsked, from))
	if err != nil {
		return false, err
	}
	judged.Outcome, judged.Reason = labelRefused, flow.WhyRunOver
	if begun {
		judged.Reason = labelCutShort
	}
	return false, nil
}

// labelPending says that a setting of the label on the collecting issue is
// recorded and not dealt with yet. One the repository has switched off since is
// not waited for, unless its release has begun; while the repository itself is
// off, every one waits.
func (r refineLabels) labelPending(ctx context.Context, run *refineRun, collecting int) (bool, error) {
	_, set := r.pin(ctx)
	all, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, events.AcceptedLabeled, time.Time{})
	if err != nil {
		return false, err
	}
	for _, ev := range all {
		var p events.AcceptedLabel
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return false, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Issue != collecting || !strings.EqualFold(p.Repo, run.repo) {
			continue
		}
		from := releaseSource{LabelEvent: p.LabelEvent}
		over, err := anyLogged(ctx, r.store, keyAcceptedClosed+ev.Key, releaseKey(run, EventRefineReleaseAnswered, from))
		if err != nil {
			return false, err
		}
		if over {
			continue
		}
		if !set.Accepting(run.repo) || strings.EqualFold(r.labelOn(set, run.repo), p.Label) {
			return true, nil
		}
		if begun, err := anyLogged(ctx, r.store, releaseKey(run, EventRefineReleaseAsked, from)); begun || err != nil {
			return begun, err
		}
	}
	return false, nil
}

// anyLogged reports whether the log holds an event of the dispatcher with one of
// the keys.
func anyLogged(ctx context.Context, s eventByKeyStore, keys ...string) (bool, error) {
	for _, key := range keys {
		ev, err := s.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil || ev != nil {
			return err == nil, err
		}
	}
	return false, nil
}

// labelOn is the accepted label of a repository, empty when nothing works it.
func (r refineLabels) labelOn(set refineRunSettings, repo string) string {
	if !r.works || r.releases.marks == nil || r.releases.writes == nil {
		return ""
	}
	return set.AcceptedLabel(repo)
}

// shownLabel is the accepted label the collecting issue names.
func (r refineLabels) shownLabel(ctx context.Context, repo string) string {
	_, set := r.pin(ctx)
	return r.labelOn(set, repo)
}

// labelNote is what the collecting issue says about the accepted label, nothing
// while it is off.
func labelNote(label string) string {
	if label == "" {
		return ""
	}
	return " Or set the label `" + label + "` on this issue: it means `/release all` and is then taken off."
}

// labelNoteRoom is what the note can still grow by, as the label can be switched
// on or named anew while the issue is open.
func labelNoteRoom(label string) int {
	// The longest name of a label on GitHub.
	const longest = 50
	return max(0, length(labelNote(strings.Repeat("x", longest)))-length(labelNote(label)))
}
