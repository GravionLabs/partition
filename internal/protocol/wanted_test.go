package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var answersWithAVersion = map[string]func(Message) string{
	"register.response":  func(m Message) string { return m.(*RegisterResponse).WantedVersion },
	"pull.response":      func(m Message) string { return m.(*PullResponse).WantedVersion },
	"heartbeat.response": func(m Message) string { return m.(*HeartbeatResponse).WantedVersion },
}

func TestOnlyAVersionNumberTravelsToAWorker(t *testing.T) {
	for kind, wanted := range answersWithAVersion {
		for value, ok := range map[any]bool{
			"1.2.3": true, "1.2.3-rc.1": true,
			"": false, "latest": false, "v1.2.3": false, "1.2": false, "1.2.3\n": false, "1.2.3 --force": false, "1.2.3-$(id)": false,
			"1.2.3-../x": false, "https://example.com/1.2.3": false, "1.2.3-" + strings.Repeat("1", 64): false, 1.2: false,
		} {
			answer := sample(t, kind)
			answer["wanted_version"] = value
			m := messages[kind]()
			err := Decode(marshal(t, answer), m)
			if (err == nil) != ok || ok && wanted(m) != value {
				t.Errorf("%s with %v: %q, %v", kind, value, wanted(m), err)
			}
		}
		m := messages[kind]()
		if err := Decode(marshal(t, sample(t, kind)), m); err != nil || wanted(m) != "" {
			t.Errorf("%s without a version: %q, %v", kind, wanted(m), err)
		}
	}
}

// A worker from before the field checks an answer against schemas without it.
func TestAnOlderWorkerTakesAnAnswerWithAWantedVersion(t *testing.T) {
	for kind := range answersWithAVersion {
		file, _, _ := strings.Cut(kind, ".")
		data, err := schema.FS.ReadFile("protocol/" + file + ".schema.json")
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		response := doc["$defs"].(map[string]any)["response"].(map[string]any)
		properties := response["properties"].(map[string]any)
		delete(properties, "wanted_version")
		// Without the references to other definitions the response stands alone.
		for name := range properties {
			properties[name] = map[string]any{}
		}
		older := jsonschema.NewCompiler()
		if err := older.AddResource("older.json", response); err != nil {
			t.Fatal(err)
		}
		compiled, err := older.Compile("older.json")
		if err != nil {
			t.Fatal(err)
		}
		answer := sample(t, kind)
		answer["wanted_version"] = "1.2.3"
		instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(marshal(t, answer)))
		if err != nil {
			t.Fatal(err)
		}
		if err := compiled.Validate(instance); err != nil {
			t.Errorf("an older worker refuses %s: %v", kind, err)
		}
	}
}

func TestARefusedVersionAlwaysFitsTheMessage(t *testing.T) {
	for reason, want := range map[string]string{
		"it is withdrawn":          "it is withdrawn",
		"two\nlines \x1b[2J\xff\t": "two lines [2J?",
		"":                         "",
		strings.Repeat("ü", 600):   strings.Repeat("ü", 499) + "…",
	} {
		refused := NewRefusedVersion("1.2.3", reason)
		if refused.Reason != want {
			t.Errorf("%q became %q", reason, refused.Reason)
		}
		follows := true
		req := RegisterRequest{Header: Header{Version}, Name: "server", Tags: []string{}, Slots: 1,
			Harnesses: []Harness{{Harness: "claude", Accounts: []string{"a"}}}, FollowsVersion: &follows, RefusedVersion: refused}
		if _, err := Encode(&req); err != nil {
			t.Errorf("%q: %v", reason, err)
		}
	}
}
