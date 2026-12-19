package github

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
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
	s, err := NewSource(newClient(t, f), log, []string{repo}, slog.New(slog.NewTextHandler(out, nil)))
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
