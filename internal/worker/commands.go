package worker

import "time"

// commandCount measures how long the shell commands of a session ran, as the
// worker reads its events: from a call of the shell tool to its result. Time shared by calls that overlap counts once. Only the ids of the
// calls are kept, nothing of a command or its output.
type commandCount struct {
	// calls says of each call whether it still waits for its result.
	calls map[string]bool
	open  int
	// since is when the first of the open calls was read.
	since time.Time
	total time.Duration
}

// take takes the calls of the shell tool and the results from an event, read at
// the time.
func (c *commandCount) take(e agentEvent, at time.Time) {
	switch {
	case e.Type == eventStepStarted && e.Shell && e.Call != "":
		c.call(e.Call, at)
	case e.Type == eventStepFinished:
		c.result(e.Call, at)
	}
}

func (c *commandCount) call(id string, at time.Time) {
	// A call that is read again is the same call.
	if _, seen := c.calls[id]; seen {
		return
	}
	if c.calls == nil {
		c.calls = map[string]bool{}
	}
	c.calls[id] = true
	if c.open == 0 {
		c.since = at
	}
	c.open++
}

func (c *commandCount) result(id string, at time.Time) {
	// The result of another tool, or one read before.
	if !c.calls[id] {
		return
	}
	c.calls[id] = false
	c.open--
	if c.open == 0 {
		c.total += at.Sub(c.since)
	}
}

// stop ends the calls that have no result when the session ends: they ran
// until then.
func (c *commandCount) stop(at time.Time) {
	for id, open := range c.calls {
		if open {
			c.result(id, at)
		}
	}
}
