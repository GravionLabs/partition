package report

import (
	"bytes"
	"encoding/json"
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
		w.put(store.Item{Ref: ref, FlowName: flow.NameRelease, FlowVersion: 1, Step: last,
			State: []byte(state)})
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

// ended writes a release of a repository that was requested at a minute and, if
// to is an end step, ended at another one.
func (w *world) ended(name string, number, requested, at int, to string) {
	w.t.Helper()
	w.reached(w.requested(name, number, requested), at, to)
}

// requested writes the request of a release at a minute.
func (w *world) requested(name string, number, at int) store.ItemRef {
	w.t.Helper()
	ref := store.ItemRef{Repo: name, Number: number, Kind: store.KindRelease}
	w.at(at, ref, store.SourceDispatcher, flow.EventReleaseRequested, `{}`)
	return ref
}

// reached moves a release to a step at a minute.
func (w *world) reached(ref store.ItemRef, at int, to string) {
	w.t.Helper()
	w.step(at, ref, to)
	w.put(store.Item{Ref: ref, FlowName: flow.NameRelease, FlowVersion: 1, Step: to,
		State: []byte(`{"version":"v1.0.0","release_url":"https://example.test/v1.0.0"}`)})
}

func TestTheFiguresCountTheReleasesThatEndedInThePeriod(t *testing.T) {
	w := newWorld(t)
	// The releases are written by what each period read below has of them.
	w.ended(repo, 1, 1, 4, flow.StepFailed) // ended before the period
	w.ended(repo, 2, 1, 11, flow.StepReleased)
	w.ended(repo, 4, 12, 14, flow.StepFailed)
	long := w.requested(repo, 3, 10)
	w.periodEndsHere(15)
	w.ended(repo, 5, 15, 16, flow.StepStopped)
	w.ended(repo, 6, 17, 18, flow.StepEmpty)
	w.periodEndsHere(19)
	w.ended(repo, 7, 20, 21, flow.StepBuilding) // open
	slow := w.requested(repo, 8, 20)
	w.periodEndsHere(40)
	w.reached(long, 40, flow.StepReleased)
	w.periodEndsHere(60)
	w.reached(slow, 70, flow.StepReleased) // ends after the period

	r := w.report(5, 60, "")
	f := r.ReleaseFigures
	if f.Released != 2 || f.Failed != 1 || f.Stopped != 1 || f.Empty != 1 || f.SuccessRate == nil ||
		*f.SuccessRate != 0.5 || f.MedianLead == nil || length(*f.MedianLead) != "20m00s" {
		t.Fatalf("figures %+v", f)
	}
	for _, release := range r.Releases {
		open := release.Number >= 7
		if open != (release.EndedAt == nil) || open != (release.Duration == nil) {
			t.Errorf("release %+v", release)
		}
		if want := release.Step == flow.StepReleased; want != (release.URL != "") {
			t.Errorf("address of %+v", release)
		}
	}
	var out bytes.Buffer
	w.must(r.Markdown(&out))
	for _, row := range []string{"| Released | 2 |", "| Failed | 1 |", "| Stopped | 1 |",
		"| Empty, nothing to ship | 1 |", "| Success rate | 50% |", "| Median time from request to release | 20m00s |",
		"| " + repo + "#release-7 | building |"} {
		if !strings.Contains(out.String(), row) {
			t.Errorf("no %q in\n%s", row, out.String())
		}
	}
	data, err := json.Marshal(r)
	w.must(err)
	if want := `"release_figures":{"released":2,"failed":1,"stopped":1,"empty":1,"success_rate":0.5,"median_lead_seconds":1200}`; !strings.Contains(string(data), want) {
		t.Errorf("JSON %s", data)
	}

	// Each counts in the period it ended in, also at its bounds, and in no
	// other.
	early, late := w.report(5, 40, "").ReleaseFigures, w.report(40, 60, "").ReleaseFigures
	if early.Released != 1 || late.Released != 1 || early.Failed != 1 || late.Failed != 0 {
		t.Errorf("early %+v, late %+v", early, late)
	}

	// Only empty ones: no rate and no median, not 0.
	none := w.report(17, 19, "").ReleaseFigures
	if none.Empty != 1 || none.SuccessRate != nil || none.MedianLead != nil {
		t.Errorf("only empty %+v", none)
	}

	c, err := w.compared(minute(5), minute(15), minute(15), minute(60))
	w.must(err)
	d := c.Difference
	if *c.Before.ReleasesReleased != 1 || *c.After.ReleasesReleased != 1 || *d.ReleasesReleased != 0 ||
		*d.ReleasesFailed != -1 || *d.ReleasesStopped != 1 || *d.ReleasesEmpty != 1 ||
		*c.Before.ReleaseSuccessRate != 0.5 || *c.After.ReleaseSuccessRate != 0.5 || *d.ReleaseSuccessRate != 0 ||
		length(*d.MedianReleaseLead) != "20m00s" {
		t.Errorf("before %+v, after %+v", c.Before.Figures, c.After.Figures)
	}
	out.Reset()
	w.must(c.Markdown(&out))
	for _, row := range []string{"| Releases released | 1 | 1 | 0 |", "| Releases failed | 1 | 0 | -1 |",
		"| Release success rate | 50% | 50% | 0 points |",
		"| Median time from request to release | 10m00s | 30m00s | +20m00s |"} {
		if !strings.Contains(out.String(), row) {
			t.Errorf("no %q in\n%s", row, out.String())
		}
	}
}

func TestTheReleaseFiguresOfTwoPeriodsWithItems(t *testing.T) {
	w := newWorld(t)
	w.accept(2, ref(1))
	w.ended(repo, 1, 1, 11, flow.StepReleased)
	w.ended(repo, 2, 12, 14, flow.StepFailed)
	w.periodEndsHere(30)
	w.accept(32, ref(2))
	w.ended(repo, 3, 31, 51, flow.StepReleased)
	w.ended(repo, 4, 33, 53, flow.StepReleased)
	w.ended(repo, 5, 34, 35, flow.StepStopped)
	w.ended(repo, 6, 36, 37, flow.StepEmpty)

	c := w.compare(0, 30, 30, 60)
	// The periods are known by their items, not only by their releases.
	if c.Before.Merged == nil || c.After.Merged == nil {
		t.Fatalf("periods without items: %+v", c)
	}
	if c.Before.ReleasesReleased == nil || c.After.ReleasesReleased == nil {
		t.Fatalf("no release figures: %+v", c)
	}
	d := c.Difference
	if *d.ReleasesReleased != 1 || *d.ReleasesFailed != -1 || *d.ReleasesStopped != 1 || *d.ReleasesEmpty != 1 ||
		percentText(d.ReleaseSuccessRate) != "17%" || *d.MedianReleaseLead != minutes(10) {
		js, _ := json.Marshal(d)
		t.Errorf("difference %s", js)
	}
	md := w.markdown(c)
	for _, row := range []string{
		"| Releases released | 1 | 2 | +1 |",
		"| Releases failed | 1 | 0 | -1 |",
		"| Releases stopped | 0 | 1 | +1 |",
		"| Releases empty | 0 | 1 | +1 |",
		"| Release success rate | 50% | 67% | +17 points |",
		"| Median time from request to release | 10m00s | 20m00s | +10m00s |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
}
