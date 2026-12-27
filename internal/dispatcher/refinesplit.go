// The release of a version with a split (#604). The first part is written into
// the issue; each other part is created as an issue with the label of its kind,
// the skip labels that hold the issue back and, as a sub-issue, its parent.
// Then all blockers are set: those of the parts, and each issue the original
// blocked is also blocked by the parts no other part waits for. Only then are
// the parts released, the issue itself last. The log holds what was linked to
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

// refineSplitRecord is the payload of EventRefineSplitPlanned.
type refineSplitRecord struct {
	Repo    string `json:"repo"`
	Run     int    `json:"run"`
	Comment int64  `json:"comment"`
	Issue   int    `json:"issue"`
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
}

const (
	// partName begins a blocker of a part that names an earlier part.
	partName = "part "
)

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

// releaseSplit carries out the split of one issue. It returns the skip labels
// the issue keeps and the issues of the other parts, also with an error.
func (r *Reactor) releaseSplit(ctx context.Context, set ReactorRepositories, run *refineRun, collecting int,
	comment int64, by string, asked int64, i refineReleaseIssue) (skip []string, created []int, err error) {
	v := i.Text
	first := v.Parts[0]
	sum := textSum(first.Body)
	open, marked, err := r.releaseState(ctx, run.repo, i.Number, sum, asked)
	if err != nil {
		return nil, nil, err
	}
	at, err := r.planSplit(ctx, set, run, comment, i)
	if err != nil {
		return nil, nil, err
	}
	// The first write checks that the issue is still the one the version was
	// made from, so nothing is created for another one.
	if !open && !marked {
		err := r.refinements.WriteRefined(ctx, run.repo, i.Number, events.RefinedWrite{
			FromSHA256: v.TextSHA256, Title: strings.TrimSpace(first.Title), Body: first.Body,
		})
		if err := splitError(err); err != nil {
			return nil, nil, err
		}
	}

	numbers, sums := []int{i.Number}, []string{sum}
	for k := 1; k < len(v.Parts); k++ {
		number, partSum, err := r.ensurePart(ctx, run, at, k, v.Parts[k])
		if err != nil {
			return nil, created, err
		}
		numbers, sums, created = append(numbers, number), append(sums, partSum), append(created, number)
	}
	if at.Parent != "" {
		for _, n := range created {
			if err := splitError(r.refinements.LinkSubIssue(ctx, at.Parent, run.repo, n)); err != nil {
				return nil, created, err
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
					return nil, created, events.Refused(strconv.Quote(b) + " is not an earlier part")
				}
				b, waits = ref(earlier-1), true
			}
			blockers = append(blockers, b)
		}
		// What blocks the issue already blocks each part that waits for none.
		if !waits {
			blockers = append(blockers, at.Blockers...)
		}
		if err := splitError(r.refinements.AddBlockers(ctx, run.repo, numbers[k], blockers)); err != nil {
			return nil, created, err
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
		now, err := r.refinements.RefinedIssue(ctx, of, n)
		if err != nil {
			return nil, created, &refineTrackerError{err}
		}
		// One that is closed or gone waits for nothing.
		if now.Gone || !now.Open {
			continue
		}
		if err := splitError(r.refinements.AddBlockers(ctx, of, n, last)); err != nil {
			return nil, created, err
		}
	}

	// All exist and all links are made: now the parts are released, the issue
	// itself last.
	for k := 1; k < len(numbers); k++ {
		partOpen, partMarked, err := r.releaseState(ctx, run.repo, numbers[k], sums[k], asked)
		if err != nil {
			return nil, created, err
		}
		if !partOpen && !partMarked {
			if err := r.releaseText(ctx, run, collecting, by, numbers[k], sums[k]); err != nil {
				return nil, created, err
			}
		}
	}
	if !open && !marked {
		if err := r.releaseText(ctx, run, collecting, by, i.Number, sum); err != nil {
			return nil, created, err
		}
	}
	skip, err = r.clearRefineLabels(ctx, set, run, i.Number)
	return skip, created, err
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
// those of the issue.
func (r *Reactor) planSplit(ctx context.Context, set ReactorRepositories, run *refineRun, comment int64,
	i refineReleaseIssue) (refineSplitRecord, error) {
	at := refineSplitRecord{Repo: run.repo, Run: run.number, Comment: comment, Issue: i.Number}
	key := run.key("refine-split_planned") + "/" + strconv.FormatInt(comment, 10) + "/" + strconv.Itoa(i.Number)
	done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
	if err != nil {
		return at, err
	}
	if done != nil {
		if err := json.Unmarshal(done.Payload, &at); err != nil {
			return at, fmt.Errorf("event %d: %w", done.Position, err)
		}
		return at, nil
	}
	now, err := r.refinements.RefinedIssue(ctx, run.repo, i.Number)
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
			blocker, err := r.refinements.RefinedIssue(ctx, of, n)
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
	label, clears := set.RefineLabels(run.repo)
	holds := append([]string{interactiveLabel}, set.Labels(run.repo).Skip...)
	for _, l := range now.Labels {
		if hasName(holds, l) && !hasName(clears, l) && !strings.EqualFold(l, label) {
			at.Hold = append(at.Hold, l)
		}
	}
	if at.SplitContext, err = r.refinements.SplitContext(ctx, run.repo, i.Number); err != nil {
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

// ensurePart returns the issue of part k, counted from 0, which it creates
// unless the log or GitHub holds it, and the hash of its body.
func (r *Reactor) ensurePart(ctx context.Context, run *refineRun, at refineSplitRecord, k int,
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
	number, err := r.refinements.FindRefinement(ctx, run.repo, mark, since.Time.Add(-refineFindMargin))
	if err != nil {
		return 0, "", &refineTrackerError{err}
	}
	if number == 0 {
		number, err = r.refinements.CreateProposal(ctx, run.repo, events.NewProposal{
			Title: title, Body: body, Labels: append([]string{at.Kind}, at.Hold...),
		})
		if err != nil {
			return 0, "", &refineTrackerError{err}
		}
		r.log.Info("issue of a part created", "repo", run.repo, "run", run.number, "issue", at.Issue,
			"part", k+1, "created", number)
	}
	data, err := json.Marshal(refinePartRecord{Repo: run.repo, Run: run.number, Issue: at.Issue, Part: k + 1, Number: number})
	if err != nil {
		return 0, "", err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: EventRefinePartCreated, Payload: data,
	})
	return number, textSum(body), err
}
