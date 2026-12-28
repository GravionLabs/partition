package github

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// repoID is the repository of the payloads as a listed delivery names it.
const repoID = 77

// hook is the delivery log of the app: the newest delivery first, in pages.
type hook struct {
	fake *fake

	mu       sync.Mutex
	entries  []m
	payloads map[int64]json.RawMessage
	perPage  int
	// fail answers a path instead of the log, nil for none.
	fail func(uri string) (status int, header map[string]string)
}

func newHook(f *fake) *hook {
	h := &hook{fake: f, payloads: map[int64]json.RawMessage{}, perPage: 100}
	f.override = h.serve
	return h
}

// add lists a delivery with the payload of a file of testdata or of a value.
func (h *hook) add(t *testing.T, id int64, event string, repository int64, payload any) {
	t.Helper()
	var body []byte
	var err error
	if name, ok := payload.(string); ok {
		body, err = os.ReadFile("testdata/" + name)
	} else {
		body, err = json.Marshal(payload)
	}
	var d delivery
	if err == nil {
		err = json.Unmarshal(body, &d)
	}
	if err != nil {
		t.Fatal(err)
	}
	at := h.fake.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.payloads[id] = body
	h.entries = append([]m{{"id": id, "delivered_at": at, "event": event, "action": d.Action, "repository_id": repository}}, h.entries...)
}

// serve runs with the lock of the fake.
func (h *hook) serve(w http.ResponseWriter, r *http.Request) bool {
	uri := r.URL.RequestURI()
	if !strings.HasPrefix(uri, deliveriesRoute) {
		return false
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghs_") {
		h.fake.t.Errorf("%s was read with an installation token", uri)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail != nil {
		if status, header := h.fail(uri); status != 0 {
			for k, v := range header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(status)
			return true
		}
	}
	if id, ok := strings.CutPrefix(uri, deliveriesRoute+"/"); ok {
		var n int64
		_, _ = fmt.Sscan(id, &n)
		payload, ok := h.payloads[n]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		fmt.Fprintf(w, `{"id":%d,"request":{"headers":{},"payload":%s}}`, n, payload)
		return true
	}
	from := 0
	_, _ = fmt.Sscan(r.URL.Query().Get("cursor"), &from)
	to := min(from+h.perPage, len(h.entries))
	body, err := json.Marshal(append([]m{}, h.entries[from:to]...))
	if err != nil {
		h.fake.t.Error(err)
	}
	if to < len(h.entries) {
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=100&cursor=%d>; rel="next"`, h.fake.server.URL, deliveriesRoute, to))
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	_, _ = w.Write(body)
	return true
}

// deliveriesSource is a source with a delivery log and one open pull request
// that ended its checks.
func deliveriesSource(t *testing.T) (*fake, *hook, *Source, *memory) {
	t.Helper()
	f := newFake(t)
	f.ready(body7)
	f.pulls(pullJSON(9, "open", sha1))
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	f.set("/commits/"+sha1+"/check-suites?per_page=100", m{"check_suites": []m{
		{"status": "completed", "conclusion": "success", "latest_check_runs_count": 2},
	}})
	s, log := newSource(t, f)
	s.UseDeliveries(time.Hour)
	return f, newHook(f), s, log
}

func readDeliveries(t *testing.T, s *Source) {
	t.Helper()
	if err := s.readDeliveries(context.Background()); err != nil {
		t.Fatal(err)
	}
}

var opened9 = "pull_request.opened " + repo + "#9/head/" + sha1

func TestTheDeliveryLogGivesTheEventsOfTheWebhook(t *testing.T) {
	payloads := [][2]string{
		{"issues", "issues_labeled.json"},
		{"pull_request", "pull_request_opened.json"},
		{"check_suite", "check_suite_completed.json"},
	}
	_, _, posted, want := deliveriesSource(t)
	_, h, s, log := deliveriesSource(t)
	for i, p := range payloads {
		if code := deliver(t, posted, p[0], p[1], secret); code != http.StatusOK {
			t.Fatalf("%s: %d", p[0], code)
		}
		h.add(t, int64(100+i), p[0], repoID, p[1])
	}
	readDeliveries(t, s)
	if len(want.keys()) != 3 {
		t.Fatalf("the webhook gave %v", want.keys())
	}
	equal(t, log.keys(), want.keys()...)

	// Nothing new costs one conditional read; a repeat adds no event.
	s.client.TakeCounts()
	readDeliveries(t, s)
	h.add(t, 110, "pull_request", repoID, "pull_request_opened.json")
	readDeliveries(t, s)
	equal(t, log.keys(), want.keys()...)
	counts := map[string]CallCount{}
	for _, n := range s.client.TakeCounts() {
		counts[n.Route+" "+n.Token] = n
	}
	list := counts["GET /app/hook/deliveries app:deliveries"]
	if list.Calls != 2 || list.NotModified != 1 {
		t.Errorf("the reads of the log: %+v of %v", list, counts)
	}
}

func TestADeliveryOfNoUseIsLeftOutWithoutItsPayload(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.add(t, 1, "issues", repoID, m{"action": "assigned", "repository": m{"full_name": repo}})
	h.add(t, 2, "milestone", repoID, m{"action": "created", "repository": m{"full_name": repo}})
	readDeliveries(t, s)
	if n := f.count("GET " + deliveriesRoute + "/"); n != 0 {
		t.Errorf("%d payloads read for events of no use", n)
	}
	// The log names a repository by id: the first payload says which it is.
	other := m{"action": "closed", "repository": m{"full_name": "o/elsewhere"}, "issue": m{"number": 7}}
	h.add(t, 3, "issues", 99, other)
	h.add(t, 4, "issues", 99, other)
	readDeliveries(t, s)
	h.add(t, 5, "issues", 99, other)
	readDeliveries(t, s)
	if n := f.count("GET " + deliveriesRoute + "/"); n != 1 {
		t.Errorf("%d payloads read of another repository, want 1", n)
	}
	equal(t, log.keys())
}

func TestTheLogIsReadBackToTheLastDeliveryOverItsPages(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.perPage = 2
	// Older than the start: the first round of the reader has it.
	h.add(t, 1, "issues", repoID, "issues_labeled.json")
	f.advance(time.Hour)
	s.UseDeliveries(time.Hour)
	unused := m{"action": "assigned", "repository": m{"full_name": repo}}
	h.add(t, 2, "pull_request", repoID, "pull_request_opened.json")
	for id := int64(3); id <= 6; id++ {
		h.add(t, id, "issues", repoID, unused)
	}
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)

	h.add(t, 7, "check_suite", repoID, "check_suite_completed.json")
	for id := int64(8); id <= 11; id++ {
		h.add(t, id, "issues", repoID, unused)
	}
	readDeliveries(t, s)
	equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/success")
	if n := f.count("GET " + deliveriesRoute + "/"); n != 2 {
		t.Errorf("%d payloads read, want 2", n)
	}
}

func TestAGapLongerThanAReadIsLeftToTheReader(t *testing.T) {
	_, h, s, log := deliveriesSource(t)
	h.perPage = 1
	h.add(t, 1, "issues", repoID, "issues_labeled.json")
	for id := int64(2); id <= deliveriesPages+1; id++ {
		h.add(t, id, "issues", repoID, m{"action": "assigned"})
	}
	readDeliveries(t, s)
	equal(t, log.keys())
	h.add(t, 50, "pull_request", repoID, "pull_request_opened.json")
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)
	if err := s.reconcileItems(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	equal(t, log.keys(), opened9, accepted(hash7))
}

func TestAFailedReadLosesNoDelivery(t *testing.T) {
	for name, path := range map[string]string{"the log": deliveriesRoute + "?", "a payload": deliveriesRoute + "/1"} {
		t.Run(name, func(t *testing.T) {
			_, h, s, log := deliveriesSource(t)
			h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
			h.add(t, 2, "check_suite", repoID, "check_suite_completed.json")
			h.fail = func(uri string) (int, map[string]string) {
				if strings.HasPrefix(uri, path) {
					return http.StatusBadGateway, nil
				}
				return 0, nil
			}
			if err := s.readDeliveries(context.Background()); err == nil {
				t.Fatal("no error")
			}
			h.fail = nil
			readDeliveries(t, s)
			if keys := log.keys(); len(keys) != 2 || !slices.Contains(keys, opened9) {
				t.Errorf("events %v", keys)
			}
		})
	}
}

func TestADeliveryThatKeepsFailingHoldsUpNoOther(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.add(t, 1, "issues", repoID, "issues_labeled.json")
	h.add(t, 2, "pull_request", repoID, "pull_request_opened.json")
	h.fail = func(uri string) (int, map[string]string) {
		if uri == deliveriesRoute+"/1" {
			return http.StatusBadGateway, nil
		}
		return 0, nil
	}
	if err := s.readDeliveries(context.Background()); err == nil {
		t.Fatal("no error")
	}
	equal(t, log.keys(), opened9)
	f.advance(deliveryGivenUp - time.Second)
	if err := s.readDeliveries(context.Background()); err == nil {
		t.Fatal("given up too early")
	}
	f.advance(time.Second)
	readDeliveries(t, s)
	h.fail = nil
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)
}

// The reader saw the second head, and only then the delivery of the first one
// is handled, as after a start.
func TestAnOldDeliveryDoesNotSetAHeadBack(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	f.pulls(pullJSON(9, "open", sha2))
	f.set("/pulls/9", pullJSON(9, "open", sha2))
	f.set("/commits/"+sha2+"/check-suites?per_page=100", m{"check_suites": []m{}})
	if err := s.reconcilePulls(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	want := "pull_request.opened " + repo + "#9/head/" + sha2
	equal(t, log.keys(), want)
	h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
	readDeliveries(t, s)
	equal(t, log.keys(), want)
}

// The delivery of the pull request fails or is too old: the checks still belong
// to its item, as their event is written once.
func TestChecksBeforeTheirPullRequestBelongToItsItem(t *testing.T) {
	for _, name := range []string{"the pull request fails", "the pull request is too old"} {
		t.Run(name, func(t *testing.T) {
			f, h, s, log := deliveriesSource(t)
			h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
			if name == "the pull request is too old" {
				f.advance(time.Hour)
				s.UseDeliveries(time.Hour)
			}
			h.add(t, 2, "check_suite", repoID, "check_suite_completed.json")
			h.fail = func(uri string) (int, map[string]string) {
				if uri == deliveriesRoute+"/1" {
					return http.StatusBadGateway, nil
				}
				return 0, nil
			}
			_ = s.readDeliveries(context.Background())
			equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/success")
			for _, ev := range log.events {
				if ev.Item == nil || ev.Item.Number != 7 {
					t.Errorf("%s belongs to %v", ev.Key, ev.Item)
				}
			}
		})
	}
}

func TestAStartReadsTheLogFromShortlyBefore(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.add(t, 1, "issues", repoID, "issues_labeled.json")
	f.advance(2 * time.Minute)
	h.add(t, 2, "pull_request", repoID, "pull_request_opened.json")
	f.advance(time.Minute)
	s.UseDeliveries(time.Hour)
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)
}

// The repository of the delivery is limited, not the log.
func TestARateLimitOfARepositoryDoesNotStopTheLog(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
	serveLog := h.serve
	limited := true
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if limited && strings.HasSuffix(r.URL.Path, "/pulls/9") {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			return true
		}
		return serveLog(w, r)
	}
	err := s.readDeliveries(context.Background())
	if wait := s.wait(err, time.Second); wait != time.Second {
		t.Errorf("the log waits %s after %v", wait, err)
	}
	equal(t, log.keys())
	limited = false
	f.advance(61 * time.Second)
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)
}

func TestADeliveryGoneFromTheLogIsLeftToTheReader(t *testing.T) {
	_, h, s, log := deliveriesSource(t)
	h.add(t, 1, "issues", repoID, "issues_labeled.json")
	h.add(t, 2, "pull_request", repoID, "pull_request_opened.json")
	delete(h.payloads, 1)
	readDeliveries(t, s)
	equal(t, log.keys(), opened9)
}

func TestARateLimitOfTheLogDoesNotHoldBackTheReader(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
	h.fail = func(string) (int, map[string]string) {
		return http.StatusTooManyRequests, map[string]string{"Retry-After": "60"}
	}
	err := s.readDeliveries(context.Background())
	if wait := s.wait(err, time.Second); err == nil || wait != time.Minute {
		t.Fatalf("waits %s after %v", wait, err)
	}
	h.fail = nil
	if err := s.readDeliveries(context.Background()); err == nil || f.count("GET "+deliveriesRoute) != 1 {
		t.Errorf("read before the reset: %v", err)
	}
	if err := s.reconcileItems(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	equal(t, log.keys(), accepted(hash7))
	f.advance(61 * time.Second)
	readDeliveries(t, s)
	equal(t, log.keys(), accepted(hash7), opened9)
}

func TestAnEmptyLogIsSaidOnce(t *testing.T) {
	_, _, s, _ := deliveriesSource(t)
	var out bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&out, nil))
	readDeliveries(t, s)
	readDeliveries(t, s)
	if n := strings.Count(out.String(), "is the webhook of the app active"); n != 1 {
		t.Errorf("said %d times:\n%s", n, out.String())
	}
}

// The reader finds the issue, which is in no delivery, and the log the pull
// request, which is opened after the only round of the reader.
func TestTheReaderRunsBesideTheDeliveryLog(t *testing.T) {
	f, h, s, log := deliveriesSource(t)
	f.pulls()
	s.UseDeliveries(5 * time.Millisecond)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx, time.Hour) }()
	defer func() { stop(); <-done }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s in %v", what, log.keys())
			}
		}
	}
	waitFor("issue", func() bool { return slices.Contains(log.keys(), accepted(hash7)) })
	waitFor("end of the round", func() bool { return !s.LastRead().IsZero() })
	h.add(t, 1, "pull_request", repoID, "pull_request_opened.json")
	waitFor("pull request", func() bool { return slices.Contains(log.keys(), opened9) })
}
