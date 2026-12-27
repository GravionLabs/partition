package dispatcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// newPeopleEnv is a web listener with the data of twoUsers and the accounts
// a-owner and a-guest.
func newPeopleEnv(t *testing.T, opts Options) *webEnv {
	t.Helper()
	read := readOptions()
	opts.RepoUsers, opts.KeepAlive = read.RepoUsers, read.KeepAlive
	e := newWebEnvWith(t, opts)
	runStream(t, e.env)
	twoUsers(e.env)
	for _, user := range []string{"owner", "guest"} {
		if err := e.store.LinkAccount(e.ctx, user, "a-"+user, store.OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// access is an access token of the account of a user, made now.
func (e *webEnv) access(user string, roles ...string) string {
	e.t.Helper()
	return e.issuer.Token("a-"+user, e.clock.Now(), map[string]any{"roles": roles})
}

func (e *webEnv) open(token string, after int64) *streamReader {
	e.t.Helper()
	return openStream(e.t, e.ctx, e.web.Client(), e.web.URL, token, after)
}

// ends reads the stream to its end and returns the events on the way.
func (s *streamReader) ends() []protocol.ReadEvent {
	s.t.Helper()
	var out []protocol.ReadEvent
	// An open stream would run into the timeout of openStream.
	begin := time.Now()
	for {
		ev, ok := s.next()
		if !ok {
			if time.Since(begin) > 20*time.Second {
				s.t.Fatal("the stream does not end")
			}
			return out
		}
		if ev.Type != "keep-alive" {
			out = append(out, ev)
		}
		if time.Since(begin) > 20*time.Second {
			s.t.Fatal("the stream does not end")
		}
	}
}

// logged waits for the line of a request, which is written after its answer.
func (e *webEnv) logged(parts ...string) {
	e.t.Helper()
	for range 200 {
		if len(e.log.lines(parts...)) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Errorf("no log line with %v:\n%s", parts, e.log.String())
}

func TestAPersonReadsWhatTheyMaySee(t *testing.T) {
	e := newPeopleEnv(t, Options{})
	for _, tt := range []struct {
		user  string
		roles []string
		all   bool
	}{
		{user: "owner"},
		{user: "guest"},
		{user: "owner", roles: []string{"hand"}},
		{user: "guest", roles: []string{"hand"}},
		{user: "owner", roles: []string{"boss"}, all: true},
		{user: "guest", roles: []string{"boss"}, all: true},
		{user: "guest", roles: []string{"boss", "hand"}, all: true},
	} {
		t.Run(fmt.Sprintf("%s %v", tt.user, tt.roles), func(t *testing.T) {
			token := e.access(tt.user, tt.roles...)
			own, other := repo, otherRepo
			if tt.user == "guest" {
				own, other = otherRepo, repo
			}

			resp, body := e.request(http.MethodGet, protocol.PathState, "Bearer "+token)
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("state: %d %s", resp.StatusCode, body)
			}
			if err := protocol.ValidateReadState([]byte(body)); err != nil {
				t.Fatal(err)
			}
			var state protocol.ReadState
			if err := json.Unmarshal([]byte(body), &state); err != nil {
				t.Fatal(err)
			}
			// The same answer as a read token of the same reach gets.
			read := e.state(e.readToken(tt.user, tt.all))
			read.ReadAt = state.ReadAt
			want, _ := json.Marshal(read)
			got, _ := json.Marshal(state)
			if string(got) != string(want) {
				t.Errorf("state\n%s\nwant that of the read token\n%s", got, want)
			}
			items := 2
			if tt.all {
				items = 4
			}
			if len(state.Items) != items {
				t.Errorf("items %+v", state.Items)
			}

			repos, _ := seen(e.open(token, 0).drain())
			wantRepos := []string{own}
			if tt.all {
				wantRepos = []string{"", otherRepo, repo}
			}
			if !slices.Equal(repos, wantRepos) {
				t.Errorf("events of %q, want %q", repos, wantRepos)
			}

			for r, want := range map[string]int{own: http.StatusOK, other: http.StatusNotFound} {
				if tt.all {
					want = http.StatusOK
				}
				resp, body := e.request(http.MethodGet, protocol.PathFindings+"?repo="+r+"&number=1", "Bearer "+token)
				if resp.StatusCode != want {
					t.Errorf("findings of %s: %d %s, want %d", r, resp.StatusCode, body, want)
				}
			}
			e.logged("user="+tt.user, "exchange=state", "status=200")
			e.logged("user="+tt.user, "exchange=findings", "status=200")
			for _, part := range strings.Split(token, ".")[1:] {
				if strings.Contains(e.log.String(), part) {
					t.Fatalf("the log holds a token:\n%s", e.log.String())
				}
			}
		})
	}

	// An account without a link reads nothing.
	stranger := e.issuer.Token("a-stranger", e.clock.Now(), map[string]any{"roles": []string{"boss"}})
	for _, path := range []string{protocol.PathState, protocol.PathStream + "?after=0", protocol.PathFindings + "?repo=" + repo + "&number=1"} {
		resp, body := e.request(http.MethodGet, path, "Bearer "+stranger)
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, codeNotLinked) {
			t.Errorf("GET %s without a link: %d %s", path, resp.StatusCode, body)
		}
	}
}

func TestAStreamOfAPersonEndsAndGoesOnWithoutALoss(t *testing.T) {
	for _, tt := range []struct {
		name, outcome string
		roles         []string
		end           func(e *webEnv)
		// next is the account the reader goes on with.
		nextRoles []string
	}{
		{name: "token expires", outcome: "token_expired", end: func(e *webEnv) {
			e.clock.Advance(6 * time.Minute)
		}},
		{name: "link ends", outcome: "link_ended", end: func(e *webEnv) {
			if err := e.store.UnlinkAccount(e.ctx, "owner", "a-owner", store.OnServer("")); err != nil {
				e.t.Fatal(err)
			}
		}},
		{name: "role is taken away", outcome: "role_changed", roles: []string{"boss"}, end: func(e *webEnv) {
			e.clock.Advance(time.Second)
			if status, body := e.me(e.access("owner")); status != http.StatusOK {
				e.t.Fatal(status, body)
			}
		}},
		{name: "role is given", outcome: "role_changed", nextRoles: []string{"hand"}, end: func(e *webEnv) {
			e.clock.Advance(time.Second)
			e.request(http.MethodGet, protocol.PathState, "Bearer "+e.access("owner", "hand"))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newPeopleEnv(t, Options{})
			e.append(events.SourceGitHub, "one", "checks.completed", repo, 1, `{"pull":1}`)
			s := e.open(e.access("owner", tt.roles...), 0)
			list := s.drain()
			last := list[len(list)-1].Position
			tt.end(e)
			if rest := s.ends(); len(rest) != 0 {
				t.Errorf("events before the end: %+v", rest)
			}
			e.logged("user=owner", "exchange=stream", "outcome="+tt.outcome)

			e.append(events.SourceGitHub, "two", "checks.completed", repo, 1, `{"pull":2}`)
			if tt.outcome == "link_ended" {
				if err := e.store.LinkAccount(e.ctx, "owner", "a-owner", store.OnServer("")); err != nil {
					t.Fatal(err)
				}
			}
			again := e.open(e.access("owner", tt.nextRoles...), last).drain()
			if len(again) != 1 || string(again[0].Data) != `{"pull":2}` {
				t.Errorf("after %d: %+v", last, again)
			}
		})
	}
}

// A token made before the roles changed opens no stream any more, and ends
// none of a newer one.
func TestAnOlderTokenDoesNotBringARoleBack(t *testing.T) {
	e := newPeopleEnv(t, Options{})
	old := e.access("owner", "boss")
	e.clock.Advance(time.Second)
	s := e.open(e.access("owner"), 0)
	s.drain()

	resp, body := e.request(http.MethodGet, protocol.PathStream+"?after=0", "Bearer "+old)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "renew the token") {
		t.Errorf("stream with the old token: %d %s", resp.StatusCode, body)
	}
	e.append(events.SourceGitHub, "still", "checks.completed", repo, 1, `{"pull":9}`)
	if ev := s.event(); string(ev.Data) != `{"pull":9}` {
		t.Errorf("event %+v", ev)
	}
}

func TestTheOpenStreamsOfAPersonAreLimited(t *testing.T) {
	e := newPeopleEnv(t, Options{PersonStreams: 2})
	// A second account of the same person counts with the first one.
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner-2", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	first := e.open(e.access("owner"), 0)
	first.drain()
	e.open(e.access("owner-2"), 0).drain()

	resp, body := e.request(http.MethodGet, protocol.PathStream+"?after=0", "Bearer "+e.access("owner"))
	if resp.StatusCode != http.StatusTooManyRequests || body != `{"error":"too many open streams: at most 2 per person"}` {
		t.Errorf("a third stream: %d %s", resp.StatusCode, body)
	}
	e.logged("user=owner", "exchange=stream", "outcome=too_many_streams", "status=429")
	// Another person has their own places.
	e.open(e.access("guest"), 0).drain()

	// A closed stream frees its place.
	first.body.Close()
	for range 200 {
		req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.web.URL+protocol.PathStream+"?after=0", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+e.access("owner"))
		resp, err := e.web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no place was freed")
}
