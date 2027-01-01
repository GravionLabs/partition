// What of a payload reaches a reader: only the fields named here, those present
// in the event (amendment of ADR 0004). Payloads of agent-events can name paths
// and commands of a session, so nothing is carried whole.

package dispatcher

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// fields names the keys of an object that are kept. A nil value keeps a scalar
// or a list of scalars; else it names the keys of the object, or of each object
// of a list, below the key.
type fields map[string]fields

func named(names string) fields {
	f := fields{}
	for _, name := range strings.Fields(names) {
		f[name] = nil
	}
	return f
}

// with adds keys that hold objects.
func (f fields) with(key string, below fields) fields {
	f[key] = below
	return f
}

var (
	itemFields  = named("number required_tags waiting tier")
	jobFields   = named("job lease worker expires_at tier")
	mergeFields = named("pull head commit reason")
	readFields  = named("pull head conflict")
	fixFields   = named("pull head conflicts repairs budget cause reason")
	claimFields = named("name until")
	timerFields = named("name at")
	writeFields = named("kind step reason pull")

	usageFields  = named("duration_ms turns cost_usd").with("models", named("model input_tokens output_tokens cache_read_tokens cache_write_tokens cost_usd"))
	resultFields = named("job lease outcome summary").
			with("result", named("number head_commit branch commit verdict")).
			with("usage", usageFields)

	sessionFields = named("v seq ts run tone needsYou outcome done total").
			with("agent", named("harness model")).
			with("step", named("name n total")).
			with("partition", named("job lease item"))

	pullFields  = named("pull head head_ref base_ref")
	checkFields = named("pull head conclusion")

	dispatcherFields = map[string]fields{
		"job.leased": jobFields, "job.lease_lost": jobFields, "job.dropped": jobFields,
		"job.result": resultFields, "job.result_refused": resultFields,
		"item.step_changed":      named("from to"),
		flow.EventSolveRequested: named("by note"), flow.EventSolveEnded: named("by outcome step"),
		"item.merge_requested": mergeFields, "item.merge_done": named("pull head commit reason allowed_paths allowed_by"),
		"item.merge_refused": mergeFields, "item.merge_failed": mergeFields,
		"item.merge_held": mergeFields, events.MergeWaits: named("pull head behind"),
		"item.paths_allowed": named("by"), "item.paths_disallowed": named("by"),
		"dispatch.paused": named("repo kind reason by"), "dispatch.unpaused": named("repo by"),
		"worker.slots_limited": named("user worker limit until by"), "worker.slots_unlimited": named("user worker by"),
		"worker.added": named("user worker by"), "worker.token_replaced": named("user worker by"),
		"worker.removed":           named("user worker by"),
		store.EventUpdateRequested: named("version by"), store.EventUpdateStopped: named("version user worker reason"),
		store.EventUpdateStarted: named("version from by"), store.EventUpdateEnded: named("version from by reason"),
		store.EventUpdateAsked:     named("version user worker"),
		"setting.changed":          named("repo user worker name old new removed by"),
		"priority.changed":         named("repo number old new by reason"),
		"item.pull_read_requested": readFields, "item.pull_read": readFields,
		"item.conflict_session": fixFields, "item.repair_session": fixFields,
		"item.claimed": claimFields, "item.claim_refused": claimFields, "item.claim_released": claimFields,
		// Only a request has the action, and with it the code of a handover.
		"tracker.write": named("kind step reason code pull"), "tracker.write_done": writeFields, "tracker.write_failed": writeFields,
		"timer.set": timerFields, "timer.fired": timerFields,
		EventBreakdownDue: named("feature"), EventBreakdownWritten: named("feature issues notes"),
		EventBreakdownSkipped: named("feature issues reason"),
	}
)

// fieldsOf returns the fields of an event by its source and type, nil for one
// that is not named.
func fieldsOf(source, typ string) fields {
	switch {
	case strings.HasPrefix(source, "worker:"):
		return sessionFields
	case source == store.SourceDispatcher:
		return dispatcherFields[typ]
	case source == events.SourceGitHub:
		switch {
		case typ == "item.accepted" || typ == "item.withdrawn":
			return itemFields
		case strings.HasPrefix(typ, "pull_request."):
			return pullFields
		case typ == "checks.completed":
			return checkFields
		}
	}
	return nil
}

// eventData returns the data of the message of an event.
func eventData(ev store.StreamEvent) json.RawMessage {
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(ev.Payload))
	dec.UseNumber()
	if dec.Decode(&payload) != nil {
		return json.RawMessage(`{}`)
	}
	// A request for a tracker write names it in its action.
	if ev.Source == store.SourceDispatcher && ev.Type == events.TrackerWrite {
		payload, _ = payload["action"].(map[string]any)
	}
	kept := keep(payload, fieldsOf(ev.Source, ev.Type))
	// What the payload does not say: the session of a worker's event, and the
	// role of a leased job.
	if ev.Lease != 0 {
		kept["lease"], kept["job"] = ev.Lease, ev.Job
	}
	if ev.Role != "" {
		kept["role"] = ev.Role
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return data
}

func keep(object map[string]any, f fields) map[string]any {
	out := map[string]any{}
	for key, below := range f {
		value, ok := object[key]
		if !ok {
			continue
		}
		if below == nil {
			if scalars(value) {
				out[key] = value
			}
			continue
		}
		switch v := value.(type) {
		case map[string]any:
			out[key] = keep(v, below)
		case []any:
			list := []any{}
			for _, e := range v {
				if o, ok := e.(map[string]any); ok {
					list = append(list, keep(o, below))
				}
			}
			out[key] = list
		case nil:
			out[key] = nil
		}
	}
	return out
}

// scalars reports whether a value is a scalar or a list of scalars.
func scalars(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		return false
	case []any:
		for _, e := range v {
			switch e.(type) {
			case map[string]any, []any:
				return false
			}
		}
	}
	return true
}
