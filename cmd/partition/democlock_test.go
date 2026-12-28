package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// With a fixed clock two runs of the demo, each loaded and served anew, say the
// same, down to every time: what the web app shows comes from these reads.
func TestTwoRunsOfADemoWithAFixedClockShowTheSameTimes(t *testing.T) {
	t.Parallel()
	const clock = "2026-01-15T14:00:00Z"
	dir := t.TempDir()
	binary := filepath.Join(dir, "partition")
	build(t, binary, "1.0.0")
	config := demoConfig(t)
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	command(t, dir, binary, "cert", "init", "--host", "127.0.0.1", "--cert", crt, "--key", key)

	first := demoReads(t, clock, binary, config, crt, key)
	time.Sleep(1100 * time.Millisecond) // past the second of the first run
	second := demoReads(t, clock, binary, config, crt, key)
	for path, want := range first {
		if got := second[path]; got != want {
			t.Errorf("%s differs between two runs:\n%s\nthen:\n%s", path, want, got)
		}
	}
	if len(first) != len(second) {
		t.Errorf("%d reads, then %d", len(first), len(second))
	}
	// The dispatcher stands at the clock, and so does what was loaded last.
	for _, field := range []string{`"read_at":"` + clock + `"`, `"last_seen":"` + clock + `"`} {
		if state := first[protocol.PathState]; !strings.Contains(state, field) {
			t.Errorf("no %s in the state:\n%s", field, state)
		}
	}
}

// demoReads loads the demo into a new database, starts a dispatcher on it and
// returns what it answers, by path.
func demoReads(t *testing.T, clock, binary, config, crt, key string) map[string]string {
	t.Helper()
	env := append(os.Environ(), envDatabaseURL+"="+storetest.NewMigratedDatabase(t, store.Migrate), demo.EnvClock+"="+clock)
	output := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		var failed strings.Builder
		cmd.Env, cmd.Stderr = env, &failed
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v: %s%s", args, err, out, failed.String())
		}
		return string(out)
	}
	output("demo", "load", "--config", config)
	token := strings.TrimSpace(strings.SplitN(output("token", "create-read", demo.User, "--all"), "\n", 2)[0])

	out := &lines{}
	cmd := exec.Command(binary, "dispatch", "--listen", "127.0.0.1:0", "--config", config, "--cert", crt, "--key", key)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			t.Errorf("the dispatcher did not stop:\n%s", out)
		}
	}()
	address := regexp.MustCompile(`Dispatching on (https://[0-9.:]+)`)
	// It says so last: the reaction loop has started.
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), "holds the demo"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no dispatcher of a demo:\n%s", out)
		}
	}
	base := address.FindStringSubmatch(out.String())[1]
	// The certificate is the one made above.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	defer client.CloseIdleConnections()

	reads := map[string]string{}
	read := func(path string) string {
		t.Helper()
		request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		answer, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		body, err := io.ReadAll(answer.Body)
		if err != nil || answer.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s %v", path, answer.StatusCode, body, err)
		}
		reads[path] = string(body)
		return string(body)
	}
	period := url.Values{"since": {"2026-01-14T00:00:00Z"}, "until": {"2026-01-16T00:00:00Z"}}.Encode()
	var state struct {
		Items []struct {
			Repo   string `json:"repo"`
			Number int    `json:"number"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(read(protocol.PathState)), &state); err != nil || len(state.Items) == 0 {
		t.Fatalf("no items: %v", err)
	}
	for _, item := range state.Items {
		of := "?" + url.Values{"repo": {item.Repo}, "number": {strconv.Itoa(item.Number)}}.Encode()
		read(protocol.PathItemEvents + of)
		read(protocol.PathFindings + of)
	}
	read(protocol.PathReport + "?" + period)
	read(protocol.PathTotals + "?" + period)
	read(protocol.PathTrends + "?time_zone=UTC&" + period)
	read(protocol.PathIntake)
	return reads
}
