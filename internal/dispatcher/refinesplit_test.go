package dispatcher

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
)

// threeParts splits an issue into a part, a second one that waits for the
// first and a third one that waits for #9 only.
func threeParts(_ int, r *protocol.Refinement) {
	r.Blockers = []string{"#7"}
	r.Parts = []protocol.RefinementPart{
		{Title: "[PBI] one", Body: refinedBody, Blockers: []string{}},
		{Title: "[PBI] two", Body: refinedBody + "\nTwo.", Blockers: []string{"part 1", "#8"}},
		{Title: "[PBI] three", Body: refinedBody + "\nThree.", Blockers: []string{"#9"}},
	}
}

// splitShown is a shown run over issue 1 with the split, its blockers #7 to #9
// and the dependent #20; change changes the issue before the release.
func splitShown(t *testing.T, split func(int, *protocol.Refinement), links events.SplitContext) *shownEnv {
	t.Helper()
	e := releaseShown(t, split, 1)
	for _, n := range []int{7, 8, 9, 20, 30} {
		e.to.Issues[n] = events.RefinedIssue{Title: "other", Open: true}
	}
	e.to.Links = map[int]events.SplitContext{1: links}
	return e
}

var linked = events.SplitContext{Parent: repo + "#105", ParentKind: "Feature",
	Blockers: []string{repo + "#30"}, Blocking: []string{repo + "#20"}}

func TestACollectingIssueShowsEachPartOfASplit(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, linked)
	got := e.comments()
	contains(t, got, "Proposed split of #1 into 3 parts, which are released together",
		"Part 1 of 3, version 1 of #1:", "Part 2 of 3, version 1 of #1:", "Part 3 of 3, version 1 of #1:",
		"[PBI] two\nBlockers: part 1, #8", "[PBI] one\nBlockers: #7", "[PBI] three\nBlockers: #9, #7",
		"The complete text of part 3", "Three.",
		// The difference is that to part 1, which a release writes into the issue.
		"```diff\n-t1\n+[PBI] one\n")
	if strings.Contains(got, "<summary>The complete text</summary>") {
		t.Errorf("a text that no release writes:\n%s", got)
	}
}

func TestAReleaseOfASplitCreatesLinksBlocksAndThenReleases(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, linked)
	e.answer(1, "/release #1")
	want := []string{
		"text #1",
		"create #600 pbi", "create #601 pbi",
		"sub-issue #600 of " + repo + "#105", "sub-issue #601 of " + repo + "#105",
		"blocker #1 #7", "blocker #1 " + repo + "#30",
		"blocker #600 " + repo + "#1", "blocker #600 #8",
		"blocker #601 #9", "blocker #601 #7", "blocker #601 " + repo + "#30",
		"blocker #20 " + repo + "#600", "blocker #20 " + repo + "#601",
		"accept #600", "mark #600", "accept #601", "mark #601", "accept #1", "mark #1",
		"unlabel #1 partition:refine",
	}
	if !slices.Equal(e.to.Log, want) {
		t.Errorf("writes\n%s", strings.Join(e.to.Log, "\n"))
	}
	if i := e.issue(1); i.Title != "[PBI] one" || i.Body != refinedBody {
		t.Errorf("%+v", i)
	}
	two := e.issue(600)
	lines := strings.SplitN(two.Body, "\n", 3)
	if two.Title != "[PBI] two" || !strings.HasPrefix(lines[0], "<!-- split-part of=") || lines[1] != "Parent Feature: #105" ||
		!strings.HasSuffix(two.Body, "\nTwo.") || !slices.Equal(two.Labels, []string{"pbi", "ready"}) {
		t.Errorf("%+v", two)
	}
	contains(t, e.comments(), "#1 is released as part 1 of its split, with the other parts #600, #601.")
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | released |")
	if !e.to.Closed[900] {
		t.Error("the run did not end")
	}
}

func TestAPartOfABugWithoutAParentIsABugAndLinkedToNone(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, events.SplitContext{})
	i := e.issue(1)
	i.Labels = []string{"Bug", config.DefaultRefineLabel}
	e.to.Issues[1] = i
	e.answer(1, "/release #1")
	if len(e.to.SubIssues) != 0 || !slices.Equal(e.issue(600).Labels, []string{"bug", "ready"}) ||
		strings.Contains(e.issue(600).Body, "Parent ") {
		t.Errorf("%v, %+v", e.to.SubIssues, e.issue(600))
	}
}

func TestPartsOfAnIssueThatIsHeldAreHeldToo(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, events.SplitContext{})
	i := e.issue(1)
	i.Labels = append(i.Labels, "interactive")
	e.to.Issues[1] = i
	e.answer(1, "/release #1")
	if got := e.issue(600).Labels; !slices.Equal(got, []string{"pbi", "interactive"}) {
		t.Errorf("%q", got)
	}
	if slices.Contains(e.to.Log, "accept #600") {
		t.Errorf("writes %q", e.to.Log)
	}
	contains(t, e.comments(), "None of them starts while it has the label `interactive`.")
}

func TestASplitThatCannotBeCarriedOutWritesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*shownEnv)
		reason string
	}{
		"a blocker that is not found": {func(e *shownEnv) { delete(e.to.Issues, 8) }, "its blocker #8 is not found"},
		"a changed text": {func(e *shownEnv) {
			i := e.issue(1)
			i.Body = "mine"
			e.to.Issues[1] = i
		}, "its title or text is not the one its version was made from"},
	} {
		t.Run(name, func(t *testing.T) {
			e := splitShown(t, threeParts, linked)
			c.change(e)
			e.answer(1, "/release #1")
			contains(t, e.comments(), "#1 is not released: "+c.reason+".")
			if len(e.to.Log) != 0 {
				t.Errorf("writes %q", e.to.Log)
			}
		})
	}
}

func TestAnInterruptedSplitIsFinishedAndCreatesNoPartTwice(t *testing.T) {
	t.Parallel()
	setUp := func() (*shownEnv, int) {
		e := splitShown(t, threeParts, linked)
		return e, e.to.Writes
	}
	e, before := setUp()
	e.answer(1, "/release all")
	total, log := e.to.Writes-before, slices.Clone(e.to.Log)
	if total < 15 || !e.to.Closed[900] {
		t.Fatalf("%d writes: %q", total, log)
	}
	for k := range total {
		t.Run("stop before write "+strconv.Itoa(k+1), func(t *testing.T) {
			e, before := setUp()
			e.to.Fail = func() error {
				if e.to.Writes-before == k {
					return errors.New("down")
				}
				return nil
			}
			e.answer(1, "/release all")
			e.to.Fail = nil
			e.restart()
			for range 3 {
				e.clock.Advance(closeRetryMax)
				e.react()
			}
			sorted := func(all []string) []string {
				out := slices.Clone(all)
				slices.Sort(out)
				return out
			}
			if e.to.Writes-before != total || fmt.Sprint(sorted(e.to.Log)) != fmt.Sprint(sorted(log)) ||
				len(e.to.Parts) != 2 || !e.to.Closed[900] {
				t.Errorf("%d writes, want %d: %q", e.to.Writes-before, total, e.to.Log)
			}
			// No mark comes before the last link.
			first := slices.IndexFunc(e.to.Log, func(w string) bool { return strings.HasPrefix(w, "mark ") })
			if slices.ContainsFunc(e.to.Log[first:], func(w string) bool {
				return strings.HasPrefix(w, "create ") || strings.HasPrefix(w, "blocker ") || strings.HasPrefix(w, "sub-issue ")
			}) {
				t.Errorf("a link after a mark: %q", e.to.Log)
			}
		})
	}
}

func TestAPartWhoseCreationGotNoAnswerIsFoundAgain(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, linked)
	e.to.Lose = func() error { return errors.New("down") }
	e.answer(1, "/release #1")
	e.to.Lose = nil
	for range 3 {
		e.clock.Advance(closeRetryMax)
		e.react()
	}
	if !slices.Equal(e.to.Parts, []int{600, 601}) || !slices.Contains(e.to.Log, "mark #1") {
		t.Errorf("parts %v, writes %q", e.to.Parts, e.to.Log)
	}
}

func TestARefusedSplitNamesItsIssuesAndALaterReleaseUsesThem(t *testing.T) {
	t.Parallel()
	e := splitShown(t, threeParts, linked)
	refuse := true
	e.to.Fail = func() error {
		// Only the first write after the links, the first blocker, is refused.
		if refuse && len(e.to.SubIssues[repo+"#105"]) == 2 {
			refuse = false
			return events.Refused("GitHub refuses #8 as its blocker")
		}
		return nil
	}
	e.answer(1, "/release #1")
	contains(t, e.comments(),
		"#1 is not released: GitHub refuses #8 as its blocker. The issues of its other parts stay open: #600, #601.")
	if slices.ContainsFunc(e.to.Log, func(w string) bool { return strings.HasPrefix(w, "mark ") }) {
		t.Errorf("writes %q", e.to.Log)
	}
	e.clock.Advance(1)
	e.answer(2, "/release #1")
	if !slices.Equal(e.to.Parts, []int{600, 601}) || !slices.Contains(e.to.Log, "mark #600") ||
		!slices.Contains(e.to.Log, "mark #1") {
		t.Errorf("parts %v, writes %q", e.to.Parts, e.to.Log)
	}
}

func TestLastPartsAreThoseNoOtherPartWaitsFor(t *testing.T) {
	t.Parallel()
	part := func(blockers ...string) protocol.RefinementPart { return protocol.RefinementPart{Blockers: blockers} }
	for name, c := range map[string]struct {
		parts []protocol.RefinementPart
		want  []int
	}{
		"a chain":        {[]protocol.RefinementPart{part(), part("part 1"), part("part 2")}, []int{2}},
		"side by side":   {[]protocol.RefinementPart{part(), part(), part()}, []int{1, 2}},
		"only the first": {[]protocol.RefinementPart{part(), part("part 1"), part("part 1")}, []int{1, 2}},
	} {
		if got := lastParts(c.parts); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestTheDecisionsOfAnswersAreWrittenIntoThePartThatReplacesTheIssue(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, func(n int, r *protocol.Refinement) {
		asking("Which port?")(n, r)
		threeParts(n, r)
	}, 1)
	e.answer(1, "1 rather the first")
	e.wait()
	next := text(1, refinedBody)
	next.Parts = []protocol.RefinementPart{{Title: "[PBI] one", Body: refinedBody, Blockers: []string{}},
		{Title: "[PBI] two", Body: refinedBody, Blockers: []string{"part 1"}}}
	e.work(protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{{Number: 1, State: protocol.QuestionAnswered, Text: "Port 80."}},
		Issues:    []protocol.AnsweredIssue{next},
	})
	for _, n := range []int{7, 8, 9} {
		e.to.Issues[n] = events.RefinedIssue{Title: "other", Open: true}
	}
	e.answer(2, "/release #1")
	contains(t, e.issue(1).Body, "## Decisions", "Port 80.")
}
