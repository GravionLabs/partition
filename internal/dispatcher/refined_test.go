package dispatcher

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// trackedIssues reads the open issues of the tracker of a run, as GitHub would.
type trackedIssues struct{ e *directEnv }

func (g trackedIssues) OpenIssues(context.Context, string) ([]protocol.ReadListedIssue, error) {
	var out []protocol.ReadListedIssue
	for n, i := range g.e.to.Issues {
		if i.Open && !i.Gone {
			out = append(out, protocol.ReadListedIssue{Number: n, Title: i.Title, Labels: append([]string{}, i.Labels...),
				CreatedAt: start, TextSHA256: protocol.TextSHA256(i.Title, i.Body)})
		}
	}
	slices.SortFunc(out, func(a, b protocol.ReadListedIssue) int { return a.Number - b.Number })
	return out, nil
}

func (g trackedIssues) OpenIssue(_ context.Context, _ string, number int) (protocol.ReadOpenIssue, []string, error) {
	i, ok := g.e.to.Issues[number]
	if !ok {
		return protocol.ReadOpenIssue{}, nil, github.ErrNotFound
	}
	return protocol.ReadOpenIssue{Number: number, Title: i.Title, Body: i.Body, BodySHA256: strings.Repeat("a", 64)}, i.Labels, nil
}

// serve lets the dispatcher of the run answer for its open issues.
func (e *directEnv) serve() {
	e.server.openIssues.github = trackedIssues{e}
	set := &fixedRead{users: readOptions().RepoUsers}
	e.server.openIssues.repositories = func() ReadRepositories { return set }
}

// isRefined is what the list, read anew, says of the issues it has.
func (e *directEnv) isRefined() map[int]bool {
	e.t.Helper()
	out := map[int]bool{}
	for _, i := range e.openList(e.readToken("owner", false), repo, "&refresh=true").Issues {
		out[i.Number] = i.Refined
	}
	return out
}

func (e *directEnv) detail(number int) *protocol.ReadRefined {
	e.t.Helper()
	status, body := e.get(openPath(protocol.PathOpenIssue, repo, "&number="+strconv.Itoa(number)), e.readToken("owner", false))
	if status != http.StatusOK {
		e.t.Fatalf("#%d: %d %s", number, status, body)
	}
	if err := protocol.ValidateReadOpenIssue([]byte(body)); err != nil {
		e.t.Fatal(err)
	}
	var out protocol.ReadOpenIssue
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out.Refined
}

func TestAWrittenIssueIsRefinedUntilItsTitleOrTextIsEdited(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.serve()
	e.finishNext(nil)
	e.finishNext(asking("Which port?"))
	if got := e.isRefined(); !got[1] || got[2] || got[7] {
		t.Errorf("refined %v", got)
	}
	r := e.detail(1)
	if r == nil || r.At.IsZero() || r.SplitFrom != 0 || r.TitleChanges != "-t1\n+t" ||
		!strings.HasPrefix(r.BodyChanges, "-b\n+## Acceptance criteria") {
		t.Errorf("%+v", r)
	}
	if r := e.detail(2); r != nil {
		t.Errorf("questions: %+v", r)
	}
	// The changes are for who may read the text.
	e.env.worker("guest", "guest-box", 1, otherRepo)
	status, body := e.get(openPath(protocol.PathOpenIssue, repo, "&number=1"), e.readToken("guest", false))
	if status != http.StatusNotFound || strings.Contains(body, "changes") {
		t.Errorf("guest: %d %s", status, body)
	}

	e.change(1, func(i *events.RefinedIssue) { i.Labels = []string{"another"} })
	e.to.Blockers = map[int][]string{1: {"#30"}}
	if !e.isRefined()[1] || e.detail(1) == nil {
		t.Error("another label or blocker ends it")
	}
	token := e.readToken("owner", false)
	e.openList(token, repo, "&refresh=true")
	// The text read for the answer decides, not the kept list.
	e.change(1, func(i *events.RefinedIssue) { i.Body = "mine" })
	kept := e.openList(token, repo)
	at := slices.IndexFunc(kept.Issues, func(i protocol.ReadListedIssue) bool { return i.Number == 1 })
	if !kept.Issues[at].Refined || e.detail(1) != nil || e.isRefined()[1] {
		t.Error("an edited text is refined")
	}
	e.change(1, func(i *events.RefinedIssue) { i.Body, i.Title = refinedBody, "mine" })
	if e.isRefined()[1] {
		t.Error("an edited title is refined")
	}
}

func TestAFineIssueIsRefinedWithoutChanges(t *testing.T) {
	t.Parallel()
	for _, write := range []bool{true, false} {
		e := newDirectEnv(t, 1)
		e.set.write = write
		e.serve()
		e.change(1, func(i *events.RefinedIssue) { i.Body = refinedBody })
		e.finishNext(func(_ int, r *protocol.Refinement) {
			r.Verdict, r.Title, r.Body = protocol.RefinementFine, "t1", refinedBody
			r.TextSHA256 = protocol.TextSHA256(r.Title, r.Body)
		})
		if r := e.detail(1); !e.isRefined()[1] || r == nil || r.TitleChanges+r.BodyChanges != "" {
			t.Errorf("write %t: %+v", write, r)
		}
	}
}

func TestAVersionThatIsNotWrittenRefinesNothing(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*directEnv){
		"writing off": func(e *directEnv) { e.set.write = false; e.finishNext(nil) },
		"text changed": func(e *directEnv) {
			e.change(1, func(i *events.RefinedIssue) { i.Body = "mine" })
			e.finishNext(nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			e.serve()
			run(e)
			if e.isRefined()[1] || e.detail(1) != nil {
				t.Error("refined")
			}
		})
	}
}

func TestThePartsOfAWrittenSplitAreRefinedAndNameTheirIssue(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	e.serve()
	e.finishNext(threeParts)
	got := e.isRefined()
	if !got[1] || !got[600] || !got[601] {
		t.Fatalf("refined %v", got)
	}
	if r := e.detail(1); r == nil || r.SplitFrom != 0 || r.BodyChanges == "" {
		t.Errorf("the first part: %+v", r)
	}
	if r := e.detail(601); r == nil || r.SplitFrom != 1 || r.TitleChanges+r.BodyChanges != "" {
		t.Errorf("a part: %+v", r)
	}
}

func TestTheListHasTheProposalsThatAreRefined(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	e.serve()
	e.env.written(repo, 1)
	e.env.written(repo, 7)
	e.change(1, func(i *events.RefinedIssue) { i.Labels = append(i.Labels, "partition:proposal") })
	e.change(8, func(i *events.RefinedIssue) { i.Labels = []string{"partition:proposal"} })
	e.finishNext(nil)
	got := e.isRefined()
	_, logged := got[7]
	_, labeled := got[8]
	if !got[1] || logged || labeled {
		t.Errorf("listed %v", got)
	}
}

func TestTheNewestRefinementOfAnIssueCounts(t *testing.T) {
	t.Parallel()
	records := []store.RefineRecord{
		{Position: 2, Type: EventRefineWritePlanned, Run: 1, Issue: 1, TextSHA256: "after"},
		{Position: 3, Type: EventRefineTextWritten, Run: 1, Issue: 1},
	}
	first := store.RefineResult{Position: 1, Input: "#1", Verdict: protocol.RefinementChanged, TextSHA256: "read"}
	if m := marksOf(repo, []store.RefineResult{first}, records)[1]; !m.refined("after") || m.refined("read") {
		t.Errorf("%+v", m)
	}
	later := store.RefineResult{Position: 4, Input: "#1", Verdict: protocol.RefinementQuestions, TextSHA256: "after"}
	if m := marksOf(repo, []store.RefineResult{first, later}, records)[1]; m.refined("after") {
		t.Errorf("a later version with questions: %+v", m)
	}
}
