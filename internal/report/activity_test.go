package report

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// ev is an event at a minute; item 0 is none.
func ev(m int, typ string, item int, payload string) store.Event {
	out := store.Event{Position: int64(m), Type: typ, Time: minute(m), Payload: []byte(payload)}
	if item != 0 {
		out.Item = &store.ItemRef{Repo: repo, Number: item}
	}
	return out
}

func stepTo(m, item int, to string) store.Event {
	return ev(m, flow.EventStepChanged, item, fmt.Sprintf(`{"to":%q}`, to))
}

// spanText is a span with its times in minutes, to is "..." while it lasts.
func spanText(s Span) string {
	at := func(t time.Time) int { return int(t.Sub(day).Minutes()) }
	to := "..."
	if s.To != nil {
		to = fmt.Sprint(at(*s.To))
	}
	out := fmt.Sprintf("%s %s#%d %d-%s", s.Kind, s.Repo, s.Number, at(s.From), to)
	if s.Title != "" {
		out += " " + s.Title
	}
	return out
}

func TestTheSpansOfAPeriodAreBuiltFromTheEvents(t *testing.T) {
	t.Parallel()
	red, green := `{"repo":"a/b"}`, `{"repo":"a/b"}`
	release := func(m int, to string) store.Event {
		out := stepTo(m, 3, to)
		out.Item.Kind = store.KindRelease
		return out
	}
	idleFrom := fmt.Sprintf(`{"since":%q}`, minute(5).Format(time.RFC3339))
	handover := protocol.SpanHandover + " " + repo + "#7 "
	for name, c := range map[string]struct {
		events []store.Event
		want   []string
	}{
		"several reds without a green are one span": {
			[]store.Event{ev(10, events.BaseRed, 0, red), ev(20, events.BaseRed, 0, red), ev(30, events.BaseGreen, 0, green)},
			[]string{"base_red a/b#0 10-30"},
		},
		"a green without a red is none": {[]store.Event{ev(10, events.BaseGreen, 0, green)}, nil},
		"a red that lasts": {
			[]store.Event{ev(10, events.BaseRed, 0, red)}, []string{"base_red a/b#0 10-..."},
		},
		"the bases of two repositories are apart": {
			[]store.Event{ev(10, events.BaseRed, 0, red), ev(20, events.BaseGreen, 0, `{"repo":"a/c"}`)},
			[]string{"base_red a/b#0 10-..."},
		},
		"a span that began before the period keeps its start": {
			[]store.Event{ev(1, events.BaseRed, 0, red), ev(70, events.BaseGreen, 0, green)},
			[]string{"base_red a/b#0 1-70"},
		},
		"one that ended before the period, or began after it, is not there": {
			[]store.Event{
				ev(1, events.BaseRed, 0, red), ev(8, events.BaseGreen, 0, green), ev(200, events.BaseRed, 0, red),
			},
			nil,
		},
		"a handover ends when the item leaves the step": {
			[]store.Event{
				ev(9, events.ItemAccepted, 7, `{"title":"T"}`), stepTo(10, 7, flow.StepHandover),
				stepTo(30, 7, flow.StepImplement),
			},
			[]string{handover + "10-30 T"},
		},
		"and when its issue is closed": {
			[]store.Event{stepTo(10, 7, flow.StepHandover), ev(30, events.ItemClosed, 7, `{}`), stepTo(40, 7, flow.StepClosed)},
			[]string{handover + "10-30"},
		},
		"and when the acceptance is withdrawn, until it is accepted again": {
			[]store.Event{
				stepTo(10, 7, flow.StepHandover), ev(30, events.ItemWithdrawn, 7, `{}`),
				ev(50, events.ItemAccepted, 7, `{"title":"New"}`),
			},
			[]string{handover + "10-30", handover + "50-... New"},
		},
		"a handover of a closed issue waits for nobody": {
			[]store.Event{ev(9, events.ItemClosed, 7, `{}`), stepTo(10, 7, flow.StepHandover)},
			nil,
		},
		"a release waits in the steps that need a person": {
			[]store.Event{
				release(10, flow.StepBuilding), release(20, flow.StepApproval), release(25, flow.StepAsking),
				release(30, flow.StepMerging), release(40, flow.StepFixing),
			},
			[]string{"release_waiting " + repo + "#3 20-30", "release_waiting " + repo + "#3 40-..."},
		},
		"an idle time begins with its quiet time, not with its event": {
			[]store.Event{ev(20, store.EventIdleStarted, 0, idleFrom), ev(45, store.EventIdleEnded, 0, `{}`)},
			[]string{"idle #0 5-45"},
		},
		"an idle time that lasts": {
			[]store.Event{ev(20, store.EventIdleStarted, 0, idleFrom)}, []string{"idle #0 5-..."},
		},
		"an end without a start is none": {[]store.Event{ev(20, store.EventIdleEnded, 0, `{}`)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The events of item are of the repository "a/b".
			for i := range c.events {
				if c.events[i].Item != nil {
					c.events[i].Item.Repo = repo
				}
			}
			spans, err := buildSpans(c.events, span{minute(9), minute(100)})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range spans {
				got = append(got, spanText(s))
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
