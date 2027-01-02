// A version with a split (#604), carried out by a release or directly (#1388). The first part is written into
// the issue; each other part is created as an issue with the label of its kind,
// the skip labels that hold the issue back and, as a sub-issue, its parent.
// Then all blockers are set: those of the parts, and each issue the original
// blocked is also blocked by the parts no other part waits for. Only then does a
// release release the parts, the issue itself last. The log holds what was linked to
// the issue before the first write and each created issue, and the first line
// of a created issue finds it again, so an interrupted release is finished
// later and creates nothing twice.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventRefineSplitPlanned records, before the first write of a split, what
	// was linked to the issue.
	EventRefineSplitPlanned = "refine.split_planned"
	// EventRefinePartCreated records the issue of a part.
	EventRefinePartCreated = "refine.part_created"
)

// refineTexts is the part of the refine runs that writes a version into its issue,
// with the parts of a split, for a release and for a direct write.
type refineTexts struct {
	store interface {
		refineLogStore
		appendStore
	}
	tracker RefinementTracker
	log     *slog.Logger
}

// refineSplitRecord is the payload of EventRefineSplitPlanned.
type refineSplitRecord struct {
	Repo string `json:"repo"`
	Run  int    `json:"run"`
	// The source is what released, the zero one without a release.
	releaseSource
	Issue int `json:"issue"`
	// Kind is the label of the parts, pbi or bug, and Hold the labels of the
	// issue that keep them from starting as they keep it.
	Kind string   `json:"kind"`
	Hold []string `json:"hold,omitempty"`
	events.SplitContext
}

// refinePartRecord is the payload of EventRefinePartCreated.
type refinePartRecord struct {
	Repo  string `json:"repo"`
	Run   int    `json:"run"`
	Issue int    `json:"issue"`
	// Part counts from 1, Number is its issue.
	Part   int `json:"part"`
	Number int `json:"number"`
	// TextSHA256 is the hash of the title and body it was given, empty in a
	// record from before #1388.
	TextSHA256 string `json:"text_sha256,omitempty"`
}

// partName begins a blocker of a part that names an earlier part.
const partName = "part "

// parentLine is the line of a sub-issue that names its parent.
var parentLine = regexp.MustCompile(`^Parent( [A-Za-z]+)?:`)

// partBlockers are the blockers of part i, counted from 0, of a version: its
// own, and those of the whole issue when it waits for no other part.
func partBlockers(v protocol.Refinement, i int) []string {
	out := slices.Clone(v.Parts[i].Blockers)
	if !slices.ContainsFunc(out, func(b string) bool { return strings.HasPrefix(b, partName) }) {
		for _, b := range v.Blockers {
			if !slices.Contains(out, b) {
				out = append(out, b)
			}
		}
	}
	return out
}

// lastParts are the parts after the first one that no other part waits for.
func lastParts(parts []protocol.RefinementPart) []int {
	var out []int
	for i := 1; i < len(parts); i++ {
		name := partName + strconv.Itoa(i+1)
		if !slices.ContainsFunc(parts, func(p protocol.RefinementPart) bool { return slices.Contains(p.Blockers, name) }) {
			out = append(out, i)
		}
	}
	return out
}

// issueName splits <owner>/<repo>#<n> or #<n>, the latter of repo.
func issueName(name, repo string) (string, int, bool) {
	of, number, ok := strings.Cut(name, "#")
	n, err := strconv.Atoi(number)
	if of == "" {
		of = repo
	}
	return of, n, ok && err == nil
}

// partBody is the body of the issue of a part: the mark by which it is found
// again, the line that names the parent, and the text of the part.
func partBody(mark string, at refineSplitRecord, text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if at.Parent != "" && !parentLine.MatchString(text) {
		name := at.Parent
		if of, n, ok := issueName(name, at.Repo); ok && strings.EqualFold(of, at.Repo) {
			name = "#" + strconv.Itoa(n)
		}
		line := "Parent: " + name
		if at.ParentKind != "" {
			line = "Parent " + at.ParentKind + ": " + name
		}
		text = line + "\n\n" + text
	}
	return mark + "\n" + text
}

func textSum(body string) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}

// releaseSplit carries out the split of one issue and then releases its parts.
// It returns the skip labels the issue keeps and the issues of the other parts,
// also with an error.
func (r *refiner) releaseSplit(ctx context.Context, set refineRunSettings, run *refineRun, of refineRelease,
	i refineReleaseIssue) (skip []string, created []int, err error) {
	sum := textSum(i.Text.Parts[0].Body)
	open, marked, err := r.releases.releaseState(ctx, run.repo, i.Number, sum, of.asked)
	if err != nil {
		return nil, nil, err
	}
	from, same, err := r.texts.writtenOver(ctx, run, i)
	if err != nil {
		return nil, nil, err
	}
	label, clears := set.RefineLabels(run.repo)
	at, err := r.texts.planSplit(ctx, set, run, of.releaseSource, i, append([]string{label}, clears...))
	if err != nil {
		return nil, nil, err
	}
	// An open record says that the first part is written.
	if open || marked {
		from = ""
	}
	carry := r.texts.carrySplit
	if same {
		carry = r.texts.writtenSplit
	}
	numbers, sums, err := carry(ctx, run, at, i, from)
	created = numbers[1:]
	if err != nil {
		return nil, created, err
	}

	// All exist and all links are made: now the parts are released, the issue
	// itself last.
	for k := 1; k < len(numbers); k++ {
		partOpen, partMarked, err := r.releases.releaseState(ctx, run.repo, numbers[k], sums[k], of.asked)
		if err != nil {
			return nil, created, err
		}
		if !partOpen && !partMarked {
			if err := r.releaseText(ctx, run, of, numbers[k], sums[k]); err != nil {
				return nil, created, err
			}
		}
	}
	if !open && !marked {
		if err := r.releaseText(ctx, run, of, i.Number, sum); err != nil {
			return nil, created, err
		}
	}
	skip, err = r.texts.clearRefineLabels(ctx, set, run, i.Number)
	return skip, created, err
}

// writeFirstPart writes the first part into the issue, over the title and text
// with the hash from; an empty one says that it is written.
func (r refineTexts) writeFirstPart(ctx context.Context, run *refineRun, i refineReleaseIssue, from string) error {
	if from == "" {
		return nil
	}
	first := i.Text.Parts[0]
	return splitError(r.tracker.WriteRefined(ctx, run.repo, i.Number, events.RefinedWrite{
		FromSHA256: from, Title: strings.TrimSpace(first.Title), Body: first.Body,
	}))
}

// splitParts returns the issues of all parts, the first of which is the issue
// itself, and the hashes of their bodies, also with an error.
func (r refineTexts) splitParts(ctx context.Context, run *refineRun, at refineSplitRecord, i refineReleaseIssue) (numbers []int, sums []string, err error) {
	numbers, sums = []int{i.Number}, []string{textSum(i.Text.Parts[0].Body)}
	for k := 1; k < len(i.Text.Parts); k++ {
		number, sum, err := r.ensurePart(ctx, run, at, k, i.Text.Parts[k])
		if err != nil {
			return numbers, sums, err
		}
		numbers, sums = append(numbers, number), append(sums, sum)
	}
	return numbers, sums, nil
}

// writtenSplit is carrySplit for a split a direct write has carried out: it
// only checks that the issue still has the text of its part.
func (r refineTexts) writtenSplit(ctx context.Context, run *refineRun, at refineSplitRecord, i refineReleaseIssue,
	from string) (numbers []int, sums []string, err error) {
	if err := r.writeFirstPart(ctx, run, i, from); err != nil {
		return []int{i.Number}, nil, err
	}
	return r.splitParts(ctx, run, at, i)
}

// carrySplit writes the first part into the issue, creates the other parts and
// makes all links. It releases nothing. It returns what splitParts does.
func (r refineTexts) carrySplit(ctx context.Context, run *refineRun, at refineSplitRecord, i refineReleaseIssue,
	from string) (numbers []int, sums []string, err error) {
	v := i.Text
	// The first write checks that the issue is still the one the version was
	// made from, so nothing is created for another one.
	if err := r.writeFirstPart(ctx, run, i, from); err != nil {
		return []int{i.Number}, nil, err
	}
	numbers, sums, err = r.splitParts(ctx, run, at, i)
	if err != nil {
		return numbers, sums, err
	}
	if at.Parent != "" {
		for _, n := range numbers[1:] {
			if err := splitError(r.tracker.LinkSubIssue(ctx, at.Parent, run.repo, n)); err != nil {
				return numbers, sums, err
			}
		}
	}

	ref := func(k int) string { return run.repo + "#" + strconv.Itoa(numbers[k]) }
	for k := range v.Parts {
		var blockers []string
		waits := false
		for _, b := range partBlockers(v, k) {
			if n, ok := strings.CutPrefix(b, partName); ok {
				earlier, err := strconv.Atoi(n)
				if err != nil || earlier < 1 || earlier > k {
					return numbers, sums, events.Refused(strconv.Quote(b) + " is not an earlier part")
				}
				b, waits = ref(earlier-1), true
			}
			blockers = append(blockers, b)
		}
		// What blocks the issue already blocks each part that waits for none.
		if !waits {
			blockers = append(blockers, at.Blockers...)
		}
		if err := splitError(r.tracker.AddBlockers(ctx, run.repo, numbers[k], blockers)); err != nil {
			return numbers, sums, err
		}
	}
	var last []string
	for _, k := range lastParts(v.Parts) {
		last = append(last, ref(k))
	}
	for _, name := range at.Blocking {
		of, n, ok := issueName(name, run.repo)
		if !ok || len(last) == 0 {
			continue
		}
		now, err := r.tracker.RefinedIssue(ctx, of, n)
		if err != nil {
			return numbers, sums, &refineTrackerError{err}
		}
		// One that is closed or gone waits for nothing.
		if now.Gone || !now.Open {
			continue
		}
		if err := splitError(r.tracker.AddBlockers(ctx, of, n, last)); err != nil {
			return numbers, sums, err
		}
	}
	return numbers, sums, nil
}

// splitError tells a write of a split that can never succeed from one that is
// tried again.
func splitError(err error) error {
	if err == nil || errors.Is(err, events.ErrRefineRefused) {
		return err
	}
	return &refineTrackerError{err}
}

// planSplit returns what the split of an issue builds on, which it reads and
// records before the first write: later the links of the parts would be among
// those of the issue. off are the labels that come off the issue, which its
// parts do not get. A release goes on with what a direct split recorded.
func (r refineTexts) planSplit(ctx context.Context, set refineRunSettings, run *refineRun, from releaseSource,
	i refineReleaseIssue, off []string) (refineSplitRecord, error) {
	at := refineSplitRecord{Repo: run.repo, Run: run.number, releaseSource: from, Issue: i.Number}
	keyOf := func(from releaseSource) string {
		return run.key("refine-split_planned") + "/" + from.id() + "/" + strconv.Itoa(i.Number)
	}
	key, direct := keyOf(from), releaseSource{}
	done, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyOf(direct))
	if err == nil && done == nil && from != direct {
		done, err = r.store.EventByKey(ctx, store.SourceDispatcher, key)
	}
	if err != nil {
		return at, err
	}
	if done != nil {
		if err := json.Unmarshal(done.Payload, &at); err != nil {
			return at, fmt.Errorf("event %d: %w", done.Position, err)
		}
		return at, nil
	}
	now, err := r.tracker.RefinedIssue(ctx, run.repo, i.Number)
	if err != nil {
		return at, &refineTrackerError{err}
	}
	switch {
	case now.Gone:
		return at, events.Refused("the issue is gone")
	case !now.Open:
		return at, events.Refused("it is closed")
	}
	// A blocker that is not there leaves everything unwritten.
	for k := range i.Text.Parts {
		for _, b := range partBlockers(i.Text, k) {
			of, n, ok := issueName(b, run.repo)
			if !ok {
				continue
			}
			blocker, err := r.tracker.RefinedIssue(ctx, of, n)
			if err != nil {
				return at, &refineTrackerError{err}
			}
			if blocker.Gone {
				return at, events.Refused("its blocker " + b + " is not found")
			}
		}
	}
	at.Kind = "pbi"
	if hasName(now.Labels, "bug") || strings.HasPrefix(strings.ToLower(now.Title), "[bug]") {
		at.Kind = "bug"
	}
	holds := append([]string{interactiveLabel}, set.Labels(run.repo).Skip...)
	for _, l := range now.Labels {
		if hasName(holds, l) && !hasName(off, l) {
			at.Hold = append(at.Hold, l)
		}
	}
	if at.SplitContext, err = r.tracker.SplitContext(ctx, run.repo, i.Number); err != nil {
		return at, &refineTrackerError{err}
	}
	data, err := json.Marshal(at)
	if err != nil {
		return at, err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: EventRefineSplitPlanned, Payload: data,
	})
	return at, err
}

// createdParts are the records of the parts created for an issue of a run.
func (r refineTexts) createdParts(ctx context.Context, run *refineRun, issue int) ([]refinePartRecord, error) {
	all, err := r.store.RefineRunEvents(ctx, store.SourceDispatcher, run.repo, run.number, EventRefinePartCreated)
	if err != nil {
		return nil, err
	}
	var out []refinePartRecord
	for _, ev := range all {
		var p refinePartRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Issue == issue {
			out = append(out, p)
		}
	}
	return out, nil
}

// leftParts are the issues created for an earlier version of a split that are
// none of the parts of the version that was released.
func (r refineTexts) leftParts(ctx context.Context, run *refineRun, issue int, parts []int) ([]int, error) {
	created, err := r.createdParts(ctx, run, issue)
	if err != nil {
		return nil, err
	}
	var out []int
	for _, p := range created {
		if !slices.Contains(parts, p.Number) && !slices.Contains(out, p.Number) {
			out = append(out, p.Number)
		}
	}
	return out, nil
}

// replacePart writes a newer version of part k, counted from 0, over the one an
// issue was created for, and returns the issue; zero when there is none.
func (r refineTexts) replacePart(ctx context.Context, run *refineRun, issue, k int, title, body string) (int, error) {
	created, err := r.createdParts(ctx, run, issue)
	if err != nil {
		return 0, err
	}
	for _, p := range slices.Backward(created) {
		if p.Part != k+1 || p.TextSHA256 == "" {
			continue
		}
		err := r.tracker.WriteRefined(ctx, run.repo, p.Number, events.RefinedWrite{FromSHA256: p.TextSHA256, Title: title, Body: body})
		if errors.Is(err, events.ErrRefineRefused) {
			return 0, events.Refused(fmt.Sprintf("the issue #%d of its part %d: %s", p.Number, k+1, events.RefusedReason(err)))
		}
		return p.Number, splitError(err)
	}
	return 0, nil
}

// ensurePart returns the issue of part k, counted from 0, which it creates
// unless the log or GitHub holds it, and the hash of its body. The issue of an
// earlier version of the part gets the new text.
func (r refineTexts) ensurePart(ctx context.Context, run *refineRun, at refineSplitRecord, k int,
	p protocol.RefinementPart) (int, string, error) {
	title := strings.TrimSpace(p.Title)
	of := protocol.TextSHA256(title, p.Body)[:16]
	mark := events.SplitPartMark(run.repo, at.Issue, k+1, of)
	body := partBody(mark, at, p.Body)
	key := run.key("refine-part_created") + "/" + strconv.Itoa(at.Issue) + "/" + strconv.Itoa(k+1) + "/" + of
	done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
	if err != nil {
		return 0, "", err
	}
	if done != nil {
		var record refinePartRecord
		if err = json.Unmarshal(done.Payload, &record); err != nil {
			return 0, "", fmt.Errorf("event %d: %w", done.Position, err)
		}
		return record.Number, textSum(body), nil
	}
	since, err := r.store.EventByKey(ctx, store.SourceDispatcher, run.key("refine-requested"))
	if err != nil {
		return 0, "", err
	}
	if since == nil {
		return 0, "", errors.New("the log does not hold the start of the run")
	}
	number, err := r.tracker.FindRefinement(ctx, run.repo, mark, since.Time.Add(-refineFindMargin))
	if err != nil {
		return 0, "", &refineTrackerError{err}
	}
	if number == 0 {
		if number, err = r.replacePart(ctx, run, at.Issue, k, title, body); err != nil {
			return 0, "", err
		}
	}
	if number == 0 {
		number, err = r.tracker.CreateProposal(ctx, run.repo, events.NewProposal{
			Title: title, Body: body, Labels: append([]string{at.Kind}, at.Hold...),
		})
		if err != nil {
			return 0, "", &refineTrackerError{err}
		}
		r.log.Info("issue of a part created", "repo", run.repo, "run", run.number, "issue", at.Issue,
			"part", k+1, "created", number)
	}
	data, err := json.Marshal(refinePartRecord{Repo: run.repo, Run: run.number, Issue: at.Issue, Part: k + 1, Number: number,
		TextSHA256: protocol.TextSHA256(title, body)})
	if err != nil {
		return 0, "", err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: EventRefinePartCreated, Payload: data,
	})
	return number, textSum(body), err
}
