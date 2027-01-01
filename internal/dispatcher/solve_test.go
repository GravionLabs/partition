package dispatcher

import (
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Try to solve from the web app: the session is told the reason of the handover
// and the note, its step is handed over with the item, and both are events.
func TestTryToSolveRunsASessionAndRecordsItsOutcome(t *testing.T) {
	t.Parallel()
	w := newWebEnvWith(t, Options{RepoUsers: map[string]string{repo: "owner"}})
	e := newReactOn(t, w.env, repairOff())
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	e.implementing()
	token := w.access("owner", "hand")
	if status, body := w.takeOver(token, repo, 7); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	e.takenOver()
	body := `{"repo":"` + repo + `","number":7,"note":"the invoice is open"}`
	status, answer := w.write(token, protocol.PathSolve, body)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, answer)
	}
	if err := protocol.ValidateSolveResponse([]byte(answer)); err != nil {
		t.Errorf("%v in %s", err, answer)
	}
	// One of Try to solve and Give back per handover.
	if status, answer := w.write(token, protocol.PathGiveBack, takeOverBody(repo, 7)); status != http.StatusConflict ||
		!strings.Contains(answer, protocol.RefusedGivenBack) {
		t.Errorf("a give-back after it: %d %s", status, answer)
	}
	e.react()
	job := e.take()
	for _, want := range []string{"> taken over by owner\n", "> the invoice is open\n"} {
		if !strings.Contains(job.Session.Prompt, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, job.Session.Prompt)
		}
	}
	e.finish(job, `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"Pay the open invoice."}]}`)
	e.react()
	item := e.itemState(7)
	if item.Step != flow.StepHandover {
		t.Fatalf("step %s, want handover", item.Step)
	}
	for typ, want := range map[string]string{
		flow.EventSolveRequested: `"by": "owner"`,
		flow.EventSolveEnded:     `"step": "Pay the open invoice"`,
	} {
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload::text LIKE '%' || $2 || '%'`, typ, want); n != 1 {
			t.Errorf("%d events %s with %s, want 1", n, typ, want)
		}
	}
}

// The session is told the findings of the latest review, and only an operator
// may ask for it.
func TestTryToSolveNeedsTheOperatorRoleAndGivesTheFindingsOfTheReview(t *testing.T) {
	t.Parallel()
	w := newWebEnvWith(t, Options{RepoUsers: map[string]string{repo: "owner"}})
	e := newReactOn(t, w.env, repairOff())
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	review := e.reviewing()
	e.finish(review, `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"the basket loses items","path":"a.go","line":3}]}`)
	e.react()
	e.take()
	token := w.access("owner", "hand")
	if status, body := w.takeOver(token, repo, 7); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	e.takenOver()
	body := `{"repo":"` + repo + `","number":7}`
	if status, answer := w.write(w.access("owner"), protocol.PathSolve, body); status != http.StatusForbidden ||
		!strings.Contains(answer, protocol.RefusedNoRight) {
		t.Errorf("without the role: %d %s", status, answer)
	}
	if status, answer := w.write(token, protocol.PathSolve, body); status != http.StatusOK {
		t.Fatalf("%d %s", status, answer)
	}
	e.react()
	const want = "> - a.go:3: the basket loses items\n"
	if job := e.take(); !strings.Contains(job.Session.Prompt, want) {
		t.Errorf("the prompt lacks %q:\n%s", want, job.Session.Prompt)
	}
}
