package flow

import (
	"bytes"
	"fmt"
	"io/fs"
	"sync"

	"github.com/GravionLabs/partition/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaBase = "https://gravionlabs.github.io/partition/schema/flow/"

// Names of the schemas in schema/flow.
const (
	SchemaItem     = "item"
	SchemaEvent    = "event"
	SchemaPolicy   = "policy"
	SchemaDecision = "decision"
)

var compiled = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	files, err := fs.Glob(schema.FS, "flow/*.schema.json")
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
	out := map[string]*jsonschema.Schema{}
	for _, name := range []string{SchemaItem, SchemaEvent, SchemaPolicy, SchemaDecision} {
		s, err := c.Compile(schemaBase + name + ".schema.json")
		if err != nil {
			return nil, err
		}
		out[name] = s
	}
	return out, nil
})

// Validate checks JSON against a schema of schema/flow by its name.
func Validate(name string, data []byte) error {
	schemas, err := compiled()
	if err != nil {
		return err
	}
	s, ok := schemas[name]
	if !ok {
		return fmt.Errorf("flow: no schema %q", name)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := s.Validate(doc); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
