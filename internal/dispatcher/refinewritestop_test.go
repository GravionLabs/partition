package dispatcher

import (
	"errors"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestAStoppedDirectWriteThatCannotBeFinishedSaysWhatItWrote(t *testing.T) {
	t.Parallel()
	const changed = "its title or text was changed after it was written"
	edit := func(i *events.RefinedIssue) { i.Body = "mine" }
	back := func(i *events.RefinedIssue) { i.Title, i.Body = "t1", "b" }
	closing := func(i *events.RefinedIssue) { i.Open = false }
	off := func(e *directEnv) { e.set.write = false }
	for name, c := range map[string]struct {
		version func(int, *protocol.Refinement)
		// stop is the number of writes before the stop.
		stop    int
		between func(*events.RefinedIssue)
		also    func(*directEnv)
		started bool
		reason  string
		parts   []int
	}{
		"a split, edited":                      {threeParts, 2, edit, nil, true, changed, []int{600}},
		"a split, closed":                      {threeParts, 2, closing, nil, true, "it is closed", []int{600}},
		"a split, its old text put back":       {threeParts, 2, back, nil, true, changed, []int{600}},
		"a split, edited and writing off":      {threeParts, 2, edit, off, true, changed, []int{600}},
		"a split without a part yet, edited":   {threeParts, 1, edit, nil, true, changed, nil},
		"a version, edited":                    {nil, 1, edit, nil, true, changed, nil},
		"a version, its old text put back":     {nil, 1, back, nil, true, changed, nil},
		"a version, closed":                    {nil, 1, closing, nil, true, "it is closed", nil},
		"a version that was not there, edited": {nil, 0, edit, nil, false, "its title or text is not the one its version was made from", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// #2 still runs, so that no write is one of the collecting issue.
			e := newDirectEnv(t, 1, 2)
			e.to.Links = map[int]events.SplitContext{1: linked}
			e.to.Fail = func() error {
				if e.to.Writes == c.stop {
					return errors.New("down")
				}
				return nil
			}
			e.finishNext(c.version)
			if len(e.to.Log) != c.stop || e.events(EventRefineWritten) != 0 {
				t.Fatalf("writes %q", e.to.Log)
			}
			e.to.Fail = nil
			e.change(1, c.between)
			if c.also != nil {
				c.also(e)
			}
			left := e.issue(1)
			e.again()

			done := e.records(EventRefineWritten)
			if len(done) != 1 || done[0].Started != c.started || done[0].Reason != c.reason || !slices.Equal(done[0].Parts, c.parts) {
				t.Fatalf("done %+v", done)
			}
			if now := e.issue(1); len(e.to.Log) != c.stop || now.Title != left.Title || now.Body != left.Body {
				t.Errorf("writes %q, %+v", e.to.Log, now)
			}
			says := "not written: " + c.reason
			if c.started {
				says = "written, not finished: " + c.reason
			}
			show, cell := says, says
			if len(c.parts) > 0 {
				show += "; the issues of its other parts: #600"
				cell += "; the issues of its other parts stay open: #600"
			}
			contains(t, e.show(), "), "+show+"\n")
			e.finishNext(nil)
			contains(t, e.body(), "| "+cell+" |")
			e.nothingAccepted()
		})
	}
}
