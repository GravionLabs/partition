package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// send sends a body to the web listener with the headers, given in pairs.
func (e *webEnv) send(path, body string, header ...string) (int, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.ctx, http.MethodPost, e.web.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := e.web.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(data))
}

func (e *webEnv) takeOver(token, r string, number int) (int, string) {
	e.t.Helper()
	return e.send(protocol.PathTakeOver, takeOverBody(r, number),
		"Authorization", "Bearer "+token, "Content-Type", "application/json")
}

func takeOverBody(r string, number int) string {
	return `{"repo":"` + r + `","number":` + strconv.Itoa(number) + `}`
}

// item stores an item in a step on a flow version.
func (e *webEnv) item(r string, number int, owner, name string, version int, step string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{
			Ref: store.ItemRef{Repo: r, Number: number}, Owner: owner, FlowName: name, FlowVersion: version,
			Step: step, State: json.RawMessage(`{}`),
		})
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// takenOverPayloads are the payloads of the take-overs of an item.
func (e *webEnv) takenOverPayloads(r string, number int) []string {
	e.t.Helper()
	all, err := e.store.EventsAfter(e.ctx, store.ItemRef{Repo: r, Number: number}, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, ev := range all {
		if ev.Type == flow.EventItemTakenOver {
			var p flow.TakenOver
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				e.t.Fatal(err)
			}
			data, _ := json.Marshal(p)
			out = append(out, string(data))
		}
	}
	return out
}

func TestTakeOverNeedsTheRoleOperator(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	own := `{"by":"owner","via":"web"}`
	other := `{"by":"owner","owner":"guest","via":"web"}`
	for i, tc := range []struct {
		name   string
		roles  []string
		repo   string
		owner  string
		status int
		event  string
	}{
		{"no role, own", nil, repo, "owner", 403, ""},
		{"no role, other", nil, otherRepo, "guest", 403, ""},
		{"operator, own", []string{"hand"}, repo, "owner", 200, own},
		{"operator, own without owner", []string{"hand"}, repo, "", 200, own},
		{"operator, other", []string{"hand"}, otherRepo, "guest", 404, ""},
		{"operator, other without owner", []string{"hand"}, otherRepo, "", 404, ""},
		{"admin, own", []string{"boss"}, repo, "owner", 403, ""},
		{"admin, other", []string{"boss"}, otherRepo, "guest", 403, ""},
		{"both, own", []string{"boss", "hand"}, repo, "owner", 200, own},
		{"both, other", []string{"boss", "hand"}, otherRepo, "guest", 200, other},
		{"both, other without owner", []string{"boss", "hand"}, otherRepo, "", 200, other},
	} {
		number := 10 + i
		e.item(tc.repo, number, tc.owner, "default", latestDefault, flow.StepImplement)
		status, body := e.takeOver(e.access("owner", tc.roles...), tc.repo, number)
		if status != tc.status {
			t.Errorf("%s: %d %s, want %d", tc.name, status, body, tc.status)
			continue
		}
		var want []string
		switch tc.status {
		case http.StatusOK:
			want = []string{tc.event}
			if err := protocol.ValidateTakeOverResponse([]byte(body)); err != nil {
				t.Errorf("%s: %v in %s", tc.name, err, body)
			}
			if !strings.Contains(body, `"step":"handover"`) {
				t.Errorf("%s: %s", tc.name, body)
			}
		case http.StatusForbidden:
			if body != `{"error":"no_right"}` {
				t.Errorf("%s: %s", tc.name, body)
			}
		}
		if got := e.takenOverPayloads(tc.repo, number); !slices.Equal(got, want) {
			t.Errorf("%s: events %q, want %q", tc.name, got, want)
		}
	}
}

func TestAnItemThePersonMayNotSeeIsAsOneThatDoesNotExist(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	e.item(otherRepo, 10, "guest", "default", latestDefault, flow.StepImplement)
	token := e.access("owner", "hand")
	hiddenStatus, hidden := e.takeOver(token, otherRepo, 10)
	missingStatus, missing := e.takeOver(token, otherRepo, 999)
	if hiddenStatus != http.StatusNotFound || hiddenStatus != missingStatus || hidden != missing {
		t.Errorf("hidden %d %s, missing %d %s", hiddenStatus, hidden, missingStatus, missing)
	}
	if status, body := e.takeOver(e.access("owner", "boss", "hand"), otherRepo, 999); status != http.StatusNotFound {
		t.Errorf("an admin and a missing item: %d %s", status, body)
	}
}

func TestATakeOverRefusesABadRequest(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	e.item(repo, 10, "owner", "default", latestDefault, flow.StepImplement)
	bearer := "Bearer " + e.access("owner", "hand")
	good := takeOverBody(repo, 10)
	for name, tc := range map[string]struct {
		body, contentType string
		status            int
	}{
		"unknown field":   {`{"repo":"` + repo + `","number":10,"user":"guest"}`, "application/json", 400},
		"other case":      {`{"Repo":"` + repo + `","number":10}`, "application/json", 400},
		"no number":       {`{"repo":"` + repo + `"}`, "application/json", 400},
		"number as text":  {`{"repo":"` + repo + `","number":"10"}`, "application/json", 400},
		"two values":      {good + good, "application/json", 400},
		"no JSON":         {"repo=x", "application/json", 400},
		"empty":           {"", "application/json", 400},
		"over 4 KiB":      {good + strings.Repeat(" ", protocol.MaxTakeOverBytes), "application/json", 413},
		"form":            {good, "application/x-www-form-urlencoded", 415},
		"text":            {good, "text/plain", 415},
		"no content type": {good, "", 415},
	} {
		header := []string{"Authorization", bearer}
		if tc.contentType != "" {
			header = append(header, "Content-Type", tc.contentType)
		}
		if status, body := e.send(protocol.PathTakeOver, tc.body, header...); status != tc.status {
			t.Errorf("%s: %d %s, want %d", name, status, body, tc.status)
		}
	}
	if got := e.takenOverPayloads(repo, 10); got != nil {
		t.Errorf("refused requests wrote %q", got)
	}
	// A charset is part of the content type.
	if status, body := e.send(protocol.PathTakeOver, good, "Authorization", bearer,
		"Content-Type", "application/json; charset=utf-8"); status != http.StatusOK {
		t.Errorf("with a charset: %d %s", status, body)
	}
}

func TestATakeOverTakesTheTokenFromTheHeaderOnly(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	e.item(repo, 10, "owner", "default", latestDefault, flow.StepImplement)
	token := e.access("owner", "hand")
	body := takeOverBody(repo, 10)
	json := []string{"Content-Type", "application/json"}
	for name, tc := range map[string]struct {
		path, body string
		header     []string
	}{
		"nowhere": {protocol.PathTakeOver, body, nil},
		"cookie":  {protocol.PathTakeOver, body, []string{"Cookie", "access_token=" + token + "; token=" + token}},
		"address": {protocol.PathTakeOver + "?access_token=" + token + "&token=" + token, body, nil},
		"body":    {protocol.PathTakeOver, `{"repo":"` + repo + `","number":10,"access_token":"` + token + `"}`, nil},
		"scheme":  {protocol.PathTakeOver, body, []string{"Authorization", "Basic " + token}},
	} {
		if status, out := e.send(tc.path, tc.body, append(tc.header, json...)...); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s, want 401", name, status, out)
		}
	}
	if got := e.takenOverPayloads(repo, 10); got != nil {
		t.Errorf("without a token: %q", got)
	}
}

func TestARefusedTakeOverHasAFixedCode(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	token := e.access("owner", "hand")
	handover := `{"action":{"kind":"` + string(flow.ActionHandover) + `","reason":"budget"}}`
	for i, tc := range []struct {
		name    string
		repo    string
		flow    string
		version int
		step    string
		// An event that was not decided yet: its type and payload.
		typ, payload string
		status       int
		code         string
	}{
		{"repository not granted", otherRepo, "default", latestDefault, flow.StepImplement, "", "", 403, protocol.RefusedNoRight},
		{"merge asked for", repo, "default", latestDefault, flow.StepMerge, EventMergeRequested, `{}`, 409, protocol.RefusedMergeAsked},
		{"taken over", repo, "default", latestDefault, flow.StepImplement, flow.EventItemTakenOver, `{"by":"owner"}`, 409, protocol.RefusedTakenOver},
		{"handed over", repo, "default", latestDefault, flow.StepHandover, events.TrackerWrite, handover, 409, protocol.RefusedEnded},
		{"merged", repo, "default", latestDefault, flow.StepMerged, "", "", 409, protocol.RefusedEnded},
		{"closed", repo, "default", latestDefault, flow.StepClosed, "", "", 409, protocol.RefusedEnded},
		{"new", repo, "default", latestDefault, flow.StepNew, "", "", 409, protocol.RefusedNotInWork},
		{"given back", repo, "default", latestDefault, flow.StepHandover, flow.EventItemResumed, `{"by":"owner"}`, 409, protocol.RefusedNotDecided},
		{"a flow without it", repo, "draft", 1, flow.StepImplement, "", "", 409, protocol.RefusedFlow},
	} {
		number := 10 + i
		// An item of the person in the repository of another is not granted.
		e.item(tc.repo, number, "owner", tc.flow, tc.version, tc.step)
		if tc.typ != "" {
			e.append(store.SourceDispatcher, "refusal/"+tc.name, tc.typ, tc.repo, number, tc.payload)
		}
		before := e.count(`SELECT count(*) FROM events`)
		status, body := e.takeOver(token, tc.repo, number)
		if want := `{"error":"` + tc.code + `"}`; status != tc.status || body != want {
			t.Errorf("%s: %d %s, want %d %s", tc.name, status, body, tc.status, want)
		}
		if after := e.count(`SELECT count(*) FROM events`); after != before {
			t.Errorf("%s: a refused take-over wrote %d events", tc.name, after-before)
		}
	}
}

func TestTheStateSaysWhatTheFlowOfAnItemAllows(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	cases := []struct {
		name       string
		version    int
		take, back bool
	}{
		{"default", 1, false, false},
		{"default", 16, false, false},
		{"default", 17, false, false},
		{"default", 18, true, true},
		{"default", latestDefault, true, true},
		{"draft", 1, false, false},
	}
	for i, tc := range cases {
		e.item(repo, 10+i, "owner", tc.name, tc.version, flow.StepImplement)
	}
	resp, body := e.request(http.MethodGet, protocol.PathState, "Bearer "+e.access("owner"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("state: %d %s", resp.StatusCode, body)
	}
	if err := protocol.ValidateReadState([]byte(body)); err != nil {
		t.Fatal(err)
	}
	var state protocol.ReadState
	if err := json.Unmarshal([]byte(body), &state); err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		j := slices.IndexFunc(state.Items, func(item protocol.ReadItem) bool { return item.Repo == repo && item.Number == 10+i })
		if j < 0 || state.Items[j].CanTakeOver != tc.take || state.Items[j].CanGiveBack != tc.back {
			t.Errorf("%s v%d: %d in %+v, want %v and %v", tc.name, tc.version, j, state.Items, tc.take, tc.back)
		}
	}
}

// A take-over of the web app does what that of the command line does: the
// session ends and the item is handed over.
func TestATakeOverFromTheWebAppHandsTheItemOver(t *testing.T) {
	t.Parallel()
	w := newWebEnvWith(t, Options{RepoUsers: map[string]string{repo: "owner"}})
	e := newReactOn(t, w.env, repairOff())
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	job := e.implementing()
	token := w.access("owner", "hand")
	if status, body := w.takeOver(token, repo, 7); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if _, err := e.store.Heartbeat(e.ctx, e.worker, job.LeaseRef); err == nil {
		t.Error("the session goes on")
	}
	e.takenOver()
	if status, body := w.takeOver(token, repo, 7); status != http.StatusConflict {
		t.Errorf("a second call: %d %s", status, body)
	}
	w.logged("user=owner", "exchange=/v1/take-over", "status=200")
	parts := strings.Split(token, ".")
	for _, part := range parts[1:] {
		if strings.Contains(w.log.String(), part) {
			t.Error("the log holds the token")
		}
		if n := e.count(`SELECT count(*) FROM events WHERE payload::text LIKE '%' || $1 || '%'`, part); n != 0 {
			t.Errorf("%d events hold the token", n)
		}
	}
}

func TestTheTakeOverIsOnTheWebListenerOnly(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	e.item(repo, 10, "owner", "default", latestDefault, flow.StepImplement)
	worker := e.worker("owner", "w", 1)
	read, err := e.store.CreateReadToken(e.ctx, "owner", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{worker, read} {
		if status, body := e.takeOver(token, repo, 10); status != http.StatusUnauthorized {
			t.Errorf("a token of the worker listener on the web listener: %d %s", status, body)
		}
	}
	for _, token := range []string{worker, read, e.access("owner", "hand")} {
		if status, body := e.env.post(protocol.PathTakeOver, token,
			protocol.TakeOverRequest{Repo: repo, Number: 10}); status != http.StatusNotFound {
			t.Errorf("on the worker listener: %d %s, want 404", status, body)
		}
	}
	if got := e.takenOverPayloads(repo, 10); got != nil {
		t.Errorf("wrote %q", got)
	}
}
