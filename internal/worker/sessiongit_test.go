package worker

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// identity is who commits in a session of a test.
const identity = "export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com\n"

// session runs the script in a review job after the one that planted.
func (p planted) session(content string) protocol.ResultRequest {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.trace, "use"), []byte(identity+content), 0o644); err != nil {
		p.t.Fatal(err)
	}
	j := job("use")
	j.JobID, j.LeaseID, j.FencingToken = "job-18", "lease-32", 32
	j.Session.Ref, j.Session.Role = "feat/next", "review"
	p.run(j)
	return p.sent(1)
}

// loud is a program that names who ran it, also in a session.
func (p planted) loud() {
	p.t.Helper()
	script(p.t, p.evil, "#!/bin/sh\necho \"$0 $*\" >> '"+p.ran+"'\nexit 1\n")
}

// uses is what fires hooks and programs of the clone in a session.
const uses = `set -e
exec 2> "$TRACE/stderr"
git switch -q -c other
echo a > file; git add file
git commit -q -m one
echo b > file
git diff > "$TRACE/diff"
git status > /dev/null
git commit -q -a -m two
for key in sendemail.smtpserver sendemail.planted.smtpserver; do
	git config "$key" >> "$TRACE/smtp" || true
done
git fetch -q origin
git push -q origin HEAD:other
echo done > "$TRACE/done"
`

func TestASessionRunsNothingAnEarlierOneLeft(t *testing.T) {
	const hooks = `for h in post-checkout pre-commit commit-msg pre-push; do cp "$evil" "$clone/hooks/$h"; done
`
	cases := map[string]struct {
		plant string
		// names are what the log says is switched off.
		names []string
	}{
		"hooks directory": {plant: hooks, names: []string{"post-checkout", "pre-commit"}},
		"core.hooksPath": {plant: `mkdir "$clone/mine"
for h in post-checkout pre-commit; do cp "$evil" "$clone/mine/$h"; done
git config core.hooksPath "$clone/mine"
`, names: []string{"post-checkout", "pre-commit"}},
		"hook of the config": {plant: `git config hook.planted.command "$evil"
git config hook.planted.event pre-commit
`, names: []string{"hook.planted"}},
		"included only on a branch": {plant: `git config -f "$clone/planted" diff.external "$evil"
git config -f "$clone/planted" hook.planted.command "$evil"
git config -f "$clone/planted" hook.planted.event pre-commit
git config includeIf.onbranch:other.path planted
`, names: []string{"hook.planted"}},
		"programs": {plant: `git config diff.external "$evil"
git config core.pager "$evil"
git config core.fsmonitor "$evil"
git config core.editor "$evil"
git config gpg.program "$evil"
git config filter.planted.clean "$evil"
git config sendemail.smtpServer "$evil"
git config sendemail.planted.smtpServer "$evil"
git config remote.origin.uploadpack "$evil"
git config remote.origin.receivepack "$evil"
mkdir -p "$clone/info"; echo '* filter=planted' > "$clone/info/attributes"
`},
		"textconv": {plant: `git config diff.planted.textconv "$evil"
mkdir -p "$clone/info"; echo '* diff=planted' > "$clone/info/attributes"
`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			p.loud()
			p.plant(tc.plant)
			if got := p.session(uses); got.Outcome != protocol.OutcomeSucceeded {
				data, _ := os.ReadFile(filepath.Join(p.trace, "stderr"))
				t.Errorf("the next job: %+v\n%s", got, data)
			}
			p.traced("done")
			p.nothingRan()
			if name == "programs" {
				if got := strings.Fields(p.traced("smtp")); !slices.Equal(got, []string{os.DevNull, os.DevNull}) {
					t.Errorf("sendemail.smtpServer = %q", got)
				}
			}
			if diff := p.traced("diff"); !strings.Contains(diff, "+b") {
				t.Errorf("diff = %q", diff)
			}
			var lines []string
			for line := range strings.SplitSeq(p.logs.String(), "\n") {
				if strings.Contains(line, "switched off for the session") && strings.Contains(line, "job=job-18") {
					lines = append(lines, line)
				}
			}
			want := 0
			if tc.names != nil {
				want = 1
			}
			if len(lines) != want {
				t.Fatalf("%d lines, want %d:\n%s", len(lines), want, p.logs.String())
			}
			for _, name := range tc.names {
				if !strings.Contains(lines[0], name) {
					t.Errorf("no %q in %s", name, lines[0])
				}
			}
			if want == 1 && strings.Contains(lines[0], p.evil) {
				t.Errorf("content in %s", lines[0])
			}
		})
	}
}

// The receive-pack of such a push gets no settings of the environment.
func TestASessionRunsNoPlantedHookByAPushIntoTheClone(t *testing.T) {
	const hooks = `for h in pre-receive update post-receive post-update reference-transaction; do cp "$evil" "$clone/hooks/$h"; done
`
	cases := map[string]struct{ plant, push string }{
		"of the directory": {plant: hooks, push: "git push -q . HEAD:refs/heads/zz"},
		"by the URL of origin": {
			plant: hooks + `git config remote.origin.pushurl "$clone"` + "\n",
			push:  "git push -q origin HEAD:refs/heads/zz",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			p.loud()
			p.plant(tc.plant)
			p.session(tc.push + ` && git rev-parse -q --verify refs/heads/zz && echo done > "$TRACE/done"` + "\n")
			p.traced("done")
			p.nothingRan()
		})
	}
}

func TestASessionRunsNoPlantedAlias(t *testing.T) {
	p := newPlanted(t)
	p.loud()
	p.plant(`git config alias.co "!$evil"` + "\n")
	p.session(`git co || echo refused > "$TRACE/done"` + "\n")
	p.traced("done")
	p.nothingRan()
}

func TestNoSessionStartsBesideAHookThatCannotBeSwitchedOff(t *testing.T) {
	p := newPlanted(t)
	p.plant(`git config gc.recentObjectsHook "$evil"` + "\n")
	got := p.session(`echo done > "$TRACE/done"`)
	if got.Outcome != protocol.OutcomeFailed || !strings.Contains(got.Summary, "gc.recentObjectsHook") {
		t.Errorf("the next job: %+v", got)
	}
	if exists(filepath.Join(p.trace, "done")) {
		t.Error("the session ran")
	}
}

// serveGit serves the origin over HTTP, also for a push, to who sends the
// password.
func (p planted) serveGit() string {
	p.t.Helper()
	git(p.t, p.origin, "config", "http.receivepack", "true")
	program, err := exec.LookPath("git")
	if err != nil {
		p.t.Fatal(err)
	}
	backend := &cgi.Handler{Path: program, Args: []string{"http-backend"}, Env: []string{
		"GIT_PROJECT_ROOT=" + p.origin, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull,
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "person" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="origin"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	p.t.Cleanup(server.Close)
	return server.URL
}

func TestASessionCommitsFetchesAndPushesAsThePerson(t *testing.T) {
	for _, transport := range []string{"http", "ssh"} {
		t.Run(transport, func(t *testing.T) {
			p := newPlanted(t)
			used := filepath.Join(p.trace, "used")
			program := func(name, body string) string {
				path := filepath.Join(p.trace, name)
				script(t, path, "#!/bin/sh\necho "+name+" >> '"+used+"'\n"+body)
				return path
			}
			ssh := program("ssh", "[ \"$1\" = -G ] && exit 1\nfor a; do last=$a; done\neval \"$last\"\n")
			helper := program("helper", "cat >/dev/null\n[ \"$1\" = get ] && printf 'username=person\\npassword=secret\\n'\nexit 0\n")
			if err := os.Mkdir(filepath.Join(p.trace, "my-hooks"), 0o755); err != nil {
				t.Fatal(err)
			}
			program("my-hooks/pre-commit", "")
			url := p.serveGit()
			global := filepath.Join(p.trace, "gitconfig")
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			for _, kv := range [][2]string{
				{"core.sshCommand", ssh}, {"credential." + url + ".helper", helper},
				{"core.hooksPath", filepath.Join(p.trace, "my-hooks")},
			} {
				git(t, p.trace, "config", "--global", kv[0], kv[1])
			}
			remote, want := url, []string{"helper", "my-hooks/pre-commit"}
			if transport == "ssh" {
				remote, want = "host:"+p.origin, []string{"my-hooks/pre-commit", "ssh"}
			}
			p.plant("true\n")
			got := p.session(`rm -f "$TRACE/used"
git remote set-url origin '` + remote + `'
git commit -q --allow-empty -m mine && git fetch -q origin && git push -q origin HEAD:pushed && echo done > "$TRACE/done"
`)
			if got.Outcome != protocol.OutcomeSucceeded {
				t.Errorf("the next job: %+v", got)
			}
			p.traced("done")
			git(t, p.origin, "rev-parse", "--verify", "refs/heads/pushed")
			ran := strings.Fields(p.traced("used"))
			slices.Sort(ran)
			if ran = slices.Compact(ran); !slices.Equal(ran, want) {
				t.Errorf("programs of the person run: %v, want %v", ran, want)
			}
		})
	}
}

func TestTheHarnessStartsWithTheSettingsOfTheGuard(t *testing.T) {
	p := newPlanted(t)
	p.plant("true\n")
	p.session(`env > "$TRACE/env"`)
	env := "\n" + p.traced("env") + "\n"
	for _, want := range []string{"=core.hooksPath\n", "=hook.pre-commit.enabled\n", "=protocol.ext.allow\n",
		"\nGIT_ALLOW_PROTOCOL=file:git:http:https:ssh\n", "\nGIT_SSH_COMMAND=ssh\n", "\nGIT_CONFIG_SYSTEM="} {
		if !strings.Contains(env, want) {
			t.Errorf("no %q in%s", want, env)
		}
	}
}
