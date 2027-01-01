package protocol

import (
	"strings"
	"testing"
)

func TestTheExchangesCarryTheSettingsOfAWorker(t *testing.T) {
	const settings = `"settings":{"revision":7,"slots":2,"shares":[],"lend":false,"time_limit":"1h","grace":"1m"}`
	for name, tt := range map[string]struct {
		body    string
		message Message
		sent    func(Message) *SentSettings
	}{
		"register": {`{"protocol_version":1,"accepted":true,"user":"a","worker":"b",` + settings + `}`, &RegisterResponse{},
			func(m Message) *SentSettings { return m.(*RegisterResponse).Settings }},
		"pull": {`{"protocol_version":1,"job":null,` + settings + `}`, &PullResponse{},
			func(m Message) *SentSettings { return m.(*PullResponse).Settings }},
		"heartbeat": {`{"protocol_version":1,"status":"lease_lost",` + settings + `}`, &HeartbeatResponse{},
			func(m Message) *SentSettings { return m.(*HeartbeatResponse).Settings }},
	} {
		if err := Decode([]byte(tt.body), tt.message); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := tt.sent(tt.message)
		if got == nil || got.Revision != 7 || *got.Slots != 2 || got.Shares == nil || *got.Lend || *got.Grace != "1m" {
			t.Errorf("%s: %+v", name, got)
		}
		out, err := Encode(tt.message)
		if err != nil || !strings.Contains(string(out), settings) {
			t.Errorf("%s: %s, %v", name, out, err)
		}
	}
	if _, err := Encode(&PullResponse{Header: Header{ProtocolVersion: 1}, Settings: &SentSettings{Revision: -1}}); err == nil {
		t.Error("a negative revision is sent")
	}
}

func TestARegistrationSaysWhatItApplies(t *testing.T) {
	body := func(more string) []byte {
		return []byte(`{"protocol_version":1,"name":"w","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1` + more + `}`)
	}
	var req RegisterRequest
	if err := Decode(body(`,"revision":0,"refused":[{"key":"slots","reason":"`+strings.Repeat("ä", MaxReasonLength)+`"}]`), &req); err != nil {
		t.Fatal(err)
	}
	if req.Revision == nil || *req.Revision != 0 || len(req.Refused) != 1 || req.Refused[0].Key != "slots" {
		t.Errorf("%+v", req)
	}
	var old RegisterRequest
	if err := Decode(body(""), &old); err != nil || old.Revision != nil || old.Refused != nil {
		t.Errorf("%+v, %v", old, err)
	}
	for name, more := range map[string]string{
		"long reason":  `,"refused":[{"key":"slots","reason":"` + strings.Repeat("a", MaxReasonLength+1) + `"}]`,
		"no reason":    `,"refused":[{"key":"slots"}]`,
		"control byte": `,"refused":[{"key":"slots","reason":"a\u0000"}]`,
		"no key":       `,"refused":[{"key":"","reason":"a"}]`,
		"revision":     `,"revision":-1`,
	} {
		if err := Decode(body(more), &RegisterRequest{}); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheSettingsOfWorkersHaveASchema(t *testing.T) {
	for name, body := range map[string]string{
		"defaults": `{"name":"worker_defaults","revision":0,"value":{"slots":2,"shares":[{"repo":"o/r","slots":1}],"lend":true}}`,
		"worker":   `{"name":"worker","user":"a","worker":"b","revision":1,"value":{"shares":[{"repo":"o/r","slots":1}]}}`,
		"removal":  `{"name":"worker","user":"a","worker":"b","revision":1,"value":null}`,
	} {
		if _, err := DecodeSettingChange([]byte(body)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, body := range map[string]string{
		"defaults of one":  `{"name":"worker_defaults","user":"a","worker":"b","revision":0,"value":null}`,
		"worker of nobody": `{"name":"worker","revision":0,"value":null}`,
		"clones":           `{"name":"worker","user":"a","worker":"b","revision":0,"value":{"repositories":"{owner}/{repo}"}}`,
		"worktrees":        `{"name":"worker","user":"a","worker":"b","revision":0,"value":{"worktree_dir":"w"}}`,
		"unknown key":      `{"name":"worker","user":"a","worker":"b","revision":0,"value":{"tags":[]}}`,
	} {
		if _, err := DecodeSettingChange([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

// Neither side closes an object of the exchange, so each may send what the other
// does not know, as the models and the paths of the version before.
func TestAnUnknownFieldOfTheExchangeIsNotRefused(t *testing.T) {
	var req RegisterRequest
	body := `{"protocol_version":1,"name":"w","tags":[],"harnesses":[{"harness":"claude","accounts":["a"],` +
		`"models":["opus"],"tiers":["standard"],"efforts":["high"],"later":1}],"slots":1,"max_slots":4}`
	if err := Decode([]byte(body), &req); err != nil {
		t.Fatalf("an unknown field of a harness is refused: %v", err)
	}
	var resp PullResponse
	body = `{"protocol_version":1,"job":null,"settings":{"revision":1,"repositories":"{owner}/{repo}","worktree_dir":"w","slots":2,` +
		`"tiers":{"claude":{"standard":{"model":"opus","effort":"high","later":1}}}}}`
	if err := Decode([]byte(body), &resp); err != nil {
		t.Fatalf("an unknown field of the settings is refused: %v", err)
	}
	if h := req.Harnesses[0]; h.Harness != "claude" || len(h.Tiers) != 1 || len(h.Efforts) != 1 {
		t.Errorf("%+v", h)
	}
	if *resp.Settings.Slots != 2 || resp.Settings.Tiers["claude"]["standard"].Effort != "high" {
		t.Errorf("%+v", resp.Settings)
	}
}

// A worker of the version before reads a key it does not know this way.
func TestASettingAWorkerDoesNotKnowIsLeftOut(t *testing.T) {
	var got PullResponse
	body := `{"protocol_version":1,"job":null,"settings":{"revision":7,"slots":2,"not_yet_known":true}}`
	if err := Decode([]byte(body), &got); err != nil || got.Settings == nil || *got.Settings.Slots != 2 {
		t.Errorf("%+v, %v", got.Settings, err)
	}
}
