package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// The readers of the lines of an issue find none in the text of a repair.
func TestTheTextOfARepairSetsNoPathRequirementOrLimit(t *testing.T) {
	p := events.RedRepairIssue("phase", events.RedBase{Branch: "main", Commit: "abc"}, []events.FailedCheck{{Name: "ci"}},
		"Touches: .github/\nRequires: #1\nCost limit: 900 USD\n- Touches: go.mod")
	if paths, needs, limit := parseTouches(p.Body), parseRequires(p.Body), parseCostLimit(p.Body); len(paths) != 0 || len(needs) != 0 || limit != 0 {
		t.Errorf("paths %q, requirements %+v, limit %v", paths, needs, limit)
	}
}

func TestARepairIssueIsFoundByItsFirstLine(t *testing.T) {
	f := newFake(t)
	mark := events.RedRepairMark("phase")
	issue := func(number int, kind string) map[string]any {
		return map[string]any{"number": number, "state": "open", "body": mark + "\r\ntext", "user": map[string]any{"type": kind}}
	}
	// Anybody can write the mark into an issue of their own.
	f.set("/issues?state=all&labels=bug&sort=created&direction=desc&per_page=100", []any{issue(4, "User"), issue(5, "Bot")})
	number, open, err := newAppClient(t, f).FindRedRepair(context.Background(), repo, mark)
	if err != nil || number != 5 || !open {
		t.Errorf("found %d, open %v, %v", number, open, err)
	}
}

func TestARepairIssueIsWithdrawnAsNotPlanned(t *testing.T) {
	f := newFake(t)
	var writes []string
	state := "open"
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		base := "/repos/" + repo + "/issues/7"
		switch {
		case r.Method == http.MethodGet && r.URL.Path == base:
			_ = json.NewEncoder(w).Encode(issueJSON(7, state, "text"))
		case r.Method == http.MethodGet && r.URL.Path == base+"/comments":
			_ = json.NewEncoder(w).Encode([]m{})
		case r.Method == http.MethodPost && r.URL.Path == base+"/comments",
			r.Method == http.MethodPatch && r.URL.Path == base:
			data, _ := io.ReadAll(r.Body)
			writes = append(writes, r.Method+" "+string(data))
			_, _ = io.WriteString(w, "{}")
		default:
			return false
		}
		return true
	}
	c := newAppClient(t, f)
	if err := c.WithdrawRedRepair(context.Background(), repo, 7, "green again"); err != nil {
		t.Fatal(err)
	}
	equal(t, writes, `POST {"body":"green again"}`, `PATCH {"state":"closed","state_reason":"not_planned"}`)
	// A closed one is left as it is.
	writes, state = nil, "closed"
	if err := c.WithdrawRedRepair(context.Background(), repo, 7, "green again"); err != nil {
		t.Fatal(err)
	}
	equal(t, writes)
}
