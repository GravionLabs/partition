package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

type fakeSender struct {
	mu   sync.Mutex
	down bool
	sent []notify.Message
}

func (f *fakeSender) Send(_ context.Context, m notify.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return errors.New("the receiver is down")
	}
	f.sent = append(f.sent, m)
	return nil
}

// take returns what was sent since the last call, as "reason number" or
// "reason ×count".
func (f *fakeSender) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, m := range f.sent {
		if m.Reason == notify.ReasonMany {
			out = append(out, fmt.Sprintf("%s ×%d", m.Reason, m.Count))
			continue
		}
		out = append(out, fmt.Sprintf("%s %d", m.Reason, m.Number))
	}
	f.sent = nil
	return out
}

type notifyEnv struct {
	*env
	sender   *fakeSender
	notifier *Notifier
}

func newNotifyEnv(t *testing.T) *notifyEnv {
	t.Helper()
	e := &notifyEnv{env: newEnv(t, Options{}), sender: &fakeSender{}}
	e.restart()
	e.once()
	return e
}

// restart replaces the notifier, as a restart of the dispatcher does.
func (e *notifyEnv) restart() {
	e.t.Helper()
	n, err := NewNotifier(NotifierOptions{Store: e.store, Sender: e.sender, Now: e.clock.Now,
		Logger: e.server.log})
	if err != nil {
		e.t.Fatal(err)
	}
	e.notifier = n
}

func (e *notifyEnv) once() {
	e.t.Helper()
	if err := e.notifier.Once(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

// expect runs the notifier once and compares what it sent.
func (e *notifyEnv) expect(want ...string) {
	e.t.Helper()
	e.once()
	if got := e.sender.take(); !slices.Equal(got, want) {
		e.t.Fatalf("sent %q, want %q", got, want)
	}
}

func (e *notifyEnv) handover(number int) {
	e.t.Helper()
	payload, err := json.Marshal(map[string]any{"action": map[string]any{
		"kind": "handover", "reason": "a finding: the text of a session"}})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("handover-%d-%d", number, e.clock.Now().UnixNano()),
		Type: events.TrackerWrite, Item: &store.ItemRef{Repo: repo, Number: number}, Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestAHandoverIsToldOnce(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.handover(7)
	e.once()
	if len(e.sender.sent) != 1 || e.sender.sent[0] != notify.Item(notify.ReasonHandover, repo, 7) {
		t.Fatalf("sent %+v", e.sender.sent)
	}
	if strings.Contains(fmt.Sprint(e.sender.sent[0]), "finding") {
		t.Errorf("the message carries the text of the handover: %+v", e.sender.sent[0])
	}
	e.sender.take()
	e.expect()
	e.restart()
	e.expect()
	// A second handover of the item is a case of its own.
	e.clock.Advance(time.Minute)
	e.handover(7)
	e.expect("handover 7")
}

func TestOldHandoversAreNotTold(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	n := &notifyEnv{env: e, sender: &fakeSender{}}
	n.handover(1) // before the first look
	n.restart()
	n.expect()
	n.handover(2) // while nobody looked
	e.clock.Advance(2 * time.Hour)
	n.restart()
	n.expect()
}

func TestMoreThanTenMessagesBecomeOne(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	for i := range 25 {
		e.handover(i + 1)
	}
	e.expect("many ×25")
	e.restart()
	e.expect()

	// Ten one by one, the next in a summary, further ones wait for the window.
	e.clock.Advance(11 * time.Minute)
	var want []string
	for i := range 10 {
		e.handover(100 + i)
		want = append(want, fmt.Sprintf("handover %d", 100+i))
		e.clock.Advance(time.Second)
	}
	e.expect(want...)
	e.handover(200)
	e.expect("many ×1")
	e.handover(201)
	e.handover(202)
	e.restart()
	e.expect()
	e.clock.Advance(11 * time.Minute)
	e.expect("handover 201", "handover 202")
}

func TestAMessageIsTriedForAnHour(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.sender.down = true
	e.handover(3)
	for range 11 {
		e.expect()
		e.clock.Advance(5 * time.Minute)
	}
	if lines := e.log.lines("dropped"); len(lines) != 0 {
		t.Fatalf("dropped too early: %v", lines)
	}
	e.clock.Advance(5 * time.Minute)
	e.expect()
	if lines := e.log.lines("message dropped", "#3", "handover"); len(lines) != 1 {
		t.Fatalf("log:\n%s", e.log.String())
	}
	e.sender.down = false
	e.clock.Advance(time.Hour)
	e.expect()
}

func TestAFailedMessageIsSentLater(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.sender.down = true
	e.handover(4)
	e.expect()
	e.sender.down = false
	e.expect() // not before the wait is over
	e.clock.Advance(time.Minute)
	e.expect("handover 4")
}

type stuckSender struct{ entered chan struct{} }

func (s stuckSender) Send(ctx context.Context, _ notify.Message) error {
	s.entered <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func TestAStuckReceiverHoldsNoConnectionAndStops(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	sender := stuckSender{entered: make(chan struct{})}
	n, err := NewNotifier(NotifierOptions{Store: e.store, Sender: sender, Now: e.clock.Now, Every: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	e.handover(5)
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		n.Run(ctx)
	}()
	<-sender.entered
	if held := e.pool.Stat().AcquiredConns(); held != 0 {
		t.Errorf("%d connections held during a delivery", held)
	}
	// The log and the items stay free for the reaction loop.
	e.handover(6)
	cancel()
	<-done
}

func TestASilentWorkerAndItsReturn(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	busy := e.worker("owner", "busy", 1, repo)
	e.worker("bob", "idle", 1) // no lease and no job of its user
	e.enqueue(8)
	if e.pull(busy, 1) == nil {
		t.Fatal("no job")
	}
	e.clock.Advance(9 * time.Minute)
	e.expect()
	// The lease has expired by now and its job is gone; the flow asks for the
	// session again, and that job waits.
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.enqueue(8)
	e.clock.Advance(2 * time.Minute)
	e.expect("worker_silent 8")
	e.clock.Advance(time.Hour)
	e.expect()
	e.restart()
	e.expect()
	if e.pull(busy, 0) != nil {
		t.Fatal("a job without a free slot")
	}
	e.expect("worker_back 8")
	e.expect()
}

func TestASilentWorkerWithALiveLease(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	busy := e.worker("owner", "busy", 1, repo)
	e.enqueue(9)
	e.pull(busy, 1)
	e.clock.Advance(11 * time.Minute)
	e.expect("worker_silent 9")
}

func TestNoWorkerIsSilentRightAfterAStart(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.worker("owner", "w", 1, repo)
	e.enqueue(10)
	e.clock.Advance(time.Hour)
	e.restart() // the dispatcher was not there to see the worker
	e.expect()
	e.clock.Advance(10 * time.Minute)
	e.expect("worker_silent 10")
}

func TestASilentWorkerOfAnotherHarnessHasNoJobWaiting(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	token := e.token("owner", "other", repo)
	var resp protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, protocol.RegisterRequest{
		Header: header, Name: "other", Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "codex", Accounts: []string{"personal"}}}, Slots: 1,
	}, &resp); status != http.StatusOK || !resp.Accepted {
		t.Fatalf("register: %d %+v", status, resp)
	}
	e.enqueue(11) // a claude job
	e.clock.Advance(11 * time.Minute)
	e.expect()
}
