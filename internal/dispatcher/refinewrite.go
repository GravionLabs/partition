// The direct writes of a refine run (#1388, ADR 0025): a version without an
// open question is written into its issue as soon as its task has ended, and a
// split creates its parts. Nothing is accepted by that: no ready mark, no accept
// label, no release. The log holds the text before and after ahead of the first
// write, and then the outcome. Every step asks first whether it is done, so a
// stopped write is finished later and writes nothing twice. What is written and
// how a split is carried out is shared with the release.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventRefineWritePlanned records, before the first write to an issue, its
	// title and text and those that are to be written.
	EventRefineWritePlanned = "refine.write_planned"
	// EventRefineTextWritten records that the title and text reached the issue,
	// before the writes that follow them.
	EventRefineTextWritten = "refine.text_written"
	// EventRefineWritten records that an issue was written without a person, or
	// with a reason why not.
	EventRefineWritten = "refine.written"
)

// refineWriteRecord is the payload of these events.
type refineWriteRecord struct {
	Repo    string `json:"repo"`
	Run     int    `json:"run"`
	Issue   int    `json:"issue"`
	Version int    `json:"version"`
	// Split to After are those of EventRefineWritePlanned. With a split After is
	// its first part.
	Split  bool        `json:"split,omitempty"`
	Before *refineText `json:"before,omitempty"`
	After  *refineText `json:"after,omitempty"`
	// AfterSHA256 is the hash of After, which the list of the open issues reads
	// without the texts.
	AfterSHA256 string `json:"after_sha256,omitempty"`
	// Reason says why the issue was not written or, with Started, why the write
	// was not finished after its title and text were written. Parts are the
	// issues of the other parts of a split, also of one that was not finished.
	Reason  string `json:"reason,omitempty"`
	Started bool   `json:"started,omitempty"`
	Parts   []int  `json:"parts,omitempty"`
}

type refineText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (t refineText) sum() string { return protocol.TextSHA256(t.Title, t.Body) }

// refineWriting is what the log holds about the direct write of an issue.
type refineWriting struct {
	plan, done *refineWriteRecord
	// text says that the title and text were written.
	text bool
}

func (w refineWriting) written() bool { return w.plan != nil && w.done != nil && w.done.Reason == "" }

// holds says that the issue has the text that was to be written.
func (w refineWriting) holds(now events.RefinedIssue) bool {
	return w.plan != nil && protocol.TextSHA256(now.Title, now.Body) == w.plan.After.sum()
}

// add takes an event of a direct write into the writings by issue.
func addWriting(to map[int]refineWriting, ev store.Event) error {
	var p refineWriteRecord
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("event %d: %w", ev.Position, err)
	}
	w := to[p.Issue]
	switch ev.Type {
	case EventRefineWritten:
		w.done = &p
	case EventRefineTextWritten:
		w.text = true
	default:
		w.plan = &p
	}
	to[p.Issue] = w
	return nil
}

// writeRefines writes the versions of the open runs that need no person.
func (r *Reactor) writeRefines(ctx context.Context) error {
	if r.refinements == nil {
		return nil
	}
	runs, err := refineRuns(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		if run.closed || run.discarded || len(run.ended) == 0 {
			continue
		}
		if err := r.writeRun(ctx, run); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the direct writes of the refine %s: %w", run.name(), err))
		}
	}
	return failed
}

func writingName(run *refineRun, issue int) string {
	return "the write of #" + strconv.Itoa(issue) + " of " + run.name()
}

// writeRun writes the issues of a run whose tasks have ended, each by itself: a
// write that fails is tried again later and holds no other one back.
func (r *Reactor) writeRun(ctx context.Context, run *refineRun) error {
	ctx, set := r.pin(ctx)
	// A repository that is switched off writes nothing: the versions wait.
	if !set.Accepting(run.repo) {
		return nil
	}
	// The log of a run holds its texts: once all that ended is settled it is
	// read again only when another task has ended.
	idle, seen := "the writes of "+run.name(), strconv.Itoa(len(run.ended))
	r.mu.Lock()
	settled := r.refineIdle[idle] == seen
	r.mu.Unlock()
	if settled {
		return nil
	}
	log, err := readRefineShown(ctx, r.store, run.repo, run.number)
	if err != nil {
		return err
	}
	tasks, err := refineTasks(ctx, r.store, run)
	if err != nil {
		return err
	}
	settled = true
	for _, t := range run.issues {
		done := run.ended[t.Number].Step == flow.StepDone
		if !done && log.versions[t.Number].Text == nil || log.writing[t.Number].done != nil || log.released[t.Number] {
			continue
		}
		name := writingName(run, t.Number)
		r.mu.Lock()
		wait := r.refineRetries[name]
		r.mu.Unlock()
		// A release that is not finished writes the issue itself.
		if log.asked[t.Number] || r.now().Before(wait.at) {
			settled = false
			continue
		}
		version, questions, err := r.latestVersion(ctx, run, log, tasks, t.Number)
		if err != nil {
			return err
		}
		done, err = r.writeClear(ctx, set, run, log, t.Number, *version, questions)
		var tracker *refineTrackerError
		if errors.As(err, &tracker) {
			r.log.Warn("writing a refined issue failed", "repo", run.repo, "run", run.number, "issue", t.Number, "error", err)
			next := min(max(2*wait.wait, closeRetry), closeRetryMax)
			r.mu.Lock()
			r.refineRetries[name] = retry{at: r.now().Add(next), wait: next}
			r.mu.Unlock()
		} else if err != nil {
			return err
		}
		settled = settled && done
	}
	if settled {
		r.mu.Lock()
		r.refineIdle[idle] = seen
		r.mu.Unlock()
	}
	return nil
}

// latestVersion returns the latest version of an issue, the result of its task
// or what answers made of it, and the number of its open questions.
func (r *Reactor) latestVersion(ctx context.Context, run *refineRun, log refineShown, tasks map[string]store.CauseTask,
	number int) (*protocol.Refinement, int, error) {
	var version *protocol.Refinement
	var asked []refineEntry
	// The questions are numbered through the listed issues, which matters only
	// once answers spoke of them.
	for _, t := range run.issues {
		if t.Number != number && (len(log.answered) == 0 || !log.lists(t.Number)) {
			continue
		}
		e := refineEntry{number: t.Number}
		if run.ended[t.Number].Step == flow.StepDone {
			var err error
			if e.first, err = refineResult(ctx, r.store, tasks[run.cause(t.Number)].Ref); err != nil {
				return nil, 0, err
			}
		}
		if t.Number == number {
			version = cmp.Or(log.versions[number].Text, e.first)
		}
		asked = append(asked, e)
	}
	return version, openQuestions(asked, log.answered)[number], nil
}

// refinedVersion is a version of an issue as the decision about its direct
// write sees it, without the state of the issue.
func refinedVersion(set ReactorRepositories, repo string, log refineShown, number int, version protocol.Refinement,
	questions int) flow.RefinedVersion {
	v := flow.RefinedVersion{Verdict: version.Verdict, Questions: questions, Parts: len(version.Parts)}
	v.Write, v.Split = set.RefineWrites(repo)
	if shown, ok := log.versions[number]; ok {
		// A first version with a question waited for its answer, not for its
		// release.
		v.Shown = !shown.Direct && (shown.Text != nil || len(version.Questions) == 0)
	}
	return v
}

// clearVersion says that the version is to be written when its issue allows it.
func clearVersion(v flow.RefinedVersion) bool {
	what, _ := flow.DecideRefined(v)
	return what == flow.RefinedWrite || what == flow.RefinedSplit
}

// writeClear writes one issue if nothing keeps it from that. done says that
// nothing is left to do for it, whatever changes.
func (r *Reactor) writeClear(ctx context.Context, set ReactorRepositories, run *refineRun, log refineShown, number int,
	first protocol.Refinement, questions int) (done bool, err error) {
	v, w := refinedVersion(set, run.repo, log, number, first, questions), log.writing[number]
	// What a change of the settings does not change.
	final := v.Shown || v.Questions > 0 || first.Verdict == protocol.RefinementClosed
	if w.plan == nil && !clearVersion(v) {
		return final, nil
	}
	// No one accepts the issue in the web app between the read and the write.
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	now, err := r.refinements.RefinedIssue(ctx, run.repo, number)
	if err != nil {
		return false, &refineTrackerError{err}
	}
	out := refineWriteRecord{Repo: run.repo, Run: run.number, Issue: number,
		Version: cmp.Or(log.versions[number].Version, 1)}
	if err := r.issueState(ctx, set, run.repo, number, now, first.TextSHA256, &v); err != nil {
		return false, err
	}
	if v.Started = w.started(now); v.Started {
		v.Changed = !w.holds(now)
	}
	switch what, reason := flow.DecideRefined(v); what {
	case flow.RefinedLeft:
		out.Reason, out.Started = reason, v.Started
		return true, r.recordLeft(ctx, run, out)
	case flow.RefinedWrite, flow.RefinedSplit:
	default:
		return final, nil
	}
	if w.plan == nil {
		plan := out
		plan.Split, plan.Before = len(first.Parts) > 0, &refineText{now.Title, now.Body}
		after := writtenText(first)
		plan.After = &after
		plan.AfterSHA256 = plan.After.sum()
		if err := r.appendWriting(ctx, run, EventRefineWritePlanned, plan); err != nil {
			return false, err
		}
	}
	wrote, parts, err := r.writeVersion(ctx, set, run, refineReleaseIssue{Number: number, Version: out.Version, Text: first}, out)
	switch {
	case errors.Is(err, events.ErrRefineRefused):
		out.Reason, out.Started = events.RefusedReason(err), v.Started || wrote
		return true, r.recordLeft(ctx, run, out)
	case err != nil:
		return false, err
	}
	out.Parts = parts
	return true, r.recordWritten(ctx, run, out)
}

// writtenText is the title and text a write of the version puts into its issue.
func writtenText(v protocol.Refinement) refineText {
	if len(v.Parts) > 0 {
		return refineText{strings.TrimSpace(v.Parts[0].Title), v.Parts[0].Body}
	}
	return refineText{strings.TrimSpace(v.Title), v.Body}
}

// started says that a write before this pass reached the title and text. The
// text itself shows it too, when the dispatcher stopped before it recorded it.
func (w refineWriting) started(now events.RefinedIssue) bool {
	return w.text || w.holds(now) && w.plan.Before.sum() != w.plan.After.sum()
}

// issueState fills in what the decision asks about the issue.
func (r *Reactor) issueState(ctx context.Context, set ReactorRepositories, repo string, number int, now events.RefinedIssue,
	read string, v *flow.RefinedVersion) error {
	v.Gone, v.Closed = now.Gone, !now.Open
	v.Changed = protocol.TextSHA256(now.Title, now.Body) != read
	v.Accepted = slices.ContainsFunc(set.Labels(repo).Accepts(), func(l string) bool { return hasName(now.Labels, l) })
	item, err := r.store.GetItem(ctx, store.ItemRef{Repo: repo, Number: number})
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return err
	default:
		v.InWork = !slices.Contains(openSteps()[store.KindIssue], item.Step)
	}
	return nil
}

// writeVersion writes the version into the issue and takes the labels off last.
// It records with record that the title and text are written, which wrote says,
// and returns the issues of the other parts of a split; both also with an error.
func (r *Reactor) writeVersion(ctx context.Context, set ReactorRepositories, run *refineRun, i refineReleaseIssue,
	record refineWriteRecord) (wrote bool, parts []int, err error) {
	// needs-refinement comes off in any case: this is the refinement.
	label, clears := set.RefineLabels(run.repo)
	off := append([]string{label, config.NeedsRefinementLabel}, clears...)
	if len(i.Text.Parts) > 0 {
		at, err := r.planSplit(ctx, set, run, releaseSource{}, i, off)
		if err != nil {
			return false, nil, err
		}
		if err := r.writeFirstPart(ctx, run, i, i.Text.TextSHA256); err != nil {
			return false, nil, err
		}
		if err := r.appendWriting(ctx, run, EventRefineTextWritten, record); err != nil {
			return true, nil, err
		}
		numbers, _, err := r.carrySplit(ctx, run, at, i, "")
		parts = numbers[1:]
		if err != nil {
			return true, parts, err
		}
	} else if err := splitError(r.refinements.WriteRefined(ctx, run.repo, i.Number, events.RefinedWrite{
		FromSHA256: i.Text.TextSHA256, Title: strings.TrimSpace(i.Text.Title), Body: i.Text.Body, Blockers: i.Text.Blockers,
	})); err != nil {
		return false, nil, err
	} else if err := r.appendWriting(ctx, run, EventRefineTextWritten, record); err != nil {
		return true, nil, err
	}
	if _, err := r.refinements.RemoveIssueLabels(ctx, run.repo, i.Number, off); err != nil {
		return true, parts, &refineTrackerError{err}
	}
	return true, parts, nil
}

// recordLeft records an outcome with a reason. It names every part that was
// created, also by a pass before this one.
func (r *Reactor) recordLeft(ctx context.Context, run *refineRun, out refineWriteRecord) error {
	created, err := r.createdParts(ctx, run, out.Issue)
	if err != nil {
		return err
	}
	for _, p := range created {
		if !slices.Contains(out.Parts, p.Number) {
			out.Parts = append(out.Parts, p.Number)
		}
	}
	return r.recordWritten(ctx, run, out)
}

func (r *Reactor) recordWritten(ctx context.Context, run *refineRun, out refineWriteRecord) error {
	if err := r.appendWriting(ctx, run, EventRefineWritten, out); err != nil {
		return err
	}
	r.log.Info("direct write of a refined issue", "repo", run.repo, "run", run.number, "issue", out.Issue, "left_out", out.Reason)
	r.mu.Lock()
	delete(r.refineRetries, writingName(run, out.Issue))
	r.mu.Unlock()
	r.lookAgain(run)
	return nil
}

func (r *Reactor) appendWriting(ctx context.Context, run *refineRun, typ string, record refineWriteRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: typ, Payload: data,
		Key: run.key(strings.ReplaceAll(typ, ".", "-")) + "/" + strconv.Itoa(record.Issue) + "/" + strconv.Itoa(record.Version),
	})
	return err
}

// writtenOver returns the hash of the title and text a release of the version
// is written over, which are those of a direct write where there was one, and
// whether the issue has this very version already.
func (r *Reactor) writtenOver(ctx context.Context, run *refineRun, i refineReleaseIssue) (from string, same bool, err error) {
	all, err := r.store.RefineRunEvents(ctx, store.SourceDispatcher, run.repo, run.number, EventRefineWritePlanned, EventRefineWritten)
	if err != nil {
		return "", false, err
	}
	of := map[int]refineWriting{}
	for _, ev := range all {
		if err := addWriting(of, ev); err != nil {
			return "", false, err
		}
	}
	w := of[i.Number]
	switch {
	case w.plan == nil:
		return i.Text.TextSHA256, false, nil
	case w.written():
		return w.plan.After.sum(), w.plan.Version == i.Version, nil
	}
	// A write that was not finished may have reached the text.
	now, err := r.refinements.RefinedIssue(ctx, run.repo, i.Number)
	if err != nil {
		return "", false, &refineTrackerError{err}
	}
	if w.holds(now) {
		return w.plan.After.sum(), false, nil
	}
	return i.Text.TextSHA256, false, nil
}

// maxRefineState is the longest a row of the table says about an issue with a
// direct write, whose reason may be long.
const maxRefineState = 200

// longestState is the longest the row of the issue can ever say.
func (e refineEntry) longestState() int {
	// Answers can have every version written or left out.
	if e.direct || e.result != nil {
		return maxRefineState
	}
	return length(refineLongestState)
}

// writingState says what became of the direct write of an issue, in a cell of a
// table; empty when there is nothing to say.
func (e refineEntry) writingState() string {
	w := e.writing
	switch {
	case w.done != nil && w.done.Reason != "":
		text := w.done.left() + w.done.Reason
		if len(w.done.Parts) > 0 {
			text += "; the issues of its other parts stay open: " + issueList(w.done.Parts)
		}
		text = strings.NewReplacer("|", "\\|", "<", "&lt;").Replace(oneLine(text))
		return cut(text, maxRefineState-len(" [cut]"))
	case w.written():
		out := "written"
		switch {
		case e.now.Gone:
			return out + ", gone"
		case !e.now.Open:
			out += ", closed"
		}
		if !w.holds(e.now) {
			out += ", text changed"
		}
		return out
	case w.holds(e.now):
		return "being written"
	}
	return ""
}

// shownAgainst returns the issue the difference of a version is shown against
// and the hash its title and text have when nobody changed them since.
func (e refineEntry) shownAgainst(version int) (now events.RefinedIssue, sum string) {
	now, sum = e.now, e.result.TextSHA256
	if !e.writing.written() && !e.writing.holds(now) {
		return now, sum
	}
	if version != e.writing.plan.Version {
		return now, e.writing.plan.After.sum()
	}
	now.Title, now.Body = e.writing.plan.Before.Title, e.writing.plan.Before.Body
	return now, sum
}

// left introduces the reason of an issue that was not written in full.
func (p refineWriteRecord) left() string {
	if p.Started {
		return "written, not finished: "
	}
	return "not written: "
}

func issueList(numbers []int) string {
	var out []string
	for _, n := range numbers {
		out = append(out, "#"+strconv.Itoa(n))
	}
	return strings.Join(out, ", ")
}

// describe says for partition refine show what became of the direct write of
// an issue, and of its parts.
func (w refineWriting) describe() string {
	switch {
	case w.done == nil && w.plan == nil:
		return ""
	case w.done == nil:
		return ", not written in full yet"
	}
	out := ", written"
	if w.done.Reason != "" {
		out = ", " + w.done.left() + oneLine(w.done.Reason)
	}
	if len(w.done.Parts) > 0 {
		out += "; the issues of its other parts: " + issueList(w.done.Parts)
	}
	return out
}
