package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"sync"

	"github.com/GravionLabs/partition/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	schemaBase = "https://gravionlabs.github.io/partition/schema/protocol/"
	// maxEventBytes is the line limit of the agent-events specification.
	maxEventBytes = 16384
)

// VersionError refuses a message of another protocol version. The dispatcher
// answers a registration with ReasonProtocolVersion.
type VersionError struct{ Got int }

func (e *VersionError) Error() string {
	return fmt.Sprintf("protocol version %d, want %d", e.Got, Version)
}

var compiler = sync.OnceValues(func() (*jsonschema.Compiler, error) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	files, err := fs.Glob(schema.FS, "*/*.schema.json")
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		data, err := schema.FS.ReadFile(file)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		id, ok := doc.(map[string]any)["$id"].(string)
		if !ok {
			return nil, fmt.Errorf("%s: no $id", file)
		}
		if err := c.AddResource(id, doc); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	return c, nil
})

// compileMu guards the compiler, which is not safe for concurrent use.
var compileMu sync.Mutex

// check validates data against a definition of schema/protocol and returns the
// decoded document.
func check(definition string, data []byte) (any, error) {
	c, err := compiler()
	if err != nil {
		return nil, err
	}
	compileMu.Lock()
	s, err := c.Compile(schemaBase + definition)
	compileMu.Unlock()
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err := s.Validate(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// Decode validates data as the message m and decodes it into m. Unknown fields
// are ignored, a missing required field is refused. A message of another
// protocol version gives a *VersionError, except a refused registration, which
// a worker of any version must be able to read.
func Decode(data []byte, m Message) error {
	doc, err := check(m.definition(), data)
	if err != nil {
		return fmt.Errorf("%T: %w", m, err)
	}
	// encoding/json matches field names without regard to case, so an unknown
	// "Lease_ID" would overwrite lease_id.
	dropUnknown(reflect.TypeOf(m), doc)
	known, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("%T: %w", m, err)
	}
	if err := json.Unmarshal(known, m); err != nil {
		return fmt.Errorf("%T: %w", m, err)
	}
	if r, ok := m.(*RegisterResponse); ok && !r.Accepted {
		return nil
	}
	if v := m.version(); v != Version {
		return &VersionError{Got: v}
	}
	if r, ok := m.(*EventsRequest); ok {
		return checkBatch(r.Events)
	}
	return nil
}

// Encode returns m as JSON and refuses a message Decode would refuse.
func Encode(m Message) ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("%T: %w", m, err)
	}
	t := reflect.TypeOf(m)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if err := Decode(data, reflect.New(t).Interface().(Message)); err != nil {
		return nil, err
	}
	return data, nil
}

// ValidateResult checks a result object against the shape a session asked for.
func ValidateResult(resultSchema string, result []byte) error {
	switch resultSchema {
	case ResultPullRequest, ResultVerdict, ResultCommits, ResultReport, ResultCandidateReport, ResultReleasePoints, ResultProposals,
		ResultInvestigation, ResultReportCheck, ResultProjectReview,
		ResultRefinement, ResultRefineAnswers, ResultBreakdown, ResultTriage:
	default:
		return fmt.Errorf("unknown result schema %q", resultSchema)
	}
	if _, err := check("result-"+resultSchema+".schema.json", result); err != nil {
		return fmt.Errorf("result %s: %w", resultSchema, err)
	}
	var rules func([]byte) error
	switch resultSchema {
	case ResultRefinement:
		rules = checkRefinement
	case ResultBreakdown:
		rules = checkBreakdown
	case ResultRefineAnswers:
		rules = checkAnswers
	}
	if rules != nil {
		if err := rules(result); err != nil {
			return fmt.Errorf("result %s: %w", resultSchema, err)
		}
	}
	return nil
}

// ResultSchemaDocument is the JSON schema of a result shape as one document: its
// references to the common definitions are replaced by them, so that a harness
// that knows nothing of the other files can hold a session to it. ValidateResult
// stays the check of what it answers.
func ResultSchemaDocument(resultSchema string) (string, error) {
	doc, err := schemaFile("result-" + resultSchema + ".schema.json")
	if err != nil {
		return "", fmt.Errorf("unknown result schema %q: %w", resultSchema, err)
	}
	common, err := schemaFile("common.schema.json")
	if err != nil {
		return "", err
	}
	defs, _ := common["$defs"].(map[string]any)
	// The validator of a harness may know neither the dialect nor the address.
	delete(doc, "$schema")
	delete(doc, "$id")
	data, err := json.Marshal(inline(doc, defs))
	return string(data), err
}

func schemaFile(name string) (map[string]any, error) {
	data, err := schema.FS.ReadFile("protocol/" + name)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	return doc, json.Unmarshal(data, &doc)
}

// inline replaces every reference to a definition of common.schema.json.
func inline(value any, common map[string]any) any {
	switch v := value.(type) {
	case []any:
		for i := range v {
			v[i] = inline(v[i], common)
		}
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			if name, ok := strings.CutPrefix(ref, "common.schema.json#/$defs/"); ok {
				return inline(common[name], common)
			}
		}
		for key := range v {
			v[key] = inline(v[key], common)
		}
	}
	return value
}

// checkBatch holds the rules of a batch that a JSON Schema cannot express.
func checkBatch(events []EventEntry) error {
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		if seen[e.ID] {
			return fmt.Errorf("event id %q is twice in the batch", e.ID)
		}
		seen[e.ID] = true
		var line bytes.Buffer
		if err := json.Compact(&line, e.Event); err != nil {
			return fmt.Errorf("event %q: %w", e.ID, err)
		}
		if line.Len() > maxEventBytes {
			return fmt.Errorf("event %q is longer than %d bytes", e.ID, maxEventBytes)
		}
	}
	return nil
}

// dropUnknown removes from doc every object key that is not exactly a JSON field
// of t. Raw values (events, result objects) stay as they are.
func dropUnknown(t reflect.Type, doc any) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch value := doc.(type) {
	case []any:
		if t.Kind() == reflect.Slice {
			for _, item := range value {
				dropUnknown(t.Elem(), item)
			}
		}
	case map[string]any:
		if t.Kind() != reflect.Struct {
			return
		}
		fields := map[string]reflect.Type{}
		for _, f := range reflect.VisibleFields(t) {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name != "" {
				fields[name] = f.Type
			}
		}
		for key, child := range value {
			if fieldType, ok := fields[key]; ok {
				dropUnknown(fieldType, child)
			} else {
				delete(value, key)
			}
		}
	}
}
