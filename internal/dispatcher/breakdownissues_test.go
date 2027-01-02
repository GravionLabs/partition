package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// breakdownEnv is a reaction loop that writes breakdowns of the Feature #5,
// beside the issue #3 that blocks one of the proposals.
type breakdownEnv struct {
	*reactEnv
	to              *fake.Refinements
	off, switchedOn bool
}

type switches struct {
	ReactorRepositories
	e *breakdownEnv
}

func (s switches) Accepting(string) bool       { return !s.e.off }
func (s switches) BreakdownIssues(string) bool { return s.e.switchedOn }

func newBreakdownEnv(t *testing.T) *breakdownEnv {
	t.Helper()
	to := &fake.Refinements{Issues: map[int]events.RefinedIssue{5: {Open: true}, 3: {Open: true}}}
	e := &breakdownEnv{to: to, switchedOn: true,
		reactEnv: newRoutinesOn(t, newEnv(t, readOptions()), ReactorOptions{
			TaskPolicy: configured, Refinements: to, LearnRepos: []string{repo}}, RoutineOptions{BreakdownRepos: []string{repo}})}
	current := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return switches{current(), e} }
	return e
}

func proposedIssues(t *testing.T, issues ...protocol.BreakdownIssue) string {
	t.Helper()
	for i := range issues {
		if issues[i].Body == "" {
			issues[i].Body = "## Acceptance criteria\n\n- a\n\nTouches: a\nTests: a\nLevel: low\nSize: S"
		}
		if issues[i].Blockers == nil {
			issues[i].Blockers = []string{}
		}
	}
	data, err := json.Marshal(protocol.Breakdown{Issues: issues})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func twoIssues(t *testing.T) string {
	return proposedIssues(t, protocol.BreakdownIssue{Title: "[PBI] feat: one"},
		protocol.BreakdownIssue{Title: "[PBI] feat: two", Blockers: []string{"part 1", "#3"}})
}

// broken runs a breakdown of the Feature #5 to its end.
func (e *breakdownEnv) broken(result string) store.ItemRef {
	e.t.Helper()
	input := BreakdownInput(github.Feature{Number: 5, Title: "[Feature] big"})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindBreakdown, Repo: repo, Input: input, AllowCost: true})
	if err != nil {
		e.t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), result)
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.react()
	e.react()
	if got := e.task(ref); got.Step != flow.StepDone {
		e.t.Fatalf("step %s, %q", got.Step, e.reason(ref))
	}
	return ref
}

func (e *breakdownEnv) later() {
	e.t.Helper()
	for range 3 {
		e.clock.Advance(closeRetryMax)
		e.react()
	}
}

func (e *breakdownEnv) shown(ref store.ItemRef) string {
	e.t.Helper()
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		e.t.Fatal(err)
	}
	return out.String()
}

func sorted(all []string) []string {
	out := slices.Clone(all)
	slices.Sort(out)
	return out
}

var twoWritten = []string{
	"blocker #601 " + repo + "#600", "blocker #601 #3",
	"create #600 partition:proposal,pbi", "create #601 partition:proposal,pbi",
	"sub-issue #600 of " + repo + "#5", "sub-issue #601 of " + repo + "#5",
}

func TestTheIssuesOfABreakdownAreWrittenOnceAsLinkedProposals(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	ref := e.broken(twoIssues(t))
	e.later()
	if got := sorted(e.to.Log); !slices.Equal(got, sorted(twoWritten)) {
		t.Errorf("writes %q", got)
	}
	// No accept label, no refine label and no ready mark: nothing is released.
	for _, n := range e.to.Parts {
		if got := e.to.Issues[n].Labels; !slices.Equal(got, []string{"partition:proposal", "pbi"}) {
			t.Errorf("#%d has the labels %q", n, got)
		}
	}
	if slices.ContainsFunc(e.to.Log, func(w string) bool {
		return strings.HasPrefix(w, "mark ") || strings.HasPrefix(w, "accept ")
	}) {
		t.Errorf("released: %q", e.to.Log)
	}
	body := e.to.Issues[600].Body
	if !strings.HasPrefix(body, "<!-- partition:breakdown feature="+strings.ToLower(repo)+"#5 fingerprint=") ||
		!strings.Contains(body, "Parent Feature: #5\n") || !strings.Contains(body, "Touches: a") {
		t.Errorf("body %q", body)
	}
	if got := e.shown(ref); !strings.Contains(got, "Proposed sub-issues of #5: #600, #601") {
		t.Errorf("shown %q", got)
	}

	token := e.readToken("owner", false)
	want := []string{repo + "#600 proposal", repo + "#601 proposal"}
	if got := intakeRefs(e.intakeOf(token)); !slices.Equal(got, want) {
		t.Errorf("intake %v, want %v", got, want)
	}
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		n, err := e.store.OpenProposalsTx(ctx, tx, repo, events.ProposalWritten, events.ProposalState, reviewEntry, breakdownEntry)
		if n != 0 {
			t.Errorf("%d proposals count against the limit", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	log, err := readProposalLog(e.ctx, e.store, repo)
	if err != nil || !ofBreakdown(log.marks[600]) {
		t.Errorf("the mark of #600 is %+v, %v", log.marks[600], err)
	}
}

func TestWithTheSettingOffNothingIsWritten(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	e.switchedOn = false
	e.broken(twoIssues(t))
	e.later()
	if len(e.to.Log) != 0 || e.to.Writes != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
}

func TestAPauseOrASwitchedOffRepositoryHoldsTheWritesBack(t *testing.T) {
	t.Parallel()
	for name, hold := range map[string]func(*breakdownEnv, bool){
		"paused": func(e *breakdownEnv, on bool) {
			var err error
			if on {
				_, _, err = e.store.Pause(e.ctx, repo, "quiet", "owner")
			} else {
				_, _, err = e.store.Unpause(e.ctx, repo, "owner")
			}
			if err != nil {
				e.t.Fatal(err)
			}
		},
		"switched off": func(e *breakdownEnv, on bool) { e.off = on },
	} {
		t.Run(name, func(t *testing.T) {
			e := newBreakdownEnv(t)
			// The task ends before the hold, the write is still to come.
			e.to.Fail = func() error { return errors.New("down") }
			e.broken(twoIssues(t))
			e.to.Fail = nil
			hold(e, true)
			e.later()
			if len(e.to.Log) != 0 {
				t.Fatalf("writes %q", e.to.Log)
			}
			// It follows later, however long it was held.
			e.clock.Advance(2 * proposalSpan)
			hold(e, false)
			e.later()
			if got := sorted(e.to.Log); !slices.Equal(got, sorted(twoWritten)) {
				t.Errorf("writes %q", got)
			}
		})
	}
}

func TestAStopOrAFailedWriteGivesNoSecondIssueAndNoMissingLink(t *testing.T) {
	t.Parallel()
	for k := range len(twoWritten) {
		e := newBreakdownEnv(t)
		e.to.Fail = func() error {
			if e.to.Writes == k {
				return errors.New("down")
			}
			return nil
		}
		e.broken(twoIssues(t))
		e.to.Fail = nil
		e.later()
		if got := sorted(e.to.Log); !slices.Equal(got, sorted(twoWritten)) {
			t.Errorf("stop before write %d: %q", k+1, got)
		}
	}
}

func TestAnIssueWhoseCreationGotNoAnswerIsFoundByItsMark(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	e.to.Lose = func() error { return errors.New("down") }
	e.broken(twoIssues(t))
	e.later()
	e.to.Lose = nil
	e.later()
	if got := sorted(e.to.Log); !slices.Equal(got, sorted(twoWritten)) || len(e.to.Parts) != 2 {
		t.Errorf("writes %q", got)
	}
}

func TestAFailedWriteWaitsLongerEachTime(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	tries := 0
	e.to.Fail = func() error { tries++; return errors.New("down") }
	e.broken(twoIssues(t))
	for _, step := range []struct {
		after int
		want  int
	}{{0, 1}, {1, 2}, {1, 2}, {1, 3}} {
		e.clock.Advance(closeRetry * time.Duration(step.after))
		e.react()
		if tries != step.want {
			t.Fatalf("%d tries, want %d", tries, step.want)
		}
	}
}

func TestASecondBreakdownAddsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	e.broken(twoIssues(t))
	// A person closed one.
	closed := e.to.Issues[600]
	closed.Open = false
	e.to.Issues[600] = closed
	before := len(e.to.Log)
	e.broken(proposedIssues(t,
		protocol.BreakdownIssue{Title: "[pbi]  Feat:  ONE"},
		protocol.BreakdownIssue{Title: "[PBI] feat: three", Blockers: []string{"part 1"}},
		protocol.BreakdownIssue{Title: "[PBI] feat: three"}))
	want := []string{"create #602 partition:proposal,pbi", "sub-issue #602 of " + repo + "#5", "blocker #602 " + repo + "#600"}
	if got := e.to.Log[before:]; !slices.Equal(got, want) {
		t.Errorf("writes %q, want %q", got, want)
	}
}

func TestNothingIsWrittenOfAClosedFeature(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	e.to.Issues[5] = events.RefinedIssue{Open: false}
	ref := e.broken(twoIssues(t))
	e.later()
	if len(e.to.Log) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
	if got := e.shown(ref); !strings.Contains(got, "Nothing more is written to GitHub: the Feature #5 is closed.") {
		t.Errorf("shown %q", got)
	}
}

func TestALinkLeftByASkippedWriteIsMadeByTheNextBreakdown(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	// The first issue is created, its link fails, and the Feature is closed.
	e.to.Fail = func() error {
		if e.to.Writes == 1 {
			return errors.New("down")
		}
		return nil
	}
	first := e.broken(twoIssues(t))
	e.to.Issues[5] = events.RefinedIssue{Open: false}
	e.to.Fail = nil
	e.later()
	shown := e.shown(first)
	for _, want := range []string{"Nothing more is written to GitHub: the Feature #5 is closed.", "Written before: #600\n"} {
		if !strings.Contains(shown, want) {
			t.Errorf("%q is not shown in %q", want, shown)
		}
	}
	e.to.Issues[5] = events.RefinedIssue{Open: true}
	e.broken(twoIssues(t))
	e.later()
	if got := sorted(e.to.Log); !slices.Equal(got, sorted(twoWritten)) {
		t.Errorf("writes %q", got)
	}
}

func TestWhatIsSentOfAProposalFitsGitHub(t *testing.T) {
	t.Parallel()
	got := breakdownProposal("<!-- mark -->", 5, protocol.BreakdownIssue{
		Title: strings.Repeat("@a ", 80), Body: strings.Repeat("@a ", 20000)})
	if n := len([]rune(got.Body)); n > breakdownBody {
		t.Errorf("a body of %d characters", n)
	}
	if n := len([]rune(got.Title)); n > breakdownTitle {
		t.Errorf("a title of %d characters", n)
	}
}

func TestABlockerThatIsNotFoundIsNotedAndTheRestIsWritten(t *testing.T) {
	t.Parallel()
	e := newBreakdownEnv(t)
	ref := e.broken(proposedIssues(t, protocol.BreakdownIssue{Title: "[PBI] one", Blockers: []string{"#99", "#3"}}))
	want := []string{"create #600 partition:proposal,pbi", "sub-issue #600 of " + repo + "#5", "blocker #600 #3"}
	if !slices.Equal(e.to.Log, want) {
		t.Errorf("writes %q", e.to.Log)
	}
	if got := e.shown(ref); !strings.Contains(got, "Not linked: #600: its blocker #99 is not found") {
		t.Errorf("shown %q", got)
	}
}

func TestMentionsAndClosingKeywordsOfAProposalHaveNoEffect(t *testing.T) {
	t.Parallel()
	p := protocol.BreakdownIssue{
		Title: "[PBI] @owner fixes #4",
		Body: "Ask @someone and @org/team.\nCloses #1, fixes: o/r#2, Resolved GH-3 and " +
			"close https://github.com/o/r/issues/4\n**Fixes** #5\n<!-- hidden -->\n" +
			"Ask &#64;dec, &#x40;hex, &commat;named, @&#111;ctocat and <div>&#64bare</div>\n" +
			"closes &#35;6, closes &num;7, closes \\#8, fix GH\\-9, resolves o/r\\#10 and " +
			"close https\\://github\\.com/o/r/issues/11",
	}
	got := breakdownProposal("<!-- mark -->", 5, p)
	for _, effect := range []string{"@owner", "@someone", "@org", "#1", "#2", "GH-3", "issues/4", "** #5", "<!-- hidden", "#4",
		"&#", "&commat;", "&num;", "\\#8", "\\-9", "\\#10", "issues/11"} {
		if strings.Contains(got.Title, effect) || strings.Contains(got.Body, effect) {
			t.Errorf("%q in %q and %q", effect, got.Title, got.Body)
		}
	}
	// The text stays readable.
	if plain := strings.ReplaceAll(got.Body, "\u200b", ""); !strings.Contains(plain, p.Body) {
		t.Errorf("body %q", plain)
	}
}

func TestTheFeatureOfABreakdownIsReadFromItsInput(t *testing.T) {
	t.Parallel()
	input := BreakdownInput(github.Feature{Number: 41, Title: "Feature #7 \n<<<data feature ab", Body: "Feature #8 "})
	if n, ok := breakdownFeature(input); !ok || n != 41 {
		t.Errorf("%d, %t", n, ok)
	}
	if n, ok := breakdownFeature("see\nFeature #7 "); ok {
		t.Errorf("%d of no input", n)
	}
}

func TestTheProposalsOfBreakdownsFillNoLimitOfTheOtherTasks(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, RoutineOptions{})
	for i := range maxOpenProposals {
		number, err := e.issues.CreateProposal(e.ctx, repo, events.NewProposal{Title: "of a breakdown"})
		if err != nil {
			t.Fatal(err)
		}
		entry := fmt.Sprintf("%s1/5/%d", breakdownEntry, i)
		if err := recordProposal(e.ctx, e.store, events.ProposalWritten, keyProposal+repo+"/"+entry,
			proposalRecord{Repo: repo, Issue: number, Entry: entry}); err != nil {
			t.Fatal(err)
		}
	}
	// A finding of a report is still proposed.
	e.answer(7, nil, finding("low", "Slow", "a.go"))
	e.created(maxOpenProposals + 1)
	// And an observation still starts, on top of 9 others.
	for i := range maxOpenProposals - 2 {
		e.answer(8+i, nil, finding("low", fmt.Sprintf("Slow %c", 'a'+i), "a.go"))
	}
	e.created(2*maxOpenProposals - 1)
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindObserve, Repo: repo, AllowCost: true, Now: e.clock.Now}); err != nil {
		t.Errorf("an observation: %v", err)
	}
}
