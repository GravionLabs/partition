package dispatcher

import (
	"errors"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// An older version asked for the write and stopped before it was done. The item
// gets no further event, and neither a tracker that is down nor a missing one
// matters.
func TestAnOpenMirrorOfAnOlderVersionIsDoneWithoutACall(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(*reactEnv){
		"tracker down": func(e *reactEnv) { e.tracker.Fail(errors.New("GitHub is down")) },
		"no tracker":   func(e *reactEnv) { e.reactor.tracker = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newReactEnv(t, ReactorOptions{})
			if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
				t.Fatal(err)
			}
			e.react()
			e.askWrite(7, `{"kind":"mirror","step":"implement"}`)
			if _, err := e.pool.Exec(e.ctx, `UPDATE items SET processed_position = (SELECT max(position) FROM events)`); err != nil {
				t.Fatal(err)
			}
			prepare(e)
			// The second pass finds nothing left to do.
			e.react()
			e.react()
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND key = 'done/write/asked' AND payload->>'kind' = 'mirror'`,
				events.TrackerWriteDone); n != 1 {
				t.Errorf("%d done events, want 1", n)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.TrackerWriteFailed); n != 0 {
				t.Errorf("%d failed writes, want none", n)
			}
			if got := e.writes(); len(got) != 0 {
				t.Errorf("writes %q, want none", got)
			}
		})
	}
}
