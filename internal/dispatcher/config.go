package dispatcher

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/GravionLabs/partition/internal/config"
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
// configuration (#47): the user whose workers take the jobs and the base
// branch. Everything else is the default policy of the flow.
type FlowConfig struct {
	// Name is the flow new items start on; empty is DefaultFlow.
	Name string `json:"name"`
	User string `json:"user"`
	Base string `json:"base"`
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
	return c, nil
}
