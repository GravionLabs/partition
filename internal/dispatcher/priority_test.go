package dispatcher

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func priorityBody(repo, priority string) string {
	return `{"repo":"` + repo + `","number":7,"priority":"` + priority + `"}`
}

func TestThePriorityFollowsTheRoles(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	own, other := priorityBody(repo, "high"), priorityBody(otherRepo, "high")
	for _, tc := range []struct {
		name  string
		roles []string
		body  string
		want  int
		code  string
	}{
		{"no role", nil, own, 403, protocol.RefusedNoRight},
		{"operator, another's repository", []string{"hand"}, other, 403, protocol.RefusedNoRight},
		{"operator, unknown repository", []string{"hand"}, priorityBody("no/where", "high"), 403, protocol.RefusedNoRight},
		{"admin, unknown repository", []string{"boss"}, priorityBody("no/where", "high"), 404, protocol.RefusedNoRepo},
		{"unknown priority", []string{"boss"}, priorityBody(repo, "urgent"), 400, protocol.RefusedInvalid},
		{"no number", []string{"boss"}, `{"repo":"` + repo + `","priority":"high"}`, 400, protocol.RefusedInvalid},
		{"unknown field", []string{"boss"}, `{"repo":"` + repo + `","number":7,"priority":"low","by":"x"}`, 400, protocol.RefusedInvalid},
		{"operator, own repository", []string{"hand"}, own, 200, ""},
		{"admin, another's repository", []string{"boss"}, other, 200, ""},
	} {
		token := e.access("owner", tc.roles...)
		before := e.events()
		status, body := e.write(token, protocol.PathPriority, tc.body)
		e.outcome(tc.name, status, body, tc.want, tc.code, before)
		if status != http.StatusOK {
			continue
		}
		if err := protocol.ValidatePriorityResponse([]byte(body)); err != nil {
			t.Errorf("%s: %v in %s", tc.name, err, body)
		}
		if !strings.Contains(body, `"changed":true`) || !strings.Contains(body, `"state":"not_accepted"`) || e.events() != before+1 {
			t.Errorf("%s: %s", tc.name, body)
		}
	}
	all := e.payloads(store.EventPriorityChanged)
	if len(all) != 2 || all[0]["by"] != "owner" || all[0]["via"] != "web" || all[0]["old"] != "normal" || all[0]["new"] != "high" {
		t.Errorf("events %v", all)
	}
}

func TestTheStateHasThePriorityAndWhatRaisesIt(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{Blocked: func() ([]store.BlockedIssue, []string) {
		return []store.BlockedIssue{{Ref: store.ItemRef{Repo: repo, Number: 8}, Blockers: []string{repo + "#9"}}}, nil
	}})
	released := true
	if err := e.store.SaveBlockers(e.ctx, store.ItemRef{Repo: repo, Number: 7}, []string{repo + "#8"}, &released); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.SetPriority(e.ctx, store.ItemRef{Repo: repo, Number: 7}, store.PriorityHigh, "owner"); err != nil {
		t.Fatal(err)
	}
	state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
	if err != nil {
		t.Fatal(err)
	}
	// An item as the state shows it, raised or not.
	state.Items = []store.ItemState{{Ref: store.ItemRef{Repo: repo, Number: 7}, User: "owner", Step: "implement", FlowName: "default", FlowVersion: latestDefault}}
	out := readState(state, e.clock.Now())
	e.server.blocked.addTo(&out, store.Reader{All: true}, e.server.repositories(), e.server.repositories().Users())
	if out.Items[0].Priority != "high" || out.Items[0].RaisedBy != "" {
		t.Errorf("item %+v", out.Items[0])
	}

	resp, body := e.request(http.MethodGet, protocol.PathState, "Bearer "+e.access("owner", "boss"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if err := protocol.ValidateReadState([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if want := `"priority":"high","raised_by":"` + repo + `#7"`; !strings.Contains(body, want) {
		t.Errorf("state %s lacks %s", body, want)
	}
	// A client from before knows neither field and goes on.
	var old struct {
		BlockedIssues []struct {
			Number int `json:"number"`
		} `json:"blocked_issues"`
	}
	if err := json.Unmarshal([]byte(body), &old); err != nil || len(old.BlockedIssues) != 1 || old.BlockedIssues[0].Number != 8 {
		t.Errorf("old client: %+v, %v", old, err)
	}
}

func TestAChangeOfAPriorityHasItsDataOnTheStream(t *testing.T) {
	t.Parallel()
	data := eventData(store.StreamEvent{Event: store.Event{
		Source: store.SourceDispatcher, Type: store.EventPriorityChanged,
		Payload: json.RawMessage(`{"repo":"o/r","number":7,"old":"normal","new":"high","by":"alice","via":"web"}`),
	}})
	if want := `{"by":"alice","new":"high","number":7,"old":"normal","repo":"o/r"}`; string(data) != want {
		t.Errorf("data %s, want %s", data, want)
	}
}
