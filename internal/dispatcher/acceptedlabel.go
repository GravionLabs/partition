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
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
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

// acceptStore is what the accepted label needs of the store.
type acceptStore interface {
	repoEventStore
	appendStore
	eventByKeyStore
	settingHistoryStore
}

// acceptSettings are those of the repositories that the accepted label follows.
type acceptSettings interface {
	Accepting(repo string) bool
	AcceptedLabel(repo string) string
	Labels(repo string) config.Labels
}

// acceptance is the routine that finishes the releases that are recorded and
// then works the accepted label, which waits for them.
type acceptance struct {
	store acceptStore
	// pin gives the settings and a context whose releases see the same ones.
	pin func(ctx context.Context) (context.Context, acceptSettings)
	// host is nil while nothing works the label.
	host     AcceptedLabelHost
	releases *IssueReleases
	// judgeCollecting decides what a setting of the label does on a collecting
	// issue of a refine run; collecting is false for another issue, and out is
	// nil while the setting waits. releaseOver says whether the release that it
	// asked for still waits, and changes judged when the run ended before.
	judgeCollecting func(ctx context.Context, p events.AcceptedLabel, issue github.RefineIssue, newest bool) (collecting bool, out *acceptedJudged, err error)
	releaseOver     func(ctx context.Context, p events.AcceptedLabel, judged *acceptedJudged) (waits bool, err error)
	log             *slog.Logger
	// calls holds the wait of the settings whose work failed, by request.
	calls callRetries
}

func (r acceptance) routine(every time.Duration) routine {
	return routine{name: "accept", every: every, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.releases.finishReleases(ctx), r.byLabel(ctx))
	}}
}

// labelWaits says whether a setting of the label waits: its repository is
// switched off, or the accepted label, empty for none, is off or another one now.
func labelWaits(p events.AcceptedLabel, accepting bool, label string) bool {
	return !accepting || !strings.EqualFold(label, p.Label)
}

// labelFacts is what a setting of the label on an issue that is no collecting
// one is judged by, beside the issue.
type labelFacts struct {
	// newest says that the label was not set again since.
	newest bool
	// own says that the setting released its text already, and ended is the type
	// of the event that ended that release, empty before it.
	own   bool
	ended string
	// setting is known unless the accepted label was changed since the pass
	// began.
	setting flow.LabelSetting
	known   bool
}

// judgeSetting decides what a setting of the label does: out is its outcome,
// waits says that it has none yet, and neither that it may release the text.
// released is the outcome of a setting that did.
func judgeSetting(p events.AcceptedLabel, issue github.RefineIssue, f labelFacts, released *acceptedJudged) (out *acceptedJudged, waits bool) {
	if f.own {
		switch f.ended {
		case "":
			return nil, true
		case events.IssueReleaseMarked:
			return released, false
		}
		return endedRelease(issue), false
	}
	if left := leftLabel(p, issue, f.newest); left != nil {
		return left, false
	}
	if issue.State != "open" {
		return &acceptedJudged{Outcome: labelRefused, Reason: labelClosed}, false
	}
	if !f.known {
		return nil, true
	}
	if issue.Pull {
		f.setting.Kind = flow.LabeledPull
	}
	reason := flow.JudgeLabel(f.setting)
	if reason == "" && protocol.TextSHA256(issue.Title, issue.Body) != p.TextSHA256 {
		reason = flow.WhyTextChanged
	}
	if reason != "" {
		return &acceptedJudged{Outcome: labelRefused, Reason: reason}, false
	}
	return nil, false
}

// leftLabel is the outcome of a setting of the label that was set again or taken
// off before it was judged, else nil.
func leftLabel(p events.AcceptedLabel, issue github.RefineIssue, newest bool) *acceptedJudged {
	switch {
	case !newest:
		return &acceptedJudged{Outcome: labelLeft, Reason: labelSuperseded}
	case !hasName(issue.Labels, p.Label):
		return &acceptedJudged{Outcome: labelLeft, Reason: labelTakenOff}
	}
	return nil
}

// byLabel carries out every setting of the accepted label that is not
// over. One of a repository that is switched off, or whose label is off or
// another one now, waits. A pause holds none back: it holds back sessions.
func (r acceptance) byLabel(ctx context.Context) error {
	if r.host == nil || r.releases.marks == nil || r.releases.writes == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	requests, settings, latest, err := labelRequests(ctx, r.store, events.AcceptedLabeled,
		func(p events.AcceptedLabel) labeledIssue { return labeledIssue{p.Repo, p.Issue} })
	if err != nil || len(requests) == 0 {
		return err
	}
	closed, _, err := requestRecords(ctx, r.store, EventAcceptedClosed)
	if err != nil {
		return err
	}
	var failed error
	for i, ev := range requests {
		p := settings[i]
		if _, over := closed[keyAcceptedClosed+ev.Key]; over ||
			labelWaits(p, set.Accepting(p.Repo), set.AcceptedLabel(p.Repo)) || r.calls.waits(ev.Key) {
			continue
		}
		newest := latest[labeledIssue{p.Repo, p.Issue}] == ev.Key
		if err := r.carryOut(ctx, set, ev.Key, p, newest); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			retryRequest(r.log, r.calls, ev.Key, "the accepted label is worked again later", store.ItemRef{Repo: p.Repo, Number: p.Issue}, err)
			failed = errors.Join(failed, fmt.Errorf("the accepted label of %s#%d: %w", p.Repo, p.Issue, err))
			continue
		}
		r.calls.tried(ev.Key, nil)
	}
	return failed
}

// carryOut carries out one setting of the label as far as it can now. Each
// write is found again after a stop, and the label comes off last.
func (r acceptance) carryOut(ctx context.Context, set acceptSettings, request string, p events.AcceptedLabel, newest bool) error {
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
		if judged, err = r.judge(ctx, set, item, p, newest); err != nil || judged == nil {
			return err
		}
		judged.Request, judged.Repo, judged.Issue = request, p.Repo, p.Issue
		judged.Label, judged.LabelEvent, judged.By = p.Label, p.LabelEvent, p.By
		if err := recordRequest(ctx, r.store, EventAcceptedJudged, keyAcceptedJudged+request, judged); err != nil {
			return err
		}
		r.log.Info("the accepted label was judged", "item", item.String(), "by", p.By, "outcome", judged.Outcome, "reason", judged.Reason)
	}
	if judged.Outcome == labelReleases {
		if waits, err := r.releaseOver(ctx, p, judged); waits || err != nil {
			return err
		}
	}
	if judged.Outcome != labelLeft && judged.Reason != flow.WhyPull {
		if text := labelComment(p, *judged); text != "" {
			if err := r.host.SayOfLabel(ctx, item, labelMark(p), text); err != nil {
				return fmt.Errorf("the comment: %w", err)
			}
		}
		if err := r.host.RemoveAcceptedLabel(ctx, item, p.Label, p.LabelEvent); err != nil {
			return fmt.Errorf("taking the label off: %w", err)
		}
	}
	return recordRequest(ctx, r.store, EventAcceptedClosed, keyAcceptedClosed+request, acceptedClosed{Request: request})
}

// judge decides what a setting of the label does and releases the text
// when it accepts. It is nil while a release of the text is still to be
// written, which finishReleases does, and when the label is another one by now.
func (r acceptance) judge(ctx context.Context, set acceptSettings, item store.ItemRef, p events.AcceptedLabel, newest bool) (*acceptedJudged, error) {
	// Held from the read of the issue to the end of the write, as by ReadyIssue.
	r.releases.mu.Lock()
	defer r.releases.mu.Unlock()
	issue, err := r.releases.writes.RefineIssue(ctx, item.Repo, item.Number)
	if errors.Is(err, github.ErrNotFound) {
		return &acceptedJudged{Outcome: labelLeft, Reason: labelGone}, nil
	}
	if err != nil {
		return nil, err
	}
	if collecting, out, err := r.judgeCollecting(ctx, p, issue, newest); collecting || err != nil {
		return out, err
	}
	labels := set.Labels(item.Repo)
	interactive := hasName(issue.Labels, interactiveLabel)
	skip := github.Shown{Labels: issue.Labels}.SkipLabels(labels)
	if interactive && !hasName(skip, interactiveLabel) {
		skip = append(skip, interactiveLabel)
	}
	released := &acceptedJudged{Outcome: labelAccepted, Skip: skip}

	facts := labelFacts{newest: newest}
	if facts.own, facts.ended, err = r.releaseOfLabel(ctx, p); err != nil {
		return nil, err
	}
	if facts.setting, facts.known, err = labelSetting(ctx, r.store, p); err != nil {
		return nil, err
	}
	if out, waits := judgeSetting(p, issue, facts, released); out != nil || waits {
		return out, nil
	}

	open, _, err := r.releases.releaseState(ctx, item.Repo, item.Number, p.BodySHA256, math.MaxInt64)
	if err != nil || open {
		return nil, err
	}
	labeled := interactive
	for _, name := range labels.Accepts() {
		labeled = labeled || hasName(issue.Labels, name)
	}
	if labeled {
		stands, err := r.releases.writes.MarkStands(ctx, item, p.BodySHA256, r.releases.recordedRelease(ctx, item))
		if err != nil {
			return nil, err
		}
		if stands {
			return &acceptedJudged{Outcome: labelStands}, nil
		}
	}
	err = r.releases.releaseLocked(ctx, events.Release{
		Repo: item.Repo, Issue: item.Number, BodySHA256: p.BodySHA256, TextSHA256: p.TextSHA256,
		By: p.By, ByKind: events.ByGitHub, Reason: fmt.Sprintf("set the label %s on GitHub", p.Label),
		NoAccept: interactive, LabelEvent: p.LabelEvent,
	})
	if errors.Is(err, events.ErrReleaseEnded) {
		// Read again: the release ended for what changed since the first read.
		if issue, err = r.releases.writes.RefineIssue(ctx, item.Repo, item.Number); err != nil && !errors.Is(err, github.ErrNotFound) {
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
func labelSetting(ctx context.Context, s settingHistoryStore, p events.AcceptedLabel) (setting flow.LabelSetting, known bool, err error) {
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
// already, and returns the type of the event that ended that release, empty while
// it has not ended.
func (r acceptance) releaseOfLabel(ctx context.Context, p events.AcceptedLabel) (own bool, ended string, err error) {
	if p.LabelEvent == 0 {
		return false, "", nil
	}
	key := events.ReleaseKey(p.Repo, p.Issue, p.BodySHA256)
	for {
		record, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil || record == nil {
			return false, "", err
		}
		var release events.Release
		if err := json.Unmarshal(record.Payload, &release); err != nil {
			return false, "", fmt.Errorf("event %d: %w", record.Position, err)
		}
		outcome, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseOutcomeKey(key))
		if err != nil {
			return false, "", err
		}
		if release.LabelEvent == p.LabelEvent {
			if outcome != nil {
				ended = outcome.Type
			}
			return true, ended, nil
		}
		if outcome == nil {
			return false, "", nil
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
