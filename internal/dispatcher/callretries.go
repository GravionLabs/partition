package dispatcher

import "time"

// callRetries holds the wait of the calls of one routine that failed, by key.
// Only that routine uses it, so it has no lock. After a restart each call is
// made at once.
type callRetries struct {
	now   func() time.Time
	byKey map[string]retry
}

func newCallRetries(now func() time.Time) callRetries {
	return callRetries{now: now, byKey: map[string]retry{}}
}

// waits says whether it is too early to make the call again.
func (c callRetries) waits(key string) bool {
	return c.now().Before(c.byKey[key].at)
}

// tried sets the wait after a failed call, which doubles each time, and forgets
// it after one that is done.
func (c callRetries) tried(key string, failure error) {
	if failure == nil {
		delete(c.byKey, key)
		return
	}
	wait := min(max(2*c.byKey[key].wait, closeRetry), closeRetryMax)
	c.byKey[key] = retry{at: c.now().Add(wait), wait: wait}
}
