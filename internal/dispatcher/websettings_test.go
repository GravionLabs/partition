package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	night    = `{"time_zone":"Europe/Berlin","schedule":[{"days":["mon"],"from":"22:00","to":"06:00","slots":1}]}`
	tenUSD   = `{"usd":10}`
	noValue  = `null`
	costName = protocol.SettingCostLimit
)

// settingsEnv has the users owner and guest, each with the worker box.
func settingsEnv(t *testing.T) *webEnv {
	t.Helper()
	e := newPeopleEnv(t, Options{})
	e.env.worker("owner", "box", 2)
	e.env.worker("guest", "box", 2)
	return e
}

func changeBody(name, user string, revision int64, value string) string {
	body := `{"name":"` + name + `"`
	if user != "" {
		body += `,"user":"` + user + `","worker":"box"`
	}
	return body + `,"revision":` + strconv.FormatInt(revision, 10) + `,"value":` + value + `}`
}

func (e *webEnv) change(token, body string) (int, string) {
	e.t.Helper()
	return e.send(protocol.PathSettings, body,
		"Authorization", "Bearer "+token, "Content-Type", "application/json")
}

// changed makes a change that must be taken and returns the setting.
func (e *webEnv) changed(token, body string) protocol.Setting {
	e.t.Helper()
	status, out := e.change(token, body)
	if status != http.StatusOK {
		e.t.Fatalf("%s: %d %s", body, status, out)
	}
	if err := protocol.ValidateSettingChangeResponse([]byte(out)); err != nil {
		e.t.Fatalf("%v in %s", err, out)
	}
	var response protocol.SettingChangeResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		e.t.Fatal(err)
	}
	return response.Setting
}

// seen are the settings a person reads, as name or name of user.
func (e *webEnv) seen(token string) []string {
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
	names := []string{}
	for _, set := range settings.Settings {
		names = append(names, strings.TrimSpace(set.Name+" "+set.User))
	}
	return names
}

func (e *webEnv) settingEvents() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed'`)
}

func TestTheSettingsAPersonReadsAndChangesFollowTheRoles(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	e.changed(admin, changeBody(costName, "", 0, tenUSD))
	e.changed(admin, changeBody("schedule", "owner", 0, night))
	e.changed(admin, changeBody("schedule", "guest", 0, night))
	// Neither a setting of a repository nor one without pages is answered.
	for _, scope := range []store.SettingScope{{Repo: repo}, {}} {
		if _, err := e.store.SetSetting(e.ctx, scope, "other", json.RawMessage(`1`), "owner", nil); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name  string
		token string
		want  []string
	}{
		{"admin", admin, []string{"daily_cost_limit", "schedule guest", "schedule owner"}},
		{"admin and operator", e.access("owner", "boss", "hand"), []string{"daily_cost_limit", "schedule guest", "schedule owner"}},
		{"operator", e.access("owner", "hand"), []string{"schedule owner"}},
		{"another operator", e.access("guest", "hand"), []string{"schedule guest"}},
		{"no role", e.access("owner"), []string{"schedule owner"}},
	} {
		if got := e.seen(tc.token); !slices.Equal(got, tc.want) {
			t.Errorf("%s reads %v, want %v", tc.name, got, tc.want)
		}
	}

	before := e.settingEvents()
	operator := e.access("owner", "hand")
	for _, tc := range []struct {
		name, token, body string
	}{
		{"operator, cost limit", operator, changeBody(costName, "", 0, noValue)},
		{"operator, another's schedule", operator, changeBody("schedule", "guest", 0, noValue)},
		{"operator, a worker nobody has", operator, changeBody("schedule", "nobody", 0, noValue)},
		{"no role, own schedule", e.access("owner"), changeBody("schedule", "owner", 0, noValue)},
		{"no role, cost limit", e.access("owner"), changeBody(costName, "", 0, noValue)},
	} {
		if status, body := e.change(tc.token, tc.body); status != http.StatusForbidden || body != `{"error":"no_right"}` {
			t.Errorf("%s: %d %s", tc.name, status, body)
		}
	}

	unlinked := e.issuer.Token("a-nobody", e.clock.Now(), map[string]any{"roles": []string{"boss", "hand"}})
	want := `{"error":"account_not_linked","sub":"a-nobody"}`
	if resp, body := e.request(http.MethodGet, protocol.PathSettings, "Bearer "+unlinked); resp.StatusCode != http.StatusForbidden || body != want {
		t.Errorf("without a link reads: %d %s", resp.StatusCode, body)
	}
	if status, body := e.change(unlinked, changeBody(costName, "", 0, noValue)); status != http.StatusForbidden || body != want {
		t.Errorf("without a link changes: %d %s", status, body)
	}
	if after := e.settingEvents(); after != before {
		t.Errorf("refused changes wrote %d events", after-before)
	}

	// An operator changes their own schedule.
	current := e.changed(admin, changeBody("schedule", "owner", e.revision(admin, "schedule", "owner"), night))
	set := e.changed(operator, changeBody("schedule", "owner", current.Revision, noValue))
	if string(set.Value) != noValue || set.By != "owner" || set.Revision <= current.Revision {
		t.Errorf("%+v", set)
	}
}

// revision is the one of a setting the person reads, 0 without it.
func (e *webEnv) revision(token, name, user string) int64 {
	e.t.Helper()
	_, body := e.request(http.MethodGet, protocol.PathSettings, "Bearer "+token)
	var settings protocol.Settings
	if err := json.Unmarshal([]byte(body), &settings); err != nil {
		e.t.Fatal(err)
	}
	for _, set := range settings.Settings {
		if set.Name == name && set.User == user {
			return set.Revision
		}
	}
	return 0
}

func TestAChangeOfASettingGoesThroughTheChecksOfTheCommands(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("guest", "boss")
	for name, tc := range map[string]struct{ body, want string }{
		"no amount":   {changeBody(costName, "", 0, `{"usd":0}`), "positive amount"},
		"local time":  {changeBody(costName, "", 0, `{"usd":1,"time_zone":"Local"}`), "not Local"},
		"no such day": {changeBody("schedule", "owner", 0, strings.Replace(night, "mon", "noday", 1)), "not one of"},
		"no zone":     {changeBody("schedule", "owner", 0, `{"time_zone":"","schedule":[]}`), "is required"},
	} {
		status, body := e.change(admin, tc.body)
		if status != http.StatusBadRequest || !strings.HasPrefix(body, `{"error":"invalid_value",`) || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if status, body := e.change(admin, changeBody("schedule", "nobody", 0, night)); status != http.StatusNotFound || body != `{"error":"no_worker"}` {
		t.Errorf("an unknown worker: %d %s", status, body)
	}
	if n := e.settingEvents(); n != 0 {
		t.Fatalf("refused changes wrote %d events", n)
	}

	set := e.changed(admin, changeBody(costName, "", 0, tenUSD))
	if string(set.Value) != `{"usd": 10, "time_zone": "UTC"}` && string(set.Value) != `{"usd":10,"time_zone":"UTC"}` {
		t.Errorf("value %s", set.Value)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed' AND payload->>'by' = 'guest'`); n != 1 {
		t.Errorf("%d events of the signed-in user", n)
	}
	day, err := e.store.CostDay(e.ctx)
	if err != nil || day == nil || day.LimitUSD != 10 {
		t.Errorf("the limit does not hold: %+v %v", day, err)
	}
}

func TestAChangeFromAnOlderStateOfASettingIsRefused(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	conflict := func(body string) protocol.Setting {
		t.Helper()
		before := e.settingEvents()
		status, out := e.change(admin, body)
		if status != http.StatusConflict {
			t.Fatalf("%s: %d %s", body, status, out)
		}
		if err := protocol.ValidateSettingConflict([]byte(out)); err != nil {
			t.Fatalf("%v in %s", err, out)
		}
		var refused protocol.SettingConflict
		if err := json.Unmarshal([]byte(out), &refused); err != nil {
			t.Fatal(err)
		}
		if after := e.settingEvents(); after != before {
			t.Errorf("a refused change wrote %d events", after-before)
		}
		return refused.Setting
	}

	// Removing what was never set writes nothing, and a state that never was is
	// refused.
	if set := e.changed(admin, changeBody(costName, "", 0, noValue)); set.Revision != 0 || string(set.Value) != noValue {
		t.Errorf("%+v", set)
	}
	if set := conflict(changeBody(costName, "", 7, tenUSD)); set.Revision != 0 || string(set.Value) != noValue {
		t.Errorf("%+v", set)
	}
	if n := e.settingEvents(); n != 0 {
		t.Fatalf("%d events", n)
	}

	first := e.changed(admin, changeBody(costName, "", 0, tenUSD))
	second := e.changed(admin, changeBody(costName, "", first.Revision, `{"usd":20}`))
	// Also a change to the value that holds now.
	for _, value := range []string{`{"usd":30}`, `{"usd":20}`, noValue} {
		got := conflict(changeBody(costName, "", first.Revision, value))
		if got.Revision != second.Revision || !strings.Contains(string(got.Value), "20") || got.By != "owner" {
			t.Errorf("current %+v, want %+v", got, second)
		}
	}
	// The value of the first change again is still a change since.
	third := e.changed(admin, changeBody(costName, "", second.Revision, tenUSD))
	if got := conflict(changeBody(costName, "", first.Revision, `{"usd":30}`)); got.Revision != third.Revision {
		t.Errorf("current %+v, want %+v", got, third)
	}
}

func TestABadChangeOfASettingHasAFixedCode(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	bearer := "Bearer " + e.access("owner", "boss")
	good := changeBody(costName, "", 0, tenUSD)
	for name, tc := range map[string]struct {
		body, contentType string
		status            int
		code              string
	}{
		"not JSON":          {"name=x", "application/json", 400, "invalid"},
		"empty":             {"", "application/json", 400, "invalid"},
		"two values":        {good + good, "application/json", 400, "invalid"},
		"unknown field":     {strings.Replace(good, `"name"`, `"by":"guest","name"`, 1), "application/json", 400, "invalid"},
		"other case":        {strings.Replace(good, `"name"`, `"Name"`, 1), "application/json", 400, "invalid"},
		"unknown in value":  {changeBody(costName, "", 0, `{"usd":1,"eur":1}`), "application/json", 400, "invalid"},
		"unknown in entry":  {changeBody("schedule", "owner", 0, strings.Replace(night, `"slots"`, `"x":1,"slots"`, 1)), "application/json", 400, "invalid"},
		"unknown setting":   {changeBody("web", "", 0, noValue), "application/json", 400, "invalid"},
		"limit of a worker": {changeBody(costName, "owner", 0, tenUSD), "application/json", 400, "invalid"},
		"no worker named":   {changeBody("schedule", "", 0, night), "application/json", 400, "invalid"},
		"no revision":       {`{"name":"daily_cost_limit","value":null}`, "application/json", 400, "invalid"},
		"no value":          {`{"name":"daily_cost_limit","revision":0}`, "application/json", 400, "invalid"},
		"huge amount":       {changeBody(costName, "", 0, `{"usd":1e999}`), "application/json", 400, "invalid"},
		"too large":         {good + strings.Repeat(" ", protocol.MaxSettingBytes), "application/json", 413, "too_large"},
		"another type":      {good, "text/plain", 415, "invalid"},
	} {
		status, body := e.send(protocol.PathSettings, tc.body, "Authorization", bearer, "Content-Type", tc.contentType)
		if want := `{"error":"` + tc.code + `"}`; status != tc.status || body != want {
			t.Errorf("%s: %d %s, want %d %s", name, status, body, tc.status, want)
		}
	}
	if n := e.settingEvents(); n != 0 {
		t.Errorf("refused changes wrote %d events", n)
	}
}

func TestSettingsTakeTheAccessTokenFromTheHeaderOnly(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	token := e.access("owner", "boss")
	body := changeBody(costName, "", 0, tenUSD)
	read, err := e.store.CreateReadToken(e.ctx, "owner", true)
	if err != nil {
		t.Fatal(err)
	}
	worker := e.env.worker("owner", "other", 1)
	for name, tc := range map[string]struct {
		query  string
		header []string
	}{
		"nowhere": {"", nil},
		"cookie":  {"", []string{"Cookie", "access_token=" + token + "; token=" + token}},
		"address": {"?access_token=" + token + "&token=" + token, nil},
		"scheme":  {"", []string{"Authorization", "Basic " + token}},
		"read":    {"", []string{"Authorization", "Bearer " + read}},
		"worker":  {"", []string{"Authorization", "Bearer " + worker}},
	} {
		header := append([]string{"Content-Type", "application/json"}, tc.header...)
		if status, out := e.send(protocol.PathSettings+tc.query, body, header...); status != http.StatusUnauthorized {
			t.Errorf("%s writes: %d %s, want 401", name, status, out)
		}
		var authorization string
		if len(tc.header) == 2 && tc.header[0] == "Authorization" {
			authorization = tc.header[1]
		}
		if resp, out := e.request(http.MethodGet, protocol.PathSettings+tc.query, authorization); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s reads: %d %s, want 401", name, resp.StatusCode, out)
		}
	}
	// The listener of the workers has neither.
	for _, bearer := range []string{worker, read, token} {
		if status, out := e.env.post(protocol.PathSettings, bearer, protocol.SettingChange{
			Name: costName, Value: json.RawMessage(tenUSD),
		}); status != http.StatusNotFound {
			t.Errorf("on the worker listener: %d %s, want 404", status, out)
		}
	}
	if n := e.settingEvents(); n != 0 {
		t.Errorf("%d events", n)
	}
}
