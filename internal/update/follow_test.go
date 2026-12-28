package update

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/restart"
)

func TestWhetherAWorkerFollowsAWantedVersion(t *testing.T) {
	t.Parallel()
	base := Wanted{Version: "1.2.0", Own: "1.1.0", Installed: "1.1.0", Allowed: true, Release: &Release{Version: "1.2.0"}}
	for name, tc := range map[string]struct {
		change func(*Wanted)
		step   Step
		why    string
	}{
		"a newer release":                  {func(*Wanted) {}, StepInstall, ""},
		"not looked up yet":                {func(w *Wanted) { w.Release = nil }, StepLook, ""},
		"installed by someone already":     {func(w *Wanted) { w.Installed = "1.2.0" }, StepExchange, ""},
		"none is wanted":                   {func(w *Wanted) { w.Version = "" }, StepNone, ""},
		"it is that version":               {func(w *Wanted) { w.Own = "1.2.0" }, StepNone, ""},
		"not allowed":                      {func(w *Wanted) { w.Allowed, w.Release = false, nil }, StepNone, "does not allow"},
		"an address":                       {func(w *Wanted) { w.Version = "https://example.com/1.2.0" }, StepNone, "no version"},
		"with the v of a tag":              {func(w *Wanted) { w.Version = "v1.2.0" }, StepNone, "no version"},
		"a build of its own":               {func(w *Wanted) { w.Own = "dev" }, StepNone, "build of its own"},
		"an older release":                 {func(w *Wanted) { w.Version, w.Release = "1.0.0", nil }, StepNone, "not newer"},
		"a pre-release of its own":         {func(w *Wanted) { w.Version, w.Release = "1.1.0-rc.1", nil }, StepNone, "not newer"},
		"tried before":                     {func(w *Wanted) { w.Tried, w.Release = map[string]string{"1.2.0": "it did not come up"}, nil }, StepNone, "it did not come up"},
		"another one was tried":            {func(w *Wanted) { w.Tried = map[string]string{"1.1.5": "it did not come up"} }, StepInstall, ""},
		"withdrawn":                        {func(w *Wanted) { w.Release = &Release{Version: "1.2.0", Withdrawn: true} }, StepNone, "withdrawn"},
		"withdrawn and installed":          {func(w *Wanted) { w.Installed, w.Release = "1.2.0", &Release{Version: "1.2.0", Withdrawn: true} }, StepNone, "withdrawn"},
		"another release was found":        {func(w *Wanted) { w.Release = &Release{Version: "1.3.0"} }, StepNone, "v1.3.0"},
		"another version is installed":     {func(w *Wanted) { w.Installed, w.Release = "1.3.0", nil }, StepNone, "a person has to restart"},
		"from before the first signed one": {func(w *Wanted) { w.Version, w.Own, w.Installed, w.Release = "0.16.0", "0.15.0", "0.15.0", nil }, StepNone, "first signed"},
	} {
		w := base
		tc.change(&w)
		step, why := w.Next()
		if step != tc.step || (tc.why == "") != (why == "") || !strings.Contains(why, tc.why) {
			t.Errorf("%s: step %d, %q; want %d, %q", name, step, why, tc.step, tc.why)
		}
	}
}

func TestTriedVersions(t *testing.T) {
	t.Parallel()
	file := Tried(filepath.Join(t.TempDir(), "worker.yaml.tried"))
	if got, err := file.Read(); err != nil || got != nil {
		t.Fatalf("without a file: %v, %v", got, err)
	}
	for _, a := range []Attempt{{Version: "1.1.0"}, {Version: "1.2.0", Reason: "broken"}, {Version: "1.1.0", Reason: "refused"}} {
		if err := file.Put(a); err != nil {
			t.Fatal(err)
		}
	}
	got, err := file.Read()
	if want := []Attempt{{Version: "1.2.0", Reason: "broken"}, {Version: "1.1.0", Reason: "refused"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v; want %v", got, err, want)
	}
	if err := file.Forget("1.2.0"); err != nil {
		t.Fatal(err)
	}
	if got, err := file.Read(); err != nil || len(got) != 1 || got[0].Version != "1.1.0" {
		t.Errorf("%v, %v", got, err)
	}
	if info, err := os.Stat(string(file)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
	// What cannot be read must not count as nothing tried.
	if err := os.WriteFile(string(file), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Read(); err == nil {
		t.Error("a broken file is read")
	}
	if err := file.Put(Attempt{Version: "1.3.0"}); err == nil {
		t.Error("a broken file is replaced")
	}
}

func TestAnAttemptIsOpenWhileItsProcessRuns(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		a    Attempt
		open bool
	}{
		"watched":           {Attempt{Version: "1.2.0", PID: os.Getppid()}, true},
		"with a result":     {Attempt{Version: "1.2.0", PID: os.Getppid(), Reason: "broken"}, false},
		"not watched yet":   {Attempt{Version: "1.2.0"}, false},
		"became the worker": {Attempt{Version: "1.2.0", PID: os.Getpid()}, false},
	} {
		if tc.a.Open() != tc.open || !strings.Contains(tc.a.Why(), "tried here before") && tc.a.Reason == "" {
			t.Errorf("%s: open %v, %q", name, tc.a.Open(), tc.a.Why())
		}
	}
}

// A worker that was exchanged once has the handover of then in its environment.
func TestAStartGetsNothingOfAnExchangeBefore(t *testing.T) {
	for _, name := range []string{"PARTITION_WORKER_EXCHANGE", "PARTITION_WORKER_HELPER", "PARTITION_EXCHANGE_STOPPED"} {
		t.Setenv(name, "1")
	}
	t.Setenv("PARTITION_WORKER_FLAGS", "kept")
	env := environment(-1) // no such process: that of this one
	if slices.ContainsFunc(env, func(v string) bool { return strings.Contains(v, "EXCHANGE") || strings.Contains(v, "HELPER") }) ||
		!slices.Contains(env, "PARTITION_WORKER_FLAGS=kept") {
		t.Errorf("%q", env)
	}
}

func TestOnlyAServiceOfSystemdNeedsAScope(t *testing.T) {
	t.Parallel()
	for service, want := range map[restart.Service]string{
		{}:                                    "a b",
		{Manager: restart.Launchd, Name: "w"}: "a b",
		{Manager: restart.Systemd, Name: "w.service"}: "systemd-run --user --scope --quiet --collect -- a b",
	} {
		if got := strings.Join(Outside(service, "a", "b"), " "); got != want {
			t.Errorf("%v: %q", service, got)
		}
	}
}
