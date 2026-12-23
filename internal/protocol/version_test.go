package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestValidVersionAgreesWithTheSchema(t *testing.T) {
	for version, want := range map[string]bool{
		"dev": true, "0.3.0-rc.1+g1234": true, "ü 1": true, strings.Repeat("ü", MaxVersionLength): true,
		"": false, strings.Repeat("1", MaxVersionLength+1): false,
		"1\n": false, "\x00": false, "1\x1b[2J": false, "1\x7f": false, "1\u009b": false,
	} {
		if got := ValidVersion(version); got != want {
			t.Errorf("ValidVersion(%q) = %v, want %v", version, got, want)
		}
		data := marshal(t, map[string]any{"version": version})
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		request := sample(t, "register.request")
		request["version"] = doc["version"]
		var decoded RegisterRequest
		if err := Decode(marshal(t, request), &decoded); (err == nil) != want {
			t.Errorf("decode %q: %v, want valid %v", version, err, want)
		}
	}
}

// A dispatcher from before the field validates a registration against a
// schema without it and drops what it does not know.
func TestAnOlderDispatcherTakesTheVersion(t *testing.T) {
	data, err := schema.FS.ReadFile("protocol/register.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	request := doc["$defs"].(map[string]any)["request"].(map[string]any)
	delete(request["properties"].(map[string]any), "version")
	// Without the references to the common definitions the request stands alone.
	properties := request["properties"].(map[string]any)
	for name := range properties {
		properties[name] = map[string]any{}
	}
	older := jsonschema.NewCompiler()
	if err := older.AddResource("older.json", request); err != nil {
		t.Fatal(err)
	}
	compiled, err := older.Compile("older.json")
	if err != nil {
		t.Fatal(err)
	}
	sent := sample(t, "register.request")
	sent["version"] = "0.3.0"
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(marshal(t, sent)))
	if err != nil {
		t.Fatal(err)
	}
	if err := compiled.Validate(instance); err != nil {
		t.Errorf("an older dispatcher refuses the version: %v", err)
	}
}
