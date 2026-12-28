package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Not parallel: it changes the current directory.
func TestCertCAAndServerLeaveTheWorkerCertificateAlone(t *testing.T) {
	t.Chdir(t.TempDir())
	certRun := func(args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"cert"}, args...), &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}
	fingerprint := regexp.MustCompile(`^sha256:[0-9a-f]{64}\n$`)
	mustRun := func(args ...string) string {
		t.Helper()
		stdout, stderr, code := certRun(args...)
		if code != 0 || !fingerprint.MatchString(stdout) {
			t.Fatalf("cert %q = %d, stdout %q: %s", args, code, stdout, stderr)
		}
		return stdout
	}
	mustRun("init", "--host", "server.lan")
	worker, err := os.ReadFile("dispatcher.crt")
	if err != nil {
		t.Fatal(err)
	}
	mustRun("ca", "--host", "server.lan")
	mustRun("server")
	mustRun("server", "--cert", "keycloak.crt", "--key", "keycloak.key")

	if now, _ := os.ReadFile("dispatcher.crt"); !bytes.Equal(now, worker) {
		t.Error("the certificate of the worker listener changed")
	}
	pair, err := tls.LoadX509KeyPair("dispatcher.crt", "dispatcher.key")
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if leaf.IsCA || !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) {
		t.Error("the certificate of the worker listener is not the self-signed one")
	}
	for _, name := range []string{"ca.key", "server.key", "keycloak.key"} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v, want mode 600", name, info, err)
		}
	}

	for _, args := range [][]string{{"ca", "--host", "server.lan"}, {"server"}} {
		if _, _, code := certRun(args...); code != 1 {
			t.Errorf("a second cert %q over the files = %d, want 1", args, code)
		}
	}
	if _, stderr, code := certRun("server", "--ca-key", filepath.Join("no", "ca.key"), "--cert", "x.crt"); code != 1 || !strings.Contains(stderr, "CA") {
		t.Errorf("a missing CA key = %d: %s", code, stderr)
	}
	for _, args := range [][]string{{"ca"}, {"ca", "--host", "x", "extra"}, {"server", "extra"}} {
		if _, stderr, code := certRun(args...); code != 2 || !strings.Contains(stderr, "partition cert "+args[0]) {
			t.Errorf("cert %q = %d: %s", args, code, stderr)
		}
	}
}
