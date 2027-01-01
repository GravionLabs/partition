// The schema of a stream event is held to the fields a reader is sent.

package dispatcher

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/schema"
)

// samples has for every plain field of dispatcherFields a value of the type the
// dispatcher sends.
var samples = map[string]any{
	"allowed_by": "owner", "feature": 5, "issues": []any{600}, "notes": []any{"n"}, "allowed_paths": []any{"go.mod"},
	"branch": "b", "budget": 3, "by": "owner", "cache_read_tokens": 1,
	"cache_write_tokens": 1, "behind": "o/r#8", "cause": "c", "code": "c", "commit": "abc", "conflict": true,
	"conflicts": 1, "cost_usd": 0.5, "duration_ms": 10, "expires_at": "2030-01-02T10:00:00Z",
	"from": "review", "head": "abc", "head_commit": "abc", "input_tokens": 1,
	"job": 1, "kind": "close", "lease": 1, "limit": 1, "model": "m", "name": "n",
	"new": 2, "note": "n", "number": 1, "old": 1, "outcome": "done", "output_tokens": 1,
	"pull": 3, "reason": "r", "removed": true, "repairs": 1, "repo": repo,
	"at": "2030-01-02T10:00:00Z", "step": "implement", "summary": "s", "tier": "fast", "to": "merge",
	"turns": 2, "until": "2030-01-02T11:00:00Z", "user": "owner", "verdict": "approve",
	"version": "1.1.0",
	"worker":  "mac",
}

// payloadOf is a payload that has every field of f.
func payloadOf(t *testing.T, f fields) map[string]any {
	t.Helper()
	out := map[string]any{}
	for name, below := range f {
		switch {
		case name == "models":
			out[name] = []any{payloadOf(t, below)}
		case below != nil:
			out[name] = payloadOf(t, below)
		default:
			value, ok := samples[name]
			if !ok {
				t.Fatalf("no sample for the field %q", name)
			}
			out[name] = value
		}
	}
	return out
}

func TestTheStreamSendsEveryTypeOfTheDispatcherAsItsSchemaSays(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	e.token("owner", "mac", repo)
	types := slices.Sorted(maps.Keys(dispatcherFields))
	for _, typ := range types {
		var payload any = payloadOf(t, dispatcherFields[typ])
		if typ == events.TrackerWrite {
			payload = map[string]any{"action": payload}
		}
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		e.append(store.SourceDispatcher, typ, typ, "", 0, string(data))
	}

	// The reader validates each message against the schema.
	stream := openStream(t, e.ctx, e.http.Client(), e.http.URL, e.readToken("owner", true), 0)
	for _, typ := range types {
		ev := stream.event()
		for ev.Type != typ {
			ev = stream.event()
		}
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatal(err)
		}
		got, want := slices.Sorted(maps.Keys(data)), slices.Sorted(maps.Keys(dispatcherFields[typ]))
		if !slices.Equal(got, want) {
			t.Errorf("%s: fields %v, want %v", typ, got, want)
		}
	}
}

// The events the store writes, so that the types are those of the dispatcher.
func TestTheStreamSendsASlotLimitAndARemovedSettingAsItsSchemaSays(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	e.worker("owner", "mac", 2, repo)
	if _, err := e.store.LimitSlots(e.ctx, "owner", "mac", 1, start.Add(time.Hour), "owner"); err != nil {
		t.Fatal(err)
	}
	limit := json.RawMessage(`{"usd":10,"time_zone":"UTC"}`)
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, "daily_cost_limit", limit, "owner", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RemoveSetting(e.ctx, store.SettingScope{}, "daily_cost_limit", "owner", nil); err != nil {
		t.Fatal(err)
	}

	stream := openStream(t, e.ctx, e.http.Client(), e.http.URL, e.readToken("owner", true), 0)
	var data map[string]any
	for data["limit"] == nil {
		if err := json.Unmarshal(stream.event().Data, &data); err != nil {
			t.Fatal(err)
		}
	}
	if data["limit"] != float64(1) {
		t.Errorf("limit %v", data["limit"])
	}
	for data["removed"] == nil {
		data = nil
		if err := json.Unmarshal(stream.event().Data, &data); err != nil {
			t.Fatal(err)
		}
	}
	if data["removed"] != true {
		t.Errorf("removed %v", data["removed"])
	}
}

// schemaPaths adds to out the path of every property below a schema.
func schemaPaths(node map[string]any, at string, out map[string]bool) {
	properties, _ := node["properties"].(map[string]any)
	for name, below := range properties {
		out[at+name] = true
		schemaPaths(below.(map[string]any), at+name+".", out)
	}
	if items, ok := node["items"].(map[string]any); ok {
		schemaPaths(items, at, out)
	}
	branches, _ := node["oneOf"].([]any)
	for _, b := range branches {
		schemaPaths(b.(map[string]any), at, out)
	}
}

func fieldPaths(f fields, at string, out map[string]bool) {
	for name, below := range f {
		out[at+name] = true
		fieldPaths(below, at+name+".", out)
	}
}

func TestTheSchemaOfAStreamEventHasTheFieldsOfTheDataAndNoOther(t *testing.T) {
	t.Parallel()
	raw, err := schema.FS.ReadFile("protocol/read-event.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Properties struct {
			Data map[string]any `json:"data"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	inSchema := map[string]bool{}
	schemaPaths(doc.Properties.Data, "", inSchema)

	sent := map[string]bool{}
	for _, f := range dispatcherFields {
		fieldPaths(f, "", sent)
	}
	for _, f := range []fields{itemFields, sessionFields, pullFields, checkFields,
		// What eventData adds to a payload.
		named("lease job role")} {
		fieldPaths(f, "", sent)
	}

	for _, path := range slices.Sorted(maps.Keys(sent)) {
		if !inSchema[path] {
			t.Errorf("the dispatcher sends data.%s, the schema does not allow it", path)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(inSchema)) {
		if !sent[path] {
			t.Errorf("the schema has data.%s, the dispatcher does not send it", path)
		}
	}
}
