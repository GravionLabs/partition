package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

type proposeEnv struct {
	*reactEnv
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

func newProposeEnv(t *testing.T, opts ReactorOptions) *proposeEnv {
	t.Helper()
	issues := &lateProposals{}
	if opts.TaskPolicy == nil {
		opts.TaskPolicy = configured
	}
	opts.Proposals = issues
	if opts.ProposalRepos == nil {
		opts.ProposalRepos = []string{repo}
	}
	e := newReactEnv(t, opts)
	issues.Tracker = e.tracker
	return &proposeEnv{reactEnv: e, issues: issues}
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

func (e *proposeEnv) red(checks ...string) int64 {
	p := events.RedBase{Repo: repo, Branch: "main", Commit: headA}
	for _, c := range checks {
		p.Failed = append(p.Failed, events.FailedCheck{Name: c})
	}
	return e.event(events.SourceGitHub, events.BaseRed, nil, p)
}

func (e *proposeEnv) handedOver(number int, reason string) int64 {
	ref := store.ItemRef{Repo: repo, Number: number}
	return e.event(store.SourceDispatcher, events.TrackerWrite, &ref,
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
	e := newProposeEnv(t, ReactorOptions{})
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
	long := strings.Repeat("ä", proposalText+10)
	if got := quotedText(long, proposalText); got != strings.Repeat("ä", proposalText)+" [cut]" {
		t.Errorf("%d characters", len([]rune(got)))
	}
}

func TestAFingerprintIsProposedOnceAndADeclinedOneNever(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.report(entryJSON("fault", "one", "t", e.handedOver(7, "two reviews approved #7 without showing it; first: a")))
	first := e.created(1)[0]

	// Another subject, item and number in the reason: the same evidence.
	e.report(entryJSON("improvement", "two", "t", e.handedOver(8, "two reviews approved #8 without showing it; first: b")))
	e.created(1)
	e.skipped("open proposal")

	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "three", "t", e.handedOver(9, "two reviews approved #9 without showing it")))
	e.created(1)
	e.skipped("declined")
}

func TestADeclinedRedPhaseHoldsForThatPhaseOnly(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	red := e.red("test")
	e.report(entryJSON("fault", "red", "t", red))
	first := e.created(1)[0]
	if !strings.Contains(first.Body, "The check `test` passes on the base.") {
		t.Errorf("body:\n%s", first.Body)
	}
	e.issues.CloseProposal(first.Number, "duplicate", e.clock.Now())
	e.report(entryJSON("fault", "same phase", "t", red))
	e.created(1)
	e.report(entryJSON("fault", "a later phase", "t", e.red("test")))
	e.created(2)
}

func TestADeclinedFailedCheckDoesNotSilenceARedBase(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	failed := e.event(events.SourceGitHub, events.ChecksCompleted, nil,
		map[string]any{"failed_checks": []events.FailedCheck{{Name: "test"}}})
	e.report(entryJSON("fault", "pull request", "t", failed))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "red", "t", e.red("test")))
	e.created(2)
}

// The reasons as the flows write them, with another commit each time.
func TestTheCommitOfAHandoverIsNotPartOfItsFingerprint(t *testing.T) {
	const one, two = "1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b", "fedcba9876543210fedcba9876543210fedcba98"
	for _, reason := range []string{
		"the checks of %s did not finish within 30 minutes",
		"the checks of %s failed, and the checks of the base main are red too",
		"a person reviews and merges #7 at %s",
	} {
		t.Run(reason, func(t *testing.T) {
			e := newProposeEnv(t, ReactorOptions{})
			e.report(entryJSON("fault", "one", "t", e.handedOver(7, fmt.Sprintf(reason, one))))
			first := e.created(1)[0]
			if !strings.Contains(first.Title, "SHA") {
				t.Errorf("title %q", first.Title)
			}
			e.report(entryJSON("fault", "two", "t", e.handedOver(8, fmt.Sprintf(reason, two))))
			e.created(1)
			e.skipped("open proposal")
		})
	}
}

func TestAProposalWhoseMarkAPersonRemovedIsStillKnown(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	red := e.red("test")
	e.report(entryJSON("fault", "a", "t", red))
	first := e.created(1)[0]
	e.issues.UnmarkProposal(first.Number)
	e.clock.Advance(proposalStates)
	e.report(entryJSON("fault", "b", "t", red))
	e.created(1)
	e.skipped("open proposal")
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'open' = 'false'`, events.ProposalState); n != 0 {
		t.Errorf("recorded as closed %d times", n)
	}
	// The phase comes from the log too.
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "c", "t", red))
	e.created(1)
	e.skipped("declined")
}

func TestACompletedRedPhaseIsProposedAgainForALaterOne(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	red := e.red("test")
	e.report(entryJSON("fault", "red", "t", red))
	first := e.created(1)[0]
	// The evidence began before the close.
	e.clock.Advance(time.Hour)
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now())
	e.report(entryJSON("fault", "from before", "t", red))
	e.created(1)
	e.skipped("before the fix")

	// A phase that begins after the close.
	e.clock.Advance(time.Hour)
	e.report(entryJSON("fault", "again", "t", e.red("test")))
	second := e.created(2)[1]
	if !strings.Contains(second.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", second.Body)
	}
}

func TestACompletedProposalIsProposedAgainOnlyFromANewVersion(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	started := func(version string) {
		e.event(store.SourceDispatcher, store.EventDispatcherStarted, nil, map[string]string{"version": version})
	}
	started("1")
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now())
	e.clock.Advance(time.Hour)
	started("1")
	e.report(entryJSON("fault", "b", "t", e.handedOver(8, "stuck")))
	e.created(1)
	started("2")
	e.report(entryJSON("fault", "c", "t", e.handedOver(9, "stuck")))
	e.created(2)
}

func TestNothingIsWrittenForARedPhaseATaskHandles(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{RedBaseRepos: []string{repo}})
	red := e.red("test")
	e.react()
	e.end(e.take(), "succeeded")
	e.report(entryJSON("fault", "red", "t", red))
	e.created(0)
	e.skipped("handles its red phase")
}

// redHandover is the reason a flow gives for a red head on a red base.
const redHandover = "the checks of " + headA + " failed, and the checks of the base main are red too"

func (e *proposeEnv) green() {
	e.event(events.SourceGitHub, events.BaseGreen, nil, events.GreenBase{Repo: repo, Branch: "main", Commit: headA})
}

func TestNothingIsWrittenForAHandoverOfARedPhaseATaskHandles(t *testing.T) {
	for _, reason := range []string{
		redHandover,
		"the checks of " + headA + " failed, and the checks of the base main were red too and have not turned green; last: x",
	} {
		t.Run(reason, func(t *testing.T) {
			e := newProposeEnv(t, ReactorOptions{RedBaseRepos: []string{repo}})
			e.red("test")
			e.react()
			e.end(e.take(), "succeeded")
			e.report(entryJSON("improvement", "red", "t", e.handedOver(7, reason)))
			e.created(0)
			e.skipped("handles its red phase")
		})
	}
}

func TestAHandoverAfterTheBaseTurnedGreenIsOfThePhaseOfItsRepairSession(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{RedBaseRepos: []string{repo}})
	e.red("test")
	e.react()
	e.end(e.take(), "succeeded")
	ref := store.ItemRef{Repo: repo, Number: 7}
	e.event(store.SourceDispatcher, flow.EventRepairSession, &ref, map[string]string{"cause": "base"})
	e.green()
	e.report(entryJSON("fault", "red", "t", e.handedOver(7, redHandover+"; a repair session looked at it")))
	e.created(0)
	e.skipped("handles its red phase")
}

func TestADeclinedRedHandoverHoldsForItsPhaseOnly(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.red("test")
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, redHandover)))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "same phase", "t", e.handedOver(8, redHandover)))
	e.created(1)
	e.skipped("declined")
	e.green()
	e.red("test")
	e.report(entryJSON("fault", "a later phase", "t", e.handedOver(9, redHandover)))
	e.created(2)
}

func TestNothingIsWrittenForACriterionThatHasAnIssue(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.event(events.SourceGitHub, events.DefectReported, nil, events.Defect{Repo: repo, Issue: 40, Item: 7})
	e.report(entryJSON("fault", "criterion", "t", e.handedOver(7, "stuck")))
	e.created(0)
	e.skipped("names item #7")
}

func TestAFailedWriteIsTriedAgainAndGivesOneIssue(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.tracker.Fail(errors.New("down"))
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(0)
	e.tracker.Fail(nil)
	e.created(0)
	e.clock.Advance(closeRetry)
	e.created(1)
	e.created(1)
}

func TestAStopBetweenTheWriteAndItsRecordWritesNoSecondProposal(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.issues.cut = true
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 0 {
		t.Fatalf("%d records", n)
	}
	// Another reactor, as after a restart, with no wait to remember.
	clear(e.reactor.proposalRetries)
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 1 {
		t.Errorf("%d records", n)
	}
}

// endedLabels are the fixed repositories with the label names of a file.
type endedLabels struct {
	ReactorRepositories
	file *config.File
}

func (r endedLabels) ProposalLabels(repo string) []string { return r.file.ProposalLabels(repo) }

func TestAProposalUnderTheOldNameIsFoundUntilTheChangeoverEnds(t *testing.T) {
	for name, c := range map[string]struct {
		ended bool
		asked []string
		want  int
	}{
		"not ended": {false, []string{"partition:proposal", "agent:proposal"}, 1},
		"ended":     {true, []string{"partition:proposal"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := newProposeEnv(t, ReactorOptions{})
			file := &config.File{Repos: []config.Repo{{Repo: repo, OldLabelsEnded: c.ended}}}
			set := endedLabels{fixedReactor{e.reactor}, file}
			e.reactor.repositories = func() ReactorRepositories { return set }
			// An issue under the old name that the log has no record of.
			e.issues.labels, e.issues.cut = []string{"agent:proposal"}, true
			e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
			e.created(1)
			clear(e.reactor.proposalRetries)
			e.created(c.want)
			if !slices.Equal(e.issues.asked, c.asked) {
				t.Errorf("asked for %v, want %v", e.issues.asked, c.asked)
			}
		})
	}
}

func TestWithoutTheSettingThereIsNoProposal(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{ProposalRepos: []string{"acme/other"}})
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(0)
}

func TestWithTenOpenProposalsNoObservationStarts(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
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

func TestWithTheSettingOffClosedProposalsLetAnObservationStart(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{ProposalRepos: []string{"acme/other"}})
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	// Written while the setting was on; one repository is no longer configured.
	for range maxOpenProposals {
		n, err := e.tracker.CreateProposal(e.ctx, repo, events.NewProposal{})
		if err != nil {
			t.Fatal(err)
		}
		e.event(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: repo, Issue: n})
	}
	e.event(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: "acme/gone", Issue: 1})
	later := start.Add(100 * time.Hour)
	first := e.created(maxOpenProposals)[0]
	if _, err := e.observe(true, later); err == nil || !strings.Contains(err.Error(), "10 proposals of "+repo+" are open") {
		t.Fatalf("start: %v", err)
	}
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now())
	e.clock.Advance(proposalStates)
	// The entry of the report is still not written.
	e.created(maxOpenProposals)
	if _, err := e.observe(true, later); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalState); n != 1 {
		t.Errorf("%d states", n)
	}
}

func TestAClosedProposalIsRecorded(t *testing.T) {
	e := newProposeEnv(t, ReactorOptions{})
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	p := e.created(1)[0]
	e.issues.CloseProposal(p.Number, "completed", e.clock.Now())
	e.clock.Advance(proposalStates)
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'open' = 'false'`, events.ProposalState); n != 1 {
		t.Errorf("%d states", n)
	}
}

func TestProtectedPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"docs/flow.md": false, "docs/research-log/": false, "site/src/content/x.md": false,
		"docs/": true, "docs/adr/0009.md": true, "docs/names_test.go": true, "internal/flow/": true,
		"docs/../scripts/": true, "new/": true, ".": true,
		"GLOSSARY.md": false, "docs/GLOSSARY.md": false, "web/GLOSSARY.md": true,
		"web/src/app/item/item.ts": false, "web/src/app/item/": false, "web/src/app/item/item.spec.ts": false,
		"web/src/index.html": false, "web/src/app/data/read.ts": false, "web/src/app/authors.ts": false,
		"web/src/app/auth/session.ts": true, "web/src/app/auth/": true, "web/src/app/auth/oidc-session.spec.ts": true,
		"web/src/app/data/api.ts": true, "web/src/main.ts": true, "web/src/app/app.config.ts": true,
		"web/src/testing/dispatcher.ts": true, "web/src/testing/": true,
		"web/src/app/item/../auth/session.ts": true,
		// A folder that holds a closed path.
		"web/": true, "web/src/": true, "web/src/app/": true, "web/src/app/data/": true,
		"web/angular.json": true, "web/package.json": true, "web/eslint.config.js": true, "web/new/a.ts": true,
	} {
		if got := protectedPath(path); got != want {
			t.Errorf("protected(%q) = %v", path, got)
		}
	}
}

func TestAProposalNamesTheConfiguredProtectedPaths(t *testing.T) {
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
