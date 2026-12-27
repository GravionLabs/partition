package worker

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	profile        = "partition@1"
	batchEvents    = 200
	batchBytes     = 1 << 20
	maxSessionLine = 16384
)

// eventLog writes the events of one run and holds those the dispatcher has
// not accepted yet. An entry keeps its id until it is accepted.
type eventLog struct {
	lease *lease
	log   *slog.Logger
	run   string

	mu      sync.Mutex
	seq     int
	nextID  int
	queue   []protocol.EventEntry
	offsets map[string]int64
	dir     string // AGENT_EVENTS_DIR of the session
	// clean, when set, takes the tokens of the job out of an event.
	clean func([]byte) []byte

	flushing sync.Mutex
}

func newEventLog(l *lease, log *slog.Logger) *eventLog {
	return &eventLog{lease: l, log: log, run: newRunID(time.Now()), offsets: map[string]int64{}}
}

// newRunID returns a UUIDv7.
func newRunID(now time.Time) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ms := uint64(now.UnixMilli())
	for i := range 6 {
		b[i] = byte(ms >> (40 - 8*i))
	}
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// cleanWith has every event pass clean, also one that is read meanwhile.
func (e *eventLog) cleanWith(clean func([]byte) []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clean = clean
}

// emit adds an event of the worker's own run.
func (e *eventLog) emit(eventType, tone string, fields map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	event := map[string]any{
		"v": 1, "seq": e.seq + 1, "ts": time.Now().UTC().Format(time.RFC3339Nano),
		"run": e.run, "type": eventType, "tone": tone,
	}
	for k, v := range fields {
		event[k] = v
	}
	data, err := json.Marshal(event)
	if err == nil && e.addLocked(data) {
		e.seq++
	}
}

// addLocked queues an event the dispatcher will accept. An invalid one is
// dropped: it would get every batch it is in refused.
func (e *eventLog) addLocked(data []byte) bool {
	if e.clean != nil {
		data = e.clean(data)
	}
	entry := protocol.EventEntry{ID: strconv.Itoa(e.nextID + 1), Event: data}
	_, err := protocol.Encode(&protocol.EventsRequest{Header: header, Lease: e.lease.ref, Events: []protocol.EventEntry{entry}})
	if err != nil {
		e.log.Warn("event dropped", "error", err)
		return false
	}
	e.nextID++
	e.queue = append(e.queue, entry)
	return true
}

// collect queues the complete lines the session wrote to AGENT_EVENTS_DIR
// since the last call.
func (e *eventLog) collect() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dir == "" {
		return
	}
	_ = filepath.WalkDir(e.dir, func(path string, d fs.DirEntry, err error) error {
		// A link could point anywhere; only files of the session are read.
		if err != nil || !d.Type().IsRegular() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		e.readLocked(path)
		return nil
	})
}

func (e *eventLog) readLocked(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(e.offsets[path], io.SeekStart); err != nil {
		return
	}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return // an incomplete line is read once it is complete
		}
		e.offsets[path] += int64(len(line))
		line = bytes.TrimSpace(line)
		if len(line) == 0 || len(line) > maxSessionLine {
			continue
		}
		e.addLocked(withProfile(line))
	}
}

// withProfile adds partition@1 to the profiles of a session's run.started,
// which the dispatcher requires of every run it takes.
func withProfile(line []byte) []byte {
	var event map[string]json.RawMessage
	if json.Unmarshal(line, &event) != nil {
		return line
	}
	var eventType string
	var profiles []string
	if json.Unmarshal(event["type"], &eventType) != nil || eventType != "run.started" ||
		json.Unmarshal(event["profiles"], &profiles) != nil || slices.Contains(profiles, profile) {
		return line
	}
	added, err := json.Marshal(append(profiles, profile))
	if err != nil {
		return line
	}
	event["profiles"] = added
	data, err := json.Marshal(event)
	if err != nil {
		return line
	}
	return data
}

// flush sends the queue in batches. What the dispatcher did not accept stays
// and is sent again with the same ids. It reports whether the queue is empty.
func (e *eventLog) flush() bool {
	e.flushing.Lock()
	defer e.flushing.Unlock()
	e.collect()
	for {
		batch := e.batch()
		if len(batch) == 0 {
			return true
		}
		var resp protocol.EventsResponse
		err := e.lease.send(protocol.PathEvents, &protocol.EventsRequest{Header: header, Lease: e.lease.ref, Events: batch},
			&resp, func() protocol.LeaseStatus { return resp.Status })
		switch {
		case errors.Is(err, errLeaseLost):
			return false
		case hasStatus(err, http.StatusBadRequest):
			e.log.Error("event batch refused as invalid, dropped", "error", err)
			e.remove(ids(batch))
		case err != nil:
			e.log.Warn("events not sent, sent again later", "error", err)
			return false
		case e.remove(resp.Accepted) == 0:
			return false
		}
	}
}

func (e *eventLog) batch() []protocol.EventEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	size, n := 0, 0
	for n < len(e.queue) && n < batchEvents && (n == 0 || size+len(e.queue[n].Event) <= batchBytes) {
		size += len(e.queue[n].Event)
		n++
	}
	return slices.Clone(e.queue[:n])
}

func ids(batch []protocol.EventEntry) []string {
	out := make([]string, len(batch))
	for i, entry := range batch {
		out[i] = entry.ID
	}
	return out
}

// remove drops the accepted entries and returns how many there were.
func (e *eventLog) remove(accepted []string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	before := len(e.queue)
	e.queue = slices.DeleteFunc(e.queue, func(entry protocol.EventEntry) bool {
		return slices.Contains(accepted, entry.ID)
	})
	return before - len(e.queue)
}
