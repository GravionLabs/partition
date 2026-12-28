package main

import (
	"bytes"
	"context"
	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestLogFlags(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := filepath.Join(dir, "open")
	token := filepath.Join(dir, "token")
	for path, mode := range map[string]os.FileMode{open: 0o644, token: 0o600} {
		if err := os.WriteFile(path, []byte("some-key"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(dir, "worker.yaml")
	content := "slots: 1\nrepositories: " + dir + "/{owner}/{repo}\nharnesses: [{harness: claude, accounts: [a]}]\n" +
		"dispatcher_fingerprint: sha256:" + strings.Repeat("a", 64) + "\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	viewer := []string{"--logs-url", "https://server:45341", "--logs-fingerprint", "sha256:" + strings.Repeat("b", 64)}
	commands := map[string][]string{
		"worker":   {"worker", "--dispatcher", "https://x", "--token-file", token, "--config", config},
		"dispatch": {"dispatch", "--listen", "127.0.0.1:0", "--config", config, "--cert", config, "--key", config},
	}
	for name, command := range commands {
		for flags, want := range map[string]struct {
			args []string
			code int
			text string
		}{
			"URL alone":    {[]string{"--logs-url", "https://server:45341"}, 2, "go together"},
			"key alone":    {[]string{"--logs-key-file", token}, 2, "go together"},
			"readable key": {append([]string{"--logs-key-file", open}, viewer...), 1, "it must have 0600"},
		} {
			var stdout, stderr bytes.Buffer
			code := run(append(append([]string{}, command...), want.args...), &stdout, &stderr)
			if code != want.code || !strings.Contains(stderr.String(), want.text) {
				t.Errorf("%s, %s: code %d, %s", name, flags, code, stderr.String())
			}
		}
	}
}

// output is what a command writes while it runs.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

func await(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s", what)
		}
	}
}

// A running dispatcher and a running worker send their lines, and none holds a
// token or a key.
// Not parallel: it sets environment variables and signals this process.
func TestDispatcherAndWorkerSendTheirLogs(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// The job fails at the clone: no call may reach GitHub.
	write("gh", "#!/bin/sh\nexit 1\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	command := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q = %d: %s", args, code, stderr.String())
		}
		return strings.TrimSpace(stdout.String())
	}
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	fingerprint := command("cert", "init", "--host", "127.0.0.1", "--cert", crt, "--key", key)
	command("user", "create", "owner")
	command("user", "grant", "owner", "a/b")
	token := command("token", "create", "owner", "server")

	viewer := logstest.New(t)
	logFlags := []string{
		"--logs-url", viewer.URL(), "--logs-fingerprint", viewer.Fingerprint(),
		"--logs-key-file", write("logs.key", logstest.Key+"\n", 0o600),
	}
	partition := write("partition.yaml", "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n", 0o600)

	ctx := context.Background()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.GrantRepo(ctx, "owner", "a/b"); err != nil {
		t.Fatal(err)
	}
	set, err := dispatcher.RepositorySetting(config.Repo{Repo: "a/b", Base: "main", User: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ImportSettings(ctx, []store.Setting{set}, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := s.EnqueueJob(ctx, tx, store.JobSpec{
			User: "owner", Item: store.ItemRef{Repo: "a/b", Number: 1},
			Session: protocol.Session{
				Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
				Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
			},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	start := func(args []string) (*output, *output, <-chan int) {
		stdout, stderr := &output{}, &output{}
		done := make(chan int, 1)
		go func() { done <- run(append(args, logFlags...), stdout, stderr) }()
		return stdout, stderr, done
	}
	dispatched, dispatcherLog, dispatcherDone := start([]string{"dispatch", "--listen", "127.0.0.1:0", "--config", partition, "--cert", crt, "--key", key})
	address := regexp.MustCompile(`https://127\.0\.0\.1:\d+`)
	await(t, "dispatcher", func() bool { return address.MatchString(dispatched.String()) })
	config := write("worker.yaml", "slots: 1\nname: elsewhere\nrepositories: "+dir+"/clones/{owner}/{repo}\n"+
		"harnesses: [{harness: claude, accounts: [personal]}]\ndispatcher_fingerprint: "+fingerprint+"\n", 0o600)
	_, workerLog, workerDone := start([]string{"worker", "--dispatcher", address.FindString(dispatched.String()), "--token-file", write("worker.token", token+"\n", 0o600), "--config", config})
	await(t, "result", func() bool { return strings.Contains(workerLog.String(), "result sent") })
	await(t, "events", func() bool {
		for _, line := range viewer.Lines("job leased") {
			if line["type"] == "job.leased" {
				return true
			}
		}
		return false
	})

	// Both commands wait for this signal.
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	for name, done := range map[string]<-chan int{"dispatcher": dispatcherDone, "worker": workerDone} {
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("%s = %d: %s%s", name, code, dispatcherLog, workerLog)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("the %s did not stop", name)
		}
	}

	if want := "New items of a/b: flow default v"; !strings.Contains(dispatched.String(), want) {
		t.Errorf("the start of the dispatcher %q, want %q", dispatched.String(), want)
	}

	job := map[string]string{"worker": "server", "repo": "a/b", "item": "a/b#1", "role": "writer"}
	with := func(more ...string) map[string]string {
		out := map[string]string{}
		for k, v := range job {
			out[k] = v
		}
		for i := 0; i < len(more); i += 2 {
			out[more[i]] = more[i+1]
		}
		return out
	}
	viewer.Want("job leased", with("service", "worker"))
	viewer.Want("worktree not prepared", with("service", "worker"))
	viewer.Want("result sent", with("service", "worker"))
	viewer.Want("request", with("service", "dispatcher", "exchange", "pull", "outcome", "leased"))
	viewer.Want("request", with("service", "dispatcher", "exchange", "result"))
	// The dispatcher sends the events of the log beside its lines.
	viewer.Want("job leased", map[string]string{
		"service": "dispatcher", "type": "job.leased", "source": "dispatcher",
		"item": "a/b#1", "repo": "a/b", "worker": "server",
	})
	for _, message := range []string{"job leased", "result sent"} {
		for _, line := range viewer.Lines(message) {
			if line["job"] == nil || line["lease"] == nil {
				t.Errorf("%s names no job or lease: %v", message, line)
			}
		}
	}
	for _, secret := range []string{token, logstest.Key, "Authorization", "Bearer "} {
		if strings.Contains(viewer.Raw(), secret) {
			t.Errorf("a line holds %q", secret)
		}
	}
	for _, terminal := range []string{dispatcherLog.String(), workerLog.String()} {
		if strings.Contains(terminal, "service=") {
			t.Errorf("the terminal shows the fields of the viewer: %s", terminal)
		}
	}
}
