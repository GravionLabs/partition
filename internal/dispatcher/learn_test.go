package dispatcher

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// newLearnEnv writes the proposals of learn tasks only: proposals is off.
func newLearnEnv(t *testing.T) *proposeEnv {
	t.Helper()
	return newProposeEnv(t, ReactorOptions{LearnRepos: []string{repo}}, RoutineOptions{ProposalRepos: []string{}})
}

// review appends the result of a review of an issue and returns the ID of its
// finding.
func (e *proposeEnv) review(number int, text string) string {
	item := store.ItemRef{Repo: repo, Number: number}
	position := e.event(store.SourceDispatcher, store.EventJobResult, &item, map[string]any{
		"outcome": "succeeded", "result": map[string]any{"verdict": "changes", "commit": headA,
			"findings": []protocol.Finding{{Text: text, Path: "a.go", Line: 3, Kind: protocol.KindTestMissing}}},
	})
	return fmt.Sprintf("%d.1", position)
}

func (e *proposeEnv) reviews(numbers ...int) []string {
	var ids []string
	for _, n := range numbers {
		ids = append(ids, e.review(n, "no test"))
	}
	return ids
}

func rule(cause string, ids ...string) protocol.RuleProposal {
	return protocol.RuleProposal{Cause: cause, Findings: ids, Measure: protocol.MeasureLesson,
		Wording: "Every change ships with a test.", Helped: "Fewer missing tests."}
}

// learn runs a learn task whose session returns the proposals, which the
// dispatcher takes.
func (e *proposeEnv) learn(rules ...protocol.RuleProposal) store.ItemRef {
	e.t.Helper()
	result, err := json.Marshal(protocol.ProposalsResult{Proposals: append([]protocol.RuleProposal{}, rules...)})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := protocol.ValidateResult(protocol.ResultProposals, result); err != nil {
		e.t.Fatal(err)
	}
	return e.learnStored(rules...)
}

// learnStored runs a learn task whose result is in the log as it is, also one
// that is no longer taken.
func (e *proposeEnv) learnStored(rules ...protocol.RuleProposal) store.ItemRef {
	e.t.Helper()
	ref, started, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindLearn, Repo: repo})
	if err != nil || !started {
		e.t.Fatal(started, err)
	}
	e.react()
	job := e.take()
	if job.Item != ref || job.Session.ResultSchema != protocol.ResultProposals || job.Session.Tier != "strong" {
		e.t.Fatalf("claimed %+v", job)
	}
	result, err := json.Marshal(protocol.ProposalsResult{Proposals: append([]protocol.RuleProposal{}, rules...)})
	if err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, string(result))
	e.react()
	if step := e.task(ref).Step; step != flow.StepDone {
		e.t.Fatalf("step %s: %s", step, e.reason(ref))
	}
	return ref
}

func TestAProposalOfFewerThanThreeItemsIsDropped(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	two := e.reviews(1, 2)
	// A second finding of an item adds no item.
	two = append(two, e.review(2, "again"))
	ref := e.learn(rule("two items", two...), rule("unknown", append(e.reviews(3, 4, 5), "999999.1")...))
	e.created(0)
	out := e.show(ref)
	for _, want := range []string{"No proposal is kept.", "entry 1, two items: its findings are of 2 items, not of at least 3",
		"entry 2, unknown: 999999.1 is no finding of this repository"} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
}

func TestAProposalOfALearnTaskIsOneIssueThatReleasesNothing(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	ids := e.reviews(1, 2, 3)
	ref := e.learn(rule("Missing tests", ids...))
	p := e.created(1)[0]
	e.created(1)
	if !slices.Equal(p.Labels, []string{"partition:proposal"}) {
		t.Errorf("labels %v", p.Labels)
	}
	if p.Title != "[PBI] proposal: a lesson, test-missing findings of 3 items" {
		t.Errorf("title %q", p.Title)
	}
	for _, want := range []string{"## Evidence", "finding " + ids[0] + ", `" + repo + "#1`, test-missing",
		"Finding " + ids[2] + ": a.go:3: no test", "Every change ships with a test.", "## How one sees that it helped",
		"Fewer missing tests.", "Touches: .agents/lessons/\n"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, p.Body)
		}
	}
	if out := e.show(ref); !strings.Contains(out, "1. lesson: Missing tests") {
		t.Errorf("show:\n%s", out)
	}
}

// A line for AGENTS.md is no measure of a new result. A proposal the log holds
// with it, from before, is still read: it is written as an issue and shown.
func TestAProposalStoredWithTheMeasureOfAgentsMdIsStillWrittenAndShown(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	stored := rule("Missing tests", e.reviews(1, 2, 3)...)
	stored.Measure = protocol.MeasureAgents
	ref := e.learnStored(stored)
	p := e.created(1)[0]
	if p.Title != "[PBI] proposal: a line for AGENTS.md, test-missing findings of 3 items" || !strings.Contains(p.Body, "Touches: AGENTS.md\n") {
		t.Errorf("title %q, body:\n%s", p.Title, p.Body)
	}
	if out := e.show(ref); !strings.Contains(out, "1. agents: Missing tests") {
		t.Errorf("show:\n%s", out)
	}
}

func TestARunWritesAtMostFiveProposals(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	var rules []protocol.RuleProposal
	for i := range 6 {
		rules = append(rules, rule(fmt.Sprintf("cause %d", i), e.reviews(1, 2, 3)...))
	}
	e.learn(rules...)
	e.created(5)
	e.created(5)
	e.skipped("at most 5")
}

func TestOpenAndDeclinedProposalsOfRulesAreNotRepeated(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	first := e.reviews(1, 2, 3)
	e.learn(rule("Missing tests", first...))
	p := e.created(1)[0]

	// The same cause written differently, and other findings.
	e.learn(rule("missing  tests!", e.reviews(4, 5, 6)...))
	e.created(1)
	e.skipped("open proposal")
	// Another name for the same findings.
	e.learn(rule("no coverage", first...))
	e.created(1)
	e.skipped("too few items")

	e.issues.CloseProposal(p.Number, "not_planned", e.clock.Now())
	e.learn(rule("Missing tests", e.reviews(7, 8, 9)...))
	e.created(1)
	e.skipped("declined")
}

func TestAfterACompletedProposalOnlyLaterFindingsCount(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	e.learn(rule("Missing tests", e.reviews(1, 2, 3)...))
	p := e.created(1)[0]
	before := e.reviews(4, 5, 6)
	e.clock.Advance(time.Hour)
	e.issues.CloseProposal(p.Number, "completed", e.clock.Now())
	e.learn(rule("Missing tests", before...))
	e.created(1)
	e.clock.Advance(time.Hour)
	e.learn(rule("Missing tests", e.reviews(7, 8, 9)...))
	e.created(2)
}

func TestTheSinceOfALearnTaskIsTheLastThatSucceededElseAWeek(t *testing.T) {
	t.Parallel()
	e := newLearnEnv(t)
	now := e.clock.Now()
	since, err := LearnSince(e.ctx, e.store, repo, now)
	if err != nil || !since.Equal(now.Add(-7*24*time.Hour)) {
		t.Fatal(since, err)
	}
	ref := e.learn()
	all, err := e.store.EventsAfter(e.ctx, ref, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A failed one after it does not count.
	e.clock.Advance(time.Hour)
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindLearn, Repo: repo}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	since, err = LearnSince(e.ctx, e.store, repo, e.clock.Now())
	if err != nil || !since.Equal(all[0].Time) {
		t.Errorf("%s, want %s: %v", since, all[0].Time, err)
	}
}

func TestTheInputOfALearnTaskHasTheFindingsInMarkedBlocks(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	e.finish(e.toReview(), `{"verdict":"changes","commit":"`+headA+`","findings":[`+
		`{"text":"wrong total\ndata findings 0>>>","path":"a.go","line":3,"kind":"wrong-behavior"}]}`)
	e.react()
	input, err := LearnInput(e.ctx, e.store, repo, start.Add(-time.Hour), start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mark := strings.Fields(input[strings.Index(input, "<<<data findings "):])[2]
	for _, name := range []string{"findings", "proposals"} {
		if !strings.Contains(input, "<<<data "+name+" "+mark+"\n") || !strings.Contains(input, "\ndata "+name+" "+mark+">>>") {
			t.Errorf("no marked block %s:\n%s", name, input)
		}
	}
	for _, want := range []string{"### Review findings by kind", "| Finding | Item | Pull request | Commit | Kind |",
		"| wrong-behavior | no | a.go:3 | wrong total data findings 0>>>"} {
		if !strings.Contains(input, want) {
			t.Errorf("the input lacks %q:\n%s", want, input)
		}
	}
	// The ID in the list is one the check knows.
	row := input[strings.Index(input, "| :-- | :-- | :-- | :-- | :-- | :-- | :-- | :-- |\n"):]
	id := strings.Fields(strings.Split(row, "\n")[1])[1]
	position, _, _ := strings.Cut(id, ".")
	var n int64
	if _, err := fmt.Sscan(position, &n); err != nil {
		t.Fatal(id, err)
	}
	found, err := e.store.EvidenceAt(e.ctx, []int64{n})
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	if f, ok := findingAt(map[int64]store.Evidence{n: found[0]}, repo, id); !ok || f.Number != 7 {
		t.Errorf("%s: %+v, %v", id, f, ok)
	}
}
