package dispatcher

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

var everyone = store.Reader{User: "boss", All: true}

func forbids(w *store.UpdateWorker) { no := false; w.Follows = &no }

func ofOther(w *store.UpdateWorker) { w.User = "other" }

func TestWhereAnUpdateStands(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	off := func(w *store.UpdateWorker) { w.LastSeen = nil }
	first := &protocol.ReadWorkerRef{User: "owner", Name: "a"}
	for name, tc := range map[string]struct {
		workers []func(*store.UpdateWorker)
		step    store.UpdateStep
		own     string
		reader  store.Reader
		state   string
		turn    *protocol.ReadWorkerRef
		reason  string
	}{
		"a worker has its turn":            {workers: []func(*store.UpdateWorker){ready, ready}, step: store.UpdateStep{Turn: 1}, state: protocol.UpdateGoesOn, turn: first},
		"the turn is over":                 {workers: []func(*store.UpdateWorker){has("1.1.0"), ready}, step: store.UpdateStep{Turn: 1}, state: protocol.UpdateGoesOn},
		"nobody's turn yet":                {workers: []func(*store.UpdateWorker){off}, state: protocol.UpdateGoesOn},
		"all have it":                      {workers: []func(*store.UpdateWorker){has("1.1.0")}, step: store.UpdateStep{Turn: 1}, state: protocol.UpdateDone},
		"who does not follow is no matter": {workers: []func(*store.UpdateWorker){has("1.1.0"), forbids}, state: protocol.UpdateDone},
		"stopped":                          {workers: []func(*store.UpdateWorker){ready, ready}, step: store.UpdateStep{Turn: 1, Stopped: "why"}, state: protocol.UpdateStopped, turn: first, reason: "why"},
		"stopped at a removed worker":      {workers: []func(*store.UpdateWorker){ready}, step: store.UpdateStep{Turn: 9, Stopped: "why"}, state: protocol.UpdateStopped, reason: "why"},
		"the dispatcher has another one":   {workers: []func(*store.UpdateWorker){ready}, step: store.UpdateStep{Turn: 1}, own: "1.0.0", state: protocol.UpdateHeld},
		"the turn of another's worker": {workers: []func(*store.UpdateWorker){ofOther, ready}, step: store.UpdateStep{Turn: 1, Stopped: "why"},
			reader: store.Reader{User: "owner"}, state: protocol.UpdateStopped},
	} {
		t.Run(name, func(t *testing.T) {
			u := updating(now, tc.workers...)
			u.UpdateStep = tc.step
			own, reader := "1.1.0", tc.reader
			if tc.own != "" {
				own = tc.own
			}
			if reader.User == "" {
				reader = everyone
			}
			got := readUpdate(u, reader, own, now)
			if got.State != tc.state || got.Stopped != (tc.state == protocol.UpdateStopped) || got.Reason != tc.reason ||
				(got.Turn == nil) != (tc.turn == nil) || got.Turn != nil && *got.Turn != *tc.turn {
				t.Errorf("got %+v, turn %+v", got, got.Turn)
			}
		})
	}
	if readUpdate(store.InstanceUpdate{Workers: updating(now, ready).Workers}, everyone, "1.1.0", now) != nil {
		t.Error("an update nobody asked for")
	}
}

func TestTheUpdateBeforeIsNamedToWhoMaySeeItsWorker(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	u := updating(now, ready)
	u.Before = &store.StoppedUpdate{Version: "1.1.0", By: "alice", Since: now, User: "other", Worker: "x", Reason: "why"}
	if b := readUpdate(u, everyone, "1.1.0", now).Before; b == nil || b.By != "alice" || b.Reason != "why" || b.Turn == nil || b.Turn.Name != "x" {
		t.Errorf("to an admin: %+v", b)
	}
	if b := readUpdate(u, store.Reader{User: "owner"}, "1.1.0", now).Before; b == nil || b.Reason != "" || b.Turn != nil {
		t.Errorf("to another user: %+v", b)
	}
}

func TestWhetherAnUpdateOfTheWorkersIsOffered(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		workers []func(*store.UpdateWorker)
		// last is the version of the last update, empty without one.
		last, stopped, own string
		offered            bool
		// lacking are the reasons in the order of the workers, a + before that
		// of one that is asked.
		lacking []string
		refused bool
	}{
		"no update yet":              {workers: []func(*store.UpdateWorker){ready, has("1.1.0"), forbids}, offered: true, lacking: []string{"+no update", "follow_version"}},
		"after one to another":       {workers: []func(*store.UpdateWorker){ready}, last: "1.0.5", offered: true, lacking: []string{"+no update"}},
		"one goes on":                {workers: []func(*store.UpdateWorker){ready}, last: "1.1.0", lacking: []string{"+it waits for its turn"}},
		"it stopped":                 {workers: []func(*store.UpdateWorker){ready}, last: "1.1.0", stopped: "why", offered: true, lacking: []string{"+the update stopped"}},
		"nobody follows":             {workers: []func(*store.UpdateWorker){forbids, has("1.2.0")}, lacking: []string{"follow_version", "newer"}},
		"everybody has it":           {workers: []func(*store.UpdateWorker){has("1.1.0")}},
		"no worker":                  {},
		"a build of its own":         {workers: []func(*store.UpdateWorker){ready, has("dev")}, own: "dev", refused: true, lacking: []string{"without a release version"}},
		"the last was to a newer":    {workers: []func(*store.UpdateWorker){has("1.2.0"), ready}, last: "1.2.0", offered: true, lacking: []string{"newer", "+no update"}},
		"one stopped to another one": {workers: []func(*store.UpdateWorker){forbids}, last: "1.0.5", stopped: "why", lacking: []string{"follow_version"}},
	} {
		t.Run(name, func(t *testing.T) {
			u := updating(now, tc.workers...)
			u.Version, u.Stopped = tc.last, tc.stopped
			own := "1.1.0"
			if tc.own != "" {
				own = tc.own
			}
			got := readWorkersUpdate(u, everyone, own, now)
			if got.Offered != tc.offered || (got.Refused != "") != tc.refused || len(got.Lacking) != len(tc.lacking) {
				t.Fatalf("got %+v", got)
			}
			for i, want := range tc.lacking {
				reason, asked := strings.CutPrefix(want, "+")
				if l := got.Lacking[i]; l.Asked != asked || !strings.Contains(l.Reason, reason) {
					t.Errorf("got %+v, want %q", l, want)
				}
			}
		})
	}
	if readWorkersUpdate(updating(now, ready), everyone, "", now) != nil {
		t.Error("a dispatcher without a version says who lacks it")
	}
	if got := readWorkersUpdate(updating(now, ofOther), store.Reader{User: "owner"}, "1.1.0", now); got.Offered || len(got.Lacking) != 0 {
		t.Errorf("another's worker: %+v", got)
	}
}
