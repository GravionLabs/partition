package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// What the merges and the merge trains need of memoryStore, and the tests that
// hold it to the store.

func (m *memoryStore) Trains(context.Context) ([]store.TrainRow, error) {
	return slices.Clone(m.trains), nil
}

func (m *memoryStore) SaveTrain(ctx context.Context, train store.TrainRow, news []store.NewEvent) error {
	log := slices.Clone(m.log)
	for _, ev := range news {
		if _, _, err := m.AppendEvent(ctx, ev); err != nil {
			m.log = log
			return err
		}
	}
	m.trains = slices.DeleteFunc(m.trains, func(t store.TrainRow) bool { return t.Repo == train.Repo && t.Base == train.Base })
	m.trains = append(m.trains, train)
	slices.SortFunc(m.trains, func(a, b store.TrainRow) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Base, b.Base))
	})
	return nil
}

func (m *memoryStore) MergeAskers(_ context.Context, step, asked, noted string) ([]store.MergeAsker, error) {
	var out []store.MergeAsker
	for ref, item := range m.items {
		all := m.where(func(ev store.Event) bool {
			return ev.Source == store.SourceDispatcher && (ev.Type == asked || ev.Type == noted) && ev.Item != nil && *ev.Item == ref
		})
		if ref.Kind == store.KindIssue && item.Step == step && len(all) > 0 {
			out = append(out, store.MergeAsker{Item: ref, Since: all[len(all)-1].Position})
		}
	}
	slices.SortFunc(out, func(a, b store.MergeAsker) int {
		return cmp.Or(cmp.Compare(a.Item.Repo, b.Item.Repo), cmp.Compare(a.Item.Number, b.Item.Number))
	})
	return out, nil
}

func (m *memoryStore) MergesSince(_ context.Context, repo string, position int64, hostSource, hostType, ownType string) ([]store.MergedPull, error) {
	first, base := map[int]int64{}, map[int]string{}
	var order []int
	for _, ev := range m.log {
		host := ev.Source == hostSource && ev.Type == hostType && strings.HasPrefix(ev.Key, repo+"#")
		own := ev.Source == store.SourceDispatcher && ev.Type == ownType && ev.Item != nil && ev.Item.Repo == repo
		if !host && !own {
			continue
		}
		var p mergeNote
		m.read(ev, &p)
		if _, ok := first[p.Pull]; !ok {
			first[p.Pull] = ev.Position
			order = append(order, p.Pull)
		}
		base[p.Pull] = max(base[p.Pull], p.BaseRef)
	}
	var out []store.MergedPull
	for _, pull := range slices.Backward(order) {
		if first[pull] > position {
			out = append(out, store.MergedPull{Pull: pull, BaseRef: base[pull]})
		}
	}
	return out, nil
}

func (m *memoryStore) ConflictedItems(_ context.Context, repo, conflict string, work store.InWork) ([]store.ConflictedItem, error) {
	var out []store.ConflictedItem
	for ref, item := range m.items {
		if ref.Repo != repo || ref.Kind != store.KindIssue || slices.Contains(work.Ended, item.Step) || item.FlowVersion < work.Oldest[item.FlowName] {
			continue
		}
		c, accepted := store.ConflictedItem{Item: ref}, false
		for _, ev := range m.where(func(ev store.Event) bool { return ev.Item != nil && *ev.Item == ref }) {
			switch {
			case ev.Type == work.Accepted || ev.Type == work.Withdrawn:
				c, accepted = store.ConflictedItem{Item: ref}, ev.Type == work.Accepted
			case ev.Type == conflict && ev.Source == store.SourceDispatcher:
				var p mergeNote
				m.read(ev, &p)
				c.First, c.Last, c.Pull = cmp.Or(c.First, ev.Position), ev.Time, p.Pull
			}
		}
		if accepted && c.First > 0 {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b store.ConflictedItem) int { return cmp.Compare(a.First, b.First) })
	return out, nil
}

func (s testedStore) putIssue(number int, step string) store.ItemRef {
	s.put(store.Item{Ref: ref(number), FlowName: "default", FlowVersion: latestDefault, Step: step})
	return ref(number)
}

func TestStoresKeepATrainTogetherWithItsEvents(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		save := func(repo, base string, size int, keys ...string) error {
			var news []store.NewEvent
			for _, key := range keys {
				news = append(news, store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: "typ", Payload: json.RawMessage(`{}`)})
			}
			return s.SaveTrain(t.Context(), store.TrainRow{Repo: repo, Base: base, Data: json.RawMessage(fmt.Sprintf(`{"size":%d}`, size))}, news)
		}
		holds := func(want, wantKeys string) {
			t.Helper()
			var got []string
			for _, row := range must(s.Trains(t.Context()))(t) {
				var d struct {
					Size int `json:"size"`
				}
				if err := json.Unmarshal(row.Data, &d); err != nil {
					t.Fatal(err)
				}
				got = append(got, fmt.Sprintf("%s %s %d", row.Repo, row.Base, d.Size))
			}
			if strings.Join(got, ", ") != want {
				t.Errorf("trains %q, want %q", got, want)
			}
			if keys := keysOf(must(s.RepoEventsSince(t.Context(), store.SourceDispatcher, "typ", time.Time{}))(t)); keys != wantKeys {
				t.Errorf("events %q, want %q", keys, wantKeys)
			}
		}
		holds("", "")
		if err := errors.Join(save("o/r", "next", 1), save("o/r", "main", 1, "a", "b"), save("a/r", "main", 1)); err != nil {
			t.Fatal(err)
		}
		holds("a/r main 1, o/r main 1, o/r next 1", "a b")
		// The same event again is stored once; the train is replaced.
		if err := save("o/r", "main", 2, "b", "c"); err != nil {
			t.Fatal(err)
		}
		holds("a/r main 1, o/r main 2, o/r next 1", "a b c")
		// An event that cannot be stored leaves the train and the others out.
		if err := save("o/r", "main", 3, "d", ""); err == nil {
			t.Error("an event without a key was taken")
		}
		holds("a/r main 1, o/r main 2, o/r next 1", "a b c")
	})
}

func TestStoresNameTheIssuesThatAskedForAMerge(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		const src = store.SourceDispatcher
		waiting, noted, other, never := s.putIssue(8, flow.StepMerge), s.putIssue(7, flow.StepMerge), s.putIssue(9, flow.StepFix), s.putIssue(10, flow.StepMerge)
		s.add(t, src, "1", EventMergeRequested, &waiting, `{}`)
		asked := s.add(t, src, "2", EventMergeRequested, &waiting, `{}`)
		s.add(t, src, "3", EventMergeRequested, &noted, `{}`)
		moved := s.add(t, src, "4", flow.EventBaseMoved, &noted, `{}`)
		s.add(t, src, "5", EventMergeRequested, &other, `{}`)
		s.add(t, "github", "6", EventMergeRequested, &never, `{}`)
		got := must(s.MergeAskers(t.Context(), flow.StepMerge, EventMergeRequested, flow.EventBaseMoved))(t)
		if want := []store.MergeAsker{{Item: noted, Since: moved}, {Item: waiting, Since: asked}}; !slices.Equal(got, want) {
			t.Errorf("askers %+v, want %+v", got, want)
		}
	})
}

func TestStoresNameTheMergesSinceAPosition(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		issue, elsewhere := ref(7), store.ItemRef{Repo: otherRepo, Number: 7}
		merged := func(position int64) string {
			t.Helper()
			var got []string
			for _, m := range must(s.MergesSince(t.Context(), repo, position, events.SourceGitHub, events.PullMerged, flow.EventMergeDone))(t) {
				got = append(got, fmt.Sprintf("%d %s", m.Pull, m.BaseRef))
			}
			return strings.Join(got, ", ")
		}
		first := s.add(t, events.SourceGitHub, events.MergedKey(repo, 12), events.PullMerged, nil, `{"pull":12,"base_ref":"main"}`)
		s.add(t, store.SourceDispatcher, "own", flow.EventMergeDone, &issue, `{"pull":13}`)
		s.add(t, events.SourceGitHub, events.MergedKey(otherRepo, 14), events.PullMerged, nil, `{"pull":14,"base_ref":"main"}`)
		s.add(t, store.SourceDispatcher, "other", flow.EventMergeDone, &elsewhere, `{"pull":15}`)
		s.add(t, events.SourceGitHub, events.MergedKey(repo, 16), events.PullMerged, nil, `{"pull":16,"base_ref":"other"}`)
		if got := merged(0); got != "16 other, 13 , 12 main" {
			t.Errorf("merges %q", got)
		}
		// The second event of a merge, by the other source, is no new merge, but
		// it may name the base.
		last := s.add(t, events.SourceGitHub, events.MergedKey(repo, 13), events.PullMerged, nil, `{"pull":13,"base_ref":"main"}`)
		if got := merged(first); got != "16 other, 13 main" {
			t.Errorf("merges after the first %q", got)
		}
		if got := merged(last - 1); got != "" {
			t.Errorf("merges after all %q", got)
		}
	})
}

func TestStoresNameTheItemsWithAConflict(t *testing.T) {
	t.Parallel()
	onBothStores(t, func(t *testing.T, s testedStore) {
		github, own := events.SourceGitHub, store.SourceDispatcher
		n := 0
		add := func(source, typ string, item store.ItemRef, pull int) {
			t.Helper()
			n++
			s.add(t, source, fmt.Sprint("e", n), typ, &item, fmt.Sprintf(`{"pull":%d}`, pull))
		}
		var items []store.ItemRef
		for _, number := range []int{1, 2, 3, 4, 5, 6} {
			items = append(items, s.putIssue(number, flow.StepFix))
			add(github, events.ItemAccepted, ref(number), 0)
		}
		s.putIssue(3, flow.StepHandover)
		s.put(store.Item{Ref: ref(6), FlowName: "default", FlowVersion: 1, Step: flow.StepFix})
		conflict := func(number, pull int) { t.Helper(); add(own, flow.EventConflictSession, ref(number), pull) }
		conflict(2, 12)
		conflict(1, 11)
		conflict(3, 13)
		conflict(4, 14)
		conflict(6, 16)
		add(github, flow.EventConflictSession, ref(5), 15)
		s.clock.Advance(time.Hour)
		conflict(2, 22)
		// Accepted anew: the conflicts before do not count.
		add(github, events.ItemWithdrawn, ref(4), 0)
		work := InWork()
		work.Oldest = flow.Builtin().Oldest()
		named := func() string {
			t.Helper()
			var got []string
			for _, c := range must(s.ConflictedItems(t.Context(), repo, flow.EventConflictSession, work))(t) {
				got = append(got, fmt.Sprintf("%d:%d %s", c.Item.Number, c.Pull, c.Last.Sub(start)))
			}
			return strings.Join(got, ", ")
		}
		if got := named(); got != "2:22 1h0m0s, 1:11 0s" {
			t.Errorf("items %q of %v", got, items)
		}
		add(github, events.ItemAccepted, ref(4), 0)
		add(github, events.ItemAccepted, ref(2), 0)
		if got := named(); got != "1:11 0s" {
			t.Errorf("items after they were accepted anew %q", got)
		}
	})
}
