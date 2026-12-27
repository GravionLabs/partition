package worker

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The token has no shape a filter knows, so only the worker can keep it out.
const jobToken = "job-token-0123456789"

// tokenJob is a job with a token of the session app. use is what its session
// runs, before it writes a result.
func tokenJob(f *fixture, token string, expires time.Time, use string) protocol.Job {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.trace, "use"), []byte(use), 0o644); err != nil {
		f.t.Fatal(err)
	}
	j := job("use")
	j.GitHubToken = &protocol.SessionToken{Token: token, ExpiresAt: expires}
	return j
}

// tokenFixture is a fixture whose temporary files are its own, with the logins
// of a person in every place git and gh look.
func tokenFixture(t *testing.T) (f *fixture, temp string) {
	t.Helper()
	f = newFixture(t)
	temp = t.TempDir()
	t.Setenv("TMPDIR", temp)
	dir := t.TempDir()
	askpass := filepath.Join(dir, "askpass")
	script(t, askpass, "#!/bin/sh\necho person-askpass\n")
	helper := `"!f() { echo username=person; echo password=person-password; }; f"`
	config := filepath.Join(dir, "gitconfig")
	var content strings.Builder
	content.WriteString("[core]\n\taskPass = " + askpass + "\n\tsshCommand = false\n")
	for _, section := range []string{"credential", `credential "https://github.com"`, `credential "https://github.com/owner/repo"`,
		`credential "https://x-access-token@github.com/owner/repo"`} {
		content.WriteString("[" + section + "]\n\thelper = " + helper + "\n")
	}
	content.WriteString("[url \"git@github.com:\"]\n\tinsteadOf = https://github.com/\n\tpushInsteadOf = https://github.com/\n")
	if err := os.WriteFile(config, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GH_TOKEN", "person-gh-token")
	t.Setenv("SSH_AUTH_SOCK", "/person/agent")
	f.worker.config.Inherit.Names = append(f.worker.config.Inherit.Names, "GH_TOKEN")
	return f, temp
}

func tokenDirs(t *testing.T, temp string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(temp, tokenDirPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// recordingTools replace git and gh of the worker: each command notes the token
// it would log in with. The pull request has the description in trace/body.
func recordingTools(f *fixture) {
	f.t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		f.t.Fatal(err)
	}
	dir := f.t.TempDir()
	note := `token=$(sed -n 's/.*oauth_token: "\(.*\)"/\1/p' "$GH_CONFIG_DIR/hosts.yml" 2>/dev/null)
echo "$token ${GH_TOKEN:-none} $*" >> "$TRACE/`
	git := filepath.Join(dir, "git")
	script(f.t, git, "#!/bin/sh\n"+note+"git\"\nexec "+real+" \"$@\"\n")
	gh := filepath.Join(dir, "gh")
	script(f.t, gh, "#!/bin/sh\n"+note+`gh"
case "$1 $2" in
"repo clone") exec git clone -q '`+f.origin+`' "$4" ;;
"api --method") for a; do case "$a" in body=@*) cp "${a#body=@}" "$TRACE/body"; echo patched >> "$TRACE/patches" ;; esac; done ;;
"api repos/owner/repo/pulls/7") cat "$TRACE/body" ;;
esac
`)
	f.worker.repos.git, f.worker.repos.gh = git, gh
}

func TestTheWorkerUsesTheTokenOfTheJobForItsCommands(t *testing.T) {
	f, _ := tokenFixture(t)
	recordingTools(f)
	f.run(tokenJob(f, jobToken, time.Now().Add(time.Hour), ":"))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result %+v\n%s", r, f.logs)
	}
	// The commands that reach GitHub: every one of gh, and those of git that
	// fetch or check files out. The others read and write the clone only.
	for tool, commands := range map[string][]string{"git": {"fetch ", "worktree add ", "reset "}, "gh": {"repo clone", "api rate_limit"}} {
		calls := f.traced(tool)
		for _, command := range commands {
			found := 0
			for line := range strings.Lines(calls) {
				if !strings.Contains(line, " "+command) {
					continue
				}
				found++
				if !strings.HasPrefix(line, jobToken+" none ") {
					t.Errorf("%s ran with another login: %s", tool, line)
				}
			}
			if found == 0 {
				t.Errorf("no %s %s in %s", tool, command, calls)
			}
		}
	}
}

// look writes what a session finds of its logins.
const look = `
echo "$GH_CONFIG_DIR" > "$TRACE/dir"
ls -ld "$GH_CONFIG_DIR" "$GH_CONFIG_DIR"/* > "$TRACE/modes"
env > "$TRACE/env"
url='url=https://x-access-token@github.com/owner/repo.git'
printf '%s\n\n' "$url" | git credential fill > "$TRACE/credential" 2>&1
printf 'url=https://github.com/owner/repo\n\n' | git credential fill > "$TRACE/plain" 2>&1
printf 'url=https://github.com/other/repo\n\n' | git credential fill > "$TRACE/other" 2>&1
printf '%s\npassword=refused\n\n' "$url" | git credential reject
printf '%s\n\n' "$url" | git credential fill > "$TRACE/again" 2>&1
git ls-remote --get-url https://github.com/owner/repo > "$TRACE/url"
git ls-remote --get-url git@github.com:owner/repo.git > "$TRACE/sshurl"
git ls-remote --get-url https://github.com/other/repo > "$TRACE/otherurl"
`

func TestTheSessionGetsTheTokenInAFileAndNoLoginOfThePerson(t *testing.T) {
	f, temp := tokenFixture(t)
	f.run(tokenJob(f, jobToken, time.Now().Add(time.Hour), look))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result %+v\n%s", r, f.logs)
	}
	for _, name := range []string{"credential", "plain", "other", "again"} {
		if got := f.traced(name); !strings.Contains(got, "username=x-access-token") || !strings.Contains(got, "password="+jobToken) || strings.Contains(got, "person") {
			t.Errorf("%s: %s", name, got)
		}
	}
	for name, want := range map[string]string{
		"url": "https://x-access-token@github.com/owner/repo", "sshurl": "https://x-access-token@github.com/owner/repo.git",
		"otherurl": "https://x-access-token@github.com/other/repo",
	} {
		if got := f.traced(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	env := f.traced("env")
	for _, no := range []string{"person-gh-token", "/person/agent", jobToken} {
		if strings.Contains(env, no) {
			t.Errorf("the environment holds %s", no)
		}
	}
	dir := f.traced("dir")
	if filepath.Dir(dir) != filepath.Clean(temp) || strings.HasPrefix(dir, f.clone) {
		t.Errorf("token files in %s", dir)
	}
	for i, line := range strings.Split(f.traced("modes"), "\n") {
		want := "-rw-------"
		if i == 0 {
			want = "drwx------"
		}
		if !strings.HasPrefix(line, want) {
			t.Errorf("mode: %s", line)
		}
	}
	if left := tokenDirs(t, temp); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestAJobWithoutATokenRunsAsBefore(t *testing.T) {
	f, temp := tokenFixture(t)
	j := tokenJob(f, jobToken, time.Now(), `env > "$TRACE/env"
printf 'url=https://github.com/owner/repo\n\n' | git credential fill > "$TRACE/plain" 2>&1`)
	j.GitHubToken = nil
	f.run(j)
	f.result()
	if got := f.traced("plain"); !strings.Contains(got, "password=person-password") {
		t.Errorf("credential: %s", got)
	}
	env := f.traced("env")
	for _, want := range []string{"GH_TOKEN=person-gh-token", "SSH_AUTH_SOCK=/person/agent"} {
		if !strings.Contains(env, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Contains(env, "GH_CONFIG_DIR="+temp) || len(tokenDirs(t, temp)) != 0 {
		t.Error("token files for a job without a token")
	}
}

// GitHub refuses the token: the worker's fetch fails and offers no other login.
func TestARefusedTokenIsNotFollowedByTheLoginOfTheMachine(t *testing.T) {
	for name, token := range map[string]string{"with a token": jobToken, "without": ""} {
		t.Run(name, func(t *testing.T) {
			f, _ := tokenFixture(t)
			var mu sync.Mutex
			var logins []string
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if _, encoded, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok {
					login, _ := base64.StdEncoding.DecodeString(encoded)
					logins = append(logins, string(login))
				}
				w.Header().Set("WWW-Authenticate", `Basic realm="t"`)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()
			host := strings.TrimPrefix(server.URL, "https://")
			t.Setenv("GH_HOST", host)
			t.Setenv("GIT_SSL_NO_VERIFY", "1")
			git(t, filepath.Dir(f.origin), "clone", "-q", f.origin, f.clone)
			git(t, f.clone, "remote", "set-url", "origin", server.URL+"/owner/repo.git")

			j := job("ok")
			if token != "" {
				j.GitHubToken = &protocol.SessionToken{Token: token, ExpiresAt: time.Now().Add(time.Hour)}
			}
			f.run(j)
			if r := f.result(); r.Outcome != protocol.OutcomeFailed {
				t.Fatalf("result %+v", r)
			}
			mu.Lock()
			defer mu.Unlock()
			// With the user in the URL git first names it without a password.
			logins = slices.DeleteFunc(logins, func(l string) bool { return l == tokenUser+":" })
			want := "person:person-password"
			if token != "" {
				want = tokenUser + ":" + token
			}
			if len(logins) == 0 || slices.ContainsFunc(logins, func(l string) bool { return l != want }) {
				t.Errorf("logins %v, want only %s\n%s", logins, want, f.logs)
			}
		})
	}
}

func TestAnOriginWithALoginOfItsOwnIsNotUsed(t *testing.T) {
	f, _ := tokenFixture(t)
	git(t, filepath.Dir(f.origin), "clone", "-q", f.origin, f.clone)
	git(t, f.clone, "remote", "set-url", "origin", "https://person:person-password@example.invalid/owner/repo.git")
	f.run(tokenJob(f, jobToken, time.Now().Add(time.Hour), ":"))
	if r := f.result(); r.Outcome != protocol.OutcomeFailed || !strings.Contains(r.Summary, "login of its own") {
		t.Errorf("result %+v", r)
	}
	if strings.Contains(f.logs.String(), "person-password") {
		t.Errorf("the password is logged:\n%s", f.logs)
	}
}

func TestTheTokenFilesGoWithAStoppedSession(t *testing.T) {
	f, temp := tokenFixture(t)
	j := tokenJob(f, jobToken, time.Now().Add(time.Hour), `echo started > "$TRACE/started"; exec sleep 30`)
	ctx, stop := context.WithCancelCause(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.worker.runJob(ctx, j, f.worker.inForce())
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	if len(tokenDirs(t, temp)) != 1 {
		t.Fatalf("token directories %v", tokenDirs(t, temp))
	}
	stop(errShutdown)
	<-done
	if left := tokenDirs(t, temp); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestTheNextWorkerRemovesTheTokenFilesOfOneThatCrashed(t *testing.T) {
	f, temp := tokenFixture(t)
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	dir := func(pid int) string {
		path := filepath.Join(temp, tokenDirPrefix+strconv.Itoa(pid)+"-1")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	crashed, exchanged, running := dir(gone.Process.Pid), dir(os.Getpid()), dir(os.Getppid())
	used, err := f.worker.repos.credential("owner/repo", protocol.SessionToken{Token: jobToken})
	if err != nil {
		t.Fatal(err)
	}
	f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	if exists(crashed) || exists(exchanged) || !exists(running) || !exists(used.dir) {
		t.Errorf("left: %v", tokenDirs(t, temp))
	}
}

// waitForToken waits in the session until gh has the new token, then asks git.
const waitForToken = `
while ! grep -q new-token "$GH_CONFIG_DIR/hosts.yml"; do sleep 0.02; done
printf 'url=https://github.com/owner/repo\n\n' | git credential fill > "$TRACE/plain" 2>&1`

func TestARunningSessionUsesTheNewToken(t *testing.T) {
	f, _ := tokenFixture(t)
	f.worker.timing.tokenMargin = time.Minute
	f.dispatcher.newToken = func() *protocol.SessionToken {
		return &protocol.SessionToken{Token: "new-token-987654", ExpiresAt: time.Now().Add(time.Hour)}
	}
	// Still valid, but within the margin.
	f.run(tokenJob(f, jobToken, time.Now().Add(30*time.Second), waitForToken))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result %+v", r)
	}
	if got := f.traced("plain"); !strings.Contains(got, "password=new-token-987654") {
		t.Errorf("credential: %s", got)
	}
	f.dispatcher.snapshot(func() {
		if n := len(f.dispatcher.tokens); n != 1 || f.dispatcher.tokens[0].JobID != "job-17" || f.dispatcher.tokens[0].LeaseID != "lease-31" {
			t.Errorf("requests %+v", f.dispatcher.tokens)
		}
	})
}

// The dispatcher gives no token for a while and the old one has ended: the
// session goes on and what logs in waits for the next one.
func TestAPushWaitsForTheNextToken(t *testing.T) {
	f, _ := tokenFixture(t)
	asked := 0
	f.dispatcher.newToken = func() *protocol.SessionToken {
		if asked++; asked < 30 {
			return nil
		}
		return &protocol.SessionToken{Token: "new-token-987654", ExpiresAt: time.Now().Add(time.Hour)}
	}
	f.run(tokenJob(f, jobToken, time.Now().Add(-time.Second),
		`printf 'url=https://github.com/owner/repo\n\n' | git credential fill > "$TRACE/plain" 2>&1`))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result %+v", r)
	}
	if got := f.traced("plain"); !strings.Contains(got, "password=new-token-987654") || strings.Contains(got, jobToken) {
		t.Errorf("credential: %s", got)
	}
}

func TestNoTokenIsInTheLogTheResultOrTheCourse(t *testing.T) {
	viewer := logstest.New(t)
	f, _ := tokenFixture(t)
	f.worker.timing.tokenMargin = time.Minute
	f.dispatcher.newToken = func() *protocol.SessionToken {
		return &protocol.SessionToken{Token: "new-token-987654", ExpiresAt: time.Now().Add(time.Hour)}
	}
	flush := viewerLog(t, f, viewer)
	f.run(tokenJob(f, jobToken, time.Now().Add(30*time.Second), `
while ! grep -q new-token "$GH_CONFIG_DIR/hosts.yml"; do sleep 0.02; done
t="`+jobToken+` new-token-987654"
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"'"$t"'"},{"type":"tool_use","id":"t1","name":"'"$t"'","input":{"command":"'"$t"'"}}]}}'
echo '{"v":1,"seq":1,"ts":"2026-12-19T10:00:00Z","run":"inner","type":"run.started","tone":"neutral","profiles":[],"host":{"a.x":"'"$t"'"}}' > "$AGENT_EVENTS_DIR/inner.jsonl"
echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789","summary":"'"$t"'"}' > "$PARTITION_RESULT"
exit 0`))
	flush()
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded || !strings.Contains(r.Summary, redactedToken) {
		t.Fatalf("result %+v\n%s", r, f.logs)
	}
	var sent string
	f.dispatcher.snapshot(func() { sent = strings.Join(f.dispatcher.bodies, "\n") })
	for where, text := range map[string]string{"log": f.logs.String(), "viewer": viewer.Raw(), "dispatcher": sent} {
		if strings.Contains(text, jobToken) || strings.Contains(text, "new-token-987654") {
			t.Errorf("a token is in the %s:\n%s", where, text)
		}
	}
	if !strings.Contains(sent, `"a.x":"`+redactedToken) {
		t.Errorf("the event of the session was not sent:\n%s", sent)
	}
	if !strings.Contains(viewer.Raw(), "session text") {
		t.Error("no course was sent")
	}
}

func TestThePullRequestNamesTheUserOfItsItem(t *testing.T) {
	for name, c := range map[string]struct {
		body, want string
		patches    bool
	}{
		"not named":     {"Closes #42", "Closes #42\n\nPartition user: `owner`", true},
		"empty":         {"", "Partition user: `owner`", true},
		"already named": {"Closes #42\n\nPartition user: `owner`", "Closes #42\n\nPartition user: `owner`", false},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := tokenFixture(t)
			recordingTools(f)
			if err := os.WriteFile(filepath.Join(f.trace, "body"), []byte(c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			j := tokenJob(f, jobToken, time.Now().Add(time.Hour),
				`echo '{"number":7,"head_commit":"0123456789012345678901234567890123456789","summary":"Done."}' > "$PARTITION_RESULT"; exit 0`)
			j.Session.ResultSchema = protocol.ResultPullRequest
			f.run(j)
			if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
				t.Fatalf("result %+v\n%s", r, f.logs)
			}
			if got := f.traced("body"); got != c.want {
				t.Errorf("body %q, want %q", got, c.want)
			}
			if got := exists(filepath.Join(f.trace, "patches")); got != c.patches {
				t.Errorf("patched %v", got)
			}
			if args := f.traced("args"); !strings.Contains(args, "Partition user: `owner`") {
				t.Errorf("the session is not told: %s", args)
			}
		})
	}
}
