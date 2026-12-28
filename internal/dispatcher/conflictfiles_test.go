package dispatcher

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheLogKeepsABoundedListOfTheFilesThatConflicted(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(9)
	job := e.pull(mac, 1)
	var files []string
	for i := range protocol.MaxConflictFiles + 5 {
		files = append(files, fmt.Sprintf("f%03d", i))
	}
	result, err := json.Marshal(map[string]any{
		"number": 12, "head_commit": "0123456789012345678901234567890123456789", "conflict_files": files,
	})
	if err != nil {
		t.Fatal(err)
	}
	var resp protocol.ResultResponse
	req := protocol.ResultRequest{Header: header, Lease: leaseOf(job), Outcome: protocol.OutcomeSucceeded,
		Result: result, Summary: "Done."}
	if status := e.call(protocol.PathResult, mac, req, &resp); status != http.StatusOK {
		t.Fatalf("result: %d", status)
	}
	var payload struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(e.item(9)[1].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if got := protocol.ConflictFilesOf(payload.Result); len(got) != protocol.MaxConflictFiles || got[0] != "f000" {
		t.Errorf("the log keeps %d files: %v", len(got), got)
	}
}
