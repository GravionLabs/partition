package worker

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

// traceNames are the names newFixture adds to the default.
var traceNames = []string{"TRACE", "COURSE", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"}

func names(environ []string) []string {
	var out []string
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		out = append(out, name)
	}
	return out
}

// unsetLogins takes the login variables out of the environment of the test.
func unsetLogins(t *testing.T) {
	t.Helper()
	for _, name := range loginVariables {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// startLog is what a worker logs at its start.
func (f *fixture) startLog() string {
	f.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.worker.Run(ctx, nil); err != nil {
		f.t.Fatal(err)
	}
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	return f.logs.String()
}

func TestASessionGetsTheDefaultTheNamedAndTheVariablesOfTheWorker(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Inherit.Names = append(f.worker.config.Inherit.Names, "NAMED_ONE")
	for name, value := range map[string]string{
		"NAMED_ONE": "named", "LC_TIME": "C", "GH_HOST": "github.example",
		"OTHER_ONE": "other-value", "GH_TOKEN": "token-value", "CARGO_HOME": "/cargo", "XDG_ACTIVATION_TOKEN": "activation",
		"PARTITION_DATABASE_URL": "postgres://secret", "PARTITION_SERVICE": "systemd:w.service",
		"PARTITION_RESULT": "/stale", "PARTITION_TIER": "stale",
	} {
		t.Setenv(name, value)
	}

	got := names(harnessRun{inherit: f.worker.config.Inherit, resultFile: "/r", eventsDir: "/e"}.command().Env)
	for _, name := range got {
		if !slices.Contains(defaultInherit, name) && !slices.Contains(traceNames, name) && !strings.HasPrefix(name, "LC_") &&
			!slices.Contains([]string{"NAMED_ONE", "PARTITION_RESULT", "AGENT_EVENTS_DIR", "PARTITION_TIER"}, name) {
			t.Errorf("a session gets %s", name)
		}
	}

	f.run(job("ok"))
	env := "\n" + f.traced("env") + "\n"
	for _, want := range []string{"NAMED_ONE=named", "LC_TIME=C", "GH_HOST=github.example", "PARTITION_TIER=standard"} {
		if !strings.Contains(env, "\n"+want+"\n") {
			t.Errorf("the session lacks %s:\n%s", want, env)
		}
	}
	for _, name := range []string{"PARTITION_RESULT", "AGENT_EVENTS_DIR", "PATH", "HOME"} {
		if !strings.Contains(env, "\n"+name+"=") {
			t.Errorf("the session lacks %s:\n%s", name, env)
		}
	}
	for _, not := range []string{"other-value", "token-value", "/cargo", "activation", "postgres://secret", "systemd:w.service", "/stale"} {
		if strings.Contains(env, not) {
			t.Errorf("the session got %q:\n%s", not, env)
		}
	}
}

func TestTheDefaultHasWhatADeliveryNeedsAndNoSecret(t *testing.T) {
	t.Parallel()
	for _, name := range strings.Fields("PATH HOME USERPROFILE SystemRoot TMPDIR TMP TEMP SSL_CERT_FILE SSL_CERT_DIR " +
		"ALL_PROXY all_proxy HTTPS_PROXY https_proxy HTTP_PROXY http_proxy NO_PROXY no_proxy USER LOGNAME SHELL TERM TZ LANG " +
		"LC_ALL LC_CTYPE XDG_CONFIG_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_CACHE_HOME XDG_RUNTIME_DIR XDG_CONFIG_DIRS XDG_DATA_DIRS " +
		"DBUS_SESSION_BUS_ADDRESS SSH_AUTH_SOCK GH_HOST GH_CONFIG_DIR CLAUDE_CONFIG_DIR") {
		if !(Inherit{}).takes(name) {
			t.Errorf("the default lacks %s", name)
		}
	}
	for _, name := range defaultInherit {
		for _, word := range []string{"TOKEN", "SECRET", "PASSWORD", "KEY"} {
			if strings.Contains(strings.ToUpper(name), word) {
				t.Errorf("the default has %s", name)
			}
		}
	}
	for _, name := range []string{"LC_TOKEN", "LC_SECRET", "LC_PASSWORD", "LC_API_KEY"} {
		if (Inherit{}).takes(name) {
			t.Errorf("the default takes %s", name)
		}
	}
}

func TestSplitNamesWhatIsHeldBackAndNoValue(t *testing.T) {
	t.Parallel()
	taken, held := Inherit{}.split([]string{"PATH=/bin", "B=2", "A=1=x", "A=3", "=C:=c:\\", "broken", "PARTITION_TIER=x"})
	if !slices.Equal(taken, []string{"PATH=/bin"}) || !slices.Equal(held, []string{"A", "B"}) {
		t.Errorf("taken %q, held %q", taken, held)
	}
}

func TestInheritIsAListOfNamesOrAll(t *testing.T) {
	t.Parallel()
	load := func(value any) (Config, error) {
		document := smallestDocument(t)
		document["inherit"] = value
		return loadDocument(t, document)
	}
	c, err := load("all")
	if err != nil || !c.Inherit.All {
		t.Errorf("all: %+v, %v", c.Inherit, err)
	}
	c, err = load([]any{"CARGO_HOME", "GH_TOKEN"})
	if err != nil || c.Inherit.All || !slices.Equal(c.Inherit.Names, []string{"CARGO_HOME", "GH_TOKEN"}) {
		t.Errorf("list: %+v, %v", c.Inherit, err)
	}
	for name, value := range map[string]any{
		"another word":  "every",
		"a number":      3,
		"a map":         map[string]any{"A": "b"},
		"a list in it":  []any{[]any{"A"}},
		"an empty name": []any{""},
		"a value":       []any{"GH_TOKEN=given-secret"},
		"a lone value":  "GH_TOKEN=given-secret",
		"the database":  []any{"PARTITION_DATABASE_URL"},
		"the service":   []any{"CARGO_HOME", "PARTITION_SERVICE"},
	} {
		_, err := load(value)
		if err == nil || !strings.Contains(err.Error(), "inherit") {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "given-secret") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
}

func TestInheritAllKeepsTheWholeEnvironmentAndWarns(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Inherit = Inherit{All: true}
	unsetLogins(t)
	t.Setenv("OTHER_ONE", "other-value")
	t.Setenv("GH_TOKEN", "token-value")
	t.Setenv("PARTITION_DATABASE_URL", "postgres://secret")
	t.Setenv("PARTITION_SERVICE", "systemd:w.service")

	f.run(job("ok"))
	env := f.traced("env")
	for _, want := range []string{"OTHER_ONE=other-value", "GH_TOKEN=token-value", "PARTITION_TIER=standard"} {
		if !strings.Contains(env, want) {
			t.Errorf("the session lacks %s:\n%s", want, env)
		}
	}
	if strings.Contains(env, "postgres://secret") || strings.Contains(env, "PARTITION_SERVICE") {
		t.Errorf("environment of the session:\n%s", env)
	}
	log := f.startLog()
	if !strings.Contains(log, `level=WARN msg="inherit is all`) || strings.Contains(log, LoginHint) {
		t.Errorf("log:\n%s", log)
	}
}

func TestTheStartNamesWhatIsHeldBack(t *testing.T) {
	for _, login := range []string{"GH_TOKEN", "GITHUB_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"} {
		t.Run(login, func(t *testing.T) {
			f := newFixture(t)
			unsetLogins(t)
			t.Setenv(login, "token-value")
			t.Setenv("OTHER_ONE", "other-value")
			log := f.startLog()
			if !strings.Contains(log, `msg="variables held back from sessions"`) || !strings.Contains(log, "OTHER_ONE") {
				t.Errorf("log:\n%s", log)
			}
			if !strings.Contains(log, LoginHint+`" `) || !strings.Contains(log, "names="+login) {
				t.Errorf("no hint for %s:\n%s", login, log)
			}
			if strings.Contains(log, "token-value") || strings.Contains(log, "other-value") || strings.Contains(log, "inherit is all") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
	t.Run("a named login", func(t *testing.T) {
		f := newFixture(t)
		unsetLogins(t)
		t.Setenv("GH_TOKEN", "token-value")
		f.worker.config.Inherit.Names = append(f.worker.config.Inherit.Names, "GH_TOKEN")
		if log := f.startLog(); strings.Contains(log, "GH_TOKEN") || strings.Contains(log, LoginHint) {
			t.Errorf("log:\n%s", log)
		}
	})
}

func TestTheCallsOfTheWorkerKeepTheWholeEnvironment(t *testing.T) {
	f := newFixture(t)
	t.Setenv("OTHER_ONE", "other-value")
	t.Setenv("GH_TOKEN", "token-value")
	gh, git := f.trace+"/gh", f.trace+"/git"
	script(t, gh, "#!/bin/sh\nenv > \"$TRACE/gh-env\"\nexec '"+f.worker.repos.gh+"' \"$@\"\n")
	script(t, git, "#!/bin/sh\nenv > \"$TRACE/git-env\"\nexec git \"$@\"\n")
	f.worker.repos.gh, f.worker.repos.git = gh, git
	f.run(job("ok"))
	for _, name := range []string{"gh-env", "git-env"} {
		env := f.traced(name)
		for _, want := range []string{"OTHER_ONE=other-value", "GH_TOKEN=token-value"} {
			if !strings.Contains(env, want) {
				t.Errorf("%s lacks %s", name, want)
			}
		}
	}
}
