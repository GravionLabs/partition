package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func itemEventsPath(repo string, number int, more string) string {
	return fmt.Sprintf("%s?repo=%s&number=%d%s", protocol.PathItemEvents, repo, number, more)
}

func (e *env) itemEvents(path, token string) protocol.ReadItemEvents {
	e.t.Helper()
	status, body := e.get(path, token)
	if status != http.StatusOK {
		e.t.Fatalf("%s: %d %s", path, status, body)
	}
	if err := protocol.ValidateReadItemEvents([]byte(body)); err != nil {
		e.t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadItemEvents
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func positions(events []protocol.ReadEvent) (out []int64) {
	for _, ev := range events {
		out = append(out, ev.Position)
	}
	return out
}

func TestTheEventsOfAnItemAreReadByTheVisibilityOfTheReadSide(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	twoUsers(e)
	owner, guest := e.readToken("owner", false), e.readToken("guest", false)

	got := e.itemEvents(itemEventsPath(repo, 1, ""), owner)
	var types []string
	for _, ev := range got.Events {
		types = append(types, ev.Type)
		if ev.Item == nil || ev.Item.Repo != repo || ev.Item.Number != 1 {
			t.Errorf("an event of another item: %+v", ev)
		}
		data := string(ev.Data)
		if strings.Contains(data, "SECRET") || strings.Contains(data, "fencing_token") {
			t.Errorf("unnamed fields: %s", data)
		}
		switch ev.Type {
		case "job.leased":
			if !strings.Contains(data, `"role":"writer"`) {
				t.Errorf("no role: %s", data)
			}
		case "step.started":
			// The session is named, although its events do not say it.
			if !strings.Contains(data, `"lease":`) || !strings.Contains(data, `"job":`) || ev.Worker == nil {
				t.Errorf("no session: %+v %s", ev.Worker, data)
			}
		}
	}
	if !slices.Contains(types, "job.leased") || !slices.Contains(types, "step.started") || got.More {
		t.Errorf("%v, more %v", types, got.More)
	}

	// An item of another user and one that does not exist are one answer.
	hidden, hiddenBody := e.get(itemEventsPath(repo, 1, ""), guest)
	unknown, unknownBody := e.get(itemEventsPath(repo, 99, ""), guest)
	if hidden != http.StatusNotFound || hidden != unknown || hiddenBody != unknownBody {
		t.Errorf("hidden %d %q, unknown %d %q", hidden, hiddenBody, unknown, unknownBody)
	}
	// So is a position beyond the end, which else would tell them apart.
	if status, body := e.get(itemEventsPath(repo, 1, "&after=999999"), guest); status != hidden || body != hiddenBody {
		t.Errorf("hidden beyond the end: %d %q", status, body)
	}
	if status, _ := e.get(itemEventsPath(repo, 1, "&after=999999"), owner); status != http.StatusConflict {
		t.Errorf("beyond the end: %d", status)
	}
	if all := e.itemEvents(itemEventsPath(repo, 1, ""), e.readToken("guest", true)); !slices.Equal(positions(all.Events), positions(got.Events)) {
		t.Errorf("a token for all: %v, want %v", positions(all.Events), positions(got.Events))
	}
	for _, query := range []string{"", "?repo=" + repo, "?number=1", "?repo=" + repo + "&number=0",
		"?repo=" + repo + "&number=1&after=-1", "?repo=" + repo + "&number=1&after=x",
		"?repo=" + repo + "&number=1&limit=0", "?repo=" + repo + "&number=1&limit=201"} {
		if status, _ := e.get(protocol.PathItemEvents+query, owner); status != http.StatusBadRequest {
			t.Errorf("%q: %d", query, status)
		}
	}
	if status, _ := e.get(itemEventsPath(repo, 1, ""), "ptr_unknown"); status != http.StatusUnauthorized {
		t.Errorf("an unknown token: %d", status)
	}
}

func TestThePartsAndTheStreamGiveEveryEventOfAnItemOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	put := func(number int) {
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref(number), Owner: "owner", FlowName: "default",
				FlowVersion: latestDefault, Step: "merged", Policy: json.RawMessage(`{"budget":5}`)})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	e.token("owner", "mac", repo)
	put(1)
	put(2)
	add := func(n, number int) {
		e.append("dispatcher", fmt.Sprintf("k%d", n), "item.something_new", repo, number, `{}`)
	}
	for n := range 10 {
		add(n, 1+n%2)
	}
	owner := e.readToken("owner", false)

	var seen []int64
	var after int64
	parts := 0
	for {
		part := e.itemEvents(itemEventsPath(repo, 1, fmt.Sprintf("&limit=2&after=%d", after)), owner)
		seen, after = append(seen, positions(part.Events)...), part.Position
		parts++
		// An event that comes while the parts are read is in a later one.
		if parts == 1 {
			add(10, 1)
		}
		if !part.More {
			break
		}
	}
	if parts < 3 || len(seen) != 6 {
		t.Fatalf("%d parts, %v", parts, seen)
	}
	// The stream goes on from there: nothing twice, nothing missing.
	s := openStream(t, e.ctx, e.http.Client(), e.http.URL, owner, after)
	add(11, 2)
	add(12, 1)
	for len(seen) < 7 {
		if ev := s.event(); ev.Item != nil && ev.Item.Number == 1 {
			seen = append(seen, ev.Position)
		}
	}
	whole := e.itemEvents(itemEventsPath(repo, 1, ""), owner)
	if !slices.Equal(seen, positions(whole.Events)) {
		t.Errorf("%v, want %v", seen, positions(whole.Events))
	}

	// The budget of the policy is in the state.
	for _, item := range e.state(owner).Items {
		if item.Budget != 5 {
			t.Errorf("item %d: budget %d", item.Number, item.Budget)
		}
	}
}

func TestAPersonReadsTheEventsOfAnItem(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	status := func(user string) (int, string) {
		resp, body := e.request(http.MethodGet, itemEventsPath(repo, 1, ""), "Bearer "+e.access(user))
		return resp.StatusCode, body
	}
	if code, body := status("owner"); code != http.StatusOK || !strings.Contains(body, `"job.leased"`) {
		t.Errorf("owner: %d %s", code, body)
	}
	if code, body := status("guest"); code != http.StatusNotFound {
		t.Errorf("guest: %d %s", code, body)
	}
	if resp, _ := e.request(http.MethodGet, itemEventsPath(repo, 1, ""), "Bearer "+e.readToken("owner", false)); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a read token on the web listener: %d", resp.StatusCode)
	}
}
