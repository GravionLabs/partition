package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/store"
)

// shipper sends to a viewer of the test, which keeps the lines.
func shipper(t *testing.T) (*logs.Shipper, *logstest.Viewer) {
	t.Helper()
	viewer := logstest.New(t)
	s, err := logs.New(logs.Options{
		URL: viewer.URL(), Key: logstest.Key, Fingerprint: viewer.Fingerprint(),
		Service: "dispatcher", Terminal: slog.DiscardHandler,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, viewer
}

// add appends an event and returns its position.
func (e *env) add(source, key, typ string, item int, payload string) int64 {
	e.t.Helper()
	ev := store.NewEvent{Source: source, Key: key, Type: typ, Payload: json.RawMessage(payload)}
	if item > 0 {
		ev.Item = &store.ItemRef{Repo: repo, Number: item}
	}
	position, duplicate, err := e.store.AppendEvent(e.ctx, ev)
	if err != nil || duplicate {
		e.t.Fatalf("append %s: %v %v", key, duplicate, err)
	}
	return position
}

// send sends all that is waiting.
func (e *env) send(viewer Viewer) {
	e.t.Helper()
	for {
		more, err := e.server.sendToViewer(e.ctx, viewer)
		if err != nil {
			e.t.Fatal(err)
		}
		if !more {
			return
		}
	}
}

// takenLines keeps the lines it is given.
type takenLines struct{ lines []logs.Line }

func (r *takenLines) Deliver(_ context.Context, lines []logs.Line) error {
	r.lines = append(r.lines, lines...)
	return nil
}

func (r *takenLines) keys() string {
	var out []string
	for _, l := range r.lines {
		out = append(out, l.Fields["key"].(string))
	}
	r.lines = nil
	return strings.Join(out, " ")
}

func TestEveryEventIsSentToTheViewerWithItsNamedFields(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	sender, viewer := shipper(t)
	d, gh := store.SourceDispatcher, events.SourceGitHub
	token := "ghp_0123456789abcdefghij"
	added := []struct {
		source, key, typ string
		item             int
		payload          string
	}{
		{d, "step", "item.step_changed", 7, `{"from":"review","to":"fix","at":"2030-01-02T10:00:00Z"}`},
		{d, "write/1", events.TrackerWrite, 7, `{"id":"write/1","action":{"kind":"handover","reason":"the budget is used ` + token + `","secret":"no"}}`},
		{d, "result/3", store.EventJobResult, 7, `{"job":2,"lease":3,"outcome":"succeeded","summary":"reviewed",` +
			`"result":{"verdict":"changes","commit":"` + headA + `","findings":[{"text":"add a test","path":"a.go","line":4,"other":"no"}],"evidence":[]},` +
			`"usage":{"duration_ms":723000,"turns":9,"cost_usd":0.4211}}`},
		{d, "new", "item.brand_new", 7, `{"reason":"unnamed-payload"}`},
		{gh, "red", events.BaseRed, 0, `{"repo":"acme/shop","branch":"main","commit":"` + headA + `","failed_checks":[{"name":"ci"}],"merges":[]}`},
		{gh, "conflict", events.ReleaseConflicting, 0, `{"repo":"acme/shop","pull":3,"branch":"release/next","head":"` + headA + `",` +
			`"base_branch":"main","base":"` + headA + `","other":"unnamed-field"}`},
		{store.WorkerSource("owner", "mac"), "3/a", "run.finished", 7,
			`{"v":1,"seq":2,"type":"run.finished","outcome":"failed","text":"unnamed-text","partition":{"job":"job-2","lease":"lease-3"}}`},
		{store.WorkerSource("owner", "mac"), "3/b", "claude.tool", 7, `{"type":"claude.tool","outcome":"unnamed-outcome"}`},
	}
	positions := map[string]int64{}
	for _, a := range added {
		positions[a.key] = e.add(a.source, a.key, a.typ, a.item, a.payload)
	}
	e.send(sender)

	for _, a := range added {
		var found []map[string]any
		for _, message := range []string{
			"step changed: review → fix", "handover: the budget is used [redacted]",
			"session succeeded: review says changes, findings: 1, 12m3s, $0.42", "item brand new",
			"base red: main of acme/shop",
			"release conflicting: release/next into main of acme/shop", "run finished", "claude tool",
		} {
			for _, line := range viewer.Lines(message) {
				if line["key"] == a.key {
					found = append(found, line)
				}
			}
		}
		if len(found) != 1 {
			t.Errorf("%s: %d lines in %s", a.key, len(found), viewer.Raw())
			continue
		}
		line := found[0]
		if line["position"] != float64(positions[a.key]) || line["source"] != a.source || line["type"] != a.typ ||
			line["service"] != "dispatcher" || line["@t"] != start.Format(time.RFC3339Nano) {
			t.Errorf("%s: %v", a.key, line)
		}
		if a.item > 0 && (line["item"] != repo+"#7" || line["repo"] != repo) {
			t.Errorf("%s names no item: %v", a.key, line)
		}
	}
	result := viewer.Lines("session succeeded: review says changes, findings: 1, 12m3s, $0.42")
	if len(result) == 1 {
		got, _ := json.Marshal(result[0]["data"])
		want := `{"job":2,"lease":3,"outcome":"succeeded","result":{"commit":"` + headA + `",` +
			`"findings":[{"line":4,"path":"a.go","text":"add a test"}],"verdict":"changes"},` +
			`"summary":"reviewed","usage":{"cost_usd":0.4211,"duration_ms":723000,"turns":9}}`
		if string(got) != want {
			t.Errorf("data %s, want %s", got, want)
		}
		if result[0]["job"] != "job-2" || result[0]["lease"] != "lease-3" {
			t.Errorf("result names %v %v", result[0]["job"], result[0]["lease"])
		}
	}
	if run := viewer.Lines("run finished"); len(run) != 1 || run[0]["worker"] != "mac" || run[0]["job"] != "job-2" || run[0]["lease"] != "lease-3" {
		t.Errorf("session line %v", run)
	}
	for _, unknown := range []string{"item brand new", "claude tool"} {
		for _, line := range viewer.Lines(unknown) {
			if _, ok := line["data"]; ok {
				t.Errorf("an unknown type carries data: %v", line)
			}
		}
	}
	for _, unwanted := range []string{"unnamed-", `"secret"`, `"other"`, `"evidence"`, token} {
		if strings.Contains(viewer.Raw(), unwanted) {
			t.Errorf("the viewer holds %s", unwanted)
		}
	}
}

func TestSendingGoesOnAfterARestartWithAtMost24Hours(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	var got takenLines
	e.add("dispatcher", "a", "item.resumed", 1, `{}`)
	e.send(&got)
	if keys := got.keys(); keys != "a" {
		t.Fatalf("sent %q", keys)
	}
	e.add("dispatcher", "old", "item.resumed", 1, `{}`)
	e.clock.Advance(2 * time.Hour)
	e.add("dispatcher", "b", "item.resumed", 1, `{}`)
	e.clock.Advance(23 * time.Hour)
	e.add("dispatcher", "c", "item.resumed", 1, `{}`)

	restarted, err := New(Options{Store: e.store, Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e.server = restarted
	e.send(&got)
	if keys := got.keys(); keys != "b c" {
		t.Errorf("after the restart %q, want the ones of 24 hours after a", keys)
	}
	e.send(&got)
	if keys := got.keys(); keys != "" {
		t.Errorf("sent again %q", keys)
	}
}

func TestSendingSendsMoreThanOneBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	for i := range viewerBatch + 1 {
		e.add("dispatcher", fmt.Sprint(i), "item.resumed", 1, `{}`)
	}
	var got takenLines
	e.send(&got)
	if len(got.lines) != viewerBatch+1 {
		t.Errorf("sent %d", len(got.lines))
	}
}

// An event with a smaller log position that commits after a later one is sent.
func TestAnEventThatCommitsLateIsSent(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	var got takenLines
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	early, _, err := e.store.AppendEventTx(e.ctx, tx, store.NewEvent{Source: "dispatcher", Key: "early", Type: "item.resumed"})
	if err != nil {
		t.Fatal(err)
	}
	late := e.add("dispatcher", "late", "item.resumed", 1, `{}`)
	if early >= late {
		t.Fatalf("positions %d, %d", early, late)
	}
	e.send(&got)
	if keys := got.keys(); keys != "late" {
		t.Fatalf("sent %q", keys)
	}
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.send(&got)
	if keys := got.keys(); keys != "early" {
		t.Errorf("sent %q, want the one that committed late", keys)
	}
}

// A viewer that fails gets the same events again; none counts as sent.
func TestEventsTheViewerDidNotTakeAreSentAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.add("dispatcher", "a", "item.resumed", 1, `{}`)
	sender, viewer := shipper(t)
	if _, err := e.server.sendToViewer(e.ctx, failingViewer{}); err == nil {
		t.Fatal("no error")
	}
	if position, err := e.store.ViewerPosition(e.ctx); err != nil || position != 0 {
		t.Fatalf("position %d, %v", position, err)
	}
	e.send(sender)
	if len(viewer.Lines("item resumed")) != 1 {
		t.Errorf("lines %s", viewer.Raw())
	}
}

type failingViewer struct{}

func (failingViewer) Deliver(context.Context, []logs.Line) error { return errors.New("down") }

// stuckViewer never answers.
type stuckViewer struct{ asked atomic.Int32 }

func (v *stuckViewer) Deliver(ctx context.Context, _ []logs.Line) error {
	v.asked.Add(1)
	<-ctx.Done()
	return ctx.Err()
}

func TestAViewerThatIsDownHoldsNoTransactionAndDoesNotSlowTheLoop(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.server.viewerEvery = 10 * time.Millisecond
	e.add("dispatcher", "a", "item.resumed", 1, `{}`)
	viewer := &stuckViewer{}
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.server.RunViewer(ctx, viewer)
	}()
	stopped := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("sending did not stop")
		}
	}
	defer stopped()
	for deadline := time.Now().Add(10 * time.Second); viewer.asked.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the viewer was not asked")
		}
	}
	if n := e.pool.Stat().AcquiredConns(); n != 0 {
		t.Errorf("%d connections held while the viewer takes nothing", n)
	}
	if n := e.count(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND state LIKE 'idle in transaction%'`); n != 0 {
		t.Errorf("%d transactions open", n)
	}
	// The loop and the appends go on while the delivery hangs.
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	if job := e.take(); job.Item != ref(7) {
		t.Errorf("job %+v", job)
	}
}

// The links of the web app into the viewer (web/src/app/item/logs.ts) search
// the fields and values of web/src/testing/log-search.json: the lines must
// have them.
func TestTheSearchesOfTheWebAppFindTheLines(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../web/src/testing/log-search.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Item struct {
			Repo   string
			Number int
			Search string
		}
		Session struct {
			Job    int64
			Search string
		}
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	s, viewer := shipper(t)
	line := viewerLine(store.StreamEvent{Event: store.Event{
		Source: store.SourceDispatcher, Key: "k", Type: store.EventJobLeased,
		Item:    &store.ItemRef{Repo: want.Item.Repo, Number: want.Item.Number},
		Payload: json.RawMessage(fmt.Sprintf(`{"job":%d}`, want.Session.Job)),
	}})
	line.Message = "searched"
	if err := s.Deliver(context.Background(), []logs.Line{line}); err != nil {
		t.Fatal(err)
	}
	sent := viewer.Lines("searched")
	if len(sent) != 1 {
		t.Fatalf("lines %v", sent)
	}
	for _, search := range []string{want.Item.Search, want.Session.Search} {
		field, _, _ := strings.Cut(search, " = ")
		if got := fmt.Sprintf("%s = '%v'", field, sent[0][field]); got != search {
			t.Errorf("the web app searches %q, the line has %q", search, got)
		}
	}
}
