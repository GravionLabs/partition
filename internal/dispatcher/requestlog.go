package dispatcher

// The log line of a request, on either listener.

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
)

// record collects what the log line of a request names. The handler may
// still write it after a timeout answered the request, hence the lock.
type record struct {
	mu      sync.Mutex
	user    string
	worker  string
	job     string
	outcome string
	// item, role and lease are sent to the viewer only.
	item  string
	role  string
	lease string
}

// context is the logger with what the record names beside the request line.
// r.mu must not be held.
func (r *record) context(log *slog.Logger) *slog.Logger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return logs.Context(log,
		slog.String("user", r.user), slog.String("worker", r.worker), slog.String("job", r.job),
		slog.String("item", r.item), slog.String("role", r.role), slog.String("lease", r.lease))
}

func (r *record) set(fn func(r *record)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(r)
}

type recordKey struct{}

func recordOf(ctx context.Context) *record {
	if r, ok := ctx.Value(recordKey{}).(*record); ok {
		return r
	}
	return &record{}
}

// statusWriter remembers the status of a response.
type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController flush and set deadlines.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// logged writes one line per request: user, worker, exchange, job, outcome,
// status and duration. The token is never logged.
func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		begin := time.Now()
		rec := &record{}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), recordKey{}, rec)))
		rec.mu.Lock()
		user, worker, job, outcome := rec.user, rec.worker, rec.job, rec.outcome
		rec.mu.Unlock()
		if sw.status == http.StatusServiceUnavailable && outcome == "" {
			outcome = "timeout"
		}
		rec.context(s.log).Info("request",
			"user", user, "worker", worker, "exchange", exchange(r), "job", job,
			"outcome", outcome, "status", sw.status, "duration", time.Since(begin).Round(time.Microsecond))
	})
}

// exchange names a request: register for /v1/register, stream for GET
// /v1/events, else the path itself.
func exchange(r *http.Request) string {
	path := r.URL.Path
	if r.Method == http.MethodGet && path == protocol.PathStream {
		return "stream"
	}
	switch path {
	case protocol.PathState:
		return "state"
	case protocol.PathFindings:
		return "findings"
	case protocol.PathItemEvents:
		return "item_events"
	case protocol.PathFlows:
		return "flows"

	case protocol.PathRegister, protocol.PathPull, protocol.PathHeartbeat, protocol.PathEvents, protocol.PathResult, protocol.PathToken:
		return strings.TrimPrefix(path, "/v1/")
	}
	return path
}
