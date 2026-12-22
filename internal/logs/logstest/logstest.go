// Package logstest is a log viewer for tests: it takes CLEF over HTTPS as Seq
// does and keeps the lines.
package logstest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Key is the API key the viewer accepts.
const Key = "viewer-key-of-the-test"

// Viewer keeps what it was sent.
type Viewer struct {
	t      testing.TB
	server *httptest.Server

	mu    sync.Mutex
	lines []map[string]any
	raw   bytes.Buffer
}

// New starts a viewer that stops with the test.
func New(t testing.TB) *Viewer {
	v := &Viewer{t: t}
	v.server = httptest.NewTLSServer(http.HandlerFunc(v.serve))
	t.Cleanup(v.server.Close)
	return v
}

// URL is the URL of the ingestion.
func (v *Viewer) URL() string { return v.server.URL }

// Fingerprint is that of the certificate of the viewer.
func (v *Viewer) Fingerprint() string {
	sum := sha256.Sum256(v.server.Certificate().Raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (v *Viewer) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path != "/ingest/clef" || r.Header.Get("X-Seq-ApiKey") != Key ||
		r.Header.Get("Content-Type") != "application/vnd.serilog.clef" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.raw.Write(body)
	v.raw.WriteByte('\n')
	for _, text := range bytes.Split(body, []byte("\n")) {
		var line map[string]any
		if err := json.Unmarshal(text, &line); err != nil {
			v.t.Errorf("not a CLEF line: %v: %s", err, text)
			continue
		}
		v.lines = append(v.lines, line)
	}
	w.WriteHeader(http.StatusCreated)
}

// Raw is every body the viewer took.
func (v *Viewer) Raw() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.raw.String()
}

// Lines returns the lines with the message.
func (v *Viewer) Lines(message string) []map[string]any {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []map[string]any
	for _, line := range v.lines {
		if line["@m"] == message {
			out = append(out, line)
		}
	}
	return out
}

// Want fails unless one line with the message has every field.
func (v *Viewer) Want(message string, fields map[string]string) {
	v.t.Helper()
	found := v.Lines(message)
next:
	for _, line := range found {
		for name, want := range fields {
			if line[name] != want {
				continue next
			}
		}
		return
	}
	v.t.Errorf("no line %q with %v; got %v", message, fields, found)
}
