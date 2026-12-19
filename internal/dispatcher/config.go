package dispatcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Config is the file of partition dispatch --config: the settings of the
// dispatcher. Secrets never go into it; the database URL stays in
// PARTITION_DATABASE_URL.
type Config struct {
	// RequestTimeout bounds every request; zero is DefaultRequestTimeout.
	RequestTimeout Duration `json:"request_timeout"`
}

// Duration is a time.Duration written as a Go duration string, "30s".
type Duration time.Duration

// UnmarshalJSON reads a duration string.
func (d *Duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return errors.New(`a duration is a string such as "30s"`)
	}
	v, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	if v <= 0 {
		return fmt.Errorf("duration %q is not positive", text)
	}
	*d = Duration(v)
	return nil
}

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
	return c, nil
}
