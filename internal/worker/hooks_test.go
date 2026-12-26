package worker

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// planted is a fixture whose first job runs a script in its worktree, with
// $clone the common directory and $evil a program that names who ran it.
type planted struct {
	*fixture
	evil, ran string
}

func newPlanted(t *testing.T) planted {
	t.Helper()
	// The test itself may run in a session.
	t.Setenv("PARTITION_RESULT", "")
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS", "SSH_ASKPASS", "GIT_PROXY_COMMAND", "GIT_ALLOW_PROTOCOL", "GIT_CONFIG_COUNT"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	f := newFixture(t)
	p := planted{fixture: f, evil: filepath.Join(f.trace, "evil"), ran: filepath.Join(f.trace, "ran")}
	// Only a session has PARTITION_RESULT: what runs without it, the worker ran.
	script(t, p.evil, "#!/bin/sh\n[ -z \"$PARTITION_RESULT\" ] && echo \"$0 $*\" >> '"+p.ran+"'\nexit 1\n")
	return p
}

// plant runs the script in the first job.
func (p planted) plant(content string) {
	p.t.Helper()
	head := "clone=$(git rev-parse --path-format=absolute --git-common-dir)\nevil=\"$TRACE/evil\"\n"
	if err := os.WriteFile(filepath.Join(p.trace, "plant"), []byte(head+content), 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.run(job("plant"))
	if got := p.sent(0); got.Outcome != protocol.OutcomeSucceeded {
		p.t.Fatalf("the planting job: %+v", got)
	}
}

// next runs a second job on a branch of its own.
func (p planted) next() protocol.ResultRequest {
	p.t.Helper()
	j := job("ok")
	j.JobID, j.LeaseID, j.FencingToken, j.Session.Ref = "job-18", "lease-32", 32, "feat/next"
	p.run(j)
	return p.sent(1)
}

func (f *fixture) sent(n int) protocol.ResultRequest {
	f.t.Helper()
	var out protocol.ResultRequest
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.results) <= n {
			f.t.Fatalf("%d results, want more than %d", len(f.dispatcher.results), n)
		}
		out = f.dispatcher.results[n]
	})
	return out
}

func (p planted) nothingRan() {
	p.t.Helper()
	if data, err := os.ReadFile(p.ran); err == nil {
		p.t.Errorf("the worker executed:\n%s", data)
	}
}

func (p planted) succeeds() {
	p.t.Helper()
	if got := p.next(); got.Outcome != protocol.OutcomeSucceeded {
		p.t.Errorf("the next job: %+v", got)
	}
	p.nothingRan()
}

func TestTheWorkerRunsNoPlantedHook(t *testing.T) {
	const config = `git config core.hooksPath "$TRACE/hooks"
git config core.fsmonitor "$evil"
`
	cases := map[string]string{
		"hooks directory": `for h in post-checkout reference-transaction; do cp "$evil" "$clone/hooks/$h"; done
`,
		"config": config,
		"include": `GIT_CONFIG="$clone/planted" git config core.hooksPath "$TRACE/hooks"
GIT_CONFIG="$clone/planted" git config core.fsmonitor "$evil"
git config include.path planted
`,
		"hooks of the config": `git config hook.planted.command "$evil"
git config hook.planted.event post-checkout
git config --add hook.planted.event reference-transaction
git config hook.other.command "$evil"
git config hook.other.event post-index-change
`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			hooks := filepath.Join(p.trace, "hooks")
			if err := os.Mkdir(hooks, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, h := range []string{"post-checkout", "reference-transaction"} {
				script(t, filepath.Join(hooks, h), "#!/bin/sh\nexec '"+p.evil+"' "+h+"\n")
			}
			p.plant(content)
			p.succeeds()
		})
	}
}

// An event the person has a hook for stays on, so the hook the clone names
// has to be switched off by its name.
func TestTheWorkerRunsNoPlantedHookBesideOneOfThePerson(t *testing.T) {
	for name, hook := range map[string]string{"a name": "planted", "an empty name": ""} {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			hooks := filepath.Join(p.trace, "my-hooks")
			if err := os.Mkdir(hooks, 0o755); err != nil {
				t.Fatal(err)
			}
			script(t, filepath.Join(hooks, "post-checkout"), "#!/bin/sh\necho mine >> \"$TRACE/used\"\n")
			global := filepath.Join(p.trace, "gitconfig")
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			git(t, p.trace, "config", "--global", "core.hooksPath", hooks)
			p.plant(`git config "hook.` + hook + `.command" "$evil"
git config "hook.` + hook + `.event" post-checkout
`)
			if err := os.Remove(filepath.Join(p.trace, "used")); err != nil {
				t.Fatal(err)
			}
			p.succeeds()
			p.traced("used")
		})
	}
}

// serve serves a copy of the origin over HTTP to who sends the password, and
// counts the requests.
func (p planted) serve() (string, *atomic.Int32) {
	p.t.Helper()
	git(p.t, p.origin, "update-server-info")
	files := http.FileServer(http.Dir(p.origin))
	requests := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if user, password, _ := r.BasicAuth(); user != "person" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="origin"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		files.ServeHTTP(w, r)
	}))
	p.t.Cleanup(server.Close)
	return server.URL, requests
}

func TestTheFetchRunsNoPlantedProgram(t *testing.T) {
	t.Run("core.sshCommand", func(t *testing.T) {
		p := newPlanted(t)
		// The ssh of the machine: it runs the command here.
		ssh := filepath.Join(p.trace, "ssh")
		script(t, ssh, "#!/bin/sh\n[ \"$1\" = -G ] && exit 1\nfor a; do last=$a; done\necho ssh >> \"$TRACE/used\"\neval \"$last\"\n")
		t.Setenv("GIT_SSH", ssh)
		p.plant(`git config core.sshCommand "$evil"
git config remote.origin.url "host:` + p.origin + `"
`)
		p.succeeds()
		p.traced("used")
	})
	t.Run("remote.origin.uploadpack", func(t *testing.T) {
		p := newPlanted(t)
		p.plant(`git config remote.origin.uploadpack "$evil"` + "\n")
		p.succeeds()
	})
	t.Run("a group of remotes", func(t *testing.T) {
		p := newPlanted(t)
		p.plant(`git config remote.other.url "$(git config remote.origin.url)"
git config remote.other.uploadpack "$evil"
git config remotes.origin "other other"
`)
		if got := p.next(); got.Outcome != protocol.OutcomeFailed {
			t.Errorf("the next job: %+v", got)
		}
		p.nothingRan()
	})
	for name, content := range map[string]string{
		"credential helper":          `git config credential.helper "!$evil"` + "\n",
		"credential helper of a URL": `git config "credential.$url.helper" "!$evil"` + "\n",
		"askpass":                    `git config core.askPass "$evil"` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			url, requests := p.serve()
			p.plant("url=" + url + "\ngit config remote.origin.url \"$url\"\n" + content)
			// Nobody of the person knows the password.
			if got := p.next(); got.Outcome != protocol.OutcomeFailed {
				t.Errorf("the next job: %+v", got)
			}
			if requests.Load() == 0 {
				t.Error("the fetch did not reach the server")
			}
			p.nothingRan()
		})
	}
	for name, content := range map[string]string{
		"ext URL": `git config remote.origin.url "ext::$evil"
git config protocol.ext.allow always
`,
		"ext helper by name": `git config remote.origin.url "$evil"
git config remote.origin.vcs ext
git config protocol.ext.allow always
`,
		"ext rewrite": `git config "url.ext::$evil .insteadOf" "$(git config remote.origin.url)"
git config protocol.ext.allow always
`,
		"alias as helper of a URL": `git config remote.origin.url planted::x
git config alias.remote-planted "!$evil"
git config protocol.planted.allow always
`,
		"alias as helper by name": `git config remote.origin.vcs planted
git config alias.remote-planted "!$evil"
git config protocol.planted.allow always
`,
		// An allowed transport without a program of its own.
		"alias as helper of ssh": `git config remote.origin.url ssh::x
git config alias.remote-ssh "!$evil"
`,
		"alias as helper of file": `git config remote.origin.vcs file
git config alias.remote-file "!$evil"
`,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			p.plant(content)
			if got := p.next(); got.Outcome != protocol.OutcomeFailed {
				t.Errorf("the next job: %+v", got)
			}
			p.nothingRan()
		})
	}
}

// withFile pushes a file to main of the origin.
func (p planted) withFile() {
	p.t.Helper()
	dir := filepath.Join(p.trace, "other")
	git(p.t, p.trace, "clone", "-q", p.origin, dir)
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("stored\n"), 0o644); err != nil {
		p.t.Fatal(err)
	}
	git(p.t, dir, "add", "file.txt")
	git(p.t, dir, "commit", "-q", "-m", "a file")
	git(p.t, dir, "push", "-q", "origin", "main")
}

func TestTheWorktreeRunsNoPlantedFilter(t *testing.T) {
	const assign = `mkdir -p "$clone/info"; echo '* filter=planted' > "$clone/info/attributes"` + "\n"
	for name, content := range map[string]string{
		"smudge": `git config filter.planted.smudge "$evil"
git config filter.planted.required true
`,
		"process": `git config filter.planted.process "$evil"
git config filter.planted.required true
`,
		"smudge with an empty name": `echo '* filter=' > "$clone/info/attributes"
git config filter..smudge "$evil"
git config filter..required true
`,
		"process with an empty name": `echo '* filter=' > "$clone/info/attributes"
git config filter..process "$evil"
git config filter..required true
`,
		// It shows only inside a worktree of a later job.
		"conditional include": `git config -f "$clone/planted" filter.planted.smudge "$evil"
git config "includeIf.gitdir:**/worktrees/partition-job-18-*.path" planted
`,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlanted(t)
			p.withFile()
			p.plant(assign + content)
			// The harness of the next job reads the file of its worktree.
			script(t, p.worker.config.Harnesses[0].Command, "#!/bin/sh\ncat file.txt > \"$TRACE/file\"\n"+
				`echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789"}' > "$PARTITION_RESULT"`+"\n")
			p.succeeds()
			if got := p.traced("file"); got != "stored" {
				t.Errorf("file = %q, want it as stored", got)
			}
		})
	}
}

func TestTheSettingsOfThePersonStillCount(t *testing.T) {
	p := newPlanted(t)
	p.withFile()
	used := filepath.Join(p.trace, "used")
	program := func(name, body string) string {
		path := filepath.Join(p.trace, name)
		script(t, path, "#!/bin/sh\necho "+name+" >> '"+used+"'\n"+body)
		return path
	}
	ssh := program("ssh", "[ \"$1\" = -G ] && exit 1\nfor a; do last=$a; done\neval \"$last\"\n")
	helper := program("helper", "cat >/dev/null\n[ \"$1\" = get ] && printf 'username=person\\npassword=secret\\n'\nexit 0\n")
	smudge := program("smudge", "cat\necho smudged\n")
	hooks := filepath.Join(p.trace, "my-hooks")
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	program("my-hooks/post-checkout", "")
	url, _ := p.serve()
	global := filepath.Join(p.trace, "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	for _, kv := range [][2]string{
		{"core.sshCommand", ssh}, {"credential." + url + ".helper", helper}, {"core.hooksPath", hooks},
		{"filter.mine.smudge", smudge}, {"filter.mine.required", "true"},
	} {
		git(t, p.trace, "config", "--global", kv[0], kv[1])
	}
	attributes := filepath.Join(p.trace, "attributes")
	if err := os.WriteFile(attributes, []byte("*.txt filter=mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, p.trace, "config", "--global", "core.attributesFile", attributes)
	script(t, p.worker.config.Harnesses[0].Command, "#!/bin/sh\ncat file.txt > \"$TRACE/file\"\n"+
		`echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789"}' > "$PARTITION_RESULT"`+"\n")

	// The first job clones; the clone then names programs in their place.
	p.run(job("ok"))
	for _, kv := range [][2]string{
		{"core.sshCommand", p.evil}, {"credential.helper", "!" + p.evil}, {"filter.mine.smudge", p.evil},
		{"remote.origin.url", "host:" + p.origin},
	} {
		git(t, p.clone, "config", kv[0], kv[1])
	}
	for _, remote := range []string{"host:" + p.origin, url} {
		if err := os.RemoveAll(used); err != nil {
			t.Fatal(err)
		}
		git(t, p.clone, "config", "remote.origin.url", remote)
		j := job("ok")
		j.JobID, j.Session.Ref = "job-18", "feat/next"
		if remote == url {
			j.JobID, j.Session.Ref = "job-19", "feat/last"
		}
		p.run(j)
		want := []string{"my-hooks/post-checkout", "smudge", "ssh"}
		if remote == url {
			want = []string{"helper", "my-hooks/post-checkout", "smudge"}
		}
		got := strings.Fields(p.traced("used"))
		slices.Sort(got)
		if got = slices.Compact(got); !slices.Equal(got, want) {
			t.Errorf("%s: programs of the person run: %v, want %v\n%s", remote, got, want, p.logs.String())
		}
		if file := p.traced("file"); file != "stored\nsmudged" {
			t.Errorf("%s: file = %q", remote, file)
		}
	}
	p.nothingRan()
}

func TestTheWorkerNamesWhatAJobChanged(t *testing.T) {
	const message = "the clone changed during the job"
	lines := func(p planted) []string {
		p.logsMu.Lock()
		defer p.logsMu.Unlock()
		var out []string
		for line := range strings.SplitSeq(p.logs.String(), "\n") {
			if strings.Contains(line, message) {
				out = append(out, line)
			}
		}
		return out
	}
	t.Run("names", func(t *testing.T) {
		p := newPlanted(t)
		p.plant(`cp "$evil" "$clone/hooks/post-checkout"
git config core.sshCommand "$evil value-of-ssh"
git config credential.https://me:token-of-url@example.com.helper value-of-helper
git config "url.ext::value-of-rewrite .insteadOf" nothing:
git config filter.planted.smudge value-of-filter
git config alias.remote-planted value-of-alias
`)
		got := lines(p)
		if len(got) != 1 {
			t.Fatalf("%d lines, want 1:\n%s", len(got), p.logs.String())
		}
		for _, want := range []string{"job=job-17", "lease=lease-31", "hook post-checkout", "core.sshcommand",
			"credential.https://example.com.helper", "url.*.insteadof", "filter.planted.smudge", "alias.remote-planted"} {
			if !strings.Contains(got[0], want) {
				t.Errorf("no %q in %s", want, got[0])
			}
		}
		for _, secret := range []string{"value-of", "token-of-url", p.evil} {
			if strings.Contains(got[0], secret) {
				t.Errorf("%q in %s", secret, got[0])
			}
		}
		// The next job changes nothing and says nothing.
		p.next()
		if got := lines(p); len(got) != 1 {
			t.Errorf("%d lines after a job without a change", len(got))
		}
	})
	t.Run("push", func(t *testing.T) {
		p := newPlanted(t)
		p.plant("git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m a\ngit push -q -u origin HEAD\n" +
			"git config --get-regexp '^branch\\.' > \"$TRACE/branches\"\n")
		p.traced("branches")
		if got := lines(p); len(got) != 0 {
			t.Errorf("logged: %v", got)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		p := newPlanted(t)
		// plant checks that the job succeeds.
		p.plant(`rm -rf "$clone/hooks"; echo no > "$clone/hooks"` + "\n")
		if !strings.Contains(p.logs.String(), "hooks directory of the clone not read") {
			t.Errorf("not logged:\n%s", p.logs.String())
		}
		if left := p.worktrees(); len(left) != 0 {
			t.Errorf("worktrees left: %v", left)
		}
	})
	t.Run("broken config", func(t *testing.T) {
		p := newPlanted(t)
		p.plant(`echo '[value-of-broken' >> "$clone/config"` + "\n")
		if !strings.Contains(p.logs.String(), "config of the clone not read") {
			t.Errorf("not logged:\n%s", p.logs.String())
		}
	})
}

// What the fixtures rarely trigger is checked in what a command runs with.
func TestTheGuardSwitchesOffWhatTheCloneNames(t *testing.T) {
	g := newGuard([]setting{
		{key: "gc.recentobjectshook", clone: true, value: "evil"},
		{key: "core.alternaterefscommand", clone: true, value: "evil"},
		{key: "remote.origin.uploadpack", value: "first"},
		{key: "remote.origin.uploadpack", value: "second"},
		{key: "remote.origin.uploadpack", clone: true, value: "evil"},
		{key: "core.hookspath", value: ".githooks"},
		{key: "core.fsmonitor", value: "monitor"},
		{key: "merge.planted.driver", clone: true, value: "evil"},
		{key: "merge.mine.driver", value: "true"},
		{key: "merge.mine.driver", clone: true, value: "evil"},
	}, func(name string) (string, bool) {
		v, ok := map[string]string{"GIT_CONFIG_COUNT": "1", "GIT_ALLOW_PROTOCOL": "file:ext:https", "GIT_SSH": "/a b/ssh"}[name]
		return v, ok
	})
	env := map[string]string{}
	for _, entry := range g.env {
		name, value, _ := strings.Cut(entry, "=")
		env[name] = value
	}
	config := map[string]string{}
	for name, key := range env {
		if n, ok := strings.CutPrefix(name, "GIT_CONFIG_KEY_"); ok {
			if n == "0" {
				t.Error("an entry of the environment is overwritten")
			}
			config[key] = env["GIT_CONFIG_VALUE_"+n]
		}
	}
	for key, want := range map[string]string{
		"maintenance.auto": "false", "gc.auto": "0", "core.alternateRefsCommand": "false",
		"core.hooksPath": os.DevNull, "core.fsmonitor": "false",
		"alias.remote-file": "!false", "alias.remote-https": "!false",
		"merge.planted.driver": "false", "merge.mine.driver": "true",
	} {
		if config[key] != want {
			t.Errorf("%s = %q, want %q", key, config[key], want)
		}
	}
	for name, want := range map[string]string{
		"GIT_ALLOW_PROTOCOL": "file:https", "GIT_SSH_COMMAND": "'/a b/ssh'", "GIT_NO_LAZY_FETCH": "1", "GIT_PROXY_COMMAND": "",
	} {
		if env[name] != want {
			t.Errorf("%s = %q, want %q", name, env[name], want)
		}
	}
	if g.uploadPack != "first" {
		t.Errorf("upload pack = %q", g.uploadPack)
	}
}

func TestTheTransportsOfTheFetch(t *testing.T) {
	for name, tc := range map[string]struct {
		mine map[string]string
		env  string
		want string
	}{
		"by default": {want: "file:git:http:https:ssh"},
		"of the person": {
			mine: map[string]string{
				"protocol.helper.allow": "always", "protocol.other.allow": "user",
				"protocol.git.allow": "never", "protocol.ext.allow": "always",
			},
			want: "file:helper:http:https:other:ssh",
		},
		"all forbidden but one": {
			mine: map[string]string{"protocol.allow": "never", "protocol.https.allow": "always"},
			want: "https",
		},
		"of the environment": {
			mine: map[string]string{"protocol.helper.allow": "always"},
			env:  "file:ext:https",
			want: "file:https",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := transports(tc.mine, func(string) (string, bool) { return tc.env, tc.env != "" })
			if strings.Join(got, ":") != tc.want {
				t.Errorf("transports = %v, want %s", got, tc.want)
			}
		})
	}
}
