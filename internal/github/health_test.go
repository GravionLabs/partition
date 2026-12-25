package github

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestOnlyAReadWithoutAnErrorIsNoted(t *testing.T) {
	f := newFake(t)
	s, _ := newSource(t, f)
	f.ready("Do it.", "agent:auto")
	f.pulls()
	if at := s.LastRead(); !at.IsZero() {
		t.Fatalf("noted before the first read: %s", at)
	}

	if err := s.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := s.LastRead()
	if !first.Equal(s.client.now()) {
		t.Fatalf("noted at %s, want %s", first, s.client.now())
	}

	// One repository that cannot be read makes the read fail.
	f.advance(10)
	f.mu.Lock()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.Contains(r.URL.Path, "/pulls") {
			return false
		}
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	f.mu.Unlock()
	if err := s.Reconcile(context.Background()); err == nil {
		t.Fatal("the read succeeded")
	}
	if got := s.LastRead(); !got.Equal(first) {
		t.Errorf("a failed read is noted: %s", got)
	}

	// A read at once leaves out repositories and does not count.
	f.mu.Lock()
	f.override = nil
	f.mu.Unlock()
	if err := s.reconcileWoken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.LastRead(); !got.Equal(first) {
		t.Errorf("a read at once is noted: %s", got)
	}
}
