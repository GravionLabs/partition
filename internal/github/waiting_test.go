package github

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// blocks is an issue that says how many open issues it blocks.
func blocks(number int, state string, blocking int) m {
	i := issueJSON(number, state, body7, "ready")
	i["issue_dependencies_summary"] = m{"blocked_by": 1, "blocking": blocking}
	return i
}

func blocking(number int) string {
	return fmt.Sprintf("/issues/%d/dependencies/blocking?per_page=100", number)
}

func acceptedWaiting(t *testing.T, log *memory) int {
	t.Helper()
	if len(log.events) != 1 || log.events[0].Type != events.ItemAccepted {
		t.Fatalf("events %q, want the acceptance", log.keys())
	}
	var item events.Item
	if err := json.Unmarshal(log.events[0].Payload, &item); err != nil {
		t.Fatal(err)
	}
	return item.Waiting
}

func TestTheAcceptanceCountsWhatWaitsForTheItem(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.set("/issues/7", blocks(7, "open", 3))
	elsewhere := blocks(30, "open", 4)
	elsewhere["repository_url"] = "https://api.github.com/repos/GravionLabs/other"
	// 7 blocks 8 and 9, both block 10, and 10 blocks 7 again: a cycle.
	f.set(blocking(7), []m{blocks(8, "open", 1), blocks(9, "open", 1), blocks(20, "closed", 4), elsewhere})
	f.set(blocking(8), []m{blocks(10, "open", 2)})
	f.set(blocking(9), []m{blocks(10, "open", 2)})
	f.set(blocking(10), []m{blocks(7, "open", 3), blocks(11, "open", 0)})
	s, log := newSource(t, f)
	reconcile(t, s)
	if got := acceptedWaiting(t, log); got != 4 {
		t.Errorf("%d wait, want 8, 9, 10 and 11", got)
	}
	reads := func() int {
		n := 0
		for _, c := range f.calls {
			if strings.Contains(c, "/dependencies/blocking") {
				n++
			}
		}
		return n
	}
	if n := reads(); n != 4 {
		t.Errorf("%d reads, want one for each of 7, 8, 9 and 10", n)
	}
	reconcile(t, s)
	if n := reads(); n != 4 {
		t.Errorf("%d reads after another reconcile, want no more for a standing acceptance", n)
	}
}

func TestAnItemThatBlocksNothingCostsNoRead(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.set("/issues/7", blocks(7, "open", 0))
	s, log := newSource(t, f)
	reconcile(t, s)
	if got := acceptedWaiting(t, log); got != 0 || strings.Contains(string(log.events[0].Payload), "waiting") {
		t.Errorf("payload %s", log.events[0].Payload)
	}
	if n := f.count("GET /repos/" + repo + blocking(7)); n != 0 {
		t.Errorf("%d reads", n)
	}
}

func TestTheReadsOfOneCountAreBounded(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.set("/issues/7", blocks(7, "open", 1))
	f.set(blocking(7), []m{blocks(100, "open", 1)})
	for n := 100; n < 150; n++ {
		f.set(blocking(n), []m{blocks(n+1, "open", 1)})
	}
	s, log := newSource(t, f)
	reconcile(t, s)
	if got := acceptedWaiting(t, log); got != maxWaitingReads {
		t.Errorf("%d wait, want the %d seen", got, maxWaitingReads)
	}
}

func TestAFailedCountDoesNotHoldTheItemBackButARateLimitDoes(t *testing.T) {
	for status, accepts := range map[int]bool{http.StatusBadGateway: true, http.StatusTooManyRequests: false} {
		f := newFake(t)
		f.ready(body7)
		f.pulls()
		f.set("/issues/7", blocks(7, "open", 2))
		f.set(blocking(7), []m{blocks(8, "open", 1), blocks(9, "open", 0)})
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/issues/8/dependencies/blocking") {
				return false
			}
			w.WriteHeader(status)
			return true
		}
		s, log := newSource(t, f)
		err := s.Reconcile(t.Context())
		if !accepts {
			if err == nil || len(log.events) != 0 {
				t.Errorf("HTTP %d: %v, events %q; want the limit and no acceptance", status, err, log.keys())
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := acceptedWaiting(t, log); got != 2 {
			t.Errorf("HTTP %d: %d wait, want the 2 seen", status, got)
		}
	}
}
