package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func trendsPath(since, until time.Time, zone, repo string) string {
	q := url.Values{"since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}, "time_zone": {zone}}
	if repo != "" {
		q.Set("repo", repo)
	}
	return protocol.PathTrends + "?" + q.Encode()
}

func decodeTrends(t *testing.T, resp *http.Response) protocol.ReadTrends {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("trends: %d %s %v", resp.StatusCode, body, err)
	}
	if err := protocol.ValidateReadTrends(body); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadTrends
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheTrendsAreOfWhatTheReaderMaySeeAndAreKept(t *testing.T) {
	e := newEnv(t, readOptions())
	for _, user := range []string{"owner", "guest"} {
		if err := e.store.CreateUser(e.ctx, user, store.OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	e.worker("owner", "mac", 2, repo)
	for _, ref := range []store.ItemRef{{Repo: repo, Number: 1}, {Repo: otherRepo, Number: 3}} {
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: flow.StepMerged})
		}); err != nil {
			t.Fatal(err)
		}
		e.mergedItem(ref)
	}
	since, until := start.Add(-time.Hour), start.Add(5*24*time.Hour)
	of := func(token, zone, repo string) protocol.ReadTrends {
		t.Helper()
		return decodeTrends(t, get(t, e.ctx, e.http.Client(), e.http.URL+trendsPath(since, until, zone, repo), token))
	}
	owner, guest := e.readToken("owner", false), e.readToken("guest", false)

	// The same request of two users, in turn: neither gets the other's answer.
	for range 2 {
		got := of(owner, "UTC", "")
		if len(got.Days) != 1 || got.Days[0].Merged != 1 || len(got.Repos) != 1 || got.Repos[0].Repo != repo {
			t.Errorf("owner: %+v", got)
		}
		if len(got.Workers) != 1 || got.Workers[0].Name != "mac" || got.Workers[0].SlotsLastRegistered != 2 {
			t.Errorf("owner's workers: %+v", got.Workers)
		}
		got = of(guest, "UTC", "")
		if len(got.Repos) != 1 || got.Repos[0].Repo != otherRepo || len(got.Workers) != 0 {
			t.Errorf("guest: %+v", got)
		}
	}
	all := e.readToken("guest", true)
	if got := of(all, "UTC", ""); got.Days[0].Merged != 2 || len(got.Workers) != 1 {
		t.Errorf("all: %+v", got)
	}
	if got := of(all, "UTC", otherRepo); got.Days[0].Merged != 1 || got.Repo != otherRepo {
		t.Errorf("one repository: %+v", got)
	}

	// An answer is kept for a short time, for the same time zone only.
	read := e.clock.Now()
	e.clock.Advance(totalsKept - time.Second)
	if got := of(owner, "UTC", ""); !got.ReadAt.Equal(read) {
		t.Errorf("within %s: read at %s, want %s", totalsKept, got.ReadAt, read)
	}
	if got := of(owner, "Europe/Berlin", ""); !got.ReadAt.Equal(e.clock.Now()) || got.TimeZone != "Europe/Berlin" {
		t.Errorf("another zone: %+v", got)
	}
	// Then it is given once more while a new one is worked out.
	e.clock.Advance(time.Second)
	if got := of(owner, "UTC", ""); !got.ReadAt.Equal(read) {
		t.Errorf("at %s: read at %s, want %s", totalsKept, got.ReadAt, read)
	}
	idle(t, &e.server.kept)
	if got := of(owner, "UTC", ""); !got.ReadAt.Equal(e.clock.Now()) {
		t.Errorf("after %s: read at %s", totalsKept, got.ReadAt)
	}
}

func TestARequestForTheTrendsIsChecked(t *testing.T) {
	e := newEnv(t, readOptions())
	if err := e.store.CreateUser(e.ctx, "owner", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	token := e.readToken("owner", false)
	// The 90 days of Berlin over the night the clocks are set back are an hour
	// more than 90 times 24.
	from := time.Date(2029, 7, 31, 22, 0, 0, 0, time.UTC)
	to := time.Date(2029, 10, 29, 23, 0, 0, 0, time.UTC)
	period := 90 * 24 * time.Hour
	for path, want := range map[string]int{
		trendsPath(start, start.Add(period), "UTC", ""):                       http.StatusOK,
		trendsPath(from, to, "Europe/Berlin", ""):                             http.StatusOK,
		trendsPath(start, start.Add(period+time.Hour+time.Second), "UTC", ""): http.StatusBadRequest,
		trendsPath(start, start, "UTC", ""):                                   http.StatusBadRequest,
		trendsPath(start, start.Add(time.Hour), "", ""):                       http.StatusBadRequest,
		trendsPath(start, start.Add(time.Hour), "Local", ""):                  http.StatusBadRequest,
		trendsPath(start, start.Add(time.Hour), "Mars/Base", ""):              http.StatusBadRequest,
		trendsPath(start, start.Add(time.Hour), "../etc/hosts", ""):           http.StatusBadRequest,
		protocol.PathTrends + "?time_zone=UTC":                                http.StatusBadRequest,
	} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
	}
	resp := get(t, e.ctx, e.http.Client(), e.http.URL+trendsPath(start, start.Add(time.Hour), "UTC", ""), "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}

func TestASignedInPersonReadsTheirTrends(t *testing.T) {
	e := newWebEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	path := trendsPath(start, start.Add(time.Hour), "UTC", "")
	resp, body := e.request(http.MethodGet, path, "Bearer "+e.issuer.Token("account-1", e.clock.Now(), nil))
	if resp.StatusCode != http.StatusOK || protocol.ValidateReadTrends([]byte(body)) != nil {
		t.Errorf("trends: %d %s", resp.StatusCode, body)
	}
	if resp, _ := e.request(http.MethodGet, path, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}
