package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// quotaGH replaces the gh of the fixture: it notes each call of rate_limit in
// $TRACE/quota and then runs body.
func (f *fixture) quotaGH(body string) {
	f.t.Helper()
	clone := f.worker.repos.gh
	gh := filepath.Join(f.t.TempDir(), "gh")
	script(f.t, gh, "#!/bin/sh\n[ \"$1\" = api ] || exec '"+clone+"' \"$@\"\n"+
		"[ \"$*\" = \"api rate_limit\" ] || exit 2\necho call >> \"$TRACE/quota\"\n"+body+"\n")
	f.worker.repos.gh = gh
}

func (f *fixture) readings() int {
	data, _ := os.ReadFile(filepath.Join(f.trace, "quota"))
	return strings.Count(string(data), "call")
}

func (f *fixture) quotaEvents() []map[string]any {
	var found []map[string]any
	for _, e := range f.dispatcher.events() {
		if e["type"] == "partition.quota" {
			found = append(found, e)
		}
	}
	return found
}

// noSecrets fails when a message or a log line has the login or a token.
func (f *fixture) noSecrets() {
	f.t.Helper()
	f.logsMu.Lock()
	logs := f.logs.String()
	f.logsMu.Unlock()
	f.dispatcher.snapshot(func() {
		for _, text := range append(f.dispatcher.bodies, logs) {
			for _, secret := range []string{"octo-login", "gho_secret", testToken} {
				if strings.Contains(text, secret) {
					f.t.Errorf("%q in %s", secret, text)
				}
			}
		}
	})
}

const rateLimit = `echo '{"login":"octo-login","token":"gho_secret","resources":{"core":{"limit":5000,"used":12,"remaining":4988,"reset":1900000000},"graphql":{"limit":5000,"used":3,"reset":1900000100},"search":{"limit":30,"used":1,"reset":1}}}'`

func TestTheQuotaIsReadWhenASessionStartsAndEnds(t *testing.T) {
	f := newFixture(t)
	f.quotaGH("echo 'logged in as octo-login gho_secret' >&2\n" + rateLimit)
	f.run(job("slow"))

	if got := f.result().Outcome; got != protocol.OutcomeSucceeded {
		t.Fatalf("outcome %s", got)
	}
	found := f.quotaEvents()
	if len(found) != 2 || f.readings() != 2 {
		t.Fatalf("%d events of %d readings, want 2", len(found), f.readings())
	}
	got, err := json.Marshal(found[0]["partition"])
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"core":{"limit":5000,"reset":1900000000,"used":12},"graphql":{"limit":5000,"reset":1900000100,"used":3}}`; string(got) != want {
		t.Errorf("partition %s, want %s", got, want)
	}
	f.noSecrets()
}

func TestTheQuotaIsReadAgainWhileASessionRuns(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.quota = 50 * time.Millisecond
	f.quotaGH(rateLimit)
	f.run(job("slow"))
	if n := len(f.quotaEvents()); n < 4 {
		t.Errorf("%d readings of a session of half a second, one every 50 ms", n)
	}
}

func TestAFailedOrSlowQuotaReadingDoesNotDisturbTheSession(t *testing.T) {
	for name, body := range map[string]string{
		"fails":  "echo 'HTTP 401 for octo-login with gho_secret' >&2\nexit 1",
		"odd":    "echo 'octo-login gho_secret'",
		"slow":   "sleep 30",
		"absent": `echo '{"resources":{}}'`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			// Short for the one that is to end by it; the others have their time,
			// also on a loaded machine.
			if name == "slow" {
				f.worker.timing.quotaTimeout = time.Second
			}
			f.quotaGH(body)
			began := time.Now()
			f.run(job("slow"))
			if took := time.Since(began); took > 20*time.Second {
				t.Errorf("the session took %s", took)
			}
			if got := f.result().Outcome; got != protocol.OutcomeSucceeded {
				t.Errorf("outcome %s", got)
			}
			// At the start and at the end, and not once more for the failure.
			if n := f.readings(); n != 2 {
				t.Errorf("%d readings, want 2", n)
			}
			if n := len(f.quotaEvents()); n != 0 {
				t.Errorf("%d events", n)
			}
			f.noSecrets()
		})
	}
}
