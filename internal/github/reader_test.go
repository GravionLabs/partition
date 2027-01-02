package github

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestRunReadsAtOnceGoesOnAfterAFailureAndLogsItsCounts(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	failed := false
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if failed || r.URL.Path != "/repos/"+repo+"/issues" {
			return false
		}
		failed = true
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	out := &syncBuffer{}
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, 10*time.Millisecond)
	}()
	for deadline := time.Now().Add(10 * time.Second); len(log.keys()) == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	equal(t, log.keys(), accepted(hash7))
	for _, want := range []string{
		"reconcile failed",
		`msg="github calls" route="GET /repos/{repo}/issues" token=installation:gravionlabs/sandbox`,
		`msg="github events" via=reader new=1`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "ghs_") {
		t.Errorf("a token is logged:\n%s", out.String())
	}
}

func TestEveryCallHasATimeout(t *testing.T) {
	c, err := NewClient(ClientOptions{AppID: "1", Key: testKey()})
	if err != nil {
		t.Fatal(err)
	}
	if c.http.Timeout <= 0 {
		t.Error("the default client has no timeout")
	}
}

func TestTheCallsAreRecordedInTheEventLogAndAtTheEnd(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	out := &syncBuffer{}
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.record.every = 20 * time.Millisecond
	records := func() []events.Calls {
		log.mu.Lock()
		defer log.mu.Unlock()
		var all []events.Calls
		for _, ev := range log.events {
			if ev.Type != store.EventGitHubCalls {
				continue
			}
			if ev.Source != store.SourceDispatcher || ev.Item != nil {
				t.Errorf("record %+v", ev)
			}
			if p := string(ev.Payload); strings.Contains(p, "ghs_") || strings.Contains(out.String(), "ghs_") {
				t.Errorf("a token is recorded or logged: %s", p)
			}
			var c events.Calls
			if err := json.Unmarshal(ev.Payload, &c); err != nil {
				t.Fatal(err)
			}
			all = append(all, c)
		}
		return all
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, 5*time.Millisecond)
	}()
	for deadline := time.Now().Add(10 * time.Second); len(records()) < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	before := len(records())
	cancel()
	<-done
	all := records()
	if before < 2 || len(all) <= before {
		t.Fatalf("%d records before the end, %d after", before, len(all))
	}
	calls, unchanged := 0, 0
	for i, r := range all {
		if i > 0 && r.Since.Before(all[i-1].Since) {
			t.Errorf("record %d begins before the one before it", i)
		}
		for _, c := range r.Calls {
			if strings.Contains(c.Route, "/issues") {
				calls += c.Calls
				unchanged += c.NotModified
			}
		}
	}
	if calls < 2 || unchanged == 0 || unchanged >= calls {
		t.Errorf("%d calls of the issues, %d unchanged", calls, unchanged)
	}
}

func TestCallsThatCannotBeRecordedGoIntoTheNextRecord(t *testing.T) {
	f := newFake(t)
	log := &memory{fail: true}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.client.count(request{method: http.MethodGet, route: "/x", tokenName: "app"}, false)
	s.LogCounts()
	s.recordCalls(context.Background())
	log.fail = false
	s.client.count(request{method: http.MethodGet, route: "/x", tokenName: "app"}, true)
	s.LogCounts()
	s.recordCalls(context.Background())
	var c events.Calls
	if len(log.events) != 1 {
		t.Fatalf("%d records", len(log.events))
	}
	if err := json.Unmarshal(log.events[0].Payload, &c); err != nil {
		t.Fatal(err)
	}
	if want := []events.Call{{Route: "GET /x", Token: "app", Calls: 2, NotModified: 1}}; !slices.Equal(c.Calls, want) {
		t.Errorf("calls %+v", c.Calls)
	}
}
