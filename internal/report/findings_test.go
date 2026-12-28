package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// result ends a session that starts at a minute and lasts one minute.
func (w *world) result(m int, item store.ItemRef, role, result string) {
	w.t.Helper()
	job := w.start(m, item, role)
	w.now = minute(m + 1)
	w.done(job, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "s", Result: []byte(result),
	})
	w.inReviews(role)
}

// review ends a review with the findings, each as its JSON.
func (w *world) review(m int, item store.ItemRef, commit string, findings ...string) {
	w.t.Helper()
	w.result(m, item, flow.RoleReview,
		`{"verdict":"changes_requested","commit":"`+commit+`","findings":[`+strings.Join(findings, ",")+`]}`)
}

func (w *world) merge(m int, item store.ItemRef) {
	w.t.Helper()
	w.at(m, item, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(m, item, flow.StepMerged)
}

func (r Report) kind(t *testing.T, kind protocol.FindingKind) KindFindings {
	t.Helper()
	for _, k := range r.Findings.Kinds {
		if k.Kind == kind {
			return k
		}
	}
	t.Fatalf("no kind %s in %+v", kind, r.Findings.Kinds)
	return KindFindings{}
}

func finding(kind, path, text string) string {
	data, _ := json.Marshal(map[string]string{"kind": kind, "path": path, "text": text})
	return string(data)
}

func TestFindingsByKind(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.result(1, ref(1), flow.RoleImplement, `{"number":11,"head_commit":"aaa"}`)
	w.review(3, ref(1), "aaa", finding("test-missing", "a.go", "no test"), finding("test-missing", "b.go", "none either"),
		finding("design", "a.go", "split <it> | now\n\u200bplease"))
	w.merge(8, ref(1))
	// Item 2 stays open: it counts for the findings, not per merged item. Its
	// pull request is one GitHub showed.
	w.accept(10, ref(2))
	w.at(11, ref(2), events.SourceGitHub, events.PullOpened, `{"pull":22,"head":"bbb"}`)
	w.inReviews("")
	w.review(12, ref(2), "bbb", finding("test-missing", "c.go", "no test"))
	w.accept(20, ref(3))
	w.merge(25, ref(3))

	r := w.report(0, 60, "")
	k := r.kind(t, protocol.KindTestMissing)
	if k.Findings != 3 || k.Repeated != 0 || k.Items != 2 || k.PerMergedItem == nil || *k.PerMergedItem != 1 {
		t.Errorf("test-missing %+v", k)
	}
	if len(k.TopItems) != 2 || k.TopItems[0].Number != 1 || k.TopItems[0].Findings != 2 ||
		k.TopItems[0].URL != "https://github.com/"+repo+"/issues/1" {
		t.Errorf("top items %+v", k.TopItems)
	}
	if len(r.Findings.Kinds) != 2 || r.Findings.List != nil {
		t.Errorf("findings %+v", r.Findings)
	}
	js, err := json.Marshal(r.Findings)
	w.must(err)
	if strings.Contains(string(js), `"list"`) {
		t.Errorf("listed without being asked: %s", js)
	}

	r.ListFindings()
	list := r.Findings.List
	if len(list) != 4 || list[0].Pull != 11 || list[0].Commit != "aaa" || list[3].Pull != 22 || list[3].Number != 2 {
		t.Errorf("list %+v", list)
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	for _, want := range []string{
		"| test-missing | 3 | 0 | 2 | 1.00 | [" + repo + "#1](https://github.com/" + repo + "/issues/1) (2), [" + repo + "#2]",
		"| [#11](https://github.com/" + repo + "/pull/11) | aaa | design | no | a.go | split &lt;it> \\| now please |",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
	js, err = json.Marshal(r.Findings)
	w.must(err)
	if !strings.Contains(string(js), `"list":[{`) || !strings.Contains(string(js), `"pull":22`) {
		t.Errorf("json %s", js)
	}
}

func TestAFindingWithoutAKindIsUnknown(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.review(1, ref(1), "aaa", `{"text":"before kinds","path":"a.go"}`, `{"text":"odd","kind":"nonsense"}`)
	r := w.report(0, 60, "")
	if k := r.kind(t, protocol.KindUnknown); k.Findings != 2 || k.PerMergedItem != nil || len(r.Findings.Kinds) != 1 {
		t.Errorf("unknown %+v of %+v", k, r.Findings.Kinds)
	}
}

func TestAFindingOfTheNextRoundAtTheSamePlaceIsRepeated(t *testing.T) {
	w := newWorld(t)
	same := finding("design", "a.go", "still")
	noPath := finding("design", "", "somewhere")
	noKind := `{"text":"t","path":"a.go"}`
	w.accept(0, ref(1))
	w.accept(0, ref(2))
	// The first round is before the period.
	w.review(1, ref(1), "aaa", same, noPath, noKind)
	w.review(10, ref(1), "bbb", finding("design", "a.go", "in other words"), noPath, noKind,
		finding("security", "a.go", "another kind"), finding("design", "b.go", "another path"))
	// Another item at the same place is not the same finding.
	w.review(12, ref(2), "ccc", same)
	// A round without the finding ends it.
	w.review(14, ref(1), "ddd")
	w.review(16, ref(1), "eee", same)

	r := w.report(5, 60, "")
	if k := r.kind(t, protocol.KindDesign); k.Findings != 4 || k.Repeated != 1 || k.Items != 2 {
		t.Errorf("design %+v", k)
	}
	if k := r.kind(t, protocol.KindUnknown); k.Findings != 1 || k.Repeated != 0 {
		t.Errorf("unknown %+v", k)
	}
	if k := r.kind(t, protocol.KindSecurity); k.Findings != 1 || k.Repeated != 0 {
		t.Errorf("security %+v", k)
	}
}

func TestFindingsOfTwoPeriods(t *testing.T) {
	w := newWorld(t)
	w.periodEndsHere(0)
	w.accept(0, ref(1))
	w.review(1, ref(1), "aaa", finding("design", "a.go", "one"), finding("design", "b.go", "two"))
	w.merge(8, ref(1))
	w.periodEndsHere(60)
	w.accept(60, ref(2))
	w.review(61, ref(2), "bbb", finding("design", "a.go", "one"))
	w.merge(68, ref(2))
	w.accept(70, ref(3))
	w.review(71, ref(3), "ccc", finding("security", "a.go", "leak"))
	w.merge(78, ref(3))

	c := w.compare(0, 60, 60, 120)
	d := c.FindingDifferences
	if len(d) != 2 || d[0].Kind != protocol.KindDesign || *d[0].PerMergedItem != -1.5 ||
		d[1].Kind != protocol.KindSecurity || *d[1].PerMergedItem != 0.5 {
		t.Errorf("differences %+v", d)
	}
	if c.Before.FindingList != nil {
		t.Error("listed without being asked")
	}
	c.ListFindings()
	md := w.markdown(c)
	for _, want := range []string{
		"| design | 2.00 | 0.50 | -1.50 | 2 | 1 | 0 | 0 | 1 | 1 |",
		"| security | 0.00 | 0.50 | +0.50 | 0 | 1 | 0 | 0 | 0 | 1 |",
		"### Findings before", "### Findings after", "| leak |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}

	// A period without data is unknown, not zero.
	c = w.compare(0, 60, -60, 0)
	md = w.markdown(c)
	if want := "| design | unknown | 2.00 | unknown | unknown | 2 |"; !strings.Contains(md, want) {
		t.Errorf("no %q in\n%s", want, md)
	}
}

func TestTheInputOfALearnTaskLeavesOutTheOldestFindingsFirst(t *testing.T) {
	var f Findings
	for i := 1; i <= 500; i++ {
		f.found = append(f.found, Finding{Repo: "o/r", Number: i, ID: fmt.Sprintf("%d.1", i),
			Text: fmt.Sprintf("finding %d %s", i, strings.Repeat("ü", 800))})
	}
	const size = 240_000
	input := f.LearnInput(500, size)
	if n := utf8.RuneCountInString(input); n > size || n < size-1000 {
		t.Errorf("%d characters, want just under %d", n, size)
	}
	kept := strings.Count(input, "\n| ") - 2 // without the two lines of the head
	if want := fmt.Sprintf("\n%d earlier findings are left out.\n", 500-kept); kept < 1 || !strings.Contains(input, want) {
		t.Errorf("%d rows, and no line %q", kept, want)
	}
	first := 501 - kept
	if !strings.Contains(input, "| 500.1 ") || !strings.Contains(input, fmt.Sprintf("| %d.1 ", first)) ||
		strings.Contains(input, fmt.Sprintf("| %d.1 ", first-1)) {
		t.Errorf("the rows are not the latest %d", kept)
	}

	// One long text does not take the room of the others.
	f.found[499].Text = strings.Repeat("x", size)
	input = f.LearnInput(500, size)
	if !strings.Contains(input, "| 500.1 ") || !strings.Contains(input, "| 499.1 ") || !strings.Contains(input, "x [cut] |") {
		t.Error("a long text is not cut")
	}
	if input = f.LearnInput(2, size); !strings.Contains(input, "\n498 earlier findings are left out.\n") {
		t.Error("the limit of findings does not hold")
	}
}
