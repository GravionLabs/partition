package github

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakePinax is a pinax on PATH: a script that records its arguments and its
// environment and prints the answers beside it.
type fakePinax struct {
	t   *testing.T
	dir string
}

const okRefresh = `{"outcome":"incremental","rest_calls":4,"graphql_points":1}`

const fakeScript = `#!/bin/sh
dir=$(dirname "$0")
echo "$*" >>"$dir/args"
env >"$dir/env"
if [ -f "$dir/fail" ]; then
	echo "boom with $GH_TOKEN" >&2
	exit 1
fi
if [ -f "$dir/hang" ]; then
	exec sleep 30
fi
cat "$dir/$1.json"
`

func newFakePinax(t *testing.T) *fakePinax {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake pinax is a shell script")
	}
	p := &fakePinax{t: t, dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(p.dir, "pinax"), []byte(fakeScript), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", p.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	p.write("refresh.json", okRefresh)
	p.list()
	return p
}

func (p *fakePinax) write(name, content string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *fakePinax) read(name string) string {
	data, err := os.ReadFile(filepath.Join(p.dir, name))
	if err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	return string(data)
}

// list sets the answer of pinax list.
func (p *fakePinax) list(issues ...m) {
	if issues == nil {
		issues = []m{}
	}
	data, err := json.Marshal(m{"as_of": "2026-12-19T12:00:00Z", "result": issues})
	if err != nil {
		p.t.Fatal(err)
	}
	p.write("list.json", string(data))
}

// listed is an issue of the copy with one blocker per state; "" is unknown.
func listed(number int, labels []string, blockers ...string) m {
	blockedBy := []m{}
	for _, state := range blockers {
		var s any
		if state != "" {
			s = state
		}
		blockedBy = append(blockedBy, m{"issue": repo + "#3", "state": s})
	}
	if labels == nil {
		labels = []string{}
	}
	return m{"number": number, "labels": labels, "blocked_by": blockedBy}
}

func pinaxSource(t *testing.T, f *fake, p Pinax) (*Source, *memory, *syncBuffer) {
	t.Helper()
	out := &syncBuffer{}
	log := &memory{}
	client := newAppClient(t, f)
	s, err := NewSource(checksOf(client), issuesOf(client), log, []string{repo}, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir == "" {
		p.Dir = t.TempDir()
	}
	if err := s.UsePinax(p); err != nil {
		t.Fatal(err)
	}
	return s, log, out
}

const readyList = "GET /repos/" + repo + "/issues?state=open&labels=ready"

func TestCandidatesOfTheCopyAreReadLive(t *testing.T) {
	for name, c := range map[string]struct {
		blockers []string
		live     []m
		want     []string
	}{
		"no blocker":                {want: []string{accepted(hash7)}},
		"closed blocker":            {blockers: []string{"closed"}, live: []m{issueJSON(3, "closed", "")}, want: []string{accepted(hash7)}},
		"unknown blocker":           {blockers: []string{""}, want: []string{accepted(hash7)}},
		"unknown blocker, as text":  {blockers: []string{"unknown"}, want: []string{accepted(hash7)}},
		"blocked only on GitHub":    {live: []m{issueJSON(3, "open", "")}},
		"closed in the copy, wrong": {blockers: []string{"closed"}, live: []m{issueJSON(3, "open", "")}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.pulls()
			if c.live != nil {
				f.set("/issues/7/dependencies/blocked_by?per_page=100", c.live)
			}
			p := newFakePinax(t)
			p.list(listed(7, []string{"ready"}, c.blockers...))
			s, log, out := pinaxSource(t, f, Pinax{})

			reconcile(t, s)

			equal(t, log.keys(), c.want...)
			if f.count("GET /repos/"+repo+"/issues/7/dependencies/blocked_by") != 1 || f.count(readyList) != 0 {
				t.Errorf("calls %q", f.calls)
			}
			if want := `msg="pinax refresh" repo=GravionLabs/sandbox outcome=incremental rest_calls=4 graphql_points=1`; !strings.Contains(out.String(), want) {
				t.Errorf("the log lacks %q:\n%s", want, out.String())
			}
		})
	}
}

// Each phase sets the state of GitHub and what the copy shows of it; both
// readers must append the same events.
func TestBothReadersAppendTheSameEvents(t *testing.T) {
	ready := []string{"ready"}
	changed := body7 + "more\n"
	accept := func(f *fake, p *fakePinax) {
		f.ready(body7)
		p.list(listed(7, ready))
	}
	gone := func(state string, labels []string, body string) func(*fake, *fakePinax) {
		return func(f *fake, p *fakePinax) {
			f.set("/issues?state=open&labels=ready&per_page=100", []m{})
			f.set("/issues/7", issueJSON(7, state, body, labels...))
			if state == "open" {
				p.list(listed(7, labels))
			} else {
				p.list()
			}
		}
	}
	for name, c := range map[string]struct {
		phases []func(*fake, *fakePinax)
		want   []string
	}{
		"open blocker": {phases: []func(*fake, *fakePinax){func(f *fake, p *fakePinax) {
			f.ready(body7)
			f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{issueJSON(3, "open", "")})
			p.list(listed(7, ready, "open"))
		}}},
		"closed blocker": {phases: []func(*fake, *fakePinax){func(f *fake, p *fakePinax) {
			f.ready(body7)
			f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{issueJSON(3, "closed", "")})
			p.list(listed(7, ready, "closed"))
		}}, want: []string{accepted(hash7)}},
		"a blocker after the acceptance": {phases: []func(*fake, *fakePinax){accept, func(f *fake, p *fakePinax) {
			f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{issueJSON(3, "open", "")})
			p.list(listed(7, ready, "open"))
		}}, want: []string{accepted(hash7)}},
		"closed": {phases: []func(*fake, *fakePinax){accept, gone("closed", ready, body7)},
			want: []string{accepted(hash7), withdrawn(hash7)}},
		"label lost": {phases: []func(*fake, *fakePinax){accept, gone("open", nil, body7)},
			want: []string{accepted(hash7), withdrawn(hash7)}},
		"body changed": {phases: []func(*fake, *fakePinax){accept, gone("open", ready, changed)},
			want: []string{accepted(hash7), withdrawn(hash7)}},
		"a red run and a newer green one": {phases: []func(*fake, *fakePinax){func(f *fake, _ *fakePinax) {
			f.set("/issues?state=open&labels=ready&per_page=100", []m{})
			f.pulls(pullJSON(9, "open", sha1))
			commitOf{runs: []runOf{{2, 7, "pull_request", "failure", "title"}, {2, 8, "pull_request", "success", "title"}}}.serve(f)
		}}, want: []string{"pull_request.opened " + repo + "#9/head/" + sha1, "checks.completed " + repo + "#9/checks/" + sha1 + "/success"}},
		"requires not met": {phases: []func(*fake, *fakePinax){func(f *fake, p *fakePinax) {
			f.ready("Requires: " + repo + "@M002 released\n")
			f.set("/milestones?state=all&per_page=100", []m{{"title": "M002", "state": "open"}})
			p.list(listed(7, ready))
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, reader := range []string{"rest", "pinax"} {
				t.Run(reader, func(t *testing.T) {
					f := newFake(t)
					f.pulls()
					p := newFakePinax(t)
					s, log, out := pinaxSource(t, f, Pinax{})
					if reader == "rest" {
						s.pinax = nil
					}
					for _, phase := range c.phases {
						phase(f, p)
						reconcile(t, s)
					}
					equal(t, log.keys(), c.want...)
					if strings.Contains(out.String(), "pinax failed") {
						t.Errorf("pinax failed:\n%s", out.String())
					}
				})
			}
		})
	}
}

func TestAFailingPinaxFallsBackToREST(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(*testing.T, *fakePinax)
		pinax  Pinax
		why    string
	}{
		"missing": {break_: func(t *testing.T, _ *fakePinax) { t.Setenv("PATH", t.TempDir()) },
			why: "executable file not found"},
		"non-zero exit": {break_: func(_ *testing.T, p *fakePinax) { p.write("fail", "") },
			why: "exit status 1: boom with ***"},
		"timeout": {break_: func(_ *testing.T, p *fakePinax) { p.write("hang", "") },
			pinax: Pinax{Timeout: 100 * time.Millisecond}, why: "pinax refresh: no answer within 100ms"},
		"not JSON": {break_: func(_ *testing.T, p *fakePinax) { p.write("refresh.json", "hello") },
			why: "pinax refresh: the answer is not the expected JSON"},
		"refresh without counts": {break_: func(_ *testing.T, p *fakePinax) { p.write("refresh.json", `{"outcome":"full"}`) },
			why: "pinax refresh: the answer is not the expected JSON"},
		"list without a result": {break_: func(_ *testing.T, p *fakePinax) { p.write("list.json", `{"as_of":null}`) },
			why: "pinax list: the answer is not the expected JSON"},
		"issue without labels": {break_: func(_ *testing.T, p *fakePinax) { p.write("list.json", `{"result":[{"number":7}]}`) },
			why: "pinax list: the answer is not the expected JSON"},
		"too much output": {break_: func(*testing.T, *fakePinax) {}, pinax: Pinax{maxOutput: 10},
			why: "pinax refresh: the answer is too large"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.pulls()
			p := newFakePinax(t)
			c.break_(t, p)
			s, log, out := pinaxSource(t, f, c.pinax)

			reconcile(t, s)

			equal(t, log.keys(), accepted(hash7))
			if f.count(readyList) != 1 {
				t.Errorf("calls %q", f.calls)
			}
			if !strings.Contains(out.String(), "pinax failed") || !strings.Contains(out.String(), c.why) {
				t.Errorf("the log lacks %q:\n%s", c.why, out.String())
			}
			if strings.Contains(out.String(), "ghs_") {
				t.Errorf("a token is logged:\n%s", out.String())
			}
		})
	}
}

func TestTheChildGetsTheTokenAndItsOwnDirectories(t *testing.T) {
	f := newFake(t)
	f.pulls()
	p := newFakePinax(t)
	t.Setenv("PARTITION_DATABASE_URL", "postgres://secret")
	t.Setenv("XDG_STATE_HOME", "/of/the/person")
	dir := t.TempDir()
	s, _, out := pinaxSource(t, f, Pinax{Dir: dir})

	reconcile(t, s)

	env := "\n" + p.read("env")
	for _, want := range []string{
		"\nGH_TOKEN=ghs_1\n",
		"\nXDG_STATE_HOME=" + filepath.Join(dir, "state") + "\n",
		"\nXDG_CONFIG_HOME=" + filepath.Join(dir, "config") + "\n",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("the environment lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "PARTITION_DATABASE_URL") {
		t.Errorf("the database URL reached pinax:\n%s", env)
	}
	want := "refresh --repo " + repo + " --json\n" +
		"list --repo " + repo + " --state open --json --max-age 3600\n"
	if got := p.read("args"); got != want {
		t.Errorf("arguments %q, want %q", got, want)
	}
	if strings.Contains(out.String(), "ghs_") {
		t.Errorf("a token is logged:\n%s", out.String())
	}
	if len(f.asked) != 1 || strings.Contains(f.asked[0], "write") {
		t.Errorf("tokens asked %q, want one read token", f.asked)
	}
}

func TestAShutdownIsNoFailureOfPinax(t *testing.T) {
	f := newFake(t)
	p := newFakePinax(t)
	p.write("hang", "")
	s, _, out := pinaxSource(t, f, Pinax{})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := s.Reconcile(ctx); err == nil {
		t.Error("an ended context gave no error")
	}
	if strings.Contains(out.String(), "pinax failed") || f.count(readyList) != 0 {
		t.Errorf("calls %q, log:\n%s", f.calls, out.String())
	}
}

func TestUsePinaxNeedsAnAbsoluteDirectory(t *testing.T) {
	s, _ := newSource(t, newFake(t))
	for _, dir := range []string{"", "relative"} {
		if err := s.UsePinax(Pinax{Dir: dir}); err == nil {
			t.Errorf("%q was accepted", dir)
		}
	}
}
