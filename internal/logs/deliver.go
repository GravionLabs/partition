package logs

import (
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"
)

// maxLineBytes bounds a delivered line, below what the viewer takes of one
// event: a line it refuses would be offered again and again.
const maxLineBytes = 64 << 10

// Line is a line a caller delivers itself, beside the log lines.
type Line struct {
	Time    time.Time
	Message string
	// Fields hold strings, numbers, booleans, and maps and lists of them.
	Fields map[string]any
}

// Deliver sends lines now and returns once the viewer has taken them, so the
// caller knows where to go on. It does not use the buffer of the log lines.
// Secrets are removed as from those, and a long line is cut. After an error
// some of the lines may have been taken.
func (s *Shipper) Deliver(ctx context.Context, lines []Line) error {
	var batch [][]byte
	size := 0
	for _, line := range lines {
		data, err := s.deliverable(line)
		if err != nil {
			return err
		}
		batch = append(batch, data)
		size += len(data)
		if len(batch) >= batchLines || size >= batchBytes {
			if err := s.post(ctx, batch); err != nil {
				return err
			}
			batch, size = batch[:0], 0
		}
	}
	if len(batch) == 0 {
		return nil
	}
	return s.post(ctx, batch)
}

// deliverable makes the CLEF line. One that is too long has its texts and
// lists cut further, and at last keeps only its short fields.
func (s *Shipper) deliverable(line Line) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var data []byte
	for _, cut := range []struct{ text, list int }{{maxText, 100}, {1 << 10, 30}, {256, 10}, {256, 0}} {
		out := map[string]any{}
		for k, v := range line.Fields {
			if _, nested := v.(map[string]any); nested && cut.list == 0 {
				out["truncated"] = true
				continue
			}
			out[k] = s.cleanLocked(v, cut.text, cut.list)
		}
		out["service"] = s.service
		out["@t"] = line.Time.UTC().Format(time.RFC3339Nano)
		out["@m"] = s.cleanLocked(line.Message, cut.text, cut.list)
		var err error
		if data, err = json.Marshal(out); err != nil {
			return nil, err
		}
		if len(data) <= maxLineBytes {
			break
		}
	}
	return data, nil
}

// cleanLocked removes the secrets from every text of a value and cuts texts
// and lists; s.mu is held.
func (s *Shipper) cleanLocked(value any, text, list int) any {
	switch v := value.(type) {
	case string:
		out := s.scrubLocked(v)
		if len(out) > text {
			end := text
			for end > 0 && !utf8.RuneStart(out[end]) {
				end--
			}
			out = out[:end] + "…"
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, inner := range v {
			out[k] = s.cleanLocked(inner, text, list)
		}
		return out
	case []any:
		out := make([]any, 0, min(len(v), list))
		for _, inner := range v[:min(len(v), list)] {
			out = append(out, s.cleanLocked(inner, text, list))
		}
		return out
	default:
		return v
	}
}
