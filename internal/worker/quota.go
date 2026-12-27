package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"
)

// quotaUse is one quota of the login as gh api rate_limit names it. Only these
// numbers leave the worker.
type quotaUse struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
	Reset int64 `json:"reset"`
}

// watchQuota reads the quota of the login of a job, that of its token when
// under has one, now and then every interval, never two readings at a time, and
// adds each to the events of the session. The returned function ends the
// readings; with last it reads once more. The call uses no quota.
func (w *Worker) watchQuota(under context.Context, log *slog.Logger, events *eventLog) (stop func(last bool)) {
	ctx, cancel := context.WithCancel(under)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(w.timing.quota)
		defer ticker.Stop()
		for {
			w.readQuota(ctx, log, events)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func(last bool) {
		cancel()
		<-done
		if last {
			w.readQuota(under, log, events)
		}
	}
}

// readQuota reads the quota once. A failure is not tried again and names no
// output of gh, which can hold the login or a token.
func (w *Worker) readQuota(ctx context.Context, log *slog.Logger, events *eventLog) {
	out, err := tool(ctx, w.timing.quotaTimeout, "", w.repos.gh, "api", "rate_limit")
	if ctx.Err() != nil {
		return // the session ended while gh ran
	}
	if err != nil {
		reason := "gh failed"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "gh took too long"
		}
		log.Warn("quota not read", "reason", reason)
		return
	}
	var answer struct {
		Resources struct {
			Core    *quotaUse `json:"core"`
			GraphQL *quotaUse `json:"graphql"`
		} `json:"resources"`
	}
	read := map[string]any{}
	if json.Unmarshal([]byte(out), &answer) == nil {
		for name, q := range map[string]*quotaUse{"core": answer.Resources.Core, "graphql": answer.Resources.GraphQL} {
			if q != nil && q.Used >= 0 && q.Limit > 0 && q.Reset > 0 {
				read[name] = *q
			}
		}
	}
	if len(read) == 0 {
		log.Warn("quota not read", "reason", "gh answered something else")
		return
	}
	events.emit("partition.quota", "neutral", map[string]any{"partition": read})
}
