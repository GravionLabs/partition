package dispatcher

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// evidence is what the reviews of these tests show for the one criterion.
const evidence = `"evidence":[{"criterion":"1","met":true,"test":"TestA"}]`

// A worker drops a result that is refused, and a review does not count, so a
// refusal for the evidence would lose review after review. The dispatcher takes
// it, and the flow says why it does not count.
func TestEvidenceOfAnotherShapeIsTakenAndJudgedByTheFlow(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.finish(e.toReview(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.react()
	if item := e.itemState(7); item.Step != flow.StepReview || len(e.host.Merges()) != 0 {
		t.Fatalf("item %+v, want a second review", item)
	}

	server := e.env.worker("owner", "server", 1, repo)
	job := e.pull(server, 1)
	if job == nil || job.Session.Role != flow.RoleReview || !strings.Contains(job.Session.Prompt, "that did not count: it gave no evidence") {
		t.Fatalf("job %+v, want the second review", job)
	}
	var resp protocol.ResultResponse
	if status := e.call(protocol.PathResult, server, protocol.ResultRequest{
		Header: header, Lease: leaseOf(job), Outcome: protocol.OutcomeSucceeded, Summary: "Fine.",
		Result: json.RawMessage(`{"verdict":"approve","commit":"` + headA + `","findings":[],"evidence":[{"criterion":"2 docs","met":"yes"}]}`),
	}, &resp); status != http.StatusOK || resp.Status != protocol.StatusOK {
		t.Fatalf("result: %d %+v", status, resp)
	}
	e.react()
	if got := e.handovers(); len(got) != 1 || !strings.HasSuffix(got[0], "first: it gave no evidence for the criteria; then: entry 1 of its evidence cannot be read") {
		t.Errorf("handovers %q", got)
	}
	if item := e.itemState(7); item.Step != flow.StepHandover || item.SessionsUsed != 1 || len(e.host.Merges()) != 0 {
		t.Errorf("item %+v, merges %+v", item, e.host.Merges())
	}
}

func TestTheEvidenceIsInTheLog(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.finish(e.toReview(), `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND item_number = 7
		AND payload->'result'->'evidence' = '[{"criterion":"1","met":true,"test":"TestA"}]'::jsonb`, store.EventJobResult); n != 1 {
		t.Errorf("%d results with the evidence, want 1", n)
	}
	e.react()
	if item := e.itemState(7); item.Step != flow.StepMerge {
		t.Errorf("item %+v, want the merge", item)
	}
}
