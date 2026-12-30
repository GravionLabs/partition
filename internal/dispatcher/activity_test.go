package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func activityPath(since, until time.Time, repo string) string {
	q := url.Values{"since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}}
	if repo != "" {
		q.Set("repo", repo)
	}
	return protocol.PathActivity + "?" + q.Encode()
}

func decodeActivity(t *testing.T, status int, body []byte) protocol.ReadActivity {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("activity: %d %s", status, body)
	}
	if err := protocol.ValidateReadActivity(body); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadActivity
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// spanKinds are the spans as kind and repository.
func spanKinds(a protocol.ReadActivity) []string {
	var out []string
	for _, s := range a.Spans {
		out = append(out, s.Kind+" "+s.Repo)
	}
	return out
}

func TestTheActivityIsOfWhatTheReaderMaySee(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	for _, user := range []string{"owner", "guest", "admin"} {
		if err := e.store.CreateUser(e.ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	put := func(ref store.ItemRef, step string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: latestDefault, Step: step})
		}); err != nil {
			t.Fatal(err)
		}
	}
	// One merge of each, a merge by hand, a handover and a red base of both.
	for _, ref := range []store.ItemRef{{Repo: repo, Number: 1}, {Repo: otherRepo, Number: 3}} {
		put(ref, flow.StepMerged)
		e.mergedItem(ref)
	}
	byHand := store.ItemRef{Repo: repo, Number: 2}
	put(byHand, flow.StepMerged)
	e.append(events.SourceGitHub, "by-hand/accepted", events.ItemAccepted, repo, 2, `{"number":2,"title":"By hand"}`)
	e.append(store.SourceDispatcher, "by-hand/merged", flow.EventStepChanged, repo, 2, `{"from":"review","to":"merged"}`)
	for n, r := range []string{repo, otherRepo} {
		ref := store.ItemRef{Repo: r, Number: 10 + n}
		put(ref, flow.StepHandover)
		e.append(events.SourceGitHub, "handed/"+r, events.ItemAccepted, r, ref.Number, `{"number":1,"title":"Handed"}`)
		e.append(store.SourceDispatcher, "handover/"+r, flow.EventStepChanged, r, ref.Number, `{"to":"handover"}`)
		e.append(events.SourceGitHub, r+"#0/base.red/c", events.BaseRed, "", 0, `{"repo":"`+r+`"}`)
	}
	if err := e.store.StartIdle(e.ctx, store.Idle{Since: e.clock.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	since, until := start.Add(-time.Hour), start.Add(24*time.Hour)
	of := func(token, repo string) protocol.ReadActivity {
		t.Helper()
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+activityPath(since, until, repo), token)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return decodeActivity(t, resp.StatusCode, body)
	}
	owner, guest, all := e.readToken("owner", false), e.readToken("guest", false), e.readToken("admin", true)

	got := of(owner, "")
	if want := []string{"idle ", "base_red " + repo, "handover " + repo}; !sameElements(spanKinds(got), want) {
		t.Errorf("owner: %q, want %q", spanKinds(got), want)
	}
	if len(got.Merges) != 2 || got.Merges[0].Number != 1 || got.Merges[1].Number != 2 || got.Merges[1].Title != "By hand" {
		t.Errorf("owner's merges: %+v", got.Merges)
	}
	for _, s := range got.Spans {
		if s.Kind == protocol.SpanHandover && (s.Number != 10 || s.Title == nil || *s.Title != "Handed" || s.To != nil) {
			t.Errorf("handover: %+v", s)
		}
	}
	if got := of(guest, ""); len(got.Merges) != 1 || got.Merges[0].Repo != otherRepo ||
		!sameElements(spanKinds(got), []string{"idle ", "base_red " + otherRepo, "handover " + otherRepo}) {
		t.Errorf("guest: %+v %q", got.Merges, spanKinds(got))
	}
	if got := of(all, ""); len(got.Merges) != 3 || len(got.Spans) != 5 {
		t.Errorf("all: %+v %q", got.Merges, spanKinds(got))
	}
	if got := of(all, otherRepo); got.Repo != otherRepo || len(got.Merges) != 1 ||
		!sameElements(spanKinds(got), []string{"idle ", "base_red " + otherRepo, "handover " + otherRepo}) {
		t.Errorf("one repository: %+v %q", got.Merges, spanKinds(got))
	}

	// The merges are those the totals count.
	for _, token := range []string{owner, guest, all} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+totalsPath(since, until, ""), token)
		var totals protocol.ReadTotals
		err := json.NewDecoder(resp.Body).Decode(&totals)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if n := len(of(token, "").Merges); n != totals.Merged+totals.MergedByHand {
			t.Errorf("%d merges, totals %d and %d", n, totals.Merged, totals.MergedByHand)
		}
	}
}

func sameElements(got, want []string) bool {
	count := func(all []string) map[string]int {
		out := map[string]int{}
		for _, s := range all {
			out[s]++
		}
		return out
	}
	return reflect.DeepEqual(count(got), count(want))
}

func TestARequestForTheActivityIsChecked(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	if err := e.store.CreateUser(e.ctx, "owner"); err != nil {
		t.Fatal(err)
	}
	token := e.readToken("owner", false)
	period := 8*24*time.Hour + time.Hour
	for path, want := range map[string]int{
		activityPath(start, start.Add(period), ""):                            http.StatusOK,
		activityPath(start, start.Add(period+time.Second), ""):                http.StatusBadRequest,
		activityPath(start, start, ""):                                        http.StatusBadRequest,
		protocol.PathActivity:                                                 http.StatusBadRequest,
		protocol.PathActivity + "?since=" + start.Format(time.RFC3339):        http.StatusBadRequest,
		protocol.PathActivity + "?since=yesterday&until=2030-01-01T00:00:00Z": http.StatusBadRequest,
	} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
	}
	resp := get(t, e.ctx, e.http.Client(), e.http.URL+activityPath(start, start.Add(time.Hour), ""), "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}

func TestASignedInPersonReadsTheirActivity(t *testing.T) {
	t.Parallel()
	e := newWebEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1"); err != nil {
		t.Fatal(err)
	}
	path := activityPath(start, start.Add(time.Hour), "")
	resp, body := e.request(http.MethodGet, path, "Bearer "+e.issuer.Token("account-1", e.clock.Now(), nil))
	decodeActivity(t, resp.StatusCode, []byte(body))
	if resp, _ := e.request(http.MethodGet, path, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}
