package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// keptMachine is a machine with one clone and a configuration of its worker.
type keptMachine struct {
	t             *testing.T
	clone, config string
}

func newKeptMachine(t *testing.T) keptMachine {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv(envDatabaseURL, "")
	m := keptMachine{t: t, clone: filepath.Join(root, "Source", "owner", "repo"), config: filepath.Join(root, "worker.yaml")}
	origin := filepath.Join(root, "origin.git")
	m.git(root, "init", "-q", "--bare", "-b", "main", origin)
	m.git(root, "clone", "-q", origin, m.clone)
	m.git(m.clone, "commit", "-q", "--allow-empty", "-m", "first")
	m.git(m.clone, "push", "-q", "origin", "HEAD:main")
	config := "slots: 1\nrepositories: " + filepath.Join(root, "Source", "{owner}", "{repo}") +
		"\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) +
		"\nharnesses:\n  - harness: claude\n    accounts: [personal]\n"
	if err := os.WriteFile(m.config, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m keptMachine) git(dir string, args ...string) string {
	m.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// keep makes what a worker keeps of a session: a detached worktree and a kept
// branch with one commit that no remote has, made at date.
func (m keptMachine) keep(name, date string) (path string) {
	m.t.Helper()
	path = filepath.Join(m.clone, ".worktrees", "partition-"+name)
	m.git(m.clone, "worktree", "add", "-q", "--detach", path, "origin/main")
	m.t.Setenv("GIT_COMMITTER_DATE", date)
	m.git(path, "commit", "-q", "--allow-empty", "-m", name)
	if err := os.Unsetenv("GIT_COMMITTER_DATE"); err != nil {
		m.t.Fatal(err)
	}
	m.git(path, "branch", "partition/kept/"+name)
	return path
}

// kept runs partition worker kept with the answer on stdin.
func (m keptMachine) kept(answer string, want int, args ...string) (stdout, stderr string) {
	m.t.Helper()
	var out, errs bytes.Buffer
	all := append([]string{args[0], "--config", m.config}, args[1:]...)
	if code := keptCommand(all, strings.NewReader(answer), &out, &errs); code != want {
		m.t.Fatalf("worker kept %s = %d, want %d\n%s%s", strings.Join(args, " "), code, want, out.String(), errs.String())
	}
	return out.String(), errs.String()
}

func (m keptMachine) branches() string {
	return m.git(m.clone, "for-each-ref", "--format=%(refname:short)", "refs/heads/partition")
}

func TestWorkerKeptList(t *testing.T) {
	m := newKeptMachine(t)
	var out, errs bytes.Buffer
	args := []string{"worker", "kept", "list", "--config", m.config}
	if code := run(args, &out, &errs); code != 0 || out.String() != "Nothing is kept.\n" {
		t.Fatalf("code %d: %q %q", code, out.String(), errs.String())
	}
	if got, _ := m.kept("", 0, "list", "--json"); got != `{"kept":[]}`+"\n" {
		t.Errorf("json: %q", got)
	}

	path := m.keep("job-1-lease-2", "2020-01-02T00:00:00Z")
	text, _ := m.kept("", 0, "list")
	inOrder(t, text, "JOB-LEASE", "job-1-lease-2", "owner/repo", "partition/kept/job-1-lease-2", "d  ", path, " B")

	text, _ = m.kept("", 0, "list", "--json")
	var got struct {
		Kept []struct {
			Name, Repo string
			Branches   []struct {
				Name string
				Age  int64 `json:"age_seconds"`
			}
			Worktree struct {
				Path string
				Size int64 `json:"size_bytes"`
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Kept) != 1 || got.Kept[0].Name != "job-1-lease-2" || got.Kept[0].Repo != "owner/repo" ||
		len(got.Kept[0].Branches) != 1 || got.Kept[0].Branches[0].Name != "partition/kept/job-1-lease-2" ||
		got.Kept[0].Branches[0].Age < 86400 || got.Kept[0].Worktree.Path != path || got.Kept[0].Worktree.Size <= 0 {
		t.Errorf("listed %s", text)
	}
}

func TestWorkerKeptRemoveAsksAndRemovesOne(t *testing.T) {
	m := newKeptMachine(t)
	path := m.keep("job-1-lease-2", "2020-01-02T00:00:00Z")
	other := m.keep("job-3-lease-4", "2020-01-02T00:00:00Z")
	if err := os.WriteFile(filepath.Join(path, "untracked"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, answer := range []string{"", "\n", "no\n"} {
		out, _ := m.kept(answer, 1, "remove", "job-1-lease-2")
		inOrder(t, out, path+", with uncommitted changes", "commits no remote has: 1", "Delete this?", "Nothing was removed.")
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := m.kept("y\n", 0, "remove", "job-1-lease-2")
	inOrder(t, out, "Removed the worktree "+path, "Removed the branch partition/kept/job-1-lease-2")
	if _, err := os.Stat(path); err == nil || m.branches() != "partition/kept/job-3-lease-4" {
		t.Errorf("left: %q", m.branches())
	}

	// Flags may follow the name; --yes does not ask.
	m.git(other, "switch", "-q", "-c", "mine")
	m.git(other, "switch", "-q", "--detach")
	out, _ = m.kept("", 0, "remove", "job-3-lease-4", "--yes")
	if strings.Contains(out, "Delete this?") {
		t.Errorf("asked: %s", out)
	}
	inOrder(t, out, "no uncommitted changes", "The local branch mine still holds removed commits; they are kept again")
	m.git(m.clone, "rev-parse", "--verify", "mine")

	_, errs := m.kept("", 1, "remove", "job-9-lease-9", "--yes")
	inOrder(t, errs, `nothing is kept under the name "job-9-lease-9"`)
}

func TestWorkerKeptRemoveOlderThan(t *testing.T) {
	m := newKeptMachine(t)
	old := m.keep("job-1-lease-2", "2020-01-02T00:00:00Z")
	busy := m.keep("job-3-lease-4", "2020-01-02T00:00:00Z")
	young := m.keep("job-5-lease-6", "2099-01-02T00:00:00Z")
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_ = process.Wait()
	})
	marker := `{"pid":` + strconv.Itoa(process.Process.Pid) + `}`
	if err := os.WriteFile(busy+".cleanup", []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}

	_, errs := m.kept("", 1, "remove", "job-3-lease-4", "--yes")
	inOrder(t, errs, "job-3-lease-4 of owner/repo is not removed", "names a live process")

	out, errs := m.kept("", 0, "remove", "--older-than", "720h", "--yes")
	inOrder(t, errs, "job-3-lease-4 of owner/repo is not removed", "names a live process")
	inOrder(t, out, "Removed the worktree "+old)
	for path, want := range map[string]bool{old: false, busy: true, young: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: %v", path, err)
		}
	}
	if got := m.branches(); got != "partition/kept/job-3-lease-4\npartition/kept/job-5-lease-6" {
		t.Errorf("branches: %q", got)
	}
}

func TestWorkerKeptRefuses(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	for _, c := range []struct {
		code int
		args []string
	}{
		{2, nil},
		{2, []string{"prune"}},
		{2, []string{"list"}},
		{2, []string{"list", "--config", missing, "name"}},
		{2, []string{"remove", "--config", missing}},
		{2, []string{"remove", "--config", missing, "a", "b"}},
		{2, []string{"remove", "--config", missing, "a", "--older-than", "1h"}},
		{2, []string{"remove", "--config", missing, "--older-than", "30d"}},
		{2, []string{"remove", "--config", missing, "--older-than", "-1h"}},
		{2, []string{"remove", "--config", missing, "--older-than", ""}},
		{2, []string{"remove", "a"}},
		{1, []string{"list", "--config", missing}},
	} {
		var out, errs bytes.Buffer
		if code := keptCommand(c.args, io.MultiReader(), &out, &errs); code != c.code {
			t.Errorf("worker kept %v = %d, want %d: %s", c.args, code, c.code, errs.String())
		}
	}
}
