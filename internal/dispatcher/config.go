package dispatcher

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
)

// Config is the file of partition dispatch --config: the settings of the
// dispatcher. Secrets never go into it; the database URL stays in
// PARTITION_DATABASE_URL.
type Config struct {
	// RequestTimeout bounds every request; zero is DefaultRequestTimeout.
	RequestTimeout Duration `json:"request_timeout"`
	// GitHub makes GitHub an event source; nil leaves it out.
	GitHub *config.GitHub `json:"github"`
	// Flow starts the reaction loop; nil leaves it out.
	Flow *FlowConfig `json:"flow"`
}

// FlowConfig is what the reaction loop needs until the policy comes from
// configuration (#47): the user whose workers take the jobs, the base branch
// and how the merge goes. Everything else is the default policy of the flow.
type FlowConfig struct {
	// Name is the flow new items start on; empty is DefaultFlow.
	Name string `json:"name"`
	User string `json:"user"`
	Base string `json:"base"`
	// MergeMethod is merge, squash or rebase; empty is squash.
	MergeMethod string `json:"merge_method"`
	// ChecksTimeoutMinutes bounds the wait for the checks of an approved
	// head; zero is the default of the flow.
	ChecksTimeoutMinutes int `json:"checks_timeout_minutes"`
}

// Policy returns the default policy of the flow with the settings of the
// section.
func (c FlowConfig) Policy() flow.Policy {
	p := flow.DefaultPolicy(c.User, c.Base)
	if c.MergeMethod != "" {
		p.MergeMethod = c.MergeMethod
	}
	if c.ChecksTimeoutMinutes > 0 {
		p.ChecksTimeoutMinutes = c.ChecksTimeoutMinutes
	}
	return p
}

// Duration is a time.Duration written as a Go duration string, "30s".
type Duration = config.Duration

// LoadConfig reads a configuration file. An unknown field is refused, so a
// misspelled setting does not pass silently.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	if dec.More() {
		return Config{}, fmt.Errorf("config %s: more than one JSON value", path)
	}
	if c.GitHub != nil {
		if err := c.GitHub.Validate(); err != nil {
			return Config{}, fmt.Errorf("config %s: %w", path, err)
		}
	}
	if c.Flow != nil && (c.Flow.User == "" || c.Flow.Base == "") {
		return Config{}, fmt.Errorf("config %s: flow needs a user and a base", path)
	}
	if c.Flow != nil && c.Flow.MergeMethod != "" && !slices.Contains(flow.MergeMethods, c.Flow.MergeMethod) {
		return Config{}, fmt.Errorf("config %s: flow.merge_method %q is not one of %v", path, c.Flow.MergeMethod, flow.MergeMethods)
	}
	if c.Flow != nil && c.Flow.ChecksTimeoutMinutes < 0 {
		return Config{}, fmt.Errorf("config %s: flow.checks_timeout_minutes is negative", path)
	}
	return c, nil
}
