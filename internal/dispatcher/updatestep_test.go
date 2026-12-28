package dispatcher

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// updating is an update to 1.1.0 whose workers follow, run 1.0.0 and were seen
// just now, with the ids 1, 2, ...
func updating(now time.Time, workers ...func(*store.UpdateWorker)) store.InstanceUpdate {
	u := store.InstanceUpdate{Version: "1.1.0"}
	for i, change := range workers {
		follows, seen := true, now.Add(-time.Minute)
		w := store.UpdateWorker{ID: int64(i + 1), User: "owner", Name: string(rune('a' + i)), Version: "1.0.0", Follows: &follows, LastSeen: &seen}
		change(&w)
		u.Workers = append(u.Workers, w)
	}
	return u
}

func ready(*store.UpdateWorker) {}

func has(version string) func(*store.UpdateWorker) {
	return func(w *store.UpdateWorker) { w.Version = version }
}

func TestTheNextStepOfAnUpdate(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	off := func(w *store.UpdateWorker) { seen := ago(time.Hour); w.LastSeen = &seen }
	never := func(w *store.UpdateWorker) { w.LastSeen = nil }
	forbids := func(w *store.UpdateWorker) { no := false; w.Follows = &no }
	unknowing := func(w *store.UpdateWorker) { w.Follows = nil }
	disabled := func(w *store.UpdateWorker) { w.UserDisabled = true }
	refused := func(version string, asked bool) func(*store.UpdateWorker) {
		return func(w *store.UpdateWorker) {
			w.Asked, w.Refused = asked, &protocol.RefusedVersion{Version: version, Reason: "it did not come up"}
		}
	}
	ran := func(from time.Duration, to *time.Time) func(*store.UpdateWorker) {
		return func(w *store.UpdateWorker) { w.Sessions = []store.SessionTime{{From: ago(from), To: to}} }
	}
	justNow, longAgo := ago(time.Minute), ago(16*time.Minute)

	for name, tc := range map[string]struct {
		workers []func(*store.UpdateWorker)
		turn    int64
		// since is how long the turn lasts, up how long the dispatcher runs; a
		// day when zero.
		since, up time.Duration
		stopped   string
		own       string
		want      int64
		// stops is a part of the reason, empty when the update goes on.
		stops string
	}{
		"the first worker":                          {workers: []func(*store.UpdateWorker){ready, ready}, want: 1},
		"one at a time":                             {workers: []func(*store.UpdateWorker){ready, ready}, turn: 1, since: time.Minute, want: 1},
		"the next after the report":                 {workers: []func(*store.UpdateWorker){has("1.1.0"), ready}, turn: 1, since: time.Minute, want: 2},
		"nobody is left":                            {workers: []func(*store.UpdateWorker){has("1.1.0"), has("1.1.0")}, turn: 2, since: time.Minute, want: 0},
		"no worker":                                 {want: 0},
		"the dispatcher first":                      {workers: []func(*store.UpdateWorker){ready}, own: "1.0.0", want: 0},
		"a dispatcher that went back asks no more":  {workers: []func(*store.UpdateWorker){ready}, turn: 1, since: time.Hour, own: "1.0.0", want: 1},
		"only who may be asked":                     {workers: []func(*store.UpdateWorker){forbids, unknowing, disabled, has("dev"), has("1.2.0"), ready}, want: 6},
		"one that is off is passed over":            {workers: []func(*store.UpdateWorker){off, never, ready}, want: 3},
		"one that was off gets its turn":            {workers: []func(*store.UpdateWorker){ready, has("1.1.0")}, want: 1},
		"it went back":                              {workers: []func(*store.UpdateWorker){refused("1.1.0", true), ready}, turn: 1, since: time.Minute, want: 1, stops: "did not come up"},
		"it went back after its turn":               {workers: []func(*store.UpdateWorker){refused("1.1.0", true), ready}, turn: 2, since: time.Minute, want: 1, stops: "did not come up"},
		"a refusal from before its turn":            {workers: []func(*store.UpdateWorker){refused("1.1.0", false)}, want: 1},
		"a refusal of another version":              {workers: []func(*store.UpdateWorker){refused("1.0.5", true)}, turn: 1, since: time.Minute, want: 1},
		"a refusal of one that allows it no longer": {workers: []func(*store.UpdateWorker){func(w *store.UpdateWorker) { refused("1.1.0", true)(w); forbids(w) }, ready}, turn: 1, since: time.Minute, want: 2},
		"within the limit":                          {workers: []func(*store.UpdateWorker){ready, ready}, turn: 1, since: 15 * time.Minute, want: 1},
		"no report in time":                         {workers: []func(*store.UpdateWorker){ready, ready}, turn: 1, since: 15*time.Minute + time.Second, want: 1, stops: "did not report partition 1.1.0 within 15 minutes"},
		"switched off in its turn":                  {workers: []func(*store.UpdateWorker){off, ready}, turn: 1, since: 16 * time.Minute, want: 1, stops: "did not report"},
		"the dispatcher was down meanwhile":         {workers: []func(*store.UpdateWorker){ready}, turn: 1, since: time.Hour, up: time.Minute, want: 1},
		"its session still runs":                    {workers: []func(*store.UpdateWorker){ran(3*time.Hour, nil)}, turn: 1, since: 2 * time.Hour, want: 1},
		"its session ended just now":                {workers: []func(*store.UpdateWorker){ran(3*time.Hour, &justNow)}, turn: 1, since: 2 * time.Hour, want: 1},
		"its session ended long ago":                {workers: []func(*store.UpdateWorker){ran(3*time.Hour, &longAgo)}, turn: 1, since: 2 * time.Hour, want: 1, stops: "did not report"},
		"it goes on with new sessions instead":      {workers: []func(*store.UpdateWorker){ran(time.Hour, nil)}, turn: 1, since: 2 * time.Hour, want: 1, stops: "did not report"},
		"its token was revoked in its turn":         {workers: []func(*store.UpdateWorker){has("1.1.0"), ready}, turn: 9, since: time.Minute, want: 2},
		"a stopped one stays stopped":               {workers: []func(*store.UpdateWorker){ready, ready}, turn: 1, since: time.Hour, stopped: "why", want: 1, stops: "why"},
	} {
		t.Run(name, func(t *testing.T) {
			u := updating(now, tc.workers...)
			u.UpdateStep = store.UpdateStep{Turn: tc.turn, Stopped: tc.stopped}
			if tc.turn != 0 {
				u.TurnSince = ago(tc.since)
			}
			own, up := "1.1.0", 24*time.Hour
			if tc.own != "" {
				own = tc.own
			}
			if tc.up != 0 {
				up = tc.up
			}
			got := nextUpdateStep(u, own, ago(up), now)
			if got.Turn != tc.want || (got.Stopped != "") != (tc.stops != "") || !strings.Contains(got.Stopped, tc.stops) {
				t.Errorf("got %+v, want worker %d, stopped %q", got, tc.want, tc.stops)
			}
		})
	}
}

func TestWhyAWorkerLacksTheVersion(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	off := func(w *store.UpdateWorker) { w.LastSeen = nil }
	forbids := func(w *store.UpdateWorker) { no := false; w.Follows = &no }
	for name, tc := range map[string]struct {
		worker func(*store.UpdateWorker)
		step   store.UpdateStep
		own    string
		want   string
	}{
		"it has it":                   {worker: has("1.1.0")},
		"its turn":                    {worker: ready, step: store.UpdateStep{Turn: 1}, want: "it is asked"},
		"the turn of another":         {worker: ready, step: store.UpdateStep{Turn: 2}, want: "waits for its turn"},
		"off":                         {worker: off, want: "switched off or out of reach"},
		"not allowed":                 {worker: forbids, want: "follow_version"},
		"newer":                       {worker: has("1.2.0"), want: "newer"},
		"stopped at it":               {worker: ready, step: store.UpdateStep{Turn: 1, Stopped: "no network"}, want: "stopped here: no network"},
		"stopped at another":          {worker: ready, step: store.UpdateStep{Turn: 2, Stopped: "no network"}, want: "stopped before its turn"},
		"the dispatcher lacks it too": {worker: ready, own: "1.0.0", want: "the dispatcher does not have"},
	} {
		t.Run(name, func(t *testing.T) {
			u := updating(now, tc.worker)
			u.UpdateStep = tc.step
			own := "1.1.0"
			if tc.own != "" {
				own = tc.own
			}
			if got := lacksUpdate(u, u.Workers[0], own, now); (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
