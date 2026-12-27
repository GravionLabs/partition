// The event log in the viewer (docs/logs.md): every event is sent after it
// is stored, with a readable line, so that the events of an item stand between
// its log lines. The log in Postgres stays the authority; the viewer is a copy
// for reading and may have gaps.

package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// DefaultViewerEvery is how often the events are looked for without a
	// notification.
	DefaultViewerEvery = 5 * time.Second
	// viewerRetryMax is the longest wait while the viewer takes nothing.
	viewerRetryMax = time.Minute
	// viewerWindow is how old an event may be and still be sent.
	viewerWindow = 24 * time.Hour
	// viewerBatch bounds the events one delivery reads.
	viewerBatch = 200
)

// Viewer takes the lines of events; Deliver returns once it has them.
// *logs.Shipper is one.
type Viewer interface {
	Deliver(ctx context.Context, lines []logs.Line) error
}

// RunViewer sends the events of the log to the viewer until ctx ends, going on
// after the last one sent. An event may be sent twice. It holds no database
// connection while it delivers or waits, so a viewer that is down or slow
// holds up nothing; it is asked again after a growing wait.
func (s *Server) RunViewer(ctx context.Context, viewer Viewer) {
	wait, failing := s.viewerEvery, false
	for ctx.Err() == nil {
		// Taken before the read, so an event committed during it is not missed.
		woken := s.wakeup.wait()
		more, err := s.sendToViewer(ctx, viewer)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !failing {
				s.log.Warn("events not sent to the viewer, tried again", "error", err)
				failing, wait = true, s.viewerEvery
			} else {
				wait = min(2*wait, max(viewerRetryMax, s.viewerEvery))
			}
			woken = nil
		} else {
			if failing {
				s.log.Info("events are sent to the viewer again")
				failing = false
			}
			wait = s.viewerEvery
			if more {
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-woken:
		case <-time.After(wait):
		}
	}
}

// sendToViewer delivers the next events and stores how far it got. It reports
// whether more are waiting.
func (s *Server) sendToViewer(ctx context.Context, viewer Viewer) (bool, error) {
	after, err := s.store.ViewerPosition(ctx)
	if err != nil {
		return false, err
	}
	batch, next, err := s.store.ViewerEvents(ctx, after, s.now().Add(-viewerWindow), viewerBatch)
	if err != nil || next <= after {
		return false, err
	}
	if len(batch) > 0 {
		lines := make([]logs.Line, len(batch))
		for i, ev := range batch {
			lines[i] = viewerLine(ev)
		}
		if err := viewer.Deliver(ctx, lines); err != nil {
			return false, err
		}
	}
	if err := s.store.SetViewerPosition(ctx, next); err != nil {
		return false, err
	}
	return len(batch) == viewerBatch, nil
}

// What of a payload reaches the viewer, by the type of the event. A type that
// is not named here is sent without its payload.
var (
	viewerResultFields = named("job lease outcome summary").
				with("result", named("number head_commit branch commit verdict").
					with("findings", named("text path line"))).
				with("usage", usageFields)

	viewerDispatcherFields = map[string]fields{
		store.EventJobLeased: jobFields, store.EventJobLeaseLost: jobFields, store.EventJobDropped: jobFields,
		store.EventJobResult: viewerResultFields, store.EventJobResultRefused: viewerResultFields,
		"item.step_changed": named("from to"), "item.resumed": named("by"),
		"item.taken_over":    named("by"),
		events.BaseRepair:    named("repo number phase via by"),
		"item.paths_allowed": named("by"), "item.paths_disallowed": named("by"),
		"item.merge_requested": mergeFields, events.MergeWaits: named("pull head behind"), "item.merge_done": named("pull head commit reason base_checks failed_checks base_failed_checks base_ref error allowed_paths allowed_by"),
		"item.merge_refused":       named("pull head commit reason base_checks failed_checks base_failed_checks base_ref error").with("not_started_checks", named("name message")),
		"item.merge_failed":        named("pull head commit reason base_checks failed_checks base_failed_checks base_ref error"),
		"item.pull_read_requested": readFields, "item.pull_read": named("pull head conflict error"),
		"item.conflict_session": fixFields, "item.repair_session": fixFields,
		"item.claimed": named("name until by"), "item.claim_refused": named("name until by"),
		"item.claim_released":   named("name until by"),
		events.TrackerWrite:     writeFields,
		events.TrackerWriteDone: named("kind"), events.TrackerWriteFailed: named("kind error"),
		store.EventTimerSet: timerFields, store.EventTimerFired: timerFields,
		events.FlakyReported:            named("repo check commit issue"),
		events.DependencyReported:       named("repo pull head news issue"),
		events.DependencyAlertsRead:     named("repo at"),
		events.DependencyAlertsReported: named("repo issue alerts"),
		events.CodeScanningRead:         named("repo at"),
		events.CodeScanningDue:          named("repo batch alerts at"),
		events.CodeScanningReported:     named("repo issue batch alerts at"),
		events.SecretScanningRead:       named("repo at"),
		events.SecretScanningOpen:       named("repo at new"),
		events.SyncStopped:              named("repo pull reason budget task proposed"),
		events.SyncCommentDropped:       named("repo pull code"),
		events.RedRevertOpened:          viewerRevertFields,
		events.RedRevertMerged:          viewerRevertFields,
		events.RedRevertDone:            viewerRevertFields,
		events.RedRevertAsked:           viewerRevertFields,
	}

	viewerGitHubFields = map[string]fields{
		events.ItemAccepted: itemFields, events.ItemWithdrawn: itemFields,
		events.PullOpened: viewerPullFields, events.PullHeadChanged: viewerPullFields,
		events.PullMerged: viewerPullFields, events.PullClosed: viewerPullFields,
		events.ChecksCompleted: named("pull head conclusion").with("failed_checks", named("name url")),
		events.BaseRed: named("repo branch commit last_green green_unknown").
			with("failed_checks", named("name url")).with("merges", named("commit pull item")),
		events.BaseGreen:  named("repo branch commit"),
		events.CheckFlaky: named("repo check url commit pull item failed_at"),

		events.ReleaseConflicting: viewerReleaseFields, events.ReleaseClean: viewerReleaseFields,
	}

	viewerRevertFields = named("repo pull item commit revert_pull number reason").with("check", named("name url"))

	viewerReleaseFields = named("repo pull branch head base_branch base")

	viewerPullFields = named("pull head head_ref base_ref")

	// The types of agent-events a worker delivers.
	viewerSessionTypes = map[string]bool{
		"run.started": true, "run.finished": true, "task.started": true, "task.finished": true,
		"step.started": true, "step.finished": true, "progress": true,
		"attention": true, "attention.resolved": true,
		"command.accepted": true, "command.rejected": true, "command.applied": true,
	}
)

// viewerData returns the named fields of the payload of an event.
func viewerData(ev store.StreamEvent) map[string]any {
	var f fields
	switch {
	case strings.HasPrefix(ev.Source, "worker:"):
		if viewerSessionTypes[ev.Type] {
			f = sessionFields
		}
	case ev.Source == store.SourceDispatcher:
		f = viewerDispatcherFields[ev.Type]
	case ev.Source == events.SourceGitHub:
		f = viewerGitHubFields[ev.Type]
	}
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(ev.Payload))
	dec.UseNumber()
	if f == nil || dec.Decode(&payload) != nil {
		return map[string]any{}
	}
	// A request for a tracker write names it in its action.
	if ev.Source == store.SourceDispatcher && ev.Type == events.TrackerWrite {
		payload, _ = payload["action"].(map[string]any)
	}
	return keep(payload, f)
}

// viewerLine is the line of an event. It names item, repo, job, lease and
// worker as the log lines do, so one search finds both.
func viewerLine(ev store.StreamEvent) logs.Line {
	data := viewerData(ev)
	line := map[string]any{
		"position": ev.Position, "source": ev.Source, "type": ev.Type, "key": ev.Key,
	}
	if repo, ok := data["repo"].(string); ok {
		line["repo"] = repo
	}
	if ev.Item != nil {
		line["item"], line["repo"] = ev.Item.String(), ev.Item.Repo
	}
	if name, ok := data["worker"].(string); ok {
		line["worker"] = name
	}
	if n, ok := data["job"].(json.Number); ok {
		line["job"] = jobPrefix + n.String()
	}
	if n, ok := data["lease"].(json.Number); ok {
		line["lease"] = leasePrefix + n.String()
	}
	if worker, ok := strings.CutPrefix(ev.Source, "worker:"); ok {
		_, line["worker"], _ = strings.Cut(worker, "/")
		lease, _, _ := strings.Cut(ev.Key, "/")
		line["lease"] = leasePrefix + lease
		if p, ok := data["partition"].(map[string]any); ok {
			if job, ok := p["job"].(string); ok {
				line["job"] = job
			}
		}
	}
	if len(data) > 0 {
		line["data"] = data
	}
	return logs.Line{Time: ev.Time, Message: viewerMessage(ev.Type, data), Fields: line}
}

// viewerMessage is the readable line of an event, from its named fields only.
func viewerMessage(typ string, data map[string]any) string {
	// text is a field as a part of a line, empty when it is missing.
	text := func(object map[string]any, key string) string {
		switch v := object[key].(type) {
		case string:
			return v
		case json.Number:
			return v.String()
		}
		return ""
	}
	name := strings.NewReplacer(".", " ", "_", " ").Replace(typ)
	detail := ""
	switch typ {
	case "item.step_changed":
		if to := text(data, "to"); to != "" {
			name, detail = "step changed", text(data, "from")+" → "+to
		}
	case events.TrackerWrite:
		if text(data, "kind") == "handover" {
			name, detail = "handover", text(data, "reason")
		} else {
			detail = strings.TrimSpace(text(data, "kind") + " " + text(data, "step"))
		}
	case events.TrackerWriteDone:
		detail = text(data, "kind")
	case events.TrackerWriteFailed, "item.merge_failed", "item.merge_refused", "item.pull_read":
		detail = strings.Trim(text(data, "kind")+" "+text(data, "reason")+" "+text(data, "error"), " ")
	case store.EventJobResult, store.EventJobResultRefused:
		if outcome := text(data, "outcome"); outcome != "" {
			name = "session " + outcome
			if typ == store.EventJobResultRefused {
				name = "refused result: " + name
			}
			var parts []string
			result, _ := data["result"].(map[string]any)
			if verdict := text(result, "verdict"); verdict != "" {
				findings, _ := result["findings"].([]any)
				parts = append(parts, fmt.Sprintf("review says %s, findings: %d", verdict, len(findings)))
			}
			usage, _ := data["usage"].(map[string]any)
			if ms, err := strconv.ParseInt(text(usage, "duration_ms"), 10, 64); err == nil {
				parts = append(parts, (time.Duration(ms) * time.Millisecond).Round(time.Second).String())
			}
			if cost, err := strconv.ParseFloat(text(usage, "cost_usd"), 64); err == nil {
				parts = append(parts, fmt.Sprintf("$%.2f", cost))
			}
			detail = strings.Join(parts, ", ")
		}
	case events.BaseRed, events.BaseGreen:
		detail = strings.TrimSpace(text(data, "branch") + " of " + text(data, "repo"))
	case events.ReleaseConflicting, events.ReleaseClean:
		detail = text(data, "branch") + " into " + text(data, "base_branch") + " of " + text(data, "repo")
	case events.CheckFlaky:
		detail = text(data, "check")
	}
	if detail == "" {
		return name
	}
	return name + ": " + detail
}
