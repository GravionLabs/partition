package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// memorySettings are the settings of the proposals of a test.
type memorySettings struct {
	observe, learn, patterns []string
	// gone are the repositories that left partition.yaml.
	gone    []string
	labels  func(repo string) []string
	reviews config.ReviewProposals
}

func (s *memorySettings) ProposalRepositories() []string { return s.observe }
func (s *memorySettings) PatternRepositories() []string  { return s.patterns }
func (s *memorySettings) Repositories() []string         { return s.learn }
func (s *memorySettings) TaskPolicy(repo, _ string) (flow.Policy, error) {
	if hasRepo(s.gone, repo) {
		return flow.Policy{}, flow.ErrRepoNotConfigured
	}
	return flow.Policy{}, nil
}
func (s *memorySettings) ProposalLabels(repo string) []string           { return s.labels(repo) }
func (s *memorySettings) ReviewProposals(string) config.ReviewProposals { return s.reviews }

// memoryProposals are the proposals and their figures on a store in memory and
// the fake tracker.
type memoryProposals struct {
	*memoryStore
	loggedFacts
	settings *memorySettings
	issues   *lateProposals
	pass     proposalPass
	figures  proposalMeasures
	// effects are the figures that were read.
	effects []report.EffectQuery
}

func newMemoryProposals(t *testing.T) *memoryProposals {
	t.Helper()
	m := &memoryProposals{memoryStore: newMemoryStore(t), issues: &lateProposals{Tracker: fake.NewTracker(nil)},
		settings: &memorySettings{observe: []string{repo}, labels: (&config.File{Repos: []config.Repo{{Repo: repo}}}).ProposalLabels,
			reviews: config.ReviewProposals{Limit: config.DefaultReviewProposalsLimit}}}
	m.loggedFacts = loggedFacts{m.write}
	log := slog.New(slog.DiscardHandler)
	writer := proposalWriter{store: m, create: m.issues.CreateProposal, log: log}
	protected := func(string) []string { return nil }
	m.pass = proposalPass{
		store: m, settings: m.settings, list: m.issues.Proposals, now: m.clock.Now, log: log,
		memory: proposalMemory{mu: &sync.Mutex{}, retries: map[string]retry{}, read: map[string]time.Time{}, seen: map[string]map[int]SeenProposal{}},
		entries: entryProposals{store: m, writer: writer, protected: protected,
			patternTasks: func(ctx context.Context, repo string) (map[int][]patternNote, error) {
				return patternTasks(ctx, m, repo)
			}},
		findings: findingProposals{store: m, writer: writer, protected: protected, reviews: m.settings.ReviewProposals},
		reviews:  reviewFindings{m},
		points:   checkPoints{m},
		patterns: patternProposals{store: m, writer: writer, protected: protected, now: m.clock.Now},
	}
	m.figures = proposalMeasures{
		store: m, settings: m.settings, list: m.issues.Proposals, comment: m.issues.CommentProposal,
		effect: func(_ context.Context, q report.EffectQuery) (report.Effect, error) {
			m.effects = append(m.effects, q)
			return report.Effect{Figure: q.Figure, Files: q.Files, Direction: q.Direction, Result: report.EffectBetter}, nil
		},
		retries: map[string]retry{}, now: m.clock.Now, log: log,
	}
	return m
}

// react is what a pass of the dispatcher does for the proposals.
func (m *memoryProposals) react() {
	m.t.Helper()
	if err := m.pass.run(m.t.Context()); err != nil {
		m.t.Fatal(err)
	}
	m.measure()
}

func (m *memoryProposals) measure() {
	m.t.Helper()
	if err := m.figures.run(m.t.Context()); err != nil {
		m.t.Fatal(err)
	}
}

func (m *memoryProposals) created(want int) []fake.Proposal {
	m.t.Helper()
	m.react()
	got := m.issues.Created()
	if len(got) != want {
		m.t.Fatalf("%d proposals, want %d: %+v", len(got), want, got)
	}
	return got
}

// reasons are why the entries with a part in their reason were skipped.
func (m *memoryProposals) reasons(part string) (out []string) {
	for _, ev := range m.events(EventProposalSkipped) {
		var p proposalRecord
		if m.read(ev, &p); strings.Contains(p.Reason, part) {
			out = append(out, p.Reason)
		}
	}
	return out
}

func (m *memoryProposals) skipped(part string) {
	m.t.Helper()
	if len(m.reasons(part)) == 0 {
		m.t.Errorf("no entry was skipped with %q", part)
	}
}

// closed are the issues that were recorded as closed.
func (m *memoryProposals) closed() (out []int) {
	for _, ev := range m.events(events.ProposalState) {
		var p proposalRecord
		if m.read(ev, &p); !*p.Open {
			out = append(out, p.Issue)
		}
	}
	return out
}

// task is a new task of a flow, requested now for a cause.
func (m *memoryProposals) task(flowName, cause string) store.ItemRef {
	m.t.Helper()
	ref := store.ItemRef{Repo: repo, Number: 100 + len(m.items), Kind: store.KindTask}
	m.items[ref] = store.Item{Ref: ref, FlowName: flowName, Step: flow.StepNew}
	m.write(store.SourceDispatcher, flow.EventTaskRequested, &ref, flow.TaskRequest{Cause: cause})
	return ref
}

// ends sets the state in which a task ends at a step.
func (m *memoryProposals) ends(ref store.ItemRef, step string, state any) {
	m.t.Helper()
	item := m.items[ref]
	item.Step, item.State = step, m.json(state)
	m.items[ref] = item
	m.write(store.SourceDispatcher, flow.EventStepChanged, &ref, map[string]string{"to": step})
}

// report is the kept report of a watching session with the entries.
func (m *memoryProposals) report(entries ...string) {
	m.t.Helper()
	ref := m.task(flow.KindObserve, "")
	m.write(store.SourceDispatcher, EventReportAccepted, &ref, json.RawMessage(`{"entries":[`+strings.Join(entries, ",")+`]}`))
	m.react()
}

// published accepts an issue and publishes its report.
func (m *memoryProposals) published(number int, p flow.ReportPublished) {
	m.t.Helper()
	item := ref(number)
	m.write(events.SourceGitHub, events.ItemAccepted, &item, events.Item{Number: number, Paths: []string{"internal/flow/"}})
	m.write(store.SourceDispatcher, flow.EventReportPublished, &item, p)
	m.react()
}

// answer publishes a report with confirmed findings.
func (m *memoryProposals) answer(number int, findings ...protocol.ReportFinding) {
	m.t.Helper()
	m.published(number, flow.ReportPublished{Report: &protocol.Report{Summary: "The answer.", Findings: findings}})
}

// projectReview is a project review that ended done with checked findings.
func (m *memoryProposals) projectReview(findings ...protocol.ProjectFinding) {
	m.t.Helper()
	m.reviewEnds(flow.StepDone, protocol.ProjectReport{Summary: "Stands well.", Findings: findings})
}

func (m *memoryProposals) reviewEnds(step string, of protocol.ProjectReport) {
	m.t.Helper()
	m.ends(m.task(flow.KindProjectReview, ""), step, map[string]any{"report": of, "checked": true})
	m.react()
}

// redTask is a task that was started for the red phase of a base.red event and
// ended at a step.
func (m *memoryProposals) redTask(red int64, step string) {
	m.t.Helper()
	i := slices.IndexFunc(m.log, func(ev store.Event) bool { return ev.Position == red })
	ref := store.ItemRef{Repo: repo, Number: 100 + len(m.items), Kind: store.KindTask}
	m.items[ref] = store.Item{Ref: ref, FlowName: flow.KindRedBase, Step: step}
	if _, _, err := m.AppendEvent(m.t.Context(), store.NewEvent{Source: store.SourceDispatcher, Type: flow.EventTaskRequested, Item: &ref,
		Key: fmt.Sprintf("task/%s/red-base/%s", repo, m.log[i].Key), Payload: json.RawMessage(`{}`)}); err != nil {
		m.t.Fatal(err)
	}
}
