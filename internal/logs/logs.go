// Package logs sends the log lines of a command to the log viewer (Seq,
// docs/running.md) beside the terminal. It sends CLEF, one JSON object per
// line, over HTTPS in batches from a bounded buffer. It never blocks a caller:
// a line the viewer does not take is dropped, and the number of dropped lines
// is logged in the terminal.
package logs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ingestPath is where Seq takes CLEF.
	ingestPath = "/ingest/clef"

	bufferLines = 4096
	batchLines  = 500
	batchBytes  = 1 << 20
	// maxText holds the longest text of a session, 4,000 characters.
	maxText     = 20 << 10
	sendEvery   = time.Second
	sendTimeout = 10 * time.Second
	// closeTimeout bounds how long a stop sends what the buffer holds.
	closeTimeout = 5 * time.Second
	reportEvery  = time.Minute
)

// Options configure a Shipper.
type Options struct {
	// URL is the https URL of the ingestion of the viewer.
	URL string
	// Key is the API key that may ingest, see ReadKey.
	Key string
	// Fingerprint pins the certificate of the viewer, "sha256:<64 hex>".
	Fingerprint string
	// Service is the service of every line, dispatcher or worker.
	Service string
	// Terminal is the handler of the terminal. It gets every line as without
	// a viewer, and the number of dropped lines.
	Terminal slog.Handler

	// reportEvery is shortened by tests.
	reportEvery time.Duration
}

// Shipper sends log lines to the viewer until Close.
type Shipper struct {
	endpoint string
	key      string
	service  string
	terminal slog.Handler
	client   *http.Client

	queue   chan []byte
	dropped atomic.Int64
	closed  atomic.Bool
	stop    chan struct{}
	done    sync.WaitGroup
	// ctx bounds every send; Close cancels it when its time is over.
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once

	mu      sync.Mutex
	cause   string
	secrets []string
}

var fingerprintPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ReadKey reads the API key of the viewer. The file must have mode 0600.
func ReadKey(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("logs key file: %w", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		return "", fmt.Errorf("logs key file %s has mode %04o, it must have 0600", path, mode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("logs key file: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" || strings.ContainsAny(key, " \t\r\n") {
		return "", fmt.Errorf("logs key file %s does not hold one key", path)
	}
	return key, nil
}

// New returns a shipper and starts to send. It contacts nobody before the
// first line.
func New(opts Options) (*Shipper, error) {
	u, err := url.Parse(opts.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		// The URL is not repeated: it may hold a key.
		return nil, errors.New("logs: the URL of the viewer must be https://host[:port]")
	}
	if !fingerprintPattern.MatchString(opts.Fingerprint) {
		return nil, errors.New("logs: the fingerprint must be sha256: and 64 lowercase hex digits")
	}
	if opts.Key == "" || opts.Terminal == nil {
		return nil, errors.New("logs: a key and a terminal are required")
	}
	if opts.reportEvery <= 0 {
		opts.reportEvery = reportEvery
	}
	fingerprint := opts.Fingerprint
	transport := &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// The certificate is self-signed: the pin replaces the chain check.
			InsecureSkipVerify: true,
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 {
					return errors.New("the viewer sent no certificate")
				}
				sum := sha256.Sum256(state.PeerCertificates[0].Raw)
				if got := "sha256:" + hex.EncodeToString(sum[:]); got != fingerprint {
					return fmt.Errorf("certificate %s is not the pinned one", got)
				}
				return nil
			},
		},
	}
	s := &Shipper{
		endpoint: strings.TrimSuffix(opts.URL, "/") + ingestPath,
		key:      opts.Key, service: opts.Service, terminal: opts.Terminal,
		client: &http.Client{
			Timeout:   sendTimeout,
			Transport: transport,
			// A redirect would carry the key somewhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		queue:   make(chan []byte, bufferLines),
		stop:    make(chan struct{}),
		secrets: []string{opts.Key},
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.done.Go(s.run)
	s.done.Go(func() { s.watch(opts.reportEvery) })
	return s, nil
}

// Logger returns the logger that writes to the terminal and to the viewer.
func (s *Shipper) Logger() *slog.Logger {
	return slog.New(&handler{
		shipper: s, terminal: s.terminal,
		fields: []slog.Attr{slog.String("service", s.service)},
	})
}

// Redact keeps the values out of every line that is sent from now on.
func (s *Shipper) Redact(values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range values {
		// A very short value would blank words that have nothing to do with it.
		if len(v) >= 8 {
			s.secrets = append(s.secrets, v)
		}
	}
}

// Close sends what the buffer holds, for at most 5 seconds, and logs the
// number of lines that were not sent.
func (s *Shipper) Close() {
	s.once.Do(func() {
		s.closed.Store(true)
		timer := time.AfterFunc(closeTimeout, s.cancel)
		defer timer.Stop()
		close(s.stop)
		s.done.Wait()
		s.cancel()
		s.client.CloseIdleConnections()
		s.report()
	})
}

// add queues a line without waiting; a full buffer drops it.
func (s *Shipper) add(line []byte) {
	if s.closed.Load() {
		s.dropped.Add(1)
		return
	}
	select {
	case s.queue <- line:
	default:
		s.dropped.Add(1)
	}
}

// watch logs the number of dropped lines every interval.
func (s *Shipper) watch(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.report()
		}
	}
}

// report writes to the terminal only: the line would be dropped like the rest.
func (s *Shipper) report() {
	n := s.dropped.Swap(0)
	if n == 0 {
		return
	}
	s.mu.Lock()
	cause := s.cause
	s.cause = ""
	s.mu.Unlock()
	args := []any{"lines", n}
	if cause != "" {
		args = append(args, "cause", cause)
	}
	slog.New(s.terminal).Warn("log lines not sent to the viewer", args...)
}

// run sends the queue in batches, at least every sendEvery, and after stop
// what is left.
func (s *Shipper) run() {
	ticker := time.NewTicker(sendEvery)
	defer ticker.Stop()
	var batch [][]byte
	size := 0
	// send reports false when the viewer did not take the batch.
	send := func() bool {
		if len(batch) == 0 {
			return true
		}
		err := s.post(s.ctx, batch)
		if err != nil {
			s.dropped.Add(int64(len(batch)))
			s.mu.Lock()
			s.cause = s.scrubLocked(err.Error())
			s.mu.Unlock()
		}
		batch, size = batch[:0], 0
		return err == nil
	}
	collect := func(line []byte) bool {
		batch = append(batch, line)
		size += len(line)
		return len(batch) >= batchLines || size >= batchBytes
	}
	for {
		select {
		case <-s.stop:
			for {
				select {
				case line := <-s.queue:
					// A viewer that fails once gets nothing more at a stop.
					if collect(line) && !send() {
						s.dropped.Add(int64(len(s.queue)))
						return
					}
				default:
					send()
					return
				}
			}
		case line := <-s.queue:
			if !collect(line) || send() {
				continue
			}
		case <-ticker.C:
			if send() {
				continue
			}
		}
		// The viewer failed: wait, so it is not asked in a loop.
		select {
		case <-s.stop:
		case <-time.After(sendEvery):
		}
	}
}

func (s *Shipper) post(ctx context.Context, batch [][]byte) error {
	body := bytes.Join(batch, []byte("\n"))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/vnd.serilog.clef")
	req.Header.Set("X-Seq-ApiKey", s.key)
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxText))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("the viewer answered %d", res.StatusCode)
	}
	return nil
}

// Context returns a logger whose lines carry the attributes in the viewer
// only; the terminal shows what it showed before. A logger that sends to no
// viewer is returned as it is.
func Context(log *slog.Logger, attrs ...slog.Attr) *slog.Logger {
	h, ok := log.Handler().(*handler)
	if !ok {
		return log
	}
	next := *h
	next.fields = append(slices.Clip(h.fields), attrs...)
	return slog.New(&next)
}

// handler writes each record to the terminal and queues it for the viewer.
type handler struct {
	shipper  *Shipper
	terminal slog.Handler
	// fields are the attributes of the viewer, keys with their group.
	fields []slog.Attr
	group  string
	// quiet keeps the lines out of the terminal, see Session.
	quiet bool
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.terminal.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if !h.quiet {
		err = h.terminal.Handle(ctx, r)
	}
	h.shipper.add(h.encode(r))
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.terminal = h.terminal.WithAttrs(attrs)
	next.fields = slices.Clip(h.fields)
	for _, a := range attrs {
		a.Key = h.group + a.Key
		next.fields = append(next.fields, a)
	}
	return &next
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.terminal = h.terminal.WithGroup(name)
	next.group = h.group + name + "."
	return &next
}

// encode makes the CLEF line of a record. A later attribute of a name wins
// over an earlier one, but an empty one never does: it does not apply.
func (h *handler) encode(r slog.Record) []byte {
	s := h.shipper
	s.mu.Lock()
	defer s.mu.Unlock()
	line := map[string]any{}
	var set func(prefix string, a slog.Attr)
	set = func(prefix string, a slog.Attr) {
		v := a.Value.Resolve()
		if v.Kind() == slog.KindGroup {
			if a.Key != "" {
				prefix += a.Key + "."
			}
			for _, inner := range v.Group() {
				set(prefix, inner)
			}
			return
		}
		key := prefix + a.Key
		if a.Key == "" || (v.Kind() == slog.KindString && v.String() == "") {
			return
		}
		// Names that start with @ are those of CLEF.
		if strings.HasPrefix(key, "@") {
			key = "@" + key
		}
		line[key] = s.value(v)
	}
	for _, a := range h.fields {
		set("", a)
	}
	r.Attrs(func(a slog.Attr) bool {
		set(h.group, a)
		return true
	})
	normalize(line)
	line["@t"] = r.Time.UTC().Format(time.RFC3339Nano)
	line["@m"] = s.scrubLocked(r.Message)
	switch {
	case r.Level >= slog.LevelError:
		line["@l"] = "Error"
	case r.Level >= slog.LevelWarn:
		line["@l"] = "Warning"
	case r.Level < slog.LevelInfo:
		line["@l"] = "Debug"
	}
	data, err := json.Marshal(line)
	if err != nil {
		// Only a number JSON cannot hold, such as NaN, gets here.
		data, _ = json.Marshal(map[string]any{"@t": line["@t"], "@m": line["@m"], "service": s.service})
	}
	return data
}

// normalize makes item <owner/repo>#<n> everywhere and names its repository.
func normalize(line map[string]any) {
	item, ok := line["item"].(string)
	if !ok {
		return
	}
	repo, _ := line["repo"].(string)
	before, _, full := strings.Cut(item, "#")
	switch {
	case !full && repo != "":
		line["item"] = repo + "#" + item
	case full && repo == "":
		line["repo"] = before
	}
}

// value is a resolved attribute value as JSON holds it, without secrets.
func (s *Shipper) value(v slog.Value) any {
	switch v.Kind() {
	case slog.KindBool:
		return v.Bool()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindTime:
		return v.Time().UTC().Format(time.RFC3339Nano)
	default:
		return s.scrubLocked(v.String())
	}
}

// Shapes of credentials that errors and the output of tools may hold.
var credentials = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`(?i)(proxy-)?authorization["']?\s*[:=][^\r\n]*`),
	regexp.MustCompile(`(?i)x-seq-apikey["']?\s*[:=][^\r\n]*`),
	regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`\b(gh[opsur]_|github_pat_|ptn_|sk-ant-)[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
}

// userinfo is the user and password of a URL.
var userinfo = regexp.MustCompile(`://[^/\s"'@]+@`)

const redacted = "[redacted]"

// scrubLocked removes the secrets and cuts a long text; s.mu is held.
func (s *Shipper) scrubLocked(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, redacted)
	}
	for _, pattern := range credentials {
		text = pattern.ReplaceAllString(text, redacted)
	}
	text = userinfo.ReplaceAllString(text, "://"+redacted+"@")
	if len(text) > maxText {
		text = strings.ToValidUTF8(text[:maxText], "") + "…"
	}
	return text
}
