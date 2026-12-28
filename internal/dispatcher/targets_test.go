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
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// target sets a target of the instance.
func (e *env) target(name, value string) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, "admin"); err != nil && !errors.Is(err, store.ErrExists) {
		e.t.Fatal(err)
	}
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, name, json.RawMessage(value), "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func TestTheReportSendsTheTargetsAsTheCommandJudgesThem(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.scenario()
	w.disturbances()
	token := w.readToken("owner", true)
	if _, body := w.report(token, ""); strings.Contains(body, `"targets"`) {
		t.Fatalf("targets without one: %s", body)
	}
	// The answer above is kept; a change of the targets shows at once.
	w.target(store.SettingTargetHandoverRate, "0")
	if got, body := w.report(token, ""); len(got.Targets) != 1 || got.Targets[0].Result != report.TargetTooFew {
		t.Fatalf("after one target: %s", body)
	}
	w.target(store.SettingTargetLead, "1000000")
	w.target(store.SettingTargetConflicts, "5")
	w.target(store.SettingTargetReleaseSuccess, "0.9")
	targets, err := w.store.Targets(w.ctx)
	w.must(err)
	for _, name := range []string{"", repo, otherRepo} {
		got, body := w.report(token, name)
		read, err := report.Read(w.ctx, w.store, start, start.Add(24*time.Hour), name)
		w.must(err)
		var want []protocol.ReadReportTarget
		for _, j := range report.Judge(read, targets) {
			want = append(want, protocol.ReadReportTarget{
				Figure: j.Figure, Target: j.Target, Value: j.Value, Result: j.Result, Releases: j.Releases,
			})
		}
		if len(want) != 4 || !reflect.DeepEqual(got.Targets, want) {
			t.Errorf("%q: %s\nwant %+v", name, body, want)
		}
	}
}

func TestAMissedTargetStopsNothing(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	for name, value := range map[string]string{
		store.SettingTargetLead: "1", store.SettingTargetHandoverRate: "0",
		store.SettingTargetConflicts: "0", store.SettingTargetReleaseSuccess: "1",
	} {
		e.target(name, value)
	}
	review := e.toReview()
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 3)
	e.react()
	e.checks(events.ConclusionSuccess)
	e.react()
	if e.step() != flow.StepMerged {
		t.Fatalf("step %s", e.step())
	}
	targets, err := e.store.Targets(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Enough merged items that the figures can miss their targets.
	for n := range 10 {
		item := store.ItemRef{Repo: repo, Number: 100 + n}
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: item, FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerged})
		}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []store.NewEvent{
			{Source: events.SourceGitHub, Type: events.ItemAccepted, Payload: []byte(`{"number":1}`)},
			// One was with a person first, so the handover rate is above 0.
			{Source: store.SourceDispatcher, Type: flow.EventStepChanged,
				Payload: []byte(`{"to":"` + map[bool]string{true: flow.StepHandover, false: flow.StepImplement}[n == 0] + `"}`)},
			{Source: store.SourceDispatcher, Type: flow.EventStepChanged, Payload: []byte(`{"to":"merged"}`)},
		} {
			ev.Key, ev.Item = fmt.Sprintf("target/%d/%s/%s", n, ev.Type, ev.Payload), &item
			if _, _, err := e.store.AppendEvent(e.ctx, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	read, err := report.Read(e.ctx, e.store, start, e.clock.Now().Add(time.Minute), "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(report.Judge(read, targets), func(j report.Target) bool { return j.Result == report.TargetMissed }) {
		t.Fatalf("nothing is missed: %+v", report.Judge(read, targets))
	}
	// The next item is taken and worked on as without a target.
	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	if job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1}); err != nil || job == nil {
		t.Fatalf("job %+v, %v", job, err)
	}
}
