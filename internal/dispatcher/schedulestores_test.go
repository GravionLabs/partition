package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// testedStore is a store that a test of the shared behavior runs against, with
// what changes it beside its methods.
type testedStore struct {
	scheduleStores
	limits  limitReads
	clock   *fakeClock
	pause   func(repo, kind string)
	unpause func(repo string)
	set     func(scope store.SettingScope, name string, value json.RawMessage)
	// startTask starts a task by a cause; endTask ends the one that runs.
	startTask func(cause string)
	endTask   func(outcome protocol.Outcome, usd float64)
	// put stores the state of an item; lease is that of a session of the role
	// flow.KindObserve.
	put   func(item store.Item)
	lease func() int64
}

// onBothStores runs a test against the fake, always, and against the store,
// which needs Postgres: what the tests of the reactions rest on is true of both.
func onBothStores(t *testing.T, test func(t *testing.T, s testedStore)) {
	t.Helper()
	t.Run("memory", func(t *testing.T) {
		t.Parallel()
		m := newMemoryStore(t)
		test(t, testedStore{
			scheduleStores: m, limits: m.limits(), clock: m.clock, pause: m.pause, unpause: m.unpause, set: m.set,
			startTask: func(cause string) {
				if _, _, err := m.startTask(t.Context(), TaskRequest{Kind: flow.KindObserve, Repo: repo, Cause: cause}); err != nil {
					t.Fatal(err)
				}
			},
			endTask: func(outcome protocol.Outcome, usd float64) {
				step := flow.StepDone
				if outcome != protocol.OutcomeSucceeded {
					step = flow.StepFailed
				}
				m.end(step, usd)
			},
			put: func(item store.Item) { m.items[item.Ref] = item },
			lease: func() int64 {
				m.leases[1] = flow.KindObserve
				return 1
			},
		})
	})
	t.Run("postgres", func(t *testing.T) {
		t.Parallel()
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		e.token("owner", "mac2", otherRepo)
		test(t, testedStore{
			scheduleStores: e.store, limits: limitReadsOf(e.store), clock: e.clock, unpause: e.unpause,
			pause: func(repo, kind string) {
				if kind == "" {
					e.pause(repo)
				} else if _, _, err := e.store.PauseNewItems(e.ctx, repo, "update", "alice"); err != nil {
					t.Fatal(err)
				}
			},
			set: func(scope store.SettingScope, name string, value json.RawMessage) {
				var err error
				if value == nil {
					err = e.store.RemoveSetting(e.ctx, scope, name, "owner", nil)
				} else {
					_, err = e.store.SetSetting(e.ctx, scope, name, value, "owner", nil)
				}
				if err != nil {
					t.Fatal(err)
				}
			},
			startTask: func(cause string) {
				if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
					Kind: flow.KindObserve, Repo: repo, Cause: cause, Now: e.clock.Now, AllowCost: true, byRhythm: true,
				}); err != nil {
					t.Fatal(err)
				}
				e.react()
			},
			endTask: func(outcome protocol.Outcome, usd float64) {
				if err := e.store.Complete(e.ctx, e.worker, e.take().LeaseRef, store.Completion{
					Outcome: outcome, Summary: "it ended", Result: json.RawMessage(nothingSeen), Usage: &protocol.Usage{CostUSD: &usd},
				}); err != nil {
					t.Fatal(err)
				}
				e.react()
			},
			put: func(item store.Item) {
				if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error { return e.store.PutItem(ctx, tx, item) }); err != nil {
					t.Fatal(err)
				}
			},
			lease: func() int64 {
				if _, err := e.observe(true, e.clock.Now()); err != nil {
					t.Fatal(err)
				}
				e.react()
				return e.take().LeaseRef.LeaseID
			},
		})
	})
}

// add appends an event that must be new.
func (s testedStore) add(t *testing.T, source, key, typ string, item *store.ItemRef, payload string) int64 {
	t.Helper()
	position, duplicate, err := s.AppendEvent(t.Context(), store.NewEvent{Source: source, Key: key, Type: typ, Item: item, Payload: json.RawMessage(payload)})
	if err != nil || duplicate {
		t.Fatalf("append %s: %t, %v", key, duplicate, err)
	}
	return position
}

// must gives the value of a call without an error.
func must[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func keysOf(all []store.Event) string {
	var keys []string
	for _, ev := range all {
		keys = append(keys, ev.Key)
	}
	return strings.Join(keys, " ")
}

func TestStoresKeepAnEventOnceByItsKey(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		first := s.add(t, "a", "k", "typ", nil, `{"n":1}`)
		s.clock.Advance(time.Minute)
		if next := s.add(t, "b", "k", "typ", nil, `{"n":2}`); next <= first {
			t.Errorf("position %d after %d", next, first)
		}
		again, duplicate, err := s.AppendEvent(t.Context(), store.NewEvent{Source: "a", Key: "k", Type: "other", Payload: json.RawMessage(`{"n":3}`)})
		if err != nil || !duplicate || again != first {
			t.Errorf("the key again: %d, %t, %v; want %d", again, duplicate, err, first)
		}
		got := must(s.RepoEventsSince(t.Context(), "a", "typ", time.Time{}))(t)
		if len(got) != 1 || !got[0].Time.Equal(start) || got[0].Position != first || got[0].Item != nil || !strings.Contains(string(got[0].Payload), "1") {
			t.Errorf("events %+v", got)
		}
		if _, _, err := s.AppendEvent(t.Context(), store.NewEvent{Source: "a", Type: "typ"}); err == nil {
			t.Error("an event without a key was taken")
		}
	})
}

func TestStoresGiveEventsInOrderFromATimeOn(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const src = store.SourceDispatcher
		issue, other, task := ref(1), ref(2), store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
		elsewhere := store.ItemRef{Repo: otherRepo, Number: 1}
		s.add(t, src, "early", "typ", nil, `{}`)
		first := s.add(t, src, "early-1", "typ", &issue, `{}`)
		s.clock.Advance(time.Hour)
		s.add(t, src, "z", "typ", nil, `{}`)
		s.add(t, src, "a", "typ", nil, `{}`)
		s.add(t, src, "another type", "typ2", nil, `{}`)
		s.add(t, "github", "another source", "typ", nil, `{}`)
		s.add(t, src, "z-1", "typ", &issue, `{}`)
		s.add(t, src, "a-2", "typ", &other, `{}`)
		s.add(t, src, "task", "typ", &task, `{}`)
		s.add(t, src, "elsewhere", "typ", &elsewhere, `{}`)
		s.add(t, "github", "github-1", "typ2", &issue, `{}`)
		since := start.Add(time.Hour)
		for name, c := range map[string]struct {
			got  []store.Event
			want string
		}{
			"of no item":              {must(s.RepoEventsSince(t.Context(), src, "typ", since))(t), "z a"},
			"of no item, ever":        {must(s.RepoEventsSince(t.Context(), src, "typ", time.Time{}))(t), "early z a"},
			"of no item, later":       {must(s.RepoEventsSince(t.Context(), src, "typ", since.Add(time.Second)))(t), ""},
			"of issues, in any case":  {must(s.IssueEventsSince(t.Context(), strings.ToUpper(repo), "typ", since))(t), "z-1 a-2"},
			"of an issue":             {must(s.EventsAfter(t.Context(), issue, 0))(t), "early-1 z-1 github-1"},
			"of an issue, after one":  {must(s.EventsAfter(t.Context(), issue, first))(t), "z-1 github-1"},
			"of an issue without any": {must(s.EventsAfter(t.Context(), ref(9), 0))(t), ""},
		} {
			if got := keysOf(c.got); got != c.want {
				t.Errorf("%s: %q, want %q", name, got, c.want)
			}
		}
	})
}

func TestStoresGiveTheEventsOfTasksAndOneByItsKey(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const src = store.SourceDispatcher
		task, issue := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}, ref(1)
		elsewhere := store.ItemRef{Repo: otherRepo, Number: 1, Kind: store.KindTask}
		s.add(t, src, "early", "typ", &task, `{}`)
		s.clock.Advance(time.Hour)
		s.add(t, src, "z", "typ", &task, `{}`)
		s.add(t, src, "a", "typ", &task, `{}`)
		s.add(t, src, "another type", "typ2", &task, `{}`)
		s.add(t, "github", "another source", "typ", &task, `{}`)
		s.add(t, src, "issue", "typ", &issue, `{}`)
		s.add(t, src, "elsewhere", "typ", &elsewhere, `{}`)
		since := start.Add(time.Hour)
		for want, from := range map[string]time.Time{"early z a": start, "z a": since, "": since.Add(time.Second)} {
			if got := keysOf(must(s.TaskEventsSince(t.Context(), strings.ToUpper(repo), "typ", from))(t)); got != want {
				t.Errorf("since %s: %q, want %q", from, got, want)
			}
		}
		if ev := must(s.EventByKey(t.Context(), src, "z"))(t); ev == nil || ev.Type != "typ" || ev.Item == nil || *ev.Item != task || !ev.Time.Equal(since) {
			t.Errorf("by its key: %+v", ev)
		}
		for source, key := range map[string]string{"github": "z", src: "none"} {
			if ev := must(s.EventByKey(t.Context(), source, key))(t); ev != nil {
				t.Errorf("%s of %s: %+v", key, source, ev)
			}
		}
	})
}

func TestStoresGiveTheStateOfAnItem(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		task := store.ItemRef{Repo: repo, Number: 900, Kind: store.KindTask}
		s.put(store.Item{Ref: task, FlowName: flow.KindProjectReview, FlowVersion: 1, Step: flow.StepDone, State: json.RawMessage(`{"checked": true}`)})
		got := must(s.GetItem(t.Context(), task))(t)
		if got.Ref != task || got.FlowName != flow.KindProjectReview || got.Step != flow.StepDone || string(got.State) != `{"checked": true}` {
			t.Errorf("item %+v", got)
		}
		for _, none := range []store.ItemRef{ref(900), {Repo: repo, Number: 901, Kind: store.KindTask}} {
			if _, err := s.GetItem(t.Context(), none); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s: %v", none, err)
			}
		}
	})
}

func TestStoresTellWhatEvidenceIsOf(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const src = store.SourceDispatcher
		item, bare := ref(900), ref(901)
		s.put(store.Item{Ref: item, FlowName: flow.KindAcceptance, FlowVersion: 1, Step: flow.StepDone})
		lease := s.lease()
		before := s.add(t, src, "before", "typ", &item, `{}`)
		s.add(t, src, "result", store.EventJobResult, &item, fmt.Sprintf(`{"lease":%d}`, lease))
		s.clock.Advance(time.Hour)
		after := s.add(t, src, "after", "typ", &item, `{"n":1}`)
		ofBare := s.add(t, src, "bare", "typ", &bare, `{}`)
		ofNone := s.add(t, "github", "none", "typ", nil, `{}`)
		var got []string
		for _, e := range must(s.EvidenceAt(t.Context(), []int64{ofNone, after, before, ofBare, ofNone + 1000}))(t) {
			got = append(got, fmt.Sprintf("%s %s %s %v %s|%s %s", e.Source, e.Key, e.Type, e.Item, e.Flow, e.Role, e.Time.Sub(start)))
		}
		want := []string{
			fmt.Sprintf("dispatcher before typ %v acceptance| 0s", item), fmt.Sprintf("dispatcher after typ %v acceptance|observe 1h0m0s", item),
			fmt.Sprintf("dispatcher bare typ %v | 1h0m0s", bare), "github none typ <nil> | 1h0m0s",
		}
		if !slices.Equal(got, want) {
			t.Errorf("evidence\n%q, want\n%q", got, want)
		}
		if none := must(s.EvidenceAt(t.Context(), nil))(t); len(none) != 0 {
			t.Errorf("of no position %+v", none)
		}
	})
}

func TestStoresNameTheRepositoriesWithOpenProposals(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		n := 0
		add := func(typ, repo, rest string) {
			t.Helper()
			n++
			s.add(t, store.SourceDispatcher, fmt.Sprint("p", n), typ, nil, `{"repo":"`+repo+`"`+rest+`}`)
		}
		open := func(want ...string) {
			t.Helper()
			got := must(s.OpenProposalRepos(t.Context(), events.ProposalWritten, events.ProposalState))(t)
			// Which spelling of a name is given follows the collation of the database.
			if !slices.EqualFunc(got, want, strings.EqualFold) {
				t.Errorf("open in %q, want %q", got, want)
			}
		}
		open()
		add(events.ProposalWritten, repo, `,"issue":1`)
		add(events.ProposalWritten, strings.ToUpper(repo), `,"issue":2`)
		add(events.ProposalWritten, "acme/a", `,"issue":1`)
		add(EventProposalSkipped, "acme/skipped", `,"issue":1`)
		open("acme/a", repo)
		add(events.ProposalState, "ACME/a", `,"issue":1,"open":false`)
		add(events.ProposalState, repo, `,"issue":2,"open":false`)
		open(repo)
		add(events.ProposalState, repo, `,"issue":1,"open":false`)
		add(events.ProposalState, "acme/a", `,"issue":1,"open":true`)
		open("acme/a")
	})
}

func TestStoresFindTheSessionsOfAPeriod(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const src = store.SourceDispatcher
		issue, task := ref(1), store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
		elsewhere := store.ItemRef{Repo: otherRepo, Number: 1}
		ended := func(since time.Time, findings bool) bool {
			t.Helper()
			return must(s.IssueSessionEnded(t.Context(), strings.ToUpper(repo), since, findings))(t)
		}
		s.add(t, src, "1", store.EventJobResult, &task, `{"result":{"conflict_files":["t"],"verdict":"approve","findings":[{}]}}`)
		s.add(t, src, "2", store.EventJobResult, &elsewhere, `{"result":{"conflict_files":["e"],"verdict":"approve","findings":[{}]}}`)
		if ended(start, false) {
			t.Error("a session of a task or of another repository counts")
		}
		s.add(t, src, "3", store.EventJobLeaseLost, &issue, `{}`)
		if !ended(start, false) || ended(start, true) {
			t.Error("a lost lease is an ended session without a finding")
		}
		s.add(t, src, "4", store.EventJobResult, &issue, `{"result":{"verdict":"approve","findings":[]}}`)
		s.add(t, src, "5", store.EventJobResult, &issue, `{"result":{"findings":[{}]}}`)
		if ended(start, true) {
			t.Error("a review without a finding, or a finding of no review, counts")
		}
		s.clock.Advance(time.Hour)
		s.add(t, src, "6", store.EventJobResult, &issue, `{"result":{"verdict":"request_changes","findings":[{}],"conflict_files":[]}}`)
		if now := start.Add(time.Hour); !ended(now, true) || ended(now.Add(time.Second), false) {
			t.Error("a period does not begin with its first moment")
		}
		var got []string
		for _, c := range must(s.ConflictResults(t.Context(), strings.ToUpper(repo), start))(t) {
			got = append(got, fmt.Sprint(c.Item, protocol.ConflictFilesOf(c.Result), c.Time.Sub(start)))
		}
		if want := []string{task.String() + " [t] 0s", issue.String() + " [] 1h0m0s"}; !slices.Equal(got, want) {
			t.Errorf("conflicts %q, want %q", got, want)
		}
		if late := must(s.ConflictResults(t.Context(), repo, start.Add(time.Minute)))(t); len(late) != 1 {
			t.Errorf("%d conflicts from a time on", len(late))
		}
	})
}

func TestStoresGiveThePausesThatHold(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		holds := func(want ...string) {
			t.Helper()
			var got []string
			for _, p := range must(s.Pauses(t.Context()))(t) {
				got = append(got, fmt.Sprintf("%s|%s|%s", p.Repo, p.Kind, p.Since.Sub(start)))
			}
			if !slices.Equal(got, want) {
				t.Errorf("pauses %q, want %q", got, want)
			}
		}
		holds()
		s.pause(repo, "")
		s.clock.Advance(time.Hour)
		s.pause(otherRepo, store.PauseNewItems)
		s.pause("", "")
		holds("||1h0m0s", otherRepo+"|"+store.PauseNewItems+"|1h0m0s", repo+"||0s")
		s.unpause("")
		s.pause(otherRepo, "")
		holds(otherRepo+"||1h0m0s", repo+"||0s")
		s.unpause(repo)
		s.unpause(otherRepo)
		holds()
	})
}

func TestStoresTellTheTasksAndWhatTheyCost(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		limit := func(zone string) {
			t.Helper()
			s.set(store.SettingScope{}, store.SettingCostLimit, must(store.CostLimitValue(4, zone))(t))
		}
		spent := func(want float64) {
			t.Helper()
			if d := must(s.CostDay(t.Context()))(t); d == nil || d.LimitUSD != 4 || d.SpentUSD != want || d.Reached() != (want >= 4) {
				t.Errorf("the day %+v, want $%v spent of $4", d, want)
			}
		}
		if d := must(s.CostDay(t.Context()))(t); d != nil {
			t.Errorf("without a limit: %+v", d)
		}
		// 23:00 on 2 January in UTC, 3 January in Berlin.
		s.startTask("first")
		s.clock.Advance(13 * time.Hour)
		s.endTask(protocol.OutcomeSucceeded, 1.5)
		limit("")
		spent(1.5)
		s.clock.Advance(2 * time.Hour)
		spent(0)
		s.startTask("second")
		s.endTask(protocol.OutcomeFailed, 2.5)
		spent(2.5)
		limit("Europe/Berlin")
		spent(4)

		var tasks []string
		for _, f := range must(s.FlowTasks(t.Context(), flow.KindObserve, flow.EventTaskRequested, flow.EventStepChanged))(t) {
			tasks = append(tasks, fmt.Sprintf("%s %s %s %s %s %s", f.Ref.Repo, f.Ref.Kind, f.Step, f.Cause, f.Started.Sub(start), f.Changed.Sub(start)))
		}
		want := []string{repo + " task done first 0s 13h0m0s", repo + " task failed second 15h0m0s 15h0m0s"}
		if !slices.Equal(tasks, want) {
			t.Errorf("tasks %q, want %q", tasks, want)
		}
		if of := must(s.FlowTasks(t.Context(), flow.KindLearn, flow.EventTaskRequested, flow.EventStepChanged))(t); len(of) != 0 {
			t.Errorf("tasks of another kind %+v", of)
		}

		runs := func(kind, repo string, since time.Time) (out []string) {
			t.Helper()
			for _, r := range must(s.limits.taskRuns(t.Context(), kind, repo, since))(t) {
				out = append(out, fmt.Sprint(r.Step, " ", r.Cause, " ", r.Started.Sub(start), " ", r.CostUSD, " ", r.RecentUSD))
			}
			return out
		}
		if got, want := runs(flow.KindObserve, strings.ToUpper(repo), start.Add(15*time.Hour)),
			[]string{"failed second 15h0m0s 2.5 2.5", "done first 0s 1.5 0"}; !slices.Equal(got, want) {
			t.Errorf("runs %q, want %q", got, want)
		}
		if got := append(runs(flow.KindLearn, repo, start), runs(flow.KindObserve, otherRepo, start)...); len(got) != 0 {
			t.Errorf("runs of another kind or repository %q", got)
		}
	})
}

func TestStoresCountTheOpenProposals(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		n := 0
		add := func(typ, payload string) {
			t.Helper()
			n++
			s.add(t, store.SourceDispatcher, fmt.Sprint("p", n), typ, nil, payload)
		}
		add(events.ProposalWritten, `{"repo":"`+repo+`","issue":1,"entry":"task-1/1/1"}`)
		add(events.ProposalWritten, `{"repo":"`+strings.ToUpper(repo)+`","issue":2,"entry":"task-1/1/2"}`)
		add(events.ProposalWritten, `{"repo":"`+repo+`","issue":3,"entry":"task-1/1/3"}`)
		add(events.ProposalState, `{"repo":"`+repo+`","issue":3,"open":false}`)
		add(events.ProposalWritten, `{"repo":"`+repo+`","issue":4,"entry":"task-1/1/4"}`)
		add(events.ProposalState, `{"repo":"`+repo+`","issue":4,"open":false}`)
		add(events.ProposalState, `{"repo":"`+repo+`","issue":4,"open":true}`)
		add(events.ProposalWritten, `{"repo":"`+repo+`","issue":5,"entry":"review-1/1/1"}`)
		add(events.ProposalWritten, `{"repo":"`+repo+`","issue":6,"entry":"breakdown-1/1/1"}`)
		add(events.ProposalWritten, `{"repo":"`+otherRepo+`","issue":7,"entry":"task-1/1/5"}`)
		for name, want := range map[string]int{repo: 3, otherRepo: 1, "acme/none": 0} {
			if got := must(s.limits.openProposals(t.Context(), name))(t); got != want {
				t.Errorf("%d open proposals of %s, want %d", got, name, want)
			}
		}
	})
}

func TestStoresTellTheHistoryOfASetting(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const name = "a_setting"
		scope := store.SettingScope{Repo: repo}
		s.set(scope, name, json.RawMessage(`1`))
		s.set(store.SettingScope{Repo: otherRepo}, name, json.RawMessage(`5`))
		s.set(store.SettingScope{}, name, json.RawMessage(`6`))
		s.clock.Advance(time.Hour)
		s.set(scope, name, json.RawMessage(`1`))
		s.set(scope, name, json.RawMessage(`2`))
		s.set(scope, name, nil)
		s.set(scope, name, json.RawMessage(`3`))
		var got []string
		for _, v := range must(s.RepoSettingHistory(t.Context(), strings.ToUpper(repo), name))(t) {
			got = append(got, fmt.Sprint(string(v.Value), " ", v.At.Sub(start)))
		}
		if want := []string{"1 0s", "2 1h0m0s", "null 1h0m0s", "3 1h0m0s"}; !slices.Equal(got, want) {
			t.Errorf("history %q, want %q", got, want)
		}
		now := map[string]string{}
		for _, set := range must(s.Settings(t.Context()))(t) {
			now[set.Scope.Repo+"/"+set.Name] = string(set.Value)
		}
		if want := map[string]string{repo + "/" + name: "3", otherRepo + "/" + name: "5", "/" + name: "6"}; !reflect.DeepEqual(now, want) {
			t.Errorf("settings %v, want %v", now, want)
		}
	})
}

func TestStoresNameARepositoryAsItWasGranted(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		for asked, want := range map[string]string{strings.ToUpper(repo): repo, repo: repo, "Acme/None": "Acme/None"} {
			if got, err := s.CanonicalRepo(context.Background(), asked); err != nil || got != want {
				t.Errorf("%s is %q, %v; want %q", asked, got, err, want)
			}
		}
	})
}
