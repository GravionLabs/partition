package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func healthListener(t *testing.T, handler http.HandlerFunc) (url, print, cert string) {
	t.Helper()
	ts := httptest.NewUnstartedServer(handler)
	ts.Config.ErrorLog = nil
	ts.StartTLS()
	t.Cleanup(ts.Close)
	der := ts.Certificate().Raw
	sum := sha256.Sum256(der)
	cert = filepath.Join(t.TempDir(), "d.crt")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return ts.URL, "sha256:" + hex.EncodeToString(sum[:]), cert
}

func health(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"health"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestHealthEndsWithTheStateOfTheDispatcher(t *testing.T) {
	t.Parallel()
	status, body := http.StatusOK, `[{"name":"store","state":"ok"}]`
	url, print, cert := healthListener(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" {
			t.Errorf("asked %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	for _, pin := range [][]string{{"--fingerprint", print}, {"--cert", cert}} {
		if code, out, errOut := health(append([]string{"--dispatcher", url}, pin...)...); code != 0 || out != "ok\n" || errOut != "" {
			t.Errorf("%v: %d %q %q", pin, code, out, errOut)
		}
	}

	status, body = http.StatusServiceUnavailable,
		`[{"name":"store","state":"failing"},{"name":"reactor","state":"ok"},{"name":"reader","state":"failing"}]`
	code, out, errOut := health("--dispatcher", url, "--fingerprint", print)
	if code != 1 || out != "" || errOut != "partition: failing: store, reader\n" {
		t.Errorf("503: %d %q %q", code, out, errOut)
	}

	// Another answer than a list of parts, for example of an older release.
	status, body = http.StatusNotFound, "<html>"
	if code, _, errOut := health("--dispatcher", url, "--cert", cert); code != 1 || !strings.Contains(errOut, "answered 404") {
		t.Errorf("404: %d %q", code, errOut)
	}
}

func TestHealthFailsWhenNothingAnswers(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	url, print, _ := healthListener(t, func(http.ResponseWriter, *http.Request) { <-block })
	t.Cleanup(func() { close(block) })
	code, _, errOut := health("--dispatcher", url, "--fingerprint", print, "--timeout", "200ms")
	if code != 1 || !strings.Contains(errOut, "cannot reach the dispatcher") {
		t.Errorf("timeout: %d %q", code, errOut)
	}
	if code, _, errOut := health("--dispatcher", "https://127.0.0.1:1", "--fingerprint", print); code != 1 || !strings.Contains(errOut, "cannot reach") {
		t.Errorf("no listener: %d %q", code, errOut)
	}
}

func TestHealthTrustsOnlyThePinnedCertificate(t *testing.T) {
	t.Parallel()
	url, _, _ := healthListener(t, func(http.ResponseWriter, *http.Request) {})
	code, _, errOut := health("--dispatcher", url, "--fingerprint", "sha256:"+strings.Repeat("0", 64))
	if code != 1 || !strings.Contains(errOut, "is not the pinned one") {
		t.Errorf("%d %q", code, errOut)
	}
}

func TestHealthChecksItsArguments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("no certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	print := "sha256:" + strings.Repeat("0", 64)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage: partition health"},
		{[]string{"--dispatcher", "https://server:8443"}, 2, "usage"},
		{[]string{"--dispatcher", "https://server:8443", "--fingerprint", print, "--cert", empty}, 2, "usage"},
		{[]string{"--dispatcher", "https://server:8443", "--fingerprint", "sha256:1"}, 2, "--fingerprint must be"},
		{[]string{"--dispatcher", "https://server:8443", "--fingerprint", print, "--timeout", "0s"}, 2, "not positive"},
		{[]string{"--dispatcher", "http://server:8443", "--fingerprint", print}, 1, "not an https URL"},
		{[]string{"--dispatcher", "https://server:8443", "--cert", empty}, 1, "holds none in PEM"},
		{[]string{"--dispatcher", "https://server:8443", "--cert", filepath.Join(dir, "missing")}, 1, "certificate:"},
	} {
		if code, _, errOut := health(c.args...); code != c.code || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: %d %q, want %d %q", c.args, code, errOut, c.code, c.want)
		}
	}
}
