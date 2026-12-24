package restart

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseService(t *testing.T) {
	for value, want := range map[string]Service{
		"":                                 {},
		"systemd:partition-worker.service": {Systemd, "partition-worker.service"},
		"systemd:partition@one.service":    {Systemd, "partition@one.service"},
		"launchd:com.example.partition":    {Launchd, "com.example.partition"},
	} {
		got, err := ParseService(value)
		if err != nil || got != want || got.String() != value {
			t.Errorf("%q: %+v, %v", value, got, err)
		}
	}
	for _, value := range []string{"systemd", "systemd:", "launchd:", "cron:x", "partition.service", "systemd:--now",
		"launchd:../x", "systemd:a b", " systemd:x", "Systemd:x"} {
		if got, err := ParseService(value); err == nil {
			t.Errorf("%q is taken: %+v", value, got)
		}
	}
}

func TestStateNamesTheService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.pid")
	for _, value := range []string{"systemd:w.service", ""} {
		t.Setenv(EnvService, value)
		if err := Report(path, State{Phase: PhaseRunning}); err != nil {
			t.Fatal(err)
		}
		if s, err := ReadState(path); err != nil || s.Service != value {
			t.Errorf("service %q, %v; want %q", s.Service, err, value)
		}
	}
}

// A process its manager started after the one of the exchange ended keeps what
// that one migrated; one of another service or started by hand does not.
func TestStateOfAServiceStartedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		before, own, phase string
		keeps              bool
	}{
		"exchanging":      {"systemd:d.service", "systemd:d.service", PhaseExchanging, true},
		"migrating":       {"systemd:d.service", "systemd:d.service", PhaseMigrating, true},
		"was up":          {"systemd:d.service", "systemd:d.service", PhaseRunning, false},
		"another service": {"systemd:e.service", "systemd:d.service", PhaseExchanging, false},
		"by hand":         {"", "", PhaseExchanging, false},
	} {
		path := filepath.Join(t.TempDir(), "dispatcher.pid")
		t.Setenv(EnvService, tc.before)
		if err := Report(path, State{Phase: tc.phase, Migrations: []string{"store 13"}, RunsOn: "1.0.0"}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(statePath(path))
		if err != nil {
			t.Fatal(err)
		}
		// Of the process before, with another id.
		data = append([]byte(`{"pid":1,`), data[len(`{"pid":`)+slices.Index(data[len(`{"pid":`):], ',')+1:]...)
		if err := os.WriteFile(statePath(path), data, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(EnvService, tc.own)
		if err := Report(path, State{Phase: PhaseRunning}); err != nil {
			t.Fatal(err)
		}
		s, err := ReadState(path)
		if err != nil || (len(s.Migrations) != 0) != tc.keeps || (s.RunsOn != "") != tc.keeps {
			t.Errorf("%s: %+v, %v", name, s, err)
		}
	}
}
