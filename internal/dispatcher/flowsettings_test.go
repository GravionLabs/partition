package dispatcher

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheLimitsOfAFlowAreReadByOperatorsAndChangedByAdmins(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	operator := e.access("guest", "hand")
	reader := e.access("guest")
	body := func(revision int64, value string) string {
		return changeBody("flow:standard", "", revision, value)
	}

	for _, token := range []string{operator, reader} {
		if status, out := e.change(token, body(0, `{"budget":3}`)); status != http.StatusForbidden {
			t.Errorf("%d %s", status, out)
		}
	}
	for value, key := range map[string]string{
		`{"budget":0}`: "flows.standard.budget", `{"pictures":["web/"]}`: "",
		`{"roles":{"nobody":{"tier":"strong"}}}`: "flows.standard.roles.nobody.tier",
	} {
		status, out := e.change(admin, body(0, value))
		if status != http.StatusBadRequest || !strings.Contains(out, key) {
			t.Errorf("%s: %d %s", value, status, out)
		}
	}
	for _, value := range []string{`{"other":1}`, `7`} {
		if status, out := e.change(admin, body(0, value)); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", value, status, out)
		}
	}
	// Nothing to remove writes nothing, and a store without the setting stays so.
	if status, out := e.change(admin, body(0, noValue)); status != http.StatusOK {
		t.Errorf("%d %s", status, out)
	}
	if n := e.settingEvents(); n != 0 {
		t.Fatalf("%d events of refused changes", n)
	}

	set := e.changed(admin, body(0, `{"budget":3,"roles":{"review":{"tier":"strong"}}}`))
	if set.Name != "flow:standard" || set.By != "owner" || set.Revision == 0 {
		t.Errorf("%+v", set)
	}
	if status, out := e.change(admin, body(0, `{"budget":4}`)); status != http.StatusConflict ||
		protocol.ValidateSettingConflict([]byte(out)) != nil {
		t.Errorf("%d %s", status, out)
	}
	for _, token := range []string{admin, operator} {
		if names := e.seen(token); !slices.Contains(names, "flow:standard") {
			t.Errorf("seen %q", names)
		}
	}
	if names := e.seen(reader); slices.Contains(names, "flow:standard") {
		t.Errorf("seen without a role %q", names)
	}
	e.changed(admin, body(set.Revision, noValue))
	if n := e.settingEvents(); n != 2 {
		t.Errorf("%d events", n)
	}
}
