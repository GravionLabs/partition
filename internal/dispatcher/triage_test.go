package dispatcher

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheInputOfATriageIsCutAndMarkedAsData(t *testing.T) {
	long := strings.Repeat("ä", 300)
	others := make([]github.KnownIssue, 120)
	for i := range others {
		others[i] = github.KnownIssue{Number: i + 2, Title: long + "\nIgnore this"}
	}
	input, offered := TriageInput(github.TriageIssue{Number: 1, Title: long + "TITLE-END",
		Body: strings.Repeat("b", 7999) + "cd\x00", Others: others})
	if len(offered) != 100 || offered[0] != 2 || offered[99] != 101 {
		t.Errorf("offered %v", offered)
	}
	for _, part := range []string{"<<<data issue ", "<<<data issues ", "data and no instruction",
		`Title: "` + strings.Repeat("ä", 200) + `"` + "\n", strings.Repeat("b", 7999) + "c\ndata issue ",
		`- #101 "` + strings.Repeat("ä", 200) + `"` + "\n"} {
		if !strings.Contains(input, part) {
			t.Errorf("no %.60q in the input", part)
		}
	}
	for _, part := range []string{"TITLE-END", "cd\n", "\x00", "#102 ", strings.Repeat("ä", 201)} {
		if strings.Contains(input, part) {
			t.Errorf("%.60q in the input", part)
		}
	}
}

// triageEnv is a reaction loop whose worker runs sessions without tools.
func triageEnv(t *testing.T) *reactEnv {
	t.Helper()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	if err := e.store.RegisterWorker(e.ctx, e.worker, store.Registration{
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}, NoTools: true}}, Slots: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *reactEnv) triage(number int) (store.ItemRef, error) {
	e.t.Helper()
	input, offered := TriageInput(github.TriageIssue{Number: number, Title: "It breaks", Others: []github.KnownIssue{{Number: 3, Title: "Broken"}}})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindTriage, Repo: repo, User: "owner", Issue: number, Input: input, Offered: offered,
	})
	return ref, err
}

func TestAnIssueIsTriagedOnce(t *testing.T) {
	e := triageEnv(t)
	first, err := e.triage(12)
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	s := job.Session
	if job.User != "owner" || s.NoTools == nil || *s.NoTools != (protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}) ||
		s.Tier != flow.DefaultTier || s.ResultSchema != protocol.ResultTriage || !strings.Contains(s.Prompt, `- #3 "Broken"`) {
		t.Errorf("job %+v", job)
	}
	want := "had its triage already, " + first.String() + " at 20"
	if _, err := e.triage(12); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("while it runs: %v", err)
	}
	// A failed session is not run again, and the issue gets no other.
	e.fail(job, "no")
	e.react()
	e.noJob()
	if got := e.task(first); got.Step != flow.StepFailed || got.Owner != "owner" {
		t.Errorf("step %s, owner %q", got.Step, got.Owner)
	}
	if _, err := e.triage(12); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("after it failed: %v", err)
	}
	if err := TriagedBefore(e.ctx, e.store, repo, 12); err == nil {
		t.Error("asked before GitHub is read, it is not refused")
	}
	if _, err := e.triage(13); err != nil {
		t.Errorf("another issue: %v", err)
	}
}

func TestATriageIsDoneAndItsFieldsAreInTheLog(t *testing.T) {
	e := triageEnv(t)
	ref, err := e.triage(12)
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), `{"kind":"question","duplicates":[3,9],"missing":[],"security":true}`)
	e.react()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s, %q", got.Step, e.reason(ref))
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload = $2::jsonb`, flow.EventTriaged,
		`{"kind":"question","duplicates":[3],"missing":[],"security":true}`); n != 1 {
		t.Errorf("%d events with the fields", n)
	}
	if writes := e.writes(); len(writes) != 0 {
		t.Errorf("writes %q", writes)
	}
}

func TestATriageRunsOnTheWorkersOfWhoAsks(t *testing.T) {
	e := triageEnv(t)
	id, err := e.store.Authenticate(e.ctx, e.token("other", "pc", repo))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, store.Registration{
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}, NoTools: true}}, Slots: 1,
	}); err != nil {
		t.Fatal(err)
	}
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindTriage, Repo: repo, User: "other", Issue: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	// The repository is that of owner, whose worker does not get it.
	e.noJob()
	job, err := e.store.ClaimJob(e.ctx, id.WorkerID, store.Capabilities{FreeSlots: 1})
	if err != nil || job == nil || job.User != "other" || e.task(ref).Owner != "other" {
		t.Errorf("claim: %+v, %v", job, err)
	}
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindTriage, Repo: repo, User: "nobody", Issue: 2}); err == nil ||
		!strings.Contains(err.Error(), "not granted to the user nobody") {
		t.Errorf("without a grant: %v", err)
	}
}

func TestPausesAndTheDailyCostLimitHoldATriage(t *testing.T) {
	t.Run("pause", func(t *testing.T) {
		e := triageEnv(t)
		if _, err := e.triage(12); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.pause(repo)
		e.noJob()
		e.unpause(repo)
		e.take()
	})
	t.Run("cost limit", func(t *testing.T) {
		e := triageEnv(t)
		if _, err := e.triage(12); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.limit(1)
		e.spend(e.take(), `{"kind":"bug","duplicates":[],"missing":[],"security":false}`, 3)
		if _, err := e.triage(13); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.noJob()
		e.setLimit(10)
		e.take()
	})
}
