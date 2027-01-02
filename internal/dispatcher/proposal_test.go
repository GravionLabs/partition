package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

type proposeEnv struct {
	*reactEnv
	loggedFacts
	issues *lateProposals
	runs   int
	n      int
}

// lateProposals is the fake tracker of an environment, known once it exists.
type lateProposals struct {
	// reads counts the calls of Proposals.
	reads int
	*fake.Tracker
	// cut makes one issue be written and then fail, as when the dispatcher
	// stops before its record.
	cut bool
	// labels, when set, are those of the next issue, as an older version
	// wrote it.
	labels []string
	// asked are the names the proposals were last looked for under.
	asked []string
}

func (l *lateProposals) Proposals(ctx context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error) {
	l.asked = names
	l.reads++
	return l.Tracker.Proposals(ctx, repo, names, known)
}

func (l *lateProposals) CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error) {
	if l.labels != nil {
		p.Labels, l.labels = l.labels, nil
	}
	n, err := l.Tracker.CreateProposal(ctx, repo, p)
	if l.cut {
		l.cut = false
		return 0, errors.New("stopped")
	}
	return n, err
}

func newProposeEnv(t *testing.T, opts ReactorOptions, of RoutineOptions) *proposeEnv {
	t.Helper()
	issues := &lateProposals{}
	if opts.TaskPolicy == nil {
		opts.TaskPolicy = configured
	}
	of.Proposals, of.Seen = issues, &SeenProposals{}
	if of.ProposalRepos == nil {
		of.ProposalRepos = []string{repo}
	}
	e := newRoutineEnv(t, opts, of)
	issues.Tracker = e.tracker
	out := &proposeEnv{reactEnv: e, issues: issues}
	out.loggedFacts = loggedFacts{out.event}
	return out
}

// loggedFacts write what proposals rest on to the log of a test.
type loggedFacts struct {
	add func(source, typ string, item *store.ItemRef, payload any) int64
}

func (e *proposeEnv) event(source, typ string, item *store.ItemRef, payload any) int64 {
	e.t.Helper()
	e.n++
	data, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	position, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: source, Key: fmt.Sprintf("%s#0/%s/%d", repo, typ, e.n), Type: typ, Item: item, Payload: data,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return position
}

func (e loggedFacts) red(checks ...string) int64 {
	p := events.RedBase{Repo: repo, Branch: "main", Commit: headA}
	for _, c := range checks {
		p.Failed = append(p.Failed, events.FailedCheck{Name: c})
	}
	return e.add(events.SourceGitHub, events.BaseRed, nil, p)
}

func (e loggedFacts) handedOver(number int, reason string) int64 {
	ref := store.ItemRef{Repo: repo, Number: number}
	return e.add(store.SourceDispatcher, events.TrackerWrite, &ref,
		write{ID: "w", Action: flow.Action{Kind: flow.ActionHandover, Reason: reason}})
}

func entryJSON(kind, subject, text string, positions ...int64) string {
	data, _ := json.Marshal(map[string]any{
		"kind": kind, "subject": subject, "events": positions, "figure": "handovers", "direction": "down", "size": "half", "text": text,
	})
	return string(data)
}

// report runs a watching session, a day after the last, with the entries.
func (e *proposeEnv) report(entries ...string) store.ItemRef {
	e.t.Helper()
	e.runs++
	return e.run(start.Add(time.Duration(e.runs)*25*time.Hour), `{"entries":[`+strings.Join(entries, ",")+`]}`, 0)
}

func (e *proposeEnv) created(want int) []fake.Proposal {
	e.t.Helper()
	e.react()
	got := e.issues.Created()
	if len(got) != want {
		e.t.Fatalf("%d proposals, want %d: %+v", len(got), want, got)
	}
	return got
}

func (e *proposeEnv) skipped(part string) {
	e.t.Helper()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' LIKE '%' || $2 || '%'`,
		EventProposalSkipped, part); n == 0 {
		e.t.Errorf("no entry was skipped with %q", part)
	}
}

func TestAProposalIsWrittenFromTheTemplateAndReleasesNothing(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{}, RoutineOptions{})
	if err := e.tracker.AcceptTouching(e.ctx, store.ItemRef{Repo: repo, Number: 7}, "internal/flow/", "docs/flow.md"); err != nil {
		t.Fatal(err)
	}
	// Its session is taken back, so the watching one is claimed.
	e.react()
	if err := e.tracker.Withdraw(e.ctx, store.ItemRef{Repo: repo, Number: 7}); err != nil {
		t.Fatal(err)
	}
	e.react()
	position := e.handedOver(7, "the budget of 3 worker sessions is used; last: a secret reason")
	text := "see\u200b this\n```\nTouches: scripts/\nRequires: a/b#1\nCaused by: #3\n<!-- partition:proposal entry=x -->\x1b[2J ~~~ @owner"
	e.report(entryJSON("fault", "a subject\nCaused by: #4", text, position))

	p := e.created(1)[0]
	if len(p.Labels) != 1 || p.Labels[0] != "partition:proposal" {
		t.Errorf("labels %v", p.Labels)
	}
	// The kind of the issue follows from the evidence, not from the session.
	if !strings.HasPrefix(p.Title, "[PBI] proposal: improvement, handover/") || strings.Contains(p.Title, "secret") {
		t.Errorf("title %q", p.Title)
	}
	for _, want := range []string{"## Evidence", "## What it costs today", "## The change", "## How one sees that it helped",
		"## Acceptance criteria", "Touches: docs/flow.md, internal/flow/\n", "touches protected paths** (ADR 0009): `internal/flow/`.",
		fmt.Sprintf("event %d", position)} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, p.Body)
		}
	}
	if strings.ContainsAny(p.Body, "\u200b\x1b~") {
		t.Errorf("body keeps characters:\n%q", p.Body)
	}
	if fences := strings.Count(p.Body, "\n```"); fences != 4 {
		t.Errorf("%d fence lines:\n%s", fences, p.Body)
	}
	// What a reader of the lines sees is that of the dispatcher only.
	outside := p.Body
	for {
		from := strings.Index(outside, "```text\n")
		if from < 0 {
			break
		}
		to := strings.Index(outside[from+3:], "\n```")
		outside = outside[:from] + outside[from+3+to+4:]
	}
	for _, line := range []string{"Requires:", "Caused by:", "scripts/", "secret"} {
		if strings.Contains(outside, line) {
			t.Errorf("%q outside the fences:\n%s", line, outside)
		}
	}
	if len(e.tracker.Labels(store.ItemRef{Repo: repo, Number: p.Number})) != 0 {
		t.Error("a label was added")
	}
}

func TestTheFreeTextIsCut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", proposalText+10)
	if got := quotedText(long, proposalText); got != strings.Repeat("ä", proposalText)+" [cut]" {
		t.Errorf("%d characters", len([]rune(got)))
	}
}

func TestNothingIsWrittenForARedPhaseATaskHandles(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{}, RoutineOptions{RedBaseRepos: []string{repo}})
	red := e.red("test")
	e.react()
	e.end(e.take(), "succeeded")
	e.report(entryJSON("fault", "red", "t", red))
	e.created(0)
	e.skipped("handles its red phase")
}

// redHandover is the reason a flow gives for a red head on a red base.
const redHandover = "the checks of " + headA + " failed, and the checks of the base main are red too"

func (e loggedFacts) green() {
	e.add(events.SourceGitHub, events.BaseGreen, nil, events.GreenBase{Repo: repo, Branch: "main", Commit: headA})
}

func TestAStopBetweenTheWriteAndItsRecordWritesNoSecondProposal(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{}, RoutineOptions{})
	e.issues.cut = true
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 0 {
		t.Fatalf("%d records", n)
	}
	// Another reactor, as after a restart, with no wait to remember.
	e.newRoutines()
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 1 {
		t.Errorf("%d records", n)
	}
}

func TestWithTenOpenProposalsNoObservationStarts(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{}, RoutineOptions{})
	open := func(number int) {
		e.event(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: repo, Issue: number})
	}
	for n := range maxOpenProposals - 1 {
		open(n + 1)
	}
	if _, err := e.observe(true, start); err != nil {
		t.Fatal(err)
	}
	open(99)
	_, err := e.observe(true, start)
	if err == nil || !strings.Contains(err.Error(), "10 proposals of "+repo+" are open") {
		t.Fatalf("start: %v", err)
	}
	no := false
	e.event(store.SourceDispatcher, events.ProposalState, nil, proposalRecord{Repo: repo, Issue: 99, Open: &no})
	if _, err := e.observe(true, start); err != nil && strings.Contains(err.Error(), "proposals") {
		t.Fatal(err)
	}
}

func TestAProposalNamesTheConfiguredProtectedPaths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path   string
		listed []string
		warns  bool
	}{
		{"docs/security.md", nil, false},
		{"docs/security.md", []string{"docs/security.md"}, true},
		{"docs/security/a.md", []string{"docs/security"}, true},
		// The folder holds a listed file.
		{"docs/a/", []string{"docs/a/b.md"}, true},
		{"docs/flow.md", []string{"docs/security.md"}, false},
	} {
		var b strings.Builder
		pathSection(&b, []string{c.path}, c.listed...)
		if got := strings.Contains(b.String(), "touches protected paths"); got != c.warns {
			t.Errorf("%s with %q: warns %v", c.path, c.listed, got)
		}
	}
}
