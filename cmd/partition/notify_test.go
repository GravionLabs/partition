package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: it sets the transport of the notifications.
func TestNotifyTest(t *testing.T) {
	const secret = "s3cret-topic"
	var bodies []string
	status := http.StatusOK
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		w.WriteHeader(status)
	}))
	defer server.Close()
	notifyTransport = server.Client().Transport
	defer func() { notifyTransport = nil }()

	dir := t.TempDir()
	example, err := os.ReadFile("../../deploy/partition.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	config := write("partition.yaml", string(example)+"\nnotify:\n  url_file: url\n", 0o600)
	without := write("without.yaml", string(example), 0o600)

	var all strings.Builder
	runNotify := func(config string) int {
		var stdout, stderr strings.Builder
		code := run([]string{"notify", "test", "--config", config}, &stdout, &stderr)
		all.WriteString(stdout.String() + stderr.String())
		return code
	}
	if code := runNotify(without); code != 1 || len(bodies) != 0 {
		t.Fatalf("without the section: %d, %v", code, bodies)
	}
	write("url", server.URL+"/"+secret+"\n", 0o600)
	if code := runNotify(config); code != 0 || len(bodies) != 1 || !strings.Contains(bodies[0], `"reason":"test"`) {
		t.Fatalf("test: %d, %v\n%s", code, bodies, all.String())
	}
	status = http.StatusForbidden
	if code := runNotify(config); code != 1 {
		t.Errorf("a refusing receiver: %d", code)
	}
	for _, content := range []string{"http://host/" + secret, "https://%zz/" + secret, ""} {
		write("url", content, 0o600)
		if code := runNotify(config); code != 1 {
			t.Errorf("%q: %d", content, code)
		}
	}
	write("url", server.URL+"/"+secret, 0o644)
	if code := runNotify(config); code != 1 {
		t.Errorf("a file others can read: %d", code)
	}
	if strings.Contains(all.String(), secret) || strings.Contains(all.String(), server.URL) {
		t.Errorf("the output names the address:\n%s", all.String())
	}
}
