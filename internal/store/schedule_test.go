package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// scheduled gives the worker owner/mac a schedule in the store: one slot from
// 08:00 to 13:00 in UTC and none from 14:00 to 15:00.
func (e *env) scheduled() {
	e.t.Helper()
	// A lease holds over the hours of the test.
	e.store.leaseDuration = 24 * time.Hour
	zero, one := 0, 1
	every := []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
	e.schedule(&config.WorkerSchedule{TimeZone: "UTC", Entries: []config.ScheduleEntry{
		{Days: every, From: "08:00", To: "13:00", Slots: &one},
		{Days: every, From: "14:00", To: "15:00", Slots: &zero},
	}})
}

// schedule sets or, with nil, clears the schedule of owner/mac.
func (e *env) schedule(w *config.WorkerSchedule) {
	e.t.Helper()
	value := json.RawMessage("null")
	if w != nil {
		var err error
		if value, err = ScheduleValue(*w); err != nil {
			e.t.Fatal(err)
		}
	}
	if _, err := e.store.SetSetting(e.ctx, SettingScope{User: "owner", Worker: "mac"}, SettingSchedule, value, "owner", nil); err != nil {
		e.t.Fatal(err)
	}
}

// at sets the clock of the test to a time of the day it starts on.
func (e *env) at(hour int) time.Time {
	now := e.clock.Now().UTC()
	t := time.Date(start.Year(), start.Month(), start.Day(), hour, 0, 0, 0, time.UTC)
	e.clock.Advance(t.Sub(now))
	return t
}

func TestTheScheduleOfAWorkerHoldsAtTheClaim(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(3))
	e.scheduled()
	for n := 1; n <= 6; n++ {
		e.enqueue("o/r", n)
	}
	hour := func(h int) time.Time {
		return time.Date(start.Year(), start.Month(), start.Day(), h, 0, 0, 0, time.UTC)
	}
	holds := func(limit *int, scheduled bool, until time.Time) {
		t.Helper()
		w := e.state().Workers[0]
		switch {
		case limit == nil && w.Limit != nil, limit != nil && (w.Limit == nil || w.Limit.Slots != *limit || w.Limit.Scheduled != scheduled):
			t.Errorf("at %v: limit %+v", e.clock.Now(), w.Limit)
		case !w.Until.Equal(until):
			t.Errorf("at %v: until %v, want %v", e.clock.Now(), w.Until, until)
		}
	}
	zero, one, two := 0, 1, 2

	e.at(12)
	holds(&one, true, hour(13))
	first := e.claim(id, free(3))
	if first == nil || e.claim(id, free(2)) != nil {
		t.Fatal("by day not exactly one job was given out")
	}
	if reason := e.state().WaitingJobs[0].Reason; reason != protocol.WaitSlotLimit {
		t.Errorf("reason %s", reason)
	}

	// Outside every entry the maximum counts.
	e.at(13)
	holds(nil, false, hour(14))
	if _, err := e.store.Heartbeat(e.ctx, id.WorkerID, first.LeaseRef); err != nil {
		t.Fatal(err)
	}
	second, third := e.claim(id, free(2)), e.claim(id, free(1))
	if second == nil || third == nil || e.claim(id, free(1)) != nil {
		t.Fatal("outside the schedule not the maximum")
	}

	// At a change running sessions go on, and nothing new starts.
	e.at(14)
	holds(&zero, true, hour(15))
	for _, job := range []*ClaimedJob{second, third} {
		if _, err := e.store.Heartbeat(e.ctx, id.WorkerID, job.LeaseRef); err != nil {
			t.Fatal(err)
		}
		if err := e.store.Complete(e.ctx, id.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.claim(id, free(3)); got != nil {
		t.Fatalf("a schedule of 0 gave %+v", got)
	}

	// A number set by hand comes before the schedule until it ends.
	e.limit(2, e.clock.Now().Add(30*time.Minute))
	holds(&two, false, e.clock.Now().Add(30*time.Minute))
	if e.claim(id, free(3)) == nil {
		t.Fatal("the number set by hand did not count")
	}
	e.clock.Advance(30 * time.Minute)
	holds(&zero, true, hour(15))
	if got := e.claim(id, free(3)); got != nil {
		t.Fatalf("after its end: %+v", got)
	}

	// Or until it is cleared.
	e.limit(3, time.Time{})
	holds(&[]int{3}[0], false, time.Time{})
	if _, changed, err := e.store.UnlimitSlots(e.ctx, "owner", "mac", "alice"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	holds(&zero, true, hour(15))
}

// A change is read at the next claim of the same store; running sessions go on.
func TestAChangedScheduleAppliesToTheNextClaim(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(3))
	for n := 1; n <= 3; n++ {
		e.enqueue("o/r", n)
	}
	e.at(12)
	first := e.claim(id, free(3))
	if first == nil {
		t.Fatal("without a schedule no job")
	}
	e.scheduled()
	if got := e.claim(id, free(2)); got != nil {
		t.Fatalf("a schedule of one slot gave %+v", got)
	}
	if _, err := e.store.Heartbeat(e.ctx, id.WorkerID, first.LeaseRef); err != nil {
		t.Fatal(err)
	}
	e.schedule(nil)
	if w := e.state().Workers[0]; w.Limit != nil || !w.Until.IsZero() {
		t.Errorf("cleared: %+v", w)
	}
	if e.claim(id, free(2)) == nil {
		t.Fatal("the cleared schedule still counts")
	}

	// A value that cannot be used gives no job out.
	if _, err := e.store.SetSetting(e.ctx, SettingScope{User: "owner", Worker: "mac"}, SettingSchedule,
		json.RawMessage(`{"time_zone":"UTC"}`), "owner", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ClaimJob(e.ctx, id.WorkerID, free(1)); err == nil || !strings.Contains(err.Error(), "schedule") {
		t.Errorf("err = %v", err)
	}
}

func TestWorkerExists(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{"o/r"}, claude(1))
	for name, want := range map[WorkerName]bool{{"owner", "mac"}: true, {"owner", "typo"}: false, {"nobody", "mac"}: false} {
		if got, err := e.store.WorkerExists(e.ctx, name.User, name.Worker); err != nil || got != want {
			t.Errorf("%v: %v, %v", name, got, err)
		}
	}
}
