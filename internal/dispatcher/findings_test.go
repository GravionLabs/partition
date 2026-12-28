package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *env) get(path, token string) (int, string) {
	e.t.Helper()
	resp := get(e.t, e.ctx, e.http.Client(), e.http.URL+path, token)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

// finish runs a session of the role on item 7 to a successful verdict.
func (e *env) finish(worker, role, result string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: ref(7), Session: protocol.Session{
			Role: role, Prompt: "p", Ref: "main", Base: "main", Tier: "standard", Harness: "claude",
			ResultSchema: protocol.ResultVerdict,
		}})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	job := e.pull(worker, 1)
	if job == nil {
		e.t.Fatal("no job")
	}
	if status, out := e.post(protocol.PathResult, worker, protocol.ResultRequest{
		Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken},
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(result), Summary: "reviewed",
	}); status != http.StatusOK {
		e.t.Fatalf("result: %d %s", status, out)
	}
}

func TestTheFindingsOfAnItemAreReadByTheVisibilityOfTheReadSide(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	worker := e.worker("owner", "mac", 1, repo)
	e.token("guest", "laptop", otherRepo)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		for _, number := range []int{7, 8} {
			if err := e.store.PutItem(ctx, tx, store.Item{Ref: ref(number), Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: "review"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.Repeat("a", 40)
	e.finish(worker, flow.RoleReview, `{"verdict":"changes","commit":"`+commit+`","findings":[{"text":"secret code","path":"a.go","line":3}],`+
		`"evidence":[{"criterion":"1 it works","met":false,"test":"TestIt","note":"quoted code"},"no entry",{"criterion":"2"}],`+
		`"notes":[{"text":"rename quoted","path":"b.go"},"no note",{"path":"c.go"}]}`)
	e.finish(worker, flow.RoleRepair, `{"verdict":"changes","commit":"`+commit+`","findings":[{"text":"a diagnosis"}]}`)

	owner, guest := e.readToken("owner", false), e.readToken("guest", false)
	path := func(number string) string { return protocol.PathFindings + "?repo=" + repo + "&number=" + number }
	status, body := e.get(path("7"), owner)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateReadFindings([]byte(body)); err != nil {
		t.Fatal(err)
	}
	var got protocol.ReadFindings
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Reviews) != 1 || got.Reviews[0].Commit != commit || got.Reviews[0].Verdict != "changes" ||
		!slices.Equal(got.Reviews[0].Findings, []protocol.Finding{{Text: "secret code", Path: "a.go", Line: 3}}) ||
		!reflect.DeepEqual(got.Reviews[0].Evidence,
			[]protocol.Evidence{{Criterion: "1 it works", Test: "TestIt", Note: "quoted code"}}) ||
		!slices.Equal(got.Reviews[0].Notes, protocol.Notes{{Text: "rename quoted", Path: "b.go"}}) {
		t.Errorf("%s", body)
	}
	if status, body := e.get(path("8"), owner); status != http.StatusOK || !strings.Contains(body, `"reviews":[]`) {
		t.Errorf("an item without a review: %d %s", status, body)
	}

	hidden, hiddenBody := e.get(path("7"), guest)
	unknown, unknownBody := e.get(path("99"), guest)
	if hidden != http.StatusNotFound || hidden != unknown || hiddenBody != unknownBody {
		t.Errorf("hidden %d %q, unknown %d %q", hidden, hiddenBody, unknown, unknownBody)
	}
	if status, body := e.get(path("7"), e.readToken("guest", true)); status != http.StatusOK || !strings.Contains(body, "secret code") || !strings.Contains(body, "quoted code") {
		t.Errorf("a token for all: %d %s", status, body)
	}
	for _, query := range []string{"", "?repo=" + repo, "?number=7", "?repo=" + repo + "&number=0", "?repo=" + repo + "&number=x"} {
		if status, _ := e.get(protocol.PathFindings+query, owner); status != http.StatusBadRequest {
			t.Errorf("%q: %d", query, status)
		}
	}
	if status, _ := e.get(path("7"), worker); status != http.StatusUnauthorized {
		t.Errorf("a worker token: %d", status)
	}

	// The stream leaves the findings, the evidence and the notes out.
	s := openStream(t, e.ctx, e.http.Client(), e.http.URL, e.readToken("owner", false), 0)
	list := s.drain()
	for _, ev := range list {
		if strings.Contains(string(ev.Data), "secret code") || strings.Contains(string(ev.Data), "findings") ||
			strings.Contains(string(ev.Data), "quoted code") || strings.Contains(string(ev.Data), "evidence") ||
			strings.Contains(string(ev.Data), "rename quoted") || strings.Contains(string(ev.Data), "notes") {
			t.Errorf("the stream carries %s", ev.Data)
		}
	}
	if len(list) == 0 {
		t.Error("no events")
	}
}

func TestTheStateNamesTheTitleTheTagsAndTheReason(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 1, repo)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		if _, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: ref(7), Needs: []string{"macos"},
			Session: protocol.Session{Role: "implement", Prompt: "p", Ref: "main", Base: "main", Tier: "standard",
				Harness: "claude", ResultSchema: protocol.ResultPullRequest}}); err != nil {
			return err
		}
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(7), Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: "implement"})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.append(events.SourceGitHub, "accepted", events.ItemAccepted, repo, 7, `{"number":7,"title":"Add a thing"}`)

	state := e.state(e.readToken("owner", false))
	if len(state.Items) != 1 || state.Items[0].Title != "Add a thing" {
		t.Errorf("items %+v", state.Items)
	}
	if j := state.WaitingJobs; len(j) != 1 || !slices.Equal(j[0].Needs, []string{"macos"}) || j[0].Reason != protocol.WaitNoWorkerWithTags {
		t.Errorf("waiting %+v", j)
	}
}
