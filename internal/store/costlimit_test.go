package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// limited sets the limit for the cost of a day; a nil location is UTC.
func (e *env) limited(usd float64, location *time.Location) {
	e.t.Helper()
	zone := ""
	if location != nil {
		zone = location.String()
	}
	value, err := CostLimitValue(usd, zone)
	if err != nil {
		e.t.Fatal(err)
	}
	e.setLimit(value)
}

func (e *env) setLimit(value json.RawMessage) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, "admin", OnServer("")); err != nil && !errors.Is(err, ErrExists) {
		e.t.Fatal(err)
	}
	if _, err := e.store.SetSetting(e.ctx, SettingScope{}, SettingCostLimit, value, "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func TestAChangeOfTheCostLimitAppliesToTheNextClaim(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
	for n := 1; n <= 3; n++ {
		e.enqueue("o/r", n)
	}
	e.session(id, usd(2))
	claim := func() *ClaimedJob {
		t.Helper()
		job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1})
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	e.limited(1, nil)
	if job := claim(); job != nil {
		t.Fatalf("claimed %+v beyond the limit", job)
	}
	e.setLimit(json.RawMessage("null"))
	if day, err := e.store.CostDay(e.ctx); err != nil || day != nil {
		t.Fatalf("day %+v, %v", day, err)
	}
	if job := claim(); job == nil {
		t.Fatal("nothing claimed without a limit")
	}
}

func TestAnUnusableCostLimitGivesNoJobOut(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
	e.enqueue("o/r", 1)
	for _, value := range []string{`{}`, `{"usd": 1, "time_zone": "Mars/Olympus"}`, `"40"`} {
		e.setLimit(json.RawMessage(value))
		if job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1}); err == nil || job != nil {
			t.Errorf("%s: claim %+v, %v", value, job, err)
		}
	}
}

// session runs the next job of the worker to its end; a nil cost is unknown.
func (e *env) session(worker int64, cost *float64) {
	e.t.Helper()
	job, err := e.store.ClaimJob(e.ctx, worker, Capabilities{FreeSlots: 1})
	if err != nil || job == nil {
		e.t.Fatalf("claim: %+v, %v", job, err)
	}
	c := Completion{Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{}`)}
	if cost != nil {
		c.Usage = &protocol.Usage{CostUSD: cost}
	}
	if err := e.store.Complete(e.ctx, worker, job.LeaseRef, c); err != nil {
		e.t.Fatal(err)
	}
}

func usd(v float64) *float64 { return &v }

func TestNoJobIsGivenOutAtTheCostLimitUntilTheNextDayOrAHigherOne(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
	for number := 1; number <= 5; number++ {
		e.enqueue("o/r", number)
	}
	e.limited(1, nil)

	// 0.7 + 0.1 + 0.2 is the limit exactly, which a float sum misses.
	for _, cost := range []*float64{usd(0.7), usd(0.1), nil} {
		e.session(id, cost)
	}
	day, err := e.store.CostDay(e.ctx)
	if err != nil || day.SpentUSD != 0.8 || !day.Near() || day.Reached() {
		t.Fatalf("day %+v, %v", day, err)
	}
	if day.UnknownCount != 1 || len(day.Unknown) != 1 || day.Unknown[0].Name() != "o/r#3" {
		t.Errorf("unknown %+v", day.Unknown)
	}
	e.session(id, usd(0.2))
	if job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1}); err != nil || job != nil {
		t.Fatalf("claim at the limit: %+v, %v", job, err)
	}
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil || len(state.WaitingJobs) != 1 || state.WaitingJobs[0].Reason != protocol.WaitCostLimit ||
		state.CostDay == nil || !state.CostDay.Reached() {
		t.Fatalf("state %+v, %v", state, err)
	}
	// Another user's reader is not told the names.
	state, err = e.store.ReadState(e.ctx, Reader{User: "bob"}, map[string]string{"o/r": "owner"}, InWork{})
	if err != nil || state.CostDay.UnknownCount != 1 || len(state.CostDay.Unknown) != 0 {
		t.Errorf("state of another user %+v, %v", state.CostDay, err)
	}
	// A pause comes before the limit.
	e.pause("", "update")
	state, err = e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil || state.WaitingJobs[0].Reason != protocol.WaitPaused {
		t.Errorf("reason while paused: %+v, %v", state.WaitingJobs, err)
	}
	e.unpause("")

	// A higher limit after a restart goes on.
	e.limited(2, nil)
	e.session(id, usd(1))
	e.enqueue("o/r", 6)
	if job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1}); err != nil || job != nil {
		t.Fatalf("claim at the higher limit: %+v, %v", job, err)
	}

	// So does the next day.
	e.clock.Advance(14 * time.Hour)
	day, err = e.store.CostDay(e.ctx)
	if err != nil || day.SpentUSD != 0 || day.UnknownCount != 0 {
		t.Fatalf("the next day %+v, %v", day, err)
	}
	e.session(id, usd(0.1))
}

func TestTheDayOfTheCostLimitIsOneOfItsTimeZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// The clock starts at 10:00 UTC; 13 hours later it is the next day in
	// Berlin and still the same one in UTC.
	for name, test := range map[string]struct {
		location *time.Location
		stopped  bool
	}{"utc": {nil, true}, "berlin": {berlin, false}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
			e.enqueue("o/r", 1)
			e.enqueue("o/r", 2)
			e.limited(1, test.location)
			e.session(id, usd(1))
			e.clock.Advance(13 * time.Hour)
			job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1})
			if err != nil || (job == nil) != test.stopped {
				t.Errorf("claim: %+v, %v; want stopped %v", job, err, test.stopped)
			}
		})
	}
}

func TestTheCostOfALostSessionCountsWhenItsResultComes(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
	e.enqueue("o/r", 1)
	e.limited(1, nil)
	job, err := e.store.ClaimJob(e.ctx, id, Capabilities{FreeSlots: 1})
	if err != nil || job == nil {
		t.Fatalf("claim: %+v, %v", job, err)
	}
	e.clock.Advance(time.Hour)
	if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	day, err := e.store.CostDay(e.ctx)
	if err != nil || day.UnknownCount != 1 || day.SpentUSD != 0 {
		t.Fatalf("day %+v, %v", day, err)
	}
	_ = e.store.Complete(e.ctx, id, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded, Usage: &protocol.Usage{CostUSD: usd(2)}})
	day, err = e.store.CostDay(e.ctx)
	if err != nil || day.UnknownCount != 0 || day.SpentUSD != 2 || !day.Reached() {
		t.Errorf("after the result: %+v, %v", day, err)
	}
}

func TestWithoutACostLimitNothingChanges(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(1)).WorkerID
	e.enqueue("o/r", 1)
	e.enqueue("o/r", 2)
	e.session(id, usd(1000))
	e.session(id, nil)
	if day, err := e.store.CostDay(e.ctx); err != nil || day != nil {
		t.Errorf("day %+v, %v", day, err)
	}
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil || state.CostDay != nil || slices.ContainsFunc(state.WaitingJobs,
		func(j WaitingJob) bool { return j.Reason == protocol.WaitCostLimit }) {
		t.Errorf("state %+v, %v", state, err)
	}
}
