// The accepted label: an accepted.labeled in the log accepts the text of its
// issue as ReleaseIssue does, or a comment says why not, and then the label
// comes off. What became of each setting of the label is in the log: first how
// it was judged, which decides everything after it, and last that it is over.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of no item that the accepted label writes.
const (
	// EventAcceptedJudged records what a setting of the label did.
	EventAcceptedJudged = "accepted.judged"
	// EventAcceptedClosed records that the comment is written and the label is
	// off.
	EventAcceptedClosed = "accepted.closed"
)

// Prefixes of their keys; the key of the accepted.labeled follows.
const (
	keyAcceptedJudged = "accepted-judged/"
	keyAcceptedClosed = "accepted-closed/"
)

// Outcomes of EventAcceptedJudged.
const (
	labelAccepted = "accepted"
	// labelStands: a ready mark of the text and the accept label were there.
	labelStands  = "stands_already"
	labelRefused = "refused"
	// labelReleases: on the collecting issue of an open run, it releases what
	// that shows (refinelabel.go).
	labelReleases = "releases_run"
	// labelLeft: the label was off again, or the issue gone, before it was
	// judged, or the label was set anew since. No comment says so.
	labelLeft = "left"
)

// Reasons of an outcome beside those of flow.JudgeLabel.
const (
	labelClosed     = "closed"
	labelGone       = "gone"
	labelTakenOff   = "taken_off"
	labelSuperseded = "set_again"
	// labelCutShort: the run ended during the release. It is only said.
	labelCutShort = "cut_short"
)

// AcceptedLabelHost writes what follows from the accepted label; *github.Client
// is one.
type AcceptedLabelHost interface {
	// SayOfLabel writes a comment that begins with the line mark, once.
	SayOfLabel(ctx context.Context, item store.ItemRef, mark, text string) error
	// RemoveAcceptedLabel takes the label off unless it was set anew since the
	// label event.
	RemoveAcceptedLabel(ctx context.Context, item store.ItemRef, label string, labelEvent int64) error
}

// acceptedJudged is the payload of EventAcceptedJudged.
type acceptedJudged struct {
	Request    string `json:"request"`
	Repo       string `json:"repo"`
	Issue      int    `json:"issue"`
	Label      string `json:"label"`
	LabelEvent int64  `json:"label_event"`
	By         string `json:"by,omitempty"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason,omitempty"`
	// Skip are the labels that keep an accepted issue from starting.
	Skip []string `json:"skip,omitempty"`
}

type acceptedClosed struct {
	Request string `json:"request"`
}

// acceptRoutine finishes the releases that are recorded and then works the
// accepted label, which waits for them. reads is that of the refine runs, one of
// which is looked at again at once when its collecting issue is closed.
func (r *Reactor) acceptRoutine(reads *refineReads) routine {
	calls := newCallRetries(r.now)
	return routine{name: "accept", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.issueReleases.finishReleases(ctx), r.acceptByLabel(ctx, calls, reads))
	}}
}

// acceptByLabel carries out every setting of the accepted label that is not
// over. One of a repository that is switched off, or whose label is off or
// another one now, waits. A pause holds none back: it holds back sessions.
func (r *Reactor) acceptByLabel(ctx context.Context, calls callRetries, reads *refineReads) error {
	if r.accepted == nil || r.issueReleases.marks == nil || r.issueReleases.writes == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	requests, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, events.AcceptedLabeled, time.Time{})
	if err != nil || len(requests) == 0 {
		return err
	}
	settings := make([]events.AcceptedLabel, len(requests))
	latest := map[planIssue]string{}
	for i, ev := range requests {
		if err := json.Unmarshal(ev.Payload, &settings[i]); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		latest[planIssue{settings[i].Repo, settings[i].Issue}] = ev.Key
	}
	closed, _, err := r.planKeys(ctx, EventAcceptedClosed)
	if err != nil {
		return err
	}
	var failed error
	for i, ev := range requests {
		p := settings[i]
		if _, over := closed[keyAcceptedClosed+ev.Key]; over || !set.Accepting(p.Repo) ||
			!strings.EqualFold(set.AcceptedLabel(p.Repo), p.Label) || calls.waits(ev.Key) {
			continue
		}
		newest := latest[planIssue{p.Repo, p.Issue}] == ev.Key
		if err := r.acceptLabel(ctx, set, reads, ev.Key, p, newest); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.retryLabel(calls, ev.Key, "the accepted label is worked again later", store.ItemRef{Repo: p.Repo, Number: p.Issue}, err)
			failed = errors.Join(failed, fmt.Errorf("the accepted label of %s#%d: %w", p.Repo, p.Issue, err))
			continue
		}
		calls.tried(ev.Key, nil)
	}
	return failed
}

// acceptLabel carries out one setting of the label as far as it can now. Each
// write is found again after a stop, and the label comes off last.
func (r *Reactor) acceptLabel(ctx context.Context, set ReactorRepositories, reads *refineReads, request string,
	p events.AcceptedLabel, newest bool) error {
	item := store.ItemRef{Repo: p.Repo, Number: p.Issue}
	var judged *acceptedJudged
	recorded, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyAcceptedJudged+request)
	if err != nil {
		return err
	}
	if recorded != nil {
		judged = &acceptedJudged{}
		if err := json.Unmarshal(recorded.Payload, judged); err != nil {
			return fmt.Errorf("event %d: %w", recorded.Position, err)
		}
	} else {
		if judged, err = r.judgeLabel(ctx, set, reads, item, p, newest); err != nil || judged == nil {
			return err
		}
		judged.Request, judged.Repo, judged.Issue = request, p.Repo, p.Issue
		judged.Label, judged.LabelEvent, judged.By = p.Label, p.LabelEvent, p.By
		if err := r.appendPlan(ctx, EventAcceptedJudged, keyAcceptedJudged+request, judged); err != nil {
			return err
		}
		r.log.Info("the accepted label was judged", "item", item.String(), "by", p.By, "outcome", judged.Outcome, "reason", judged.Reason)
	}
	if judged.Outcome == labelReleases {
		if waits, err := releaseOver(ctx, r.store, p, judged); waits || err != nil {
			return err
		}
	}
	if judged.Outcome != labelLeft && judged.Reason != flow.WhyPull {
		if text := labelComment(p, *judged); text != "" {
			if err := r.accepted.SayOfLabel(ctx, item, labelMark(p), text); err != nil {
				return fmt.Errorf("the comment: %w", err)
			}
		}
		if err := r.accepted.RemoveAcceptedLabel(ctx, item, p.Label, p.LabelEvent); err != nil {
			return fmt.Errorf("taking the label off: %w", err)
		}
	}
	return r.appendPlan(ctx, EventAcceptedClosed, keyAcceptedClosed+request, acceptedClosed{Request: request})
}

// judgeLabel decides what a setting of the label does and releases the text
// when it accepts. It is nil while a release of the text is still to be
// written, which finishReleases does, and when the label is another one by now.
func (r *Reactor) judgeLabel(ctx context.Context, set ReactorRepositories, reads *refineReads, item store.ItemRef,
	p events.AcceptedLabel, newest bool) (*acceptedJudged, error) {
	// Held from the read of the issue to the end of the write, as by ReadyIssue.
	r.issueReleases.mu.Lock()
	defer r.issueReleases.mu.Unlock()
	issue, err := r.issueReleases.writes.RefineIssue(ctx, item.Repo, item.Number)
	if errors.Is(err, github.ErrNotFound) {
		return &acceptedJudged{Outcome: labelLeft, Reason: labelGone}, nil
	}
	if err != nil {
		return nil, err
	}
	if collecting, out, err := judgeCollecting(ctx, r.store, reads, p, issue, newest); collecting || err != nil {
		return out, err
	}
	labels := set.Labels(item.Repo)
	interactive := hasName(issue.Labels, interactiveLabel)
	skip := github.Shown{Labels: issue.Labels}.SkipLabels(labels)
	if interactive && !hasName(skip, interactiveLabel) {
		skip = append(skip, interactiveLabel)
	}
	released := &acceptedJudged{Outcome: labelAccepted, Skip: skip}

	own, outcome, err := r.releaseOfLabel(ctx, p)
	switch {
	case err != nil:
		return nil, err
	case own && outcome == nil:
		return nil, nil
	case own && outcome.Type == events.IssueReleaseMarked:
		return released, nil
	case own:
		return endedRelease(issue), nil
	case !newest:
		return &acceptedJudged{Outcome: labelLeft, Reason: labelSuperseded}, nil
	case !hasName(issue.Labels, p.Label):
		return &acceptedJudged{Outcome: labelLeft, Reason: labelTakenOff}, nil
	case issue.State != "open":
		return &acceptedJudged{Outcome: labelRefused, Reason: labelClosed}, nil
	}

	setting, known, err := labelSetting(ctx, r.store, p)
	if err != nil || !known {
		return nil, err
	}
	if issue.Pull {
		setting.Kind = flow.LabeledPull
	}
	reason := flow.JudgeLabel(setting)
	if reason == "" && protocol.TextSHA256(issue.Title, issue.Body) != p.TextSHA256 {
		reason = flow.WhyTextChanged
	}
	if reason != "" {
		return &acceptedJudged{Outcome: labelRefused, Reason: reason}, nil
	}

	open, _, err := r.issueReleases.releaseState(ctx, item.Repo, item.Number, p.BodySHA256, math.MaxInt64)
	if err != nil || open {
		return nil, err
	}
	labeled := interactive
	for _, name := range labels.Accepts() {
		labeled = labeled || hasName(issue.Labels, name)
	}
	if labeled {
		stands, err := r.issueReleases.writes.MarkStands(ctx, item, p.BodySHA256, r.issueReleases.recordedRelease(ctx, item))
		if err != nil {
			return nil, err
		}
		if stands {
			return &acceptedJudged{Outcome: labelStands}, nil
		}
	}
	err = r.issueReleases.releaseLocked(ctx, events.Release{
		Repo: item.Repo, Issue: item.Number, BodySHA256: p.BodySHA256, TextSHA256: p.TextSHA256,
		By: p.By, ByKind: events.ByGitHub, Reason: fmt.Sprintf("set the label %s on GitHub", p.Label),
		NoAccept: interactive, LabelEvent: p.LabelEvent,
	})
	if errors.Is(err, events.ErrReleaseEnded) {
		// Read again: the release ended for what changed since the first read.
		if issue, err = r.issueReleases.writes.RefineIssue(ctx, item.Repo, item.Number); err != nil && !errors.Is(err, github.ErrNotFound) {
			return nil, err
		}
		return endedRelease(issue), nil
	}
	if err != nil {
		return nil, err
	}
	return released, nil
}

// labelSetting is the setting of the label as flow.JudgeLabel sees it. known is
// false when the label was changed since the pass began: the next one knows the
// new label.
func labelSetting(ctx context.Context, s *store.Store, p events.AcceptedLabel) (setting flow.LabelSetting, known bool, err error) {
	label, since, stored, err := acceptedSince(ctx, s, p.Repo)
	if err != nil || stored && !strings.EqualFold(label, p.Label) {
		return setting, false, err
	}
	return flow.LabelSetting{
		At: p.At, Since: since, Person: p.ByKind == events.SetByPerson, WriteAccess: p.WriteAccess,
		EditedAt: p.EditedAt, RenamedAt: p.RenamedAt,
	}, true, nil
}

// endedRelease is the outcome of a release that was never written: the issue was
// closed, or else its title or text changed.
func endedRelease(issue github.RefineIssue) *acceptedJudged {
	reason := flow.WhyTextChanged
	if issue.State != "open" {
		reason = labelClosed
	}
	return &acceptedJudged{Outcome: labelRefused, Reason: reason}
}

// releaseOfLabel reports whether the setting of the label released its text
// already, and returns the outcome of that release, nil while it has none.
func (r *Reactor) releaseOfLabel(ctx context.Context, p events.AcceptedLabel) (bool, *store.Event, error) {
	if p.LabelEvent == 0 {
		return false, nil, nil
	}
	key := events.ReleaseKey(p.Repo, p.Issue, p.BodySHA256)
	for {
		record, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil || record == nil {
			return false, nil, err
		}
		var release events.Release
		if err := json.Unmarshal(record.Payload, &release); err != nil {
			return false, nil, fmt.Errorf("event %d: %w", record.Position, err)
		}
		outcome, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseOutcomeKey(key))
		if err != nil || release.LabelEvent == p.LabelEvent {
			return err == nil, outcome, err
		}
		if outcome == nil {
			return false, nil, nil
		}
		key = events.ReleaseAgainKey(p.Repo, p.Issue, p.BodySHA256, outcome.Position)
	}
}

// labelMark is the first line of the comment about one setting of the label.
func labelMark(p events.AcceptedLabel) string {
	setting := strconv.FormatInt(p.LabelEvent, 10)
	if p.LabelEvent == 0 {
		setting += "/" + strconv.FormatInt(p.After, 10)
	}
	return fmt.Sprintf("<!-- partition: accepted label %s -->", setting)
}

// labelComment is what the issue is told, empty for nothing.
func labelComment(p events.AcceptedLabel, j acceptedJudged) string {
	label := "`" + p.Label + "`"
	if j.Reason == labelCutShort {
		return fmt.Sprintf("The label %s did not release every issue: the refine run was over before that was done.", label)
	}
	if j.Outcome == labelAccepted && len(j.Skip) > 0 {
		return fmt.Sprintf("The label %s accepted this issue. It does not start while it has: `%s`.", label, strings.Join(j.Skip, "`, `"))
	}
	if j.Outcome != labelRefused {
		return ""
	}
	why := ""
	switch j.Reason {
	case flow.WhyCollecting:
		why = "this is the collecting issue of a refine run that partition does not know"
	case flow.WhyRunOver:
		why = "the refine run of this collecting issue is over"
	case flow.WhyUnknownSetting:
		why = "GitHub does not say who set it and when, as after a rename of the label. Set it again"
	case flow.WhySetBefore:
		why = "it was set before partition accepted issues by this label here, or in the same second. Read the issue and set the label again"
	case flow.WhyNotPerson:
		why = "an app or a bot set it, and only a person accepts an issue"
	case flow.WhyNoAccess:
		why = fmt.Sprintf("`%s` has no write access to the repository", p.By)
	case flow.WhyTextChanged:
		why = "the title or the text changed after the label was set, or in the same second. Read the issue and set the label again"
	case labelClosed:
		why = "the issue is closed"
	}
	return fmt.Sprintf("The label %s accepted nothing: %s.", label, why)
}
