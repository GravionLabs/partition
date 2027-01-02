package dispatcher

import (
	"sync"
	"time"
)

// refineReads holds when the issues of each refine run were last read. The
// routine refine notes it, and what changes a run clears it, also the routine
// accept: then the collecting issue is read and written at once.
type refineReads struct {
	mu sync.Mutex
	at map[string]time.Time
}

// last is when the issues of the run were read, zero when they are to be read
// at once.
func (r *refineReads) last(run *refineRun) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.at[run.name()]
}

func (r *refineReads) note(run *refineRun, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at == nil {
		r.at = map[string]time.Time{}
	}
	r.at[run.name()] = at
}

func (r *refineReads) clear(run *refineRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.at, run.name())
}
