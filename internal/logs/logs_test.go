package logs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs/logstest"
)

type buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var timestamp = regexp.MustCompile(`time=\S+ `)

func shipper(t *testing.T, url, fingerprint string, terminal *buffer, every time.Duration) *Shipper {
	t.Helper()
	s, err := New(Options{
		URL: url, Key: logstest.Key, Fingerprint: fingerprint, Service: "worker",
		Terminal: slog.NewTextHandler(terminal, nil), reportEvery: every,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestLinesReachTheViewerAndTheTerminalShowsWhatItShowed(t *testing.T) {
	viewer := logstest.New(t)
	terminal := &buffer{}
	s := shipper(t, viewer.URL(), viewer.Fingerprint(), terminal, 0)

	write := func(log *slog.Logger) {
		log.Info("job leased", "job", "job-1", "repo", "a/b", "item", "42", "role", "writer")
		log.With("lease", "lease-2").WithGroup("g").Warn("grouped", "n", 3, "error", errors.New("boom"))
		log.Info("request", "worker", "", "item", "a/b#7")
		log.Debug("not shown")
	}
	plain := &buffer{}
	write(slog.New(slog.NewTextHandler(plain, nil)))
	log := Context(s.Logger(), slog.String("worker", "server"))
	write(log)
	s.Close()

	if got, want := timestamp.ReplaceAllString(terminal.String(), ""), timestamp.ReplaceAllString(plain.String(), ""); got != want {
		t.Errorf("terminal =\n%swant\n%s", got, want)
	}
	viewer.Want("job leased", map[string]string{"service": "worker", "worker": "server", "repo": "a/b", "item": "a/b#42", "job": "job-1", "role": "writer"})
	viewer.Want("grouped", map[string]string{"@l": "Warning", "lease": "lease-2", "g.error": "boom", "worker": "server"})
	// An empty value does not apply, and the repository follows from the item.
	viewer.Want("request", map[string]string{"worker": "server", "repo": "a/b", "item": "a/b#7"})
	if n := len(viewer.Lines("not shown")); n != 0 {
		t.Errorf("%d debug lines", n)
	}
}

func TestContextWithoutAViewerChangesNothing(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	if Context(log, slog.String("item", "a/b#1")) != log {
		t.Error("a logger without a viewer was replaced")
	}
}

func TestCredentialsAreNotSent(t *testing.T) {
	viewer := logstest.New(t)
	s := shipper(t, viewer.URL(), viewer.Fingerprint(), &buffer{}, 0)
	s.Redact("hook-secret-value")
	secrets := []string{
		logstest.Key, "hook-secret-value", "ghs_0123456789abcdefghij", "github_pat_0123456789_abcdefghij",
		"ptn_AAAAbbbbCCCCddddEEEE", "sk-ant-api03-abcdefghij", "dXNlcjpwYXNzd29yZA==", "pa55word",
		"eyJhbGciOiJSUzI1NiJ9.eyJpc3MiOiIxIn0.c2lnbmF0dXJl", "MIIEowIBAAKCAQEA",
	}
	log := s.Logger()
	log.Error("secrets "+secrets[0], "error", errors.New("hook-secret-value ghs_0123456789abcdefghij github_pat_0123456789_abcdefghij"),
		"a", "ptn_AAAAbbbbCCCCddddEEEE sk-ant-api03-abcdefghij",
		"b", "Authorization: Basic dXNlcjpwYXNzd29yZA==", "c", "https://user:pa55word@github.com/a/b",
		"d", map[string]string{"t": "eyJhbGciOiJSUzI1NiJ9.eyJpc3MiOiIxIn0.c2lnbmF0dXJl"},
		"e", "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----")
	s.Close()
	sent := viewer.Raw()
	if !strings.Contains(sent, redacted) {
		t.Fatalf("nothing was sent: %q", sent)
	}
	for _, secret := range append(secrets, "Authorization") {
		if strings.Contains(sent, secret) {
			t.Errorf("%q was sent: %s", secret, sent)
		}
	}
}

func TestAViewerThatFailsNeverBlocksAndTheDroppedLinesAreCounted(t *testing.T) {
	release := make(chan struct{})
	hanging := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	refusing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(hanging.Close)
	t.Cleanup(refusing.Close)
	t.Cleanup(func() { close(release) })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "https://" + ln.Addr().String()
	ln.Close()
	viewer := logstest.New(t)

	for name, tc := range map[string]struct{ url, fingerprint, cause string }{
		"slow":              {hanging.URL, certFingerprint(hanging), ""},
		"down":              {down, viewer.Fingerprint(), "refused"},
		"refuses":           {refusing.URL, certFingerprint(refusing), "answered 403"},
		"other certificate": {viewer.URL(), "sha256:" + strings.Repeat("0", 64), "not the pinned one"},
	} {
		t.Run(name, func(t *testing.T) {
			terminal := &buffer{}
			s := shipper(t, tc.url, tc.fingerprint, terminal, 50*time.Millisecond)
			log := s.Logger()
			begin := time.Now()
			for range bufferLines + 2*batchLines {
				log.Info("line")
			}
			if took := time.Since(begin); took > 3*time.Second {
				t.Errorf("logging took %v", took)
			}
			report := `msg="log lines not sent to the viewer" lines=`
			for deadline := time.Now().Add(5 * time.Second); !strings.Contains(terminal.String(), report) ||
				!strings.Contains(terminal.String(), tc.cause); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					last := terminal.String()
					t.Fatalf("no report with %q; the terminal ends with %s", tc.cause, last[max(len(last)-500, 0):])
				}
			}
		})
	}
	if viewer.Raw() != "" {
		t.Error("lines went to a viewer whose certificate is not pinned")
	}
}

func certFingerprint(s *httptest.Server) string {
	sum := sha256.Sum256(s.Certificate().Raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestCloseSendsTheBufferForAtMostFiveSeconds(t *testing.T) {
	release := make(chan struct{})
	hanging := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) })
	terminal := &buffer{}
	s := shipper(t, hanging.URL, certFingerprint(hanging), terminal, 0)
	for range 3 * batchLines {
		s.Logger().Info("line")
	}
	begin := time.Now()
	s.Close()
	if took := time.Since(begin); took < 4*time.Second || took > 6*time.Second {
		t.Errorf("Close took %v, want about %v", took, closeTimeout)
	}
	if !strings.Contains(terminal.String(), "lines=1500") {
		t.Errorf("the lines left were not counted: %s", terminal.String())
	}
}

func TestReadKeyWantsMode0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("secret-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if key, err := ReadKey(path); err != nil || key != "secret-key" {
		t.Errorf("ReadKey = %q, %v", key, err)
	}
	for _, mode := range []os.FileMode{0o644, 0o640, 0o400} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadKey(path); err == nil || !strings.Contains(err.Error(), "0600") || strings.Contains(err.Error(), "secret-key") {
			t.Errorf("mode %o: %v", mode, err)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	good := Options{
		URL: "https://server:45341", Key: "key", Fingerprint: "sha256:" + strings.Repeat("a", 64),
		Terminal: slog.DiscardHandler,
	}
	for name, change := range map[string]func(*Options){
		"plain HTTP":     func(o *Options) { o.URL = "http://server:5341" },
		"a key in a URL": func(o *Options) { o.URL = "https://server?apiKey=x" },
		"no fingerprint": func(o *Options) { o.Fingerprint = "" },
		"no key":         func(o *Options) { o.Key = "" },
	} {
		o := good
		change(&o)
		if _, err := New(o); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
