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
	return c, nil
}
