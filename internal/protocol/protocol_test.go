package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/schema"
)

var messages = map[string]func() Message{
	"register.request":   func() Message { return &RegisterRequest{} },
	"register.response":  func() Message { return &RegisterResponse{} },
	"pull.request":       func() Message { return &PullRequest{} },
	"pull.response":      func() Message { return &PullResponse{} },
	"heartbeat.request":  func() Message { return &HeartbeatRequest{} },
	"heartbeat.response": func() Message { return &HeartbeatResponse{} },
	"events.request":     func() Message { return &EventsRequest{} },
	"events.response":    func() Message { return &EventsResponse{} },
	"result.request":     func() Message { return &ResultRequest{} },
	"result.response":    func() Message { return &ResultResponse{} },
	"token.request":      func() Message { return &TokenRequest{} },
	"token.response":     func() Message { return &TokenResponse{} },
}

type example struct {
	kind, shape string
	body        []byte
}

var fence = regexp.MustCompile("(?ms)^```json([^\n]*)\n(.*?)^```$")

func examples(t *testing.T) []example {
	t.Helper()
	doc, err := os.ReadFile("../../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	var found []example
	for _, match := range fence.FindAllStringSubmatch(string(doc), -1) {
		info := append(strings.Fields(match[1]), "", "")
		found = append(found, example{kind: info[0], shape: info[1], body: []byte(match[2])})
	}
	return found
}

// sample returns the first documented example of a kind as a generic object.
func sample(t *testing.T, kind string) map[string]any {
	t.Helper()
	for _, e := range examples(t) {
		if e.kind == kind {
			var object map[string]any
			if err := json.Unmarshal(e.body, &object); err != nil {
				t.Fatal(err)
			}
			return object
		}
	}
	t.Fatalf("no example %s", kind)
	return nil
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDocumentedExamplesRoundTrip(t *testing.T) {
	seen := map[string]bool{}
	shapes := map[string]bool{}
	for i, e := range examples(t) {
		create, ok := messages[e.kind]
		if !ok {
			t.Errorf("example %d: unknown kind %q", i, e.kind)
			continue
		}
		seen[e.kind] = true
		first := create()
		if err := Decode(e.body, first); err != nil {
			t.Errorf("example %d (%s): %v", i, e.kind, err)
			continue
		}
		encoded, err := Encode(first)
		if err != nil {
			t.Errorf("example %d (%s): encode: %v", i, e.kind, err)
			continue
		}
		// Nothing of the example is lost or added by the Go type.
		var documented, got any
		if err := errors.Join(json.Unmarshal(e.body, &documented), json.Unmarshal(encoded, &got)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(documented, got) {
			t.Errorf("example %d (%s): got %s", i, e.kind, encoded)
		}
		if r, ok := first.(*ResultRequest); ok {
			shapes[e.shape] = true
			if err := ValidateResult(e.shape, r.Result); err != nil {
				t.Errorf("example %d: %v", i, err)
			}
		}
	}
	if want, got := slices.Sorted(maps.Keys(messages)), slices.Sorted(maps.Keys(seen)); !slices.Equal(want, got) {
		t.Errorf("documented kinds %v, want %v", got, want)
	}
	if want, got := []string{"candidate_report", "commits", "pull_request", "report", "verdict"}, slices.Sorted(maps.Keys(shapes)); !slices.Equal(want, got) {
		t.Errorf("documented result shapes %v, want %v", got, want)
	}
}

func TestDecodedJob(t *testing.T) {
	var r PullResponse
	for _, e := range examples(t) {
		if e.kind == "pull.response" && bytes.Contains(e.body, []byte("job_id")) {
			if err := Decode(e.body, &r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if r.Job == nil || r.Job.FencingToken != 31 || r.Job.User != "alice" || r.Job.Session.ResultSchema != ResultPullRequest {
		t.Fatalf("job: %+v", r.Job)
	}
}

func TestUnknownFieldsAreIgnored(t *testing.T) {
	for kind, create := range messages {
		object := sample(t, kind)
		plain := create()
		if err := Decode(marshal(t, object), plain); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		object["added_later"] = map[string]any{"x": 1}
		extended := create()
		if err := Decode(marshal(t, object), extended); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if !reflect.DeepEqual(plain, extended) {
			t.Errorf("%s: an unknown field changed the message", kind)
		}
	}
}

func TestFieldNamesAreCaseSensitive(t *testing.T) {
	var r HeartbeatRequest
	data := `{"protocol_version":1,"lease_id":"a","Lease_ID":"b","fencing_token":1,"Fencing_Token":"x","note":""}`
	if err := Decode([]byte(data), &r); err != nil {
		t.Fatal(err)
	}
	if r.LeaseID != "a" || r.FencingToken != 1 {
		t.Errorf("got %+v", r)
	}
}

func TestMissingRequiredFieldsAreRefused(t *testing.T) {
	required := map[string][]string{
		"register.request":   {"protocol_version", "name", "tags", "harnesses", "slots"},
		"register.response":  {"protocol_version", "accepted", "user", "worker"},
		"pull.request":       {"protocol_version", "free_slots", "accounts"},
		"pull.response":      {"protocol_version", "job"},
		"heartbeat.request":  {"protocol_version", "lease_id", "fencing_token", "note"},
		"heartbeat.response": {"protocol_version", "status", "lease_expires_at"},
		"events.request":     {"protocol_version", "lease_id", "fencing_token", "events"},
		"events.response":    {"protocol_version", "status", "accepted"},
		"result.request":     {"protocol_version", "lease_id", "fencing_token", "outcome", "result", "summary"},
		"result.response":    {"protocol_version", "status"},
	}
	for kind, fields := range required {
		for _, field := range fields {
			object := sample(t, kind)
			delete(object, field)
			if err := Decode(marshal(t, object), messages[kind]()); err == nil {
				t.Errorf("%s without %s: accepted", kind, field)
			}
		}
	}
}

func TestMissingFieldsOfAJobAreRefused(t *testing.T) {
	const full = `{"protocol_version":1,"job":{"job_id":"j","lease_id":"l","fencing_token":1,
		"lease_expires_at":"2026-12-19T10:00:00Z","user":"u","session":{"repo":"o/r","item":"1","role":"x",
		"prompt":"p","ref":"b","base":"main","tier":"t","harness":"h","result_schema":"commits"}}}`
	if err := Decode([]byte(full), &PullResponse{}); err != nil {
		t.Fatalf("without the optional model: %v", err)
	}
	for field, inSession := range map[string]bool{
		"job_id": false, "lease_id": false, "fencing_token": false, "lease_expires_at": false, "user": false, "session": false,
		"repo": true, "item": true, "role": true, "prompt": true, "ref": true, "base": true, "tier": true, "harness": true, "result_schema": true,
	} {
		var object map[string]any
		if err := json.Unmarshal([]byte(full), &object); err != nil {
			t.Fatal(err)
		}
		target := object["job"].(map[string]any)
		if inSession {
			target = target["session"].(map[string]any)
		}
		delete(target, field)
		if err := Decode(marshal(t, object), &PullResponse{}); err == nil {
			t.Errorf("job without %s: accepted", field)
		}
	}
}

func TestInvalidMessagesAreRefused(t *testing.T) {
	for name, test := range map[string]struct {
		kind, body string
	}{
		"not JSON":                 {"result.response", `{`},
		"limit without reset time": {"pull.request", `{"protocol_version":1,"free_slots":0,"accounts":[{"harness":"h","account":"a","at_limit":true}]}`},
		"empty list of repos":      {"pull.request", `{"protocol_version":1,"free_slots":1,"accounts":[],"repos":[]}`},
		"negative slots":           {"pull.request", `{"protocol_version":1,"free_slots":-1,"accounts":[]}`},
		"refusal without reason":   {"register.response", `{"protocol_version":1,"accepted":false}`},
		"unknown refusal reason":   {"register.response", `{"protocol_version":1,"accepted":false,"reason":"busy"}`},
		"fencing token zero":       {"heartbeat.request", `{"protocol_version":1,"lease_id":"l","fencing_token":0,"note":""}`},
		"long note":                {"heartbeat.request", `{"protocol_version":1,"lease_id":"l","fencing_token":1,"note":"` + strings.Repeat("a", 201) + `"}`},
		"bad time":                 {"heartbeat.response", `{"protocol_version":1,"status":"ok","lease_expires_at":"soon"}`},
		"unknown status":           {"result.response", `{"protocol_version":1,"status":"maybe"}`},
		"unknown outcome":          {"result.request", `{"protocol_version":1,"lease_id":"l","fencing_token":1,"outcome":"done","summary":"x."}`},
		"empty batch":              {"events.request", `{"protocol_version":1,"lease_id":"l","fencing_token":1,"events":[]}`},
	} {
		if err := Decode([]byte(test.body), messages[test.kind]()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOtherProtocolVersion(t *testing.T) {
	for kind, create := range messages {
		object := sample(t, kind)
		object["protocol_version"] = 2
		var versionError *VersionError
		if err := Decode(marshal(t, object), create()); !errors.As(err, &versionError) || versionError.Got != 2 {
			t.Errorf("%s: %v", kind, err)
		}
	}
	var refusal RegisterResponse
	if err := Decode([]byte(`{"protocol_version":2,"accepted":false,"reason":"protocol_version"}`), &refusal); err != nil {
		t.Fatal(err)
	}
	if refusal.Reason != ReasonProtocolVersion {
		t.Errorf("reason %q", refusal.Reason)
	}
}

func TestEncodeRefusesAnInvalidMessage(t *testing.T) {
	if _, err := Encode(&HeartbeatRequest{Header: Header{ProtocolVersion: Version}}); err == nil {
		t.Error("a heartbeat without a lease was encoded")
	}
}

func TestReposOfAPull(t *testing.T) {
	r := PullRequest{Header: Header{Version}, FreeSlots: 1, Accounts: []Account{}}
	if data, err := Encode(&r); err != nil || bytes.Contains(data, []byte("repos")) {
		t.Errorf("without repos: %s, %v", data, err)
	}
	r.Repos = []string{}
	if _, err := Encode(&r); err == nil {
		t.Error("an empty list of repos was encoded")
	}
	r.Repos = []string{"o/r"}
	var got PullRequest
	data, err := Encode(&r)
	if err == nil {
		err = Decode(data, &got)
	}
	if err != nil || !slices.Equal(got.Repos, r.Repos) {
		t.Errorf("repos %v, %v", got.Repos, err)
	}
}

func TestResultWithoutResultObject(t *testing.T) {
	for _, outcome := range []Outcome{OutcomeFailed, OutcomeCancelled} {
		r := ResultRequest{Header: Header{Version}, Lease: Lease{"l", 1}, Outcome: outcome, Summary: "Stopped."}
		if _, err := Encode(&r); err != nil {
			t.Errorf("%s: %v", outcome, err)
		}
	}
}

func TestSummaryHasAtMostThreeSentences(t *testing.T) {
	for summary, valid := range map[string]bool{
		"Done":                                true,
		"One. Two! Three?":                    true,
		"One. Two. Three":                     true,
		"Updated go.mod to v6.0.3. Green. Ok": true,
		"Wait... what?! Fine.":                true,
		"One. Two. Three. Four.":              false,
		"One. Two. Three. Four":               false,
		"One!\nTwo?\nThree.\nFour.":           false,
		"":                                    false,
	} {
		object := sample(t, "result.request")
		object["summary"] = summary
		if err := Decode(marshal(t, object), &ResultRequest{}); (err == nil) != valid {
			t.Errorf("%q: valid %t, error %v", summary, valid, err)
		}
	}
}

func TestValidateResult(t *testing.T) {
	const commit = `"0123456789012345678901234567890123456789"`
	for name, test := range map[string]struct {
		shape, body string
		valid       bool
	}{
		"approve":          {ResultVerdict, `{"verdict":"approve","commit":` + commit + `,"findings":[]}`, true},
		"unknown field":    {ResultCommits, `{"branch":"b","head_commit":` + commit + `,"more":1}`, true},
		"other verdict":    {ResultVerdict, `{"verdict":"maybe","commit":` + commit + `,"findings":[]}`, false},
		"no findings":      {ResultVerdict, `{"verdict":"approve","commit":` + commit + `}`, false},
		"finding, no text": {ResultVerdict, `{"verdict":"changes","commit":` + commit + `,"findings":[{}]}`, false},
		"evidence":         {ResultVerdict, `{"verdict":"approve","commit":` + commit + `,"findings":[],"evidence":[{"criterion":"1","met":true,"test":"TestA"}]}`, true},
		// The dispatcher never refuses a result for its evidence: the worker
		// would drop it, and nobody would learn of the verdict.
		"evidence as a text":  {ResultVerdict, `{"verdict":"approve","commit":` + commit + `,"findings":[],"evidence":"all met"}`, true},
		"evidence incomplete": {ResultVerdict, `{"verdict":"approve","commit":` + commit + `,"findings":[],"evidence":[{"met":"yes"}]}`, true},
		"short commit":        {ResultPullRequest, `{"number":1,"head_commit":"abc123"}`, false},
		"no number":           {ResultPullRequest, `{"head_commit":` + commit + `}`, false},
		"blocked":             {ResultPullRequest, `{"blocked":"the issue says to stop"}`, true},
		"blocked, longest":    {ResultPullRequest, `{"blocked":"` + strings.Repeat("ä", 2000) + `"}`, true},
		"blocked, too long":   {ResultPullRequest, `{"blocked":"` + strings.Repeat("ä", 2001) + `"}`, false},
		"blocked, empty":      {ResultPullRequest, `{"blocked":""}`, false},
		"blocked, blank":      {ResultPullRequest, `{"blocked":" \n"}`, false},
		"blocked, no text":    {ResultPullRequest, `{"blocked":true}`, false},
		"blocked, conflicts":  {ResultPullRequest, `{"blocked":"why","conflict_files":["a.go"]}`, true},
		"blocked and both":    {ResultPullRequest, `{"blocked":"why","number":1,"head_commit":` + commit + `}`, false},
		"blocked and number":  {ResultPullRequest, `{"blocked":"why","number":1}`, false},
		"blocked and commit":  {ResultPullRequest, `{"blocked":"why","head_commit":` + commit + `}`, false},
		"neither":             {ResultPullRequest, `{}`, false},
		"no branch":           {ResultCommits, `{"head_commit":` + commit + `}`, false},
		"unknown shape":       {"poem", `{}`, false},
		"path is not a shape": {"../common", `{}`, false},
	} {
		if err := ValidateResult(test.shape, []byte(test.body)); (err == nil) != test.valid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The shape of the evidence is described, for workers and sessions in any
// language, beside the field that does not enforce it.
func TestTheShapeOfTheEvidence(t *testing.T) {
	for body, valid := range map[string]bool{
		`[{"criterion":"1","met":true,"test":"TestA","path":"a.go","symbol":"A","note":"n"}]`: true,
		`[{"criterion":"1","met":false,"path":"a.go"}]`:                                       true,
		`[{"criterion":"1","met":true}]`:                                                      false,
		`[{"criterion":"1","test":"TestA"}]`:                                                  false,
		`[{"met":true,"test":"TestA"}]`:                                                       false,
		`"all met"`:                                                                           false,
	} {
		if _, err := check("result-verdict.schema.json#/$defs/evidence", []byte(body)); (err == nil) != valid {
			t.Errorf("%s: valid %t, error %v", body, valid, err)
		}
	}
	data := marshal(t, []Evidence{{Criterion: "1", Met: true, Test: "TestA", Path: "a.go", Symbol: "A", Note: "n"}})
	if _, err := check("result-verdict.schema.json#/$defs/evidence", data); err != nil {
		t.Errorf("the Go type gives %s: %v", data, err)
	}
}

// The shape of the faults is described and not enforced, like the evidence.
func TestTheShapeOfTheFaults(t *testing.T) {
	for body, valid := range map[string]bool{
		`[]`: true,
		`[{"title":"TestA is flaky","check":"go","run":"https://x/1","error":"timeout","issue":4}]`: true,
		`[{"check":"go"}]`:               false,
		`[{"title":"a","issue":"soon"}]`: false,
	} {
		if _, err := check("result-verdict.schema.json#/$defs/faults", []byte(body)); (err == nil) != valid {
			t.Errorf("%s: valid %t, error %v", body, valid, err)
		}
		if _, err := check("result-verdict.schema.json", []byte(`{"verdict":"approve","commit":"`+strings.Repeat("a", 40)+`","findings":[],"faults":`+body+`}`)); err != nil {
			t.Errorf("a verdict with the faults %s is refused: %v", body, err)
		}
	}
	data := marshal(t, []RepairFault{{Title: "a", Check: "b", Run: "c", Error: "d", Issue: 4}})
	if _, err := check("result-verdict.schema.json#/$defs/faults", data); err != nil {
		t.Errorf("the Go type gives %s: %v", data, err)
	}
}

func TestEventsAreValidated(t *testing.T) {
	const base = `"v":1,"seq":1,"ts":"2026-12-19T10:00:00Z","run":"r","tone":"neutral"`
	decode := func(events ...string) error {
		entries := make([]string, len(events))
		for i, event := range events {
			entries[i] = `{"id":"` + string(rune('a'+i)) + `","event":` + event + `}`
		}
		body := `{"protocol_version":1,"lease_id":"l","fencing_token":1,"events":[` + strings.Join(entries, ",") + `]}`
		return Decode([]byte(body), &EventsRequest{})
	}
	for name, test := range map[string]struct {
		event string
		valid bool
	}{
		"unknown type":                  {`{` + base + `,"type":"other.thing","extra":1}`, true},
		"core field missing":            {`{"v":1,"seq":1,"ts":"2026-12-19T10:00:00Z","run":"r","type":"x"}`, false},
		"bad time":                      {`{"v":1,"seq":1,"ts":"now","run":"r","tone":"info","type":"x"}`, false},
		"step without step":             {`{` + base + `,"type":"step.started"}`, false},
		"profile not declared":          {`{` + base + `,"type":"run.started","profiles":[],"host":{}}`, false},
		"job without item":              {`{` + base + `,"type":"partition.job","partition":{"job":"j","lease":"l"}}`, false},
		"job without object":            {`{` + base + `,"type":"partition.job"}`, false},
		"core event with profile field": {`{` + base + `,"type":"step.started","step":{"name":"n"},"partition":{"job":"j"}}`, false},
		"too long":                      {`{` + base + `,"type":"x","pad":"` + strings.Repeat("a", maxEventBytes) + `"}`, false},
	} {
		if err := decode(test.event); (err == nil) != test.valid {
			t.Errorf("%s: %v", name, err)
		}
	}
	twice := `{"protocol_version":1,"lease_id":"l","fencing_token":1,"events":[{"id":"a","event":{` + base + `,"type":"x"}},{"id":"a","event":{` + base + `,"type":"x"}}]}`
	if err := Decode([]byte(twice), &EventsRequest{}); err == nil {
		t.Error("an id twice in one batch was accepted")
	}
}

func TestPinnedCoreSchema(t *testing.T) {
	version, err := schema.FS.ReadFile("agent-events/VERSION")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(version)); got != "v0.4.2" {
		t.Errorf("version %q", got)
	}
}

// A session of a worker of the version before may still write a reproduction,
// which nothing reads any more: no shape of it refuses a result.
func TestAResultIsNeverRefusedForARemovedField(t *testing.T) {
	const commit = `"0123456789012345678901234567890123456789"`
	for name, field := range map[string]string{
		"none":          "",
		"a test":        `,"reproduction":{"test":"T","command":"c","failure":"f"}`,
		"another shape": `,"reproduction":"T fails"`,
	} {
		body := []byte(`{"number":1,"head_commit":` + commit + field + `}`)
		if err := ValidateResult(ResultPullRequest, body); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		req := marshal(t, ResultRequest{Header: Header{ProtocolVersion: Version}, Lease: Lease{LeaseID: "l", FencingToken: 1},
			Outcome: OutcomeSucceeded, Result: body, Summary: "Done."})
		var got ResultRequest
		if err := Decode(req, &got); err != nil || bytes.Contains(got.Result, []byte("reproduction")) != (field != "") {
			t.Errorf("%s: %s, %v", name, got.Result, err)
		}
	}
}

func TestTheEffortOfAResultIsOptional(t *testing.T) {
	body := func(usage string) []byte {
		return []byte(`{"protocol_version":1,"lease_id":"l","fencing_token":1,"outcome":"failed","summary":"x.","usage":` + usage + `}`)
	}
	for usage, want := range map[string]string{
		`{"effort":"high"}`: "high",
		`{"turns":1}`:       "",
		// As a dispatcher that does not know a field of the usage reads it.
		`{"turns":1,"unknown":"high"}`: "",
	} {
		var r ResultRequest
		if err := Decode(body(usage), &r); err != nil || r.Usage == nil || r.Usage.Effort != want {
			t.Errorf("%s: %v, %+v", usage, err, r.Usage)
		}
	}
	for _, usage := range []string{`{"effort":""}`, `{"effort":3}`} {
		if err := Decode(body(usage), &ResultRequest{}); err == nil {
			t.Errorf("%s: accepted", usage)
		}
	}
}

func TestTheCommandTimeOfAResultIsOptional(t *testing.T) {
	body := func(usage string) []byte {
		return []byte(`{"protocol_version":1,"lease_id":"l","fencing_token":1,"outcome":"failed","summary":"x.","usage":` + usage + `}`)
	}
	var with ResultRequest
	if err := Decode(body(`{"commands":3,"command_ms":0}`), &with); err != nil || with.Usage == nil ||
		with.Usage.Commands == nil || *with.Usage.Commands != 3 || with.Usage.CommandMS == nil || *with.Usage.CommandMS != 0 {
		t.Errorf("with: %v, %+v", err, with.Usage)
	}
	var without ResultRequest
	if err := Decode(body(`{"duration_ms":5}`), &without); err != nil || without.Usage.Commands != nil || without.Usage.CommandMS != nil {
		t.Errorf("without: %v, %+v", err, without.Usage)
	}
	// Unknown is left out, not written as 0.
	if data := marshal(t, without); bytes.Contains(data, []byte("command")) {
		t.Errorf("written: %s", data)
	}
	for _, usage := range []string{`{"commands":-1}`, `{"command_ms":-1}`, `{"commands":"3"}`, `{"command_ms":1.5}`} {
		if err := Decode(body(usage), &ResultRequest{}); err == nil {
			t.Errorf("%s: accepted", usage)
		}
	}
}

func TestTheKeptWorktreesOfARegistrationAreOptional(t *testing.T) {
	message := func(fields string) []byte {
		return []byte(`{"protocol_version":1,"name":"n","tags":[],"harnesses":[{"harness":"h","accounts":["a"]}],"slots":1` + fields + `}`)
	}
	var without RegisterRequest
	if err := Decode(message(""), &without); err != nil || without.KeptWorktrees != nil || without.KeptBytes != nil {
		t.Errorf("without: %+v, %v", without, err)
	}
	var none RegisterRequest
	if err := Decode(message(`,"kept_worktrees":0,"kept_bytes":0`), &none); err != nil ||
		none.KeptWorktrees == nil || none.KeptBytes == nil {
		t.Fatalf("zero: %+v, %v", none, err)
	}
	// Zero is said, not left out.
	data, err := Encode(&none)
	if err != nil || !strings.Contains(string(data), `"kept_worktrees":0`) || !strings.Contains(string(data), `"kept_bytes":0`) {
		t.Errorf("encoded %s, %v", data, err)
	}
	for _, fields := range []string{`,"kept_worktrees":-1`, `,"kept_bytes":-1`, `,"kept_bytes":"1"`} {
		if err := Decode(message(fields), &RegisterRequest{}); err == nil {
			t.Errorf("%s: accepted", fields)
		}
	}
}

func TestTheStartTokensOfAUsageAreOptional(t *testing.T) {
	body := func(usage string) []byte {
		return []byte(`{"protocol_version":1,"lease_id":"l","fencing_token":1,"outcome":"failed","summary":"x.","usage":` + usage + `}`)
	}
	var with, without ResultRequest
	if err := Decode(body(`{"start_tokens":0}`), &with); err != nil || with.Usage == nil ||
		with.Usage.StartTokens == nil || *with.Usage.StartTokens != 0 {
		t.Errorf("with: %v, %+v", err, with.Usage)
	}
	if err := Decode(body(`{"duration_ms":5}`), &without); err != nil || without.Usage.StartTokens != nil {
		t.Errorf("without: %v, %+v", err, without.Usage)
	}
	for _, usage := range []string{`{"start_tokens":-1}`, `{"start_tokens":"3"}`, `{"start_tokens":1.5}`} {
		if err := Decode(body(usage), &ResultRequest{}); err == nil {
			t.Errorf("%s: accepted", usage)
		}
	}
}
