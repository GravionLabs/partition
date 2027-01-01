package dispatcher

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// listed are the settings a person reads, by name and user.
func (e *webEnv) listedSettings(token string) map[string]protocol.ListedSetting {
	e.t.Helper()
	resp, body := e.request(http.MethodGet, protocol.PathSettings, "Bearer "+token)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if err := protocol.ValidateSettings([]byte(body)); err != nil {
		e.t.Fatalf("%v in %s", err, body)
	}
	var settings protocol.Settings
	if err := json.Unmarshal([]byte(body), &settings); err != nil {
		e.t.Fatal(err)
	}
	out := map[string]protocol.ListedSetting{}
	for _, set := range settings.Settings {
		out[set.Name+" "+set.User] = set
	}
	return out
}

func TestTheSettingsSayWhoSetLeanSessions(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin, owner := e.access("owner", "boss"), e.access("owner", "hand")
	other := e.access("guest", "boss")

	defaults := e.changed(admin, changeBody("worker_defaults", "", 0, `{"lean_sessions":true}`))
	own := e.changed(owner, changeBody("worker", "owner", 0, `{"slots":1,"lean_sessions":false}`))
	first := e.listedSettings(admin)
	// A later change of another key, by another person.
	e.clock.Advance(time.Minute)
	e.changed(other, changeBody("worker_defaults", "", defaults.Revision, `{"lean_sessions":true,"slots":3}`))
	own = e.changed(other, changeBody("worker", "owner", own.Revision, `{"slots":2,"lean_sessions":false}`))

	got := e.listedSettings(admin)
	for _, name := range []string{"worker_defaults ", "worker owner"} {
		set, before := got[name].LeanSessionsSet, first[name].LeanSessionsSet
		if set == nil || before == nil || set.By != "owner" || !set.At.Equal(before.At) ||
			!got[name].At.After(set.At) || got[name].By != "guest" {
			t.Errorf("%s: %+v, before %+v, last by %s", name, set, before, got[name].By)
		}
	}

	// A new value is set by who changed it, and a removed key says nothing.
	e.clock.Advance(time.Minute)
	changedAt := e.clock.Now()
	own = e.changed(other, changeBody("worker", "owner", own.Revision, `{"slots":2,"lean_sessions":true}`))
	if set := e.listedSettings(owner)["worker owner"].LeanSessionsSet; set == nil || set.By != "guest" || !set.At.Equal(changedAt) {
		t.Errorf("a new value: %+v", set)
	}
	e.changed(owner, changeBody("worker", "owner", own.Revision, `{"slots":2}`))
	if set := e.listedSettings(owner)["worker owner"]; set.Name == "" || set.LeanSessionsSet != nil {
		t.Errorf("without the key: %+v", set)
	}

	// Who may not read the settings of a worker gets neither.
	e.changed(owner, changeBody("worker", "owner", e.listedSettings(owner)["worker owner"].Revision, `{"lean_sessions":true}`))
	for name := range e.listedSettings(e.access("guest", "hand")) {
		if name == "worker owner" || name == "worker_defaults " {
			t.Errorf("another person reads %s", name)
		}
	}
}
