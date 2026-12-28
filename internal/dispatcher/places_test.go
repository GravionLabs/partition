package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The state gives each waiting job its place by the rules of the dispatcher for
// the items in work, and names what a job is behind for its overlap.
func TestTheStateHasThePlacesOfTheWaitingJobs(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 2, repo)
	for number, paths := range map[int][]string{1: {"a/"}, 2: {"a/b.go"}, 3: {"c/"}} {
		ref := store.ItemRef{Repo: repo, Number: number}
		payload, err := json.Marshal(map[string]any{"number": number, "paths": paths})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: store.SourceGitHub, Key: ref.String(), Type: events.ItemAccepted, Item: &ref, Payload: payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Item 1 starts first; 2 then overlaps it and 3 passes 2.
	for _, number := range []int{1, 2, 3} {
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			ref := store.ItemRef{Repo: repo, Number: number}
			if err := e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: latestDefault, Step: "implement"}); err != nil {
				return err
			}
			paths := map[int][]string{1: {"a/"}, 2: {"a/b.go"}, 3: {"c/"}}[number]
			_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
				User: "owner", Item: ref, Paths: paths, Waiting: 3 - number,
				Session: protocol.Session{Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
					Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest},
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	// e.state checks the answer against the schema.
	var got []string
	for _, j := range e.state(e.readToken("owner", false)).WaitingJobs {
		got = append(got, fmt.Sprintf("%d:%d:%s", j.Number, j.Place, j.Overlaps))
	}

	if want := "[1:1: 2:3:" + repo + "#1 3:2:]"; fmt.Sprint(got) != want {
		t.Errorf("number:place:overlaps %v, want %s", got, want)
	}
}
