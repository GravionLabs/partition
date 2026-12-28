// The comparison of two ended runs of one replay set (docs/report.md, "Compare
// two replays"). The figures are those of the groups of a report, of the items
// of each run from its start to now.

package report

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// ReplaySide is one of the two runs of a comparison.
type ReplaySide struct {
	Run string `json:"run"`
	// State is done or stopped, Reason why a stopped run is.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// Incomplete marks a run that was stopped, by its limit or else, before it
	// was done.
	Incomplete bool `json:"incomplete"`
	// Merged, HandedOver and NotFinished are the issues of the set by the step
	// they were on when the run ended.
	Merged      int `json:"merged_issues"`
	HandedOver  int `json:"handed_over_issues"`
	NotFinished int `json:"not_finished_issues"`
	// Flows and Models are absent when the figures are not grouped so.
	Flows  []FlowGroup  `json:"flows,omitzero"`
	Models []ModelGroup `json:"models,omitzero"`
}

// ReplayDifference is the compared run less the first one.
type ReplayDifference struct {
	Flows  []FlowDifference  `json:"flows,omitzero"`
	Models []ModelDifference `json:"models,omitzero"`
}

// ReplayComparison puts two runs of one set beside each other.
type ReplayComparison struct {
	Set        string           `json:"set"`
	Repo       string           `json:"repo"`
	Run        ReplaySide       `json:"run"`
	Compared   ReplaySide       `json:"compared_run"`
	Difference ReplayDifference `json:"difference"`

	// grouped are the comparisons the tables are written from, one per way of
	// grouping.
	grouped []Comparison
}

// CompareReplays compares two ended runs of one set, by is ByFlow, ByModel or
// empty for both. It refuses runs of different sets, and runs of a set whose
// issues or commits changed between them. now is the time of the read.
func CompareReplays(ctx context.Context, s *store.Store, name, other, by string, now time.Time) (ReplayComparison, error) {
	find := func(name string) (store.ReplayDetail, error) { return s.Replay(ctx, name) }
	report := func(run store.ReplayDetail) (Report, error) { return readReplay(ctx, s, run, now) }
	return compareReplays(find, report, name, other, by)
}

// compareReplays is CompareReplays with the runs from find and the report of
// each from report.
func compareReplays(find func(name string) (store.ReplayDetail, error), report func(store.ReplayDetail) (Report, error),
	name, other, by string) (ReplayComparison, error) {
	var out ReplayComparison
	if name == other {
		return out, errors.New("a replay run is compared with another one, not with itself")
	}
	var runs [2]store.ReplayDetail
	for i, n := range []string{name, other} {
		run, err := find(n)
		if err != nil {
			return out, err
		}
		if run.State == store.ReplayRunning {
			return out, fmt.Errorf("the replay run %s is still running: only ended runs are compared", n)
		}
		runs[i] = run
	}
	if differences := setDifferences(runs[0], runs[1]); len(differences) > 0 {
		return out, fmt.Errorf("the replay runs %s and %s cannot be compared: %s", name, other, strings.Join(differences, "; "))
	}
	var reports [2]Report
	for i, run := range runs {
		r, err := report(run)
		if err != nil {
			return out, err
		}
		reports[i] = r
	}
	out = ReplayComparison{Set: runs[0].Set, Repo: runs[0].Repo, Run: replaySide(runs[0]), Compared: replaySide(runs[1])}
	for _, group := range []string{ByFlow, ByModel} {
		if by != "" && by != group {
			continue
		}
		out.add(group, reports[0], reports[1])
	}
	return out, nil
}

// add groups the figures of both runs by flow version or model.
func (r *ReplayComparison) add(by string, run, compared Report) {
	// Merged only says that the figures of a side are known.
	c := Comparison{
		Before: Side{Figures: Figures{Merged: new(int)}, report: run},
		After:  Side{Figures: Figures{Merged: new(int)}, report: compared},
	}
	c.GroupBy(by)
	if by == ByFlow {
		r.Run.Flows, r.Compared.Flows = c.Before.Groups.Flows, c.After.Groups.Flows
		r.Difference.Flows = c.GroupDifferences.Flows
	} else {
		r.Run.Models, r.Compared.Models = c.Before.Groups.Models, c.After.Groups.Models
		r.Difference.Models = c.GroupDifferences.Models
	}
	r.grouped = append(r.grouped, c)
}

// setDifferences says how the sets of two runs differ; empty when they have the
// same name, repository, issues and commits.
func setDifferences(a, b store.ReplayDetail) []string {
	var out []string
	if a.Set != b.Set {
		out = append(out, fmt.Sprintf("the set of %s is %s, that of %s is %s", a.Name, a.Set, b.Name, b.Set))
	}
	if !strings.EqualFold(a.Repo, b.Repo) {
		out = append(out, fmt.Sprintf("the repository of %s is %s, that of %s is %s", a.Name, a.Repo, b.Name, b.Repo))
	}
	commits := func(run store.ReplayDetail) map[int]string {
		out := map[int]string{}
		for _, i := range run.Items {
			out[i.Source] = i.Commit
		}
		return out
	}
	x, y := commits(a), commits(b)
	all := maps.Clone(x)
	maps.Copy(all, y)
	for _, issue := range slices.Sorted(maps.Keys(all)) {
		from, inA := x[issue]
		to, inB := y[issue]
		switch {
		case !inB:
			out = append(out, fmt.Sprintf("issue #%d is only in %s", issue, a.Name))
		case !inA:
			out = append(out, fmt.Sprintf("issue #%d is only in %s", issue, b.Name))
		case from != to:
			out = append(out, fmt.Sprintf("issue #%d starts from commit %s in %s and from %s in %s", issue, from, a.Name, to, b.Name))
		}
	}
	return out
}

// readReplay is the report of the items of a run, from its start to now.
func readReplay(ctx context.Context, s *store.Store, run store.ReplayDetail, now time.Time) (Report, error) {
	// What happens at now is in it; the store keeps microseconds.
	until := now.Add(time.Microsecond)
	records, err := s.RecordsWithReplays(ctx, run.CreatedAt, until, run.Repo, eventTypes,
		events.SourceGitHub, []string{events.BaseRed, events.BaseGreen, events.CheckFlaky}, taskTypes, reviewQuery)
	if err != nil {
		return Report{}, err
	}
	return reportOfRun(records, run, until)
}

// reportOfRun is the report of the items of a run from the records.
func reportOfRun(records store.Records, run store.ReplayDetail, until time.Time) (Report, error) {
	items := map[store.ItemRef]bool{}
	for _, i := range run.Items {
		if i.Issue != 0 {
			items[store.ItemRef{Repo: run.Repo, Number: i.Issue}] = true
		}
	}
	return build(ofItems(records, items), run.CreatedAt, until, run.Repo)
}

// replaySide takes from a run what is said of it beside its figures.
func replaySide(run store.ReplayDetail) ReplaySide {
	out := ReplaySide{Run: run.Name, State: run.State, Reason: run.Reason, Incomplete: run.State == store.ReplayStopped}
	for _, i := range run.Items {
		switch i.Outcome {
		case flow.StepMerged:
			out.Merged++
		case flow.StepHandover:
			out.HandedOver++
		default:
			out.NotFinished++
		}
	}
	return out
}

// Markdown writes the comparison as tables.
func (r ReplayComparison) Markdown(w io.Writer) error {
	var b strings.Builder
	name, other := cell(r.Run.Run), cell(r.Compared.Run)
	fmt.Fprintf(&b, "Replay set: %s\nRepository: %s\nDifference: %s less %s\n", cell(r.Set), r.Repo, other, name)
	for _, s := range []ReplaySide{r.Run, r.Compared} {
		if s.Incomplete {
			fmt.Fprintf(&b, "\n**The run %s is incomplete: it was stopped before it was done.**\n", cell(s.Run))
		}
	}
	fmt.Fprintf(&b, "\n| Issues of the set | %s | %s |\n| :-- | --: | --: |\n", name, other)
	row := func(what string, of func(ReplaySide) string) {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", what, of(r.Run), of(r.Compared))
	}
	row("Merged", func(s ReplaySide) string { return fmt.Sprint(s.Merged) })
	row("Handed over", func(s ReplaySide) string { return fmt.Sprint(s.HandedOver) })
	row("Not finished", func(s ReplaySide) string { return fmt.Sprint(s.NotFinished) })
	row("Why the run ended", func(s ReplaySide) string { return cell(cmp.Or(s.Reason, "every issue ended")) })
	b.WriteString("\nA set has few issues, so a difference can be chance.\n")
	for _, c := range r.grouped {
		c.groupsBeside(&b, name, other, "Ended sessions of the issues of each run.")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
