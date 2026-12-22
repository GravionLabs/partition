package report

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// bug appends a defect.reported, or a defect.withdrawn, stored at minute m of
// a bug issue created at minute created.
func (w *world) bug(m int, typ string, issue, item, created int) {
	w.t.Helper()
	cause := ""
	if item != 0 {
		cause = fmt.Sprintf(`"item":%d,`, item)
	}
	w.log(minute(m), store.NewEvent{
		Source: events.SourceGitHub, Key: fmt.Sprintf("%s#%d/%s/%d/%d", repo, issue, typ, item, m), Type: typ,
		Payload: []byte(fmt.Sprintf(`{"repo":%q,"issue":%d,%s"created_at":%q}`,
			repo, issue, cause, minute(created).Format("2006-01-02T15:04:05Z07:00"))),
	})
}

func TestTheFaultsOfTheItemsMergedInThePeriod(t *testing.T) {
	w := newWorld(t)
	for _, n := range []int{1, 2, 3} {
		w.accept(n, ref(n))
	}
	w.step(10, ref(1), flow.StepMerged)
	w.step(20, ref(2), flow.StepMerged)
	// Merged after the period.
	w.step(200, ref(3), flow.StepMerged)

	// Reported after the period, they still count for it.
	w.bug(301, events.DefectReported, 20, 1, 40)
	w.bug(302, events.DefectReported, 21, 1, 70)
	w.bug(303, events.DefectReported, 22, 3, 210)
	w.bug(304, events.DefectReported, 23, 2, 50)
	w.bug(305, events.DefectWithdrawn, 23, 2, 50)
	w.bug(30, events.DefectReported, 24, 99, 30)
	w.bug(31, events.DefectReported, 25, 0, 31)
	w.bug(306, events.DefectReported, 26, 0, 306)

	r := w.report(0, 100, repo)
	d := r.Defects
	after := func(n int) *Seconds { s := minutes(n); return &s }
	want := []Fault{{Repo: repo, Issue: 20, Item: 1, AfterMerge: after(30)}, {Repo: repo, Issue: 21, Item: 1, AfterMerge: after(60)}}
	if d.MergedItems != 2 || d.Faults != 2 || d.ItemsWithFault != 1 || !reflect.DeepEqual(d.List, want) {
		t.Errorf("%+v", d)
	}
	if d.PerMergedItem == nil || *d.PerMergedItem != 1 || d.Share == nil || *d.Share != 0.5 ||
		d.MedianAfterMerge == nil || *d.MedianAfterMerge != minutes(45) {
		t.Errorf("figures %+v", d)
	}
	if !reflect.DeepEqual(d.Unknown, []Fault{{Repo: repo, Issue: 24, Item: 99}}) ||
		!reflect.DeepEqual(d.WithoutCause, []Fault{{Repo: repo, Issue: 25}}) {
		t.Errorf("unknown %+v, without %+v", d.Unknown, d.WithoutCause)
	}

	var out bytes.Buffer
	w.must(r.Markdown(&out))
	for _, line := range []string{
		"a young period looks better than it is",
		"| Faults per merged item | 1.00 |",
		"| Merged items with a fault | 50% (1 of 2) |",
		"| Median time from merge to report | 45m00s |",
		"| Bug issues of the period without a cause | 1 |",
		"| " + repo + "#24 | unknown (#99) | - |",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("the report lacks %q:\n%s", line, out.String())
		}
	}

	if other := w.report(0, 100, "GravionLabs/other").Defects; other.Faults != 0 || other.Share != nil ||
		len(other.Unknown)+len(other.WithoutCause) != 0 {
		t.Errorf("of another repository: %+v", other)
	}
}
