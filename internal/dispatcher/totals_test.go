package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func totalsPath(since, until time.Time, repo string) string {
	q := url.Values{"since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}}
	if repo != "" {
		q.Set("repo", repo)
	}
	return protocol.PathTotals + "?" + q.Encode()
}

func decodeTotals(t *testing.T, resp *http.Response) protocol.ReadTotals {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("totals: %d %s %v", resp.StatusCode, body, err)
	}
	if err := protocol.ValidateReadTotals(body); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadTotals
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// mergedItem appends the events of an item partition merged after 20 minutes.
func (e *env) mergedItem(ref store.ItemRef) {
	e.t.Helper()
	add := func(source, key, typ, payload string) {
		e.t.Helper()
		_, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: source, Key: key + "/" + ref.String(), Type: typ, Item: &ref, Payload: []byte(payload),
		})
		if err != nil {
			e.t.Fatal(err)
		}
	}
	add(events.SourceGitHub, "accepted", events.ItemAccepted, `{"number":1}`)
	e.clock.Advance(20 * time.Minute)
	add(store.SourceDispatcher, "done", flow.EventMergeDone, `{}`)
	add(store.SourceDispatcher, "merged", flow.EventStepChanged, `{"from":"merge","to":"merged"}`)
}

func TestTheTotalsAreOfWhatTheReaderMaySee(t *testing.T) {
	e := newEnv(t, readOptions())
	for _, user := range []string{"owner", "guest"} {
		if err := e.store.CreateUser(e.ctx, user, store.OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	// The items are stored as the flow stores them.
	for _, ref := range []store.ItemRef{{Repo: repo, Number: 1}, {Repo: repo, Number: 2}, {Repo: otherRepo, Number: 3}} {
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: flow.StepMerged})
		}); err != nil {
			t.Fatal(err)
		}
		e.mergedItem(ref)
	}
	since, until := start.Add(-time.Hour), start.Add(23*time.Hour)
	of := func(token, repo string) protocol.ReadTotals {
		t.Helper()
		return decodeTotals(t, get(t, e.ctx, e.http.Client(), e.http.URL+totalsPath(since, until, repo), token))
	}
	owner, guest, all := e.readToken("owner", false), e.readToken("guest", false), ""

	// The same request of two users, in turn: neither gets the other's answer.
	for range 2 {
		if got := of(owner, ""); got.Merged != 2 || got.MedianLeadSeconds == nil || *got.MedianLeadSeconds != 1200 ||
			got.MedianWaitedForStartSeconds != nil || got.MedianStartToMergedSeconds != nil ||
			got.P85LeadSeconds == nil || *got.P85LeadSeconds != 1200 || got.P85WaitedForStartSeconds != nil {
			t.Errorf("owner: %+v", got)
		}
		if got := of(guest, ""); got.Merged != 1 {
			t.Errorf("guest: %+v", got)
		}
	}
	if got := of(guest, repo); got.Merged != 0 || got.MedianLeadSeconds != nil || got.Cost.USD != nil || got.Repo != repo {
		t.Errorf("guest, a repository of another: %+v", got)
	}
	all = e.readToken("guest", true)
	if got := of(all, ""); got.Merged != 3 || !got.ReadAt.Equal(e.clock.Now()) {
		t.Errorf("all: %+v", got)
	}
	if got := of(all, otherRepo); got.Merged != 1 {
		t.Errorf("one repository: %+v", got)
	}

	// An answer is kept for a short time and says from when it is.
	read := e.clock.Now()
	e.mergedItem(store.ItemRef{Repo: repo, Number: 1 + 8})
	e.clock.Advance(-20 * time.Minute)
	e.clock.Advance(totalsKept - time.Second)
	if got := of(owner, ""); !got.ReadAt.Equal(read) {
		t.Errorf("within %s: read at %s, want %s", totalsKept, got.ReadAt, read)
	}
	// Then it is given once more while a new one is worked out.
	e.clock.Advance(time.Second)
	if got := of(owner, ""); !got.ReadAt.Equal(read) {
		t.Errorf("at %s: read at %s, want %s", totalsKept, got.ReadAt, read)
	}
	idle(t, &e.server.kept)
	if got := of(owner, ""); !got.ReadAt.Equal(e.clock.Now()) {
		t.Errorf("after %s: read at %s", totalsKept, got.ReadAt)
	}
}

func TestAPeriodOfTheTotalsIsAtMost90Days(t *testing.T) {
	e := newEnv(t, readOptions())
	if err := e.store.CreateUser(e.ctx, "owner", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	token := e.readToken("owner", false)
	for path, want := range map[string]int{
		totalsPath(start, start.Add(90*24*time.Hour), ""):                       http.StatusOK,
		totalsPath(start, start.Add(90*24*time.Hour+time.Hour), ""):             http.StatusOK,
		totalsPath(start, start.Add(90*24*time.Hour+time.Hour+time.Second), ""): http.StatusBadRequest,
		totalsPath(start, start, ""):                                            http.StatusBadRequest,
		protocol.PathTotals:                                                     http.StatusBadRequest,
		protocol.PathTotals + "?since=2030-01-01&until=2030-01-02":              http.StatusBadRequest,
	} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
	}
	resp := get(t, e.ctx, e.http.Client(), e.http.URL+totalsPath(start, start.Add(time.Hour), ""), "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}

func TestASignedInPersonReadsTheirTotals(t *testing.T) {
	e := newWebEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	token := e.issuer.Token("account-1", e.clock.Now(), nil)
	resp, body := e.request(http.MethodGet, totalsPath(start, start.Add(time.Hour), ""), "Bearer "+token)
	if resp.StatusCode != http.StatusOK || protocol.ValidateReadTotals([]byte(body)) != nil {
		t.Errorf("totals: %d %s", resp.StatusCode, body)
	}
}

func TestManyRequestsStartTheWorkOnce(t *testing.T) {
	var cache totalsCache
	var works atomic.Int32
	now := func() time.Time { return start }
	release := make(chan struct{})
	work := func() ([]byte, time.Time, error) {
		works.Add(1)
		<-release
		return []byte("figures"), start, nil
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := cache.get(context.Background(), totalsKey{repo: "a"}, now, work)
			if err != nil || string(data) != "figures" {
				t.Errorf("%q %v", data, err)
			}
		}()
	}
	close(release)
	wg.Wait()
	if n := works.Load(); n != 1 {
		t.Errorf("worked %d times, want 1", n)
	}

	// A failure is not kept, also not a panic.
	failed := errors.New("no database")
	key := totalsKey{repo: "b"}
	if _, err := cache.get(context.Background(), key, now,
		func() ([]byte, time.Time, error) { return nil, time.Time{}, failed }); !errors.Is(err, failed) {
		t.Errorf("error %v", err)
	}
	if _, err := cache.get(context.Background(), key, now,
		func() ([]byte, time.Time, error) { panic("broken") }); err == nil {
		t.Error("a panic gave no error")
	}
	if data, err := cache.get(context.Background(), key, now, work); err != nil || string(data) != "figures" {
		t.Errorf("after a failure: %q %v", data, err)
	}
}
