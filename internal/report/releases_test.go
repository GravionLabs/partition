package report

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheReportHasTheFiguresOfEachRelease(t *testing.T) {
	w := newWorld(t)
	release := func(number, requested int, state string, steps map[int]string) {
		ref := store.ItemRef{Repo: repo, Number: number, Kind: store.KindRelease}
		w.at(requested, ref, store.SourceDispatcher, flow.EventReleaseRequested, `{}`)
		last := ""
		for m := requested; m <= 60; m++ {
			if to, ok := steps[m]; ok {
				w.step(m, ref, to)
				last = to
			}
		}
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			return w.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: flow.NameRelease, FlowVersion: 1, Step: last,
				State: []byte(state)})
		}))
	}
	release(1, 1, `{}`, map[int]string{2: flow.StepStopped})
	release(2, 10, `{"items":[7,8],"earlier":1,"candidate":{"commit":"c"},"faults":[{"issue":20}],"version":"v1.4.0"}`,
		map[int]string{11: flow.StepBuilding, 40: flow.StepReleased})
	release(3, 50, `{"items":[9]}`, map[int]string{51: flow.StepBuilding})

	r := w.report(5, 60, "")
	if len(r.Releases) != 2 {
		t.Fatalf("releases %+v", r.Releases)
	}
	got, open := r.Releases[0], r.Releases[1]
	if got.Number != 2 || len(got.Items) != 2 || got.Candidates != 2 || got.Faults != 1 || got.Lead == nil ||
		length(*got.Lead) != "30m00s" || got.Version != "v1.4.0" {
		t.Errorf("released %+v", got)
	}
	if open.Number != 3 || open.Step != flow.StepBuilding || open.Lead != nil || open.Candidates != 0 {
		t.Errorf("open %+v", open)
	}
	if len(r.Items) != 0 {
		t.Errorf("items %+v", r.Items)
	}
	var out bytes.Buffer
	w.must(r.Markdown(&out))
	if !strings.Contains(out.String(), "| "+repo+"#release-2 | released | v1.4.0 | 2 | 2 | 1 | 30m00s |") {
		t.Errorf("markdown:\n%s", out.String())
	}
}
