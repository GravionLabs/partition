// Package scripts_test tests the scripts of this folder.
package scripts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/GravionLabs/partition/internal/worker"
)

const (
	testRepo = "GravionLabs/delivery-sandbox"
	timeout  = 4 * time.Minute
)

var build struct {
	once sync.Once
	path string
	out  []byte
	err  error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if build.path != "" {
		os.RemoveAll(filepath.Dir(build.path))
	}
	os.Exit(code)
}

// binary builds the candidate the script runs, once.
func binary(t *testing.T) string {
	t.Helper()
	build.once.Do(func() {
		dir, err := os.MkdirTemp("", "candidate-test")
		if err != nil {
			build.err = err
			return
		}
		build.path = filepath.Join(dir, "partition")
		build.out, build.err = exec.Command("go", "build", "-o", build.path, "../cmd/partition").CombinedOutput()
	})
	if build.err != nil {
		t.Fatalf("build: %v\n%s", build.err, build.out)
	}
	return build.path
}

func needs(t *testing.T, commands ...string) {
	t.Helper()
	for _, command := range commands {
		if _, err := exec.LookPath(command); err != nil {
			t.Skip(command + " is not installed")
		}
	}
}

func needsDocker(t *testing.T) {
	t.Helper()
	needs(t, "bash", "docker")
	for _, args := range [][]string{{"info"}, {"compose", "version"}} {
		if exec.Command("docker", args...).Run() != nil {
			t.Skip("Docker with Compose is not available")
		}
	}
}

// environment is that of the test without what would reach an instance in
// operation or its app, with more added.
func environment(more ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.HasPrefix(name, "PARTITION_") || name == "GH_TOKEN"
	})
	return append(env, more...)
}

func script(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "bash", append([]string{"try-candidate.sh"}, args...)...)
	cmd.Env = env
	return cmd
}

func run(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := script(t, env, args...)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatalf("the script did not run: %v", err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

var runID = regexp.MustCompile(`try-candidate: run (\S+)`)

// gone fails when the run of out left a process, a container, a volume, a
// network or a file in tmp.
func gone(t *testing.T, out, tmp string) {
	t.Helper()
	found := runID.FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("the output names no run:\n%s", out)
	}
	filter := "label=com.docker.compose.project=partition-candidate-" + found[1]
	for _, kind := range [][]string{{"ps", "-a"}, {"volume", "ls"}, {"network", "ls"}} {
		left, err := exec.Command("docker", append(kind, "-q", "--filter", filter)...).Output()
		if err != nil || len(bytes.TrimSpace(left)) != 0 {
			t.Errorf("%v of the run is left: %s %v", kind, left, err)
		}
	}
	// Every process of a run names a file below its directory.
	processes, err := exec.Command("ps", "-A", "-o", "args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(processes), tmp+"/partition-candidate.") {
		t.Errorf("a process of the run is left:\n%s", processes)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("the run left %s", e.Name())
	}
}

func contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("the output lacks %q:\n%s", w, out)
		}
	}
}

func file(t *testing.T, name, content string, mode fs.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalRun(t *testing.T) {
	t.Parallel()
	needsDocker(t)
	tmp := t.TempDir()
	out, code := run(t, environment("TMPDIR="+tmp), "--local", binary(t))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	contains(t, out, "database: migrating with the candidate", "worker: registered", "try-candidate: passed")
	gone(t, out, tmp)
}

func TestMigrationThatFailsEndsTheRun(t *testing.T) {
	t.Parallel()
	needsDocker(t)
	tmp := t.TempDir()
	// The dump has a table the first migration creates.
	dump := file(t, "broken.sql", "CREATE TABLE events (x int);\n", 0o600)
	out, code := run(t, environment("TMPDIR="+tmp), "--local", "--dump", dump, binary(t))
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	contains(t, out, "the migration of the candidate failed", "events")
	if strings.Contains(out, "worker: registered") {
		t.Errorf("the run went on after the migration:\n%s", out)
	}
	gone(t, out, tmp)
}

func TestInterruptCleansUp(t *testing.T) {
	t.Parallel()
	needsDocker(t)
	tmp := t.TempDir()
	cmd := script(t, environment("TMPDIR="+tmp), "--local", binary(t))
	// A group of its own, to send it what Ctrl-C sends.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out lockedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); !strings.Contains(out.String(), "try-candidate: candidate: "); time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > timeout {
			t.Fatalf("the script did not start:\n%s", out.String())
		}
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code == 0 {
		t.Errorf("an interrupted run passed:\n%s", out.String())
	}
	gone(t, out.String(), tmp)
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	needs(t, "bash")
	candidate := binary(t)
	for name, test := range map[string]struct {
		env  []string
		args []string
		code int
		want string
	}{
		"database in operation":   {env: []string{"PARTITION_DATABASE_URL=postgres://x"}, args: []string{"--local", candidate}, code: 1, want: "PARTITION_DATABASE_URL is set"},
		"empty database variable": {env: []string{"PARTITION_DATABASE_URL="}, args: []string{"--local", candidate}, code: 1, want: "PARTITION_DATABASE_URL is set"},
		"no binary":               {args: []string{"--local"}, code: 2, want: "usage:"},
		"not a binary":            {args: []string{"--local", "candidate_test.go"}, code: 2, want: "no executable file"},
		"more time":               {args: []string{"--minutes", "61", candidate}, code: 2, want: "--minutes"},
		"no time":                 {args: []string{"--minutes", "0", candidate}, code: 2, want: "--minutes"},
		"more money":              {args: []string{"--usd", "10.01", candidate}, code: 2, want: "--usd"},
		"no money":                {args: []string{"--usd", "0", candidate}, code: 2, want: "--usd"},
		"no dump":                 {args: []string{"--dump", "none.dump", candidate}, code: 2, want: "cannot read the dump"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir()
			out, code := run(t, environment(append(test.env, "TMPDIR="+tmp)...), test.args...)
			if code != test.code {
				t.Errorf("exit %d, want %d:\n%s", code, test.code, out)
			}
			contains(t, out, test.want)
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Errorf("a refused run made files: %v %v", entries, err)
			}
		})
	}
}

// TestNamesAndSettings holds the instance of a run apart from one in
// operation: by the names it uses.
func TestNamesAndSettings(t *testing.T) {
	t.Parallel()
	needs(t, "bash")
	dir := filepath.Join(t.TempDir(), "settings")
	out, code := run(t, environment(), "--settings", dir, "--minutes", "20", "--usd", "2.5", binary(t))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	found := runID.FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("the output names no run:\n%s", out)
	}
	id := found[1]
	contains(t, out,
		"database: compose project partition-candidate-"+id+" of deploy/compose.test.yaml",
		"dispatcher: https://127.0.0.1:",
		"worker: candidate-"+id+" of the user candidate",
		"label agent:debug, base candidate-test/"+id)

	settings, err := config.Load(filepath.Join(dir, "partition.yaml"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if got := settings.Repositories(); !slices.Equal(got, []string{testRepo}) {
		t.Errorf("repositories %v", got)
	}
	if got := settings.Base(testRepo); got != "candidate-test/"+id {
		t.Errorf("base %q", got)
	}
	if got := settings.Labels(testRepo).Accept; got != "agent:debug" {
		t.Errorf("accept label %q", got)
	}
	if !settings.CloseIssues(testRepo) {
		t.Error("a merge would not close its issue")
	}
	if l := settings.DailyCostLimit; l == nil || l.USD != 2.5 {
		t.Errorf("cost limit %+v", l)
	}

	w, err := worker.LoadConfig(filepath.Join(dir, "worker.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "candidate-"+id {
		t.Errorf("worker name %q", w.Name)
	}
	// The script resolves the links of the directory, as of /tmp on macOS.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(w.Repositories, dir+"/clones/") && !strings.HasPrefix(w.Repositories, resolved+"/clones/") {
		t.Errorf("clones %q are outside of %s", w.Repositories, dir)
	}
	if time.Duration(w.TimeLimit) != 20*time.Minute {
		t.Errorf("time limit %s", time.Duration(w.TimeLimit))
	}
	if info, err := os.Stat(filepath.Join(dir, "dispatcher.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("dispatcher.key: %v %v", info, err)
	}
	review, err := os.ReadFile(filepath.Join(dir, "review.md"))
	if err != nil || !bytes.Contains(review, []byte("{pull}")) || !bytes.Contains(review, []byte("candidate/two.txt")) {
		t.Errorf("review prompt %q: %v", review, err)
	}
}

func TestEmptyKeepsTheSchema(t *testing.T) {
	t.Parallel()
	url := storetest.NewDatabase(t)
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, "operation"); err != nil {
		t.Fatal(err)
	}
	statement, err := os.ReadFile("candidate/empty.sql")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, string(statement)); err != nil {
		t.Fatal(err)
	}
	if exists, err := s.UserExists(ctx, "operation"); err != nil || exists {
		t.Errorf("the user is still there: %v %v", exists, err)
	}
	pending, err := store.PendingMigrations(ctx, pool, "dev")
	if err != nil || len(pending.Missing) != 0 || len(pending.Unknown) != 0 {
		t.Errorf("the migrations are not recorded any more: %+v %v", pending, err)
	}
}

func TestJudge(t *testing.T) {
	t.Parallel()
	needs(t, "jq")
	type item struct {
		Repo      string         `json:"repo"`
		Number    int            `json:"number"`
		Outcome   string         `json:"outcome"`
		Reason    string         `json:"handover_reason,omitempty"`
		Sessions  map[string]int `json:"sessions"`
		Rounds    int            `json:"review_rounds"`
		Conflicts int            `json:"conflicts"`
	}
	good := []item{
		{testRepo, 1, "merged", "", map[string]int{"implement": 1, "review": 1}, 1, 0},
		{testRepo, 2, "merged", "", map[string]int{"implement": 1, "review": 2, "fix": 1}, 2, 0},
		{testRepo, 3, "merged", "", map[string]int{"implement": 1, "review": 1, "fix": 1}, 1, 1},
	}
	with := func(i int, change func(*item)) []item {
		items := slices.Clone(good)
		change(&items[i])
		return items
	}
	for name, test := range map[string]struct {
		items  []item
		pushed int
		ok     bool
		want   string
	}{
		"all as expected":           {items: good, pushed: 1, ok: true, want: "ok   #3"},
		"the first was sent back":   {items: with(0, func(i *item) { i.Rounds = 2 }), pushed: 1, want: "FAIL #1: expected merged at once; happened: merged, 2 review rounds"},
		"the second passed at once": {items: with(1, func(i *item) { i.Rounds, i.Sessions = 1, nil }), pushed: 1, want: "FAIL #2"},
		"no conflict":               {items: with(2, func(i *item) { i.Conflicts = 0 }), pushed: 1, want: "FAIL #3"},
		"nothing was pushed":        {items: good, want: "FAIL #3"},
		"handed over": {items: with(0, func(i *item) { i.Outcome, i.Reason = "handed over", "budget used" }), pushed: 1,
			want: "happened: handed over, 1 review rounds, 0 fix sessions, 0 conflicts, handover: budget used"},
		"merged by hand": {items: with(0, func(i *item) { i.Outcome = "merged by hand" }), pushed: 1, want: "FAIL #1"},
		"not accepted":   {items: good[1:], pushed: 1, want: "FAIL #1: expected merged at once; happened: it was not accepted"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			report, err := json.Marshal(map[string]any{"items": test.items})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("jq", "--arg", "repo", testRepo, "--argjson", "one", "1", "--argjson", "two", "2",
				"--argjson", "three", "3", "--argjson", "pushed", strconv.Itoa(test.pushed), "-f", "candidate/judge.jq")
			cmd.Stdin = bytes.NewReader(report)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var judged struct {
				OK    bool     `json:"ok"`
				Lines []string `json:"lines"`
			}
			if err := json.Unmarshal(out, &judged); err != nil {
				t.Fatal(err)
			}
			if judged.OK != test.ok || len(judged.Lines) != 3 {
				t.Errorf("ok %v, %d lines: %v", judged.OK, len(judged.Lines), judged.Lines)
			}
			contains(t, strings.Join(judged.Lines, "\n"), test.want)
		})
	}
}

// fakeGH stands in for gh. It creates the first issue and refuses the second,
// and cannot delete the branch of that issue.
const fakeGH = `#!/usr/bin/env bash
echo "$*" >>"$FAKE_DIR/calls"
case "$*" in
"issue list"*"--state open --label"*) ;;
"issue list"*) [[ ! -f "$FAKE_DIR/body" ]] || jq -n --rawfile body "$FAKE_DIR/body" '[{number: 101, state: "OPEN", body: $body}]' ;;
"issue create"*)
	[[ ! -f "$FAKE_DIR/body" ]] || exit 1
	while [[ $# -gt 0 ]]; do
		[[ "$1" != --body-file ]] || cp "$2" "$FAKE_DIR/body"
		shift
	done
	echo https://github.com/owner/repo/issues/101 ;;
"pr list"*) echo '[{"number":7,"baseRefName":"main","headRefName":"agent/101-delivery"},{"number":8,"baseRefName":"main","headRefName":"other"}]' ;;
*"matching-refs"*) echo 1 ;;
*"--method DELETE"*agent/101-delivery) exit 1 ;;
*".default_branch"*) echo main ;;
*"git/ref/heads/main"*) echo 0123456789012345678901234567890123456789 ;;
esac
`

func TestFailureRemovesWhatItWrote(t *testing.T) {
	t.Parallel()
	needsDocker(t)
	needs(t, "jq", "git", "base64")
	fake, tmp := t.TempDir(), t.TempDir()
	// claude is only looked for: no session starts.
	for name, content := range map[string]string{"gh": fakeGH, "claude": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(fake, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// With a dump nothing is downloaded.
	dump := file(t, "empty.sql", "SELECT 1;\n", 0o600)
	env := environment("TMPDIR="+tmp, "FAKE_DIR="+fake, "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PARTITION_GITHUB_APP_ID=1", "PARTITION_GITHUB_APP_KEY_FILE="+filepath.Join(fake, "none.pem"))
	out, code := run(t, env, "--dump", dump, binary(t))
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	found := runID.FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("the output names no run:\n%s", out)
	}
	calls, err := os.ReadFile(filepath.Join(fake, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	base := "candidate-test/" + found[1]
	contains(t, string(calls),
		"ref=refs/heads/"+base,
		"issue close 101 --repo "+testRepo,
		"pr close 7 --repo "+testRepo,
		"--method DELETE repos/"+testRepo+"/git/refs/heads/"+base,
		"--method DELETE repos/"+testRepo+"/git/refs/heads/agent/101-delivery")
	if strings.Contains(string(calls), "pr close 8") {
		t.Error("a pull request of another was closed")
	}
	contains(t, out, "database: emptied after the migration", "cannot create an issue",
		"could not remove: branch agent/101-delivery of "+testRepo)
	gone(t, out, tmp)
}
