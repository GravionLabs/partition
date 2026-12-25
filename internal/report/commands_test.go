package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// timed is a session of a role; a negative duration or command time is not
// reported.
func timed(role string, durationMS, commandMS int64) itemSession {
	u := &protocol.Usage{}
	if durationMS >= 0 {
		u.DurationMS = &durationMS
	}
	if commandMS >= 0 {
		u.CommandMS = &commandMS
	}
	return itemSession{SessionRecord: store.SessionRecord{Role: role, Usage: u}}
}

func encoded(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheCommandTimeIsOfTheSessionsThatReportedIt(t *testing.T) {
	got := commandTimes([]itemSession{
		timed(flow.RoleReview, 100_000, -1),
		timed(flow.RoleImplement, 100_000, 60_000),
		timed(flow.RoleImplement, 300_000, 240_000),
		timed(flow.RoleImplement, 500_000, -1),
		{SessionRecord: store.SessionRecord{Role: flow.RoleImplement}},
		timed(flow.RoleFix, 100_000, 0),
	})
	want := `[{"role":"implement","sessions":2,"sessions_without_command_time":2,"mean_duration_seconds":200,"mean_command_seconds":150,"command_share":0.75},` +
		`{"role":"review","sessions":0,"sessions_without_command_time":1,"mean_duration_seconds":null,"mean_command_seconds":null,"command_share":null},` +
		`{"role":"fix","sessions":1,"sessions_without_command_time":0,"mean_duration_seconds":100,"mean_command_seconds":0,"command_share":0}]`
	if s := encoded(t, got); s != want {
		t.Errorf("command time:\n%s\nwant\n%s", s, want)
	}
	var b strings.Builder
	Report{CommandTime: got}.commandMarkdown(&b)
	for _, row := range []string{
		"| implement | 2 | 3m20s | 2m30s | 75.0 % | 2 |",
		"| review | 0 | unknown | unknown | unknown | 1 |",
		"| fix | 1 | 1m40s | 0m00s | 0.0 % | 0 |",
	} {
		if !strings.Contains(b.String(), row) {
			t.Errorf("missing %q in\n%s", row, b.String())
		}
	}
}

func TestTheCommandTimeOfTwoPeriods(t *testing.T) {
	c := Comparison{}
	c.Before.CommandTime = commandTimes([]itemSession{timed(flow.RoleImplement, 100_000, 80_000)})
	c.After.CommandTime = commandTimes([]itemSession{
		timed(flow.RoleImplement, 100_000, 50_000), timed(flow.RoleReview, 100_000, 40_000),
	})
	c.compareCommandTimes()
	want := `[{"role":"implement","sessions":0,"sessions_without_command_time":0,"mean_duration_seconds":0,"mean_command_seconds":-30,"command_share":-0.30000000000000004},` +
		`{"role":"review","sessions":1,"sessions_without_command_time":0,"mean_duration_seconds":null,"mean_command_seconds":null,"command_share":null}]`
	if s := encoded(t, c.Difference.CommandTime); s != want {
		t.Errorf("difference:\n%s\nwant\n%s", s, want)
	}
	var b strings.Builder
	c.commandMarkdown(&b)
	for _, row := range []string{
		"| implement: mean command time | 1m20s | 0m50s | -0m30s |",
		"| implement: share of the duration | 80.0 % | 50.0 % | -30.0 points |",
		"| review: sessions that reported it | 0 | 1 | +1 |",
		"| review: mean command time | unknown | 0m40s | unknown |",
	} {
		if !strings.Contains(b.String(), row) {
			t.Errorf("missing %q in\n%s", row, b.String())
		}
	}

	// A period without data is not known at all.
	c = Comparison{}
	c.After.CommandTime = commandTimes([]itemSession{timed(flow.RoleImplement, 100_000, 50_000)})
	c.compareCommandTimes()
	b.Reset()
	c.commandMarkdown(&b)
	if c.Before.CommandTime != nil || !strings.Contains(b.String(), "| implement: mean command time | unknown | 0m50s | unknown |") {
		t.Errorf("before %v\n%s", c.Before.CommandTime, b.String())
	}
}

// From the store to the report and the comparison, with a session that did not
// report the figure.
func TestTheReportHasTheCommandTimeOfTheStoredSessions(t *testing.T) {
	w := newWorld(t)
	item := store.ItemRef{Repo: repo, Number: 1}
	w.accept(0, item)
	job := w.start(1, item, flow.RoleImplement)
	duration, command := int64(100_000), int64(40_000)
	w.now = minute(2)
	w.must(w.store.Complete(w.ctx, w.worker, job.LeaseRef, store.Completion{Outcome: protocol.OutcomeSucceeded, Summary: "s",
		Usage: &protocol.Usage{DurationMS: &duration, CommandMS: &command}}))
	w.end(12, w.start(11, item, flow.RoleImplement), protocol.OutcomeSucceeded, 1)

	want := `[{"role":"implement","sessions":1,"sessions_without_command_time":1,"mean_duration_seconds":100,"mean_command_seconds":40,"command_share":0.4}]`
	r := w.report(0, 10, "")
	if s := encoded(t, w.report(0, 20, "").CommandTime); s != want {
		t.Errorf("command time: %s", s)
	}
	var b strings.Builder
	w.must(r.Markdown(&b))
	if !strings.Contains(b.String(), "| implement | 1 | 1m40s | 0m40s | 40.0 % | 0 |") {
		t.Errorf("report:\n%s", b.String())
	}
	c := w.compare(0, 10, 10, 20)
	if s := encoded(t, c.Difference.CommandTime); !strings.Contains(s, `"sessions":-1,"sessions_without_command_time":1,"mean_duration_seconds":null`) {
		t.Errorf("difference: %s", s)
	}
	if md := w.markdown(c); !strings.Contains(md, "| implement: mean command time | 0m40s | unknown | unknown |") {
		t.Errorf("comparison:\n%s", md)
	}
}
