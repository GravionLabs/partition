package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
)

// writesTo records the writes to the fake and answers each with status.
func writesTo(f *fake, status func(*http.Request) int) *[]string {
	sent := &[]string{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		*sent = append(*sent, strings.TrimSpace(r.Method+" "+strings.TrimPrefix(r.URL.Path, "/repos/"+repo)+" "+string(data)))
		code := http.StatusOK
		if status != nil {
			code = status(r)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{}`))
		return true
	}
	return sent
}

// refined is issue 12 with the text "old", blocked by #3, and the issues #5
// and #6.
func refined(t *testing.T) (*fake, *Client) {
	f := newFake(t)
	f.set("/issues/12", issueJSON(12, "open", "old"))
	blocker := func(n int) m {
		i := issueJSON(n, "open", "")
		i["id"] = 1000 + n
		return i
	}
	f.set("/issues/5", blocker(5))
	f.set("/issues/6", blocker(6))
	f.set("/issues/12/dependencies/blocked_by?per_page=100", []m{blocker(3), blocker(5)})
	return f, newAppClient(t, f)
}

var toWrite = events.RefinedWrite{FromSHA256: protocol.TextSHA256("[PBI] feat: x", "old"), Title: " new ", Body: "text",
	Blockers: []string{"#5", "#6", repo + "#3", "#12"}}

func TestARefinedTextIsWrittenAndOnlyTheMissingBlockers(t *testing.T) {
	f, client := refined(t)
	sent := writesTo(f, nil)
	if err := client.WriteRefined(context.Background(), repo, 12, toWrite); err != nil {
		t.Fatal(err)
	}
	equal(t, *sent, `POST /issues/12/dependencies/blocked_by {"issue_id":1006}`,
		`PATCH /issues/12 {"body":"text","title":"new"}`)
}

func TestABlockerThatGitHubRefusesLeavesTheTextUnwritten(t *testing.T) {
	f, client := refined(t)
	sent := writesTo(f, func(r *http.Request) int {
		if r.Method == http.MethodPost {
			return http.StatusUnprocessableEntity
		}
		return http.StatusOK
	})
	err := client.WriteRefined(context.Background(), repo, 12, toWrite)
	if !errors.Is(err, events.ErrRefineRefused) || events.RefusedReason(err) != "GitHub refuses #6 as its blocker" {
		t.Errorf("%v", err)
	}
	equal(t, *sent, `POST /issues/12/dependencies/blocked_by {"issue_id":1006}`)
}

// A person edits the issue while its blockers are written.
func TestATextThatChangesWhileTheBlockersAreWrittenIsNotOverwritten(t *testing.T) {
	f, client := refined(t)
	sent := writesTo(f, nil)
	f.hold = func(r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/blocked_by") {
			f.set("/issues/12", issueJSON(12, "open", "mine"))
		}
	}
	if err := client.WriteRefined(context.Background(), repo, 12, toWrite); !errors.Is(err, events.ErrRefineRefused) {
		t.Errorf("%v", err)
	}
	equal(t, *sent, `POST /issues/12/dependencies/blocked_by {"issue_id":1006}`)
}

func TestATextThatIsWrittenAlreadyIsNotWrittenAgain(t *testing.T) {
	f, client := refined(t)
	now := issueJSON(12, "open", "text")
	now["title"] = "new"
	f.set("/issues/12", now)
	sent := writesTo(f, nil)
	w := toWrite
	w.Blockers = []string{"#3"}
	if err := client.WriteRefined(context.Background(), repo, 12, w); err != nil {
		t.Fatal(err)
	}
	equal(t, *sent)
}

func TestNothingIsWrittenOverAnotherTitleOrText(t *testing.T) {
	for name, change := range map[string]func(m){
		"title":  func(i m) { i["title"] = "mine" },
		"body":   func(i m) { i["body"] = "mine" },
		"closed": func(i m) { i["state"] = "closed" },
		"pull":   func(i m) { i["pull_request"] = m{} },
		"moved":  func(i m) { i["repository_url"] = "https://api.github.com/repos/o/other" },
	} {
		t.Run(name, func(t *testing.T) {
			f, client := refined(t)
			now := issueJSON(12, "open", "old")
			change(now)
			f.set("/issues/12", now)
			sent := writesTo(f, nil)
			if err := client.WriteRefined(context.Background(), repo, 12, toWrite); !errors.Is(err, events.ErrRefineRefused) {
				t.Errorf("%v", err)
			}
			equal(t, *sent)
		})
	}
}

func TestABlockerThatCannotBeFoundLeavesTheTextUnwritten(t *testing.T) {
	for _, name := range []string{"#99", "part 1"} {
		f, client := refined(t)
		sent := writesTo(f, nil)
		w := toWrite
		w.Blockers = []string{name}
		err := client.WriteRefined(context.Background(), repo, 12, w)
		if !errors.Is(err, events.ErrRefineRefused) || !strings.Contains(events.RefusedReason(err), name) {
			t.Errorf("%v", err)
		}
		equal(t, *sent)
	}
}

func TestARefusalOfGitHubIsFinalAndAFailureIsNot(t *testing.T) {
	for status, final := range map[int]bool{http.StatusUnprocessableEntity: true, http.StatusBadGateway: false} {
		for _, at := range []string{http.MethodPatch, http.MethodPost} {
			f, client := refined(t)
			writesTo(f, func(r *http.Request) int {
				if r.Method == at {
					return status
				}
				return http.StatusOK
			})
			err := client.WriteRefined(context.Background(), repo, 12, toWrite)
			if err == nil || errors.Is(err, events.ErrRefineRefused) != final {
				t.Errorf("%d at %s: %v", status, at, err)
			}
		}
	}
}

func TestTheLabelsOfAReleaseComeOffAndTheOthersStay(t *testing.T) {
	f := newFake(t)
	f.set("/issues/12", issueJSON(12, "open", "", "pbi", "Partition:Refine", "needs-decision"))
	sent := writesTo(f, nil)
	client := newAppClient(t, f)
	kept, err := client.RemoveIssueLabels(context.Background(), repo, 12, []string{"partition:refine", "needs-refinement"})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, kept, "pbi", "needs-decision")
	equal(t, *sent, "DELETE /issues/12/labels/Partition:Refine")
	// A gone issue has none, and a collecting issue is closed as completed.
	if kept, err = client.RemoveIssueLabels(context.Background(), repo, 99, []string{"x"}); err != nil || len(kept) != 0 {
		t.Errorf("%q, %v", kept, err)
	}
	*sent = nil
	if err := client.CloseRefinement(context.Background(), repo, 30); err != nil {
		t.Fatal(err)
	}
	equal(t, *sent, `PATCH /issues/30 {"state":"closed","state_reason":"completed"}`)
}

func TestAReleaseWithoutAcceptWritesTheMarkOnly(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	a := &appWrites{body: body7, state: "open"}
	a.serve(f)
	if err := issuesOf(newAppClient(t, f)).WriteReleaseMark(context.Background(), item7, hash7, nil, 4); err != nil {
		t.Fatal(err)
	}
	equal(t, a.writes, "POST /issues/7/comments")
}

func TestACommentThatWasEditedBeforeItWasReadIsMarked(t *testing.T) {
	f := newFake(t)
	edited := answerComment(2, "writer", "User", "MEMBER", "/release all")
	edited["updated_at"] = "2026-12-25T10:05:00Z"
	fresh := answerComment(1, "writer", "User", "MEMBER", "/release all")
	fresh["updated_at"] = fresh["created_at"]
	source, log := answersSource(t, f, "open", fresh, edited)
	if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
		t.Fatal(err)
	}
	got := recordedAnswers(t, log)
	if len(got) != 2 || got[0].Edited || !got[1].Edited {
		t.Errorf("%+v", got)
	}
}
