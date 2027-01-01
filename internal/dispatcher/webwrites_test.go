package dispatcher

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *webEnv) write(token, path, body string) (int, string) {
	e.t.Helper()
	return e.send(path, body, "Authorization", "Bearer "+token, "Content-Type", "application/json")
}

// payloads are the payloads of the events of a type, in order.
func (e *webEnv) payloads(typ string) []map[string]any {
	e.t.Helper()
	var raw string
	err := e.pool.QueryRow(e.ctx,
		`SELECT coalesce(jsonb_agg(payload ORDER BY position), '[]')::text FROM events WHERE type = $1`, typ).Scan(&raw)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// outcome checks the status and, of a refusal, the code and that nothing was
// written since before.
func (e *webEnv) outcome(name string, status int, body string, want int, code string, before int) {
	e.t.Helper()
	if status != want {
		e.t.Errorf("%s: %d %s, want %d", name, status, body, want)
		return
	}
	if want == http.StatusOK {
		return
	}
	if code != "" && body != `{"error":"`+code+`"}` {
		e.t.Errorf("%s: %s, want %s", name, body, code)
	}
	if after := e.count(`SELECT count(*) FROM events`); after != before {
		e.t.Errorf("%s: a refused write wrote %d events", name, after-before)
	}
}

func (e *webEnv) events() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events`)
}

func TestPauseAndUnpauseFollowTheRoles(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	both := `{"repo":"` + repo + `"}`
	other := `{"repo":"` + otherRepo + `"}`
	for _, tc := range []struct {
		name  string
		roles []string
		body  string
		want  int
	}{
		{"no role, instance", nil, `{}`, 403},
		{"no role, own repository", nil, both, 403},
		{"operator, instance", []string{"hand"}, `{}`, 403},
		{"operator, another's repository", []string{"hand"}, other, 403},
		{"operator, unknown repository", []string{"hand"}, `{"repo":"no/where"}`, 403},
		{"operator, own repository", []string{"hand"}, both, 200},
		{"admin, instance", []string{"boss"}, `{}`, 200},
		{"admin, another's repository", []string{"boss"}, other, 200},
		{"admin, own repository", []string{"boss"}, both, 200},
	} {
		token := e.access("owner", tc.roles...)
		// Each case pauses and unpauses, so each starts without a pause.
		for _, path := range []string{protocol.PathPause, protocol.PathUnpause} {
			before := e.events()
			status, body := e.write(token, path, tc.body)
			e.outcome(tc.name+" "+path, status, body, tc.want, protocol.RefusedNoRight, before)
			if status != http.StatusOK {
				continue
			}
			if err := protocol.ValidatePauseResponse([]byte(body)); err != nil {
				t.Errorf("%s: %v in %s", tc.name, err, body)
			}
			if !strings.Contains(body, `"changed":true`) || e.events() != before+1 {
				t.Errorf("%s %s: %s", tc.name, path, body)
			}
		}
	}
	for _, typ := range []string{store.EventPaused, store.EventUnpaused} {
		all := e.payloads(typ)
		if len(all) != 4 {
			t.Fatalf("%s: %v", typ, all)
		}
		for _, p := range all {
			if p["by"] != "owner" || p["via"] != "web" {
				t.Errorf("%s: %v", typ, p)
			}
		}
	}
}

func TestAPauseFromTheWebKeepsItsReasonAndSaysWhatHolds(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	admin := e.access("owner", "boss")
	if status, body := e.write(admin, protocol.PathPause, `{"reason":" upgrade "}`); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	pauses, err := e.store.Pauses(e.ctx)
	if err != nil || len(pauses) != 1 || pauses[0].Reason != "upgrade" || pauses[0].By != "owner" {
		t.Fatalf("%+v %v", pauses, err)
	}
	// Paused already: nothing changes.
	before := e.events()
	status, body := e.write(admin, protocol.PathPause, `{"reason":"other"}`)
	if status != http.StatusOK || !strings.Contains(body, `"changed":false`) || !strings.Contains(body, "upgrade") || e.events() != before {
		t.Errorf("again: %d %s", status, body)
	}
	// The unpause of a repository leaves that of the instance, and says so.
	status, body = e.write(admin, protocol.PathUnpause, `{"repo":"`+repo+`"}`)
	if status != http.StatusOK || !strings.Contains(body, `"changed":false`) || !strings.Contains(body, "upgrade") {
		t.Errorf("unpause of a repository: %d %s", status, body)
	}
	before = e.events()
	status, body = e.write(admin, protocol.PathPause, `{"repo":"no/where"}`)
	e.outcome("a repository nobody has", status, body, 404, protocol.RefusedNoRepo, before)
	status, body = e.write(admin, protocol.PathUnpause, `{"reason":"x"}`)
	e.outcome("a reason to unpause", status, body, 400, protocol.RefusedInvalid, before)
}

func TestTheSlotLimitFollowsTheRoles(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	limit := func(user, slots string) string {
		return `{"user":"` + user + `","worker":"box","slots":` + slots + `}`
	}
	for _, tc := range []struct {
		name  string
		roles []string
		user  string
		want  int
	}{
		{"no role, own", nil, "owner", 403},
		{"admin alone, own", []string{"boss"}, "owner", 403},
		{"admin alone, other", []string{"boss"}, "guest", 403},
		{"operator, other", []string{"hand"}, "guest", 403},
		{"operator, own", []string{"hand"}, "owner", 200},
		{"admin and operator, other", []string{"boss", "hand"}, "guest", 200},
		{"admin and operator, own", []string{"boss", "hand"}, "owner", 200},
	} {
		token := e.access("owner", tc.roles...)
		// The limit and its removal.
		for _, slots := range []string{"1", "null"} {
			before := e.events()
			status, body := e.write(token, protocol.PathSlots, limit(tc.user, slots))
			e.outcome(tc.name+" "+slots, status, body, tc.want, protocol.RefusedNoRight, before)
			if status != http.StatusOK {
				continue
			}
			if err := protocol.ValidateSlotsResponse([]byte(body)); err != nil {
				t.Errorf("%s: %v in %s", tc.name, err, body)
			}
			held, err := e.store.WorkerSlots(e.ctx, tc.user, "box")
			if err != nil || (slots == "null") != (held.Limit == nil) || e.events() != before+1 {
				t.Errorf("%s %s: %+v %v", tc.name, slots, held, err)
			}
		}
	}
	for _, typ := range []string{store.EventSlotsLimited, store.EventSlotsUnlimited} {
		all := e.payloads(typ)
		if len(all) != 3 {
			t.Fatalf("%s: %v", typ, all)
		}
		for _, p := range all {
			if p["by"] != "owner" || p["via"] != "web" {
				t.Errorf("%s: %v", typ, p)
			}
		}
	}
}

func TestTheSlotLimitHasAnEndAndTheChecksOfTheCommand(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	token := e.access("owner", "hand")
	until := e.clock.Now().Add(time.Hour).UTC().Truncate(time.Second)
	at := func(slots int, until time.Time) string {
		return `{"user":"owner","worker":"box","slots":` + strconv.Itoa(slots) + `,"until":"` + until.Format(time.RFC3339) + `"}`
	}
	status, body := e.write(token, protocol.PathSlots, at(0, until))
	if status != http.StatusOK || !strings.Contains(body, `"until":"`+until.Format(time.RFC3339)+`"`) {
		t.Fatalf("%d %s", status, body)
	}
	before := e.events()
	for name, tc := range map[string]struct{ body, want string }{
		"too many":    {at(3, until), "at most 2 slots"},
		"in the past": {at(1, e.clock.Now().Add(-time.Hour)), "not in the future"},
	} {
		status, got := e.write(token, protocol.PathSlots, tc.body)
		if status != http.StatusBadRequest || !strings.HasPrefix(got, `{"error":"invalid_value",`) || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %d %s", name, status, got)
		}
	}
	status, body = e.write(token, protocol.PathSlots, `{"user":"owner","worker":"none","slots":1}`)
	e.outcome("unknown worker", status, body, 404, protocol.RefusedNoWorker, before)
	for name, body := range map[string]string{
		"no slots":         `{"user":"owner","worker":"box"}`,
		"negative":         `{"user":"owner","worker":"box","slots":-1}`,
		"end of a removal": `{"user":"owner","worker":"box","slots":null,"until":"2030-01-01T00:00:00Z"}`,
		"unknown field":    `{"user":"owner","worker":"box","slots":1,"by":"x"}`,
	} {
		status, out := e.write(token, protocol.PathSlots, body)
		e.outcome(name, status, out, 400, protocol.RefusedInvalid, before)
	}
	if after := e.events(); after != before {
		t.Errorf("refused limits wrote %d events", after-before)
	}
}

func TestGivingAnItemBackFollowsTheRightsOfTheTakeOver(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	for i, tc := range []struct {
		name  string
		roles []string
		repo  string
		owner string
		want  int
		// The owner the event names.
		named any
	}{
		{"no role, own", nil, repo, "owner", 403, nil},
		{"operator, own", []string{"hand"}, repo, "owner", 200, nil},
		{"operator, own without owner", []string{"hand"}, repo, "", 200, nil},
		{"operator, another's item of an own repository", []string{"hand"}, repo, "guest", 404, nil},
		{"operator, other", []string{"hand"}, otherRepo, "guest", 404, nil},
		{"admin, own", []string{"boss"}, repo, "owner", 403, nil},
		{"admin, other", []string{"boss"}, otherRepo, "guest", 403, nil},
		{"both, own", []string{"boss", "hand"}, repo, "owner", 200, nil},
		{"both, other", []string{"boss", "hand"}, otherRepo, "guest", 200, "guest"},
		{"both, other without owner", []string{"boss", "hand"}, otherRepo, "", 200, "guest"},
	} {
		number := 10 + i
		e.item(tc.repo, number, tc.owner, "default", latestDefault, flow.StepHandover)
		before := e.events()
		status, body := e.write(e.access("owner", tc.roles...), protocol.PathGiveBack, takeOverBody(tc.repo, number))
		code := protocol.RefusedNoRight
		if tc.want == http.StatusNotFound {
			code = "no_item"
		}
		e.outcome(tc.name, status, body, tc.want, code, before)
		if status != http.StatusOK {
			continue
		}
		if err := protocol.ValidateGiveBackResponse([]byte(body)); err != nil {
			t.Errorf("%s: %v in %s", tc.name, err, body)
		}
		all := e.payloads(flow.EventItemResumed)
		if len(all) == 0 || e.events() != before+1 {
			t.Fatalf("%s: no event", tc.name)
		}
		if p := all[len(all)-1]; p["by"] != "owner" || p["via"] != "web" || p["owner"] != tc.named {
			t.Errorf("%s: %v", tc.name, p)
		}
	}
}

func TestARefusedGiveBackHasAFixedCode(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	token := e.access("owner", "hand")
	for i, tc := range []struct {
		name    string
		flow    string
		version int
		step    string
		// An event that was not decided yet.
		source, typ string
		code        string
	}{
		{"in work", "default", latestDefault, flow.StepImplement, "", "", protocol.RefusedNotHandedOver},
		{"final", "draft", 1, flow.StepHandover, "", "", protocol.RefusedFinal},
		{"withdrawn", "default", latestDefault, flow.StepHandover, "github", "item.withdrawn", protocol.RefusedWithdrawn},
		{"given back", "default", latestDefault, flow.StepHandover, store.SourceDispatcher, "given", protocol.RefusedGivenBack},
	} {
		number := 10 + i
		e.item(repo, number, "owner", tc.flow, tc.version, tc.step)
		switch tc.typ {
		case "":
		case "given":
			if status, body := e.write(token, protocol.PathGiveBack, takeOverBody(repo, number)); status != http.StatusOK {
				t.Fatalf("%d %s", status, body)
			}
		default:
			e.append(tc.source, "back/"+tc.name, tc.typ, repo, number, `{}`)
		}
		before := e.events()
		status, body := e.write(token, protocol.PathGiveBack, takeOverBody(repo, number))
		e.outcome(tc.name, status, body, 409, tc.code, before)
	}
}

// A give-back of the web app does what item resume does: the item goes on.
func TestAGiveBackFromTheWebAppGoesOn(t *testing.T) {
	t.Parallel()
	w := newWebEnvWith(t, Options{RepoUsers: map[string]string{repo: "owner"}})
	e := newReactOn(t, w.env, repairOff())
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	e.implementing()
	token := w.access("owner", "hand")
	if status, body := w.takeOver(token, repo, 7); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	e.takenOver()
	if status, body := w.write(token, protocol.PathGiveBack, takeOverBody(repo, 7)); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	e.react()
	if step := e.step(); step == flow.StepHandover {
		t.Errorf("the item stays in %s", step)
	}
}

func TestTheWritesAreForSignedInPeopleOnTheWebListenerOnly(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	e.item(repo, 10, "owner", "default", latestDefault, flow.StepHandover)
	writes := map[string]string{
		protocol.PathPause:    `{}`,
		protocol.PathPriority: `{"repo":"` + repo + `","number":10,"priority":"low"}`,
		protocol.PathUnpause:  `{}`,
		protocol.PathSlots:    `{"user":"owner","worker":"box","slots":1}`,
		protocol.PathGiveBack: takeOverBody(repo, 10),
		// The number is of no task: a signed-in operator is told so.
		protocol.PathDismissTask: takeOverBody(repo, 10),
		// The dispatcher of the test is no release: an admin is told so.
		protocol.PathUpdateWorkers: `{}`,
		protocol.PathCheckUpdate:   `{}`,
	}
	worker := e.env.worker("owner", "w", 1)
	read := e.readToken("owner", true)
	unlinked := e.issuer.Token("a-nobody", e.clock.Now(), map[string]any{"roles": []string{"boss", "hand"}})
	full := e.access("owner", "boss", "hand")
	before := e.events()
	for path, body := range writes {
		for _, token := range []string{worker, read} {
			status, out := e.write(token, path, body)
			e.outcome("a token of the worker listener "+path, status, out, 401, "", before)
		}
		status, out := e.write(unlinked, path, body)
		e.outcome("without a link "+path, status, out, 403, "", before)
		if !strings.Contains(out, codeNotLinked) {
			t.Errorf("%s: %s", path, out)
		}
		for _, token := range []string{worker, read, full} {
			status, out := e.post(path, token, body)
			if status != http.StatusNotFound {
				t.Errorf("%s on the worker listener: %d %s, want 404", path, status, out)
			}
		}
		for name, tc := range map[string]struct {
			body, contentType string
			status            int
			code              string
		}{
			"form":     {body, "text/plain", 415, protocol.RefusedInvalid},
			"over":     {body + strings.Repeat(" ", protocol.MaxWriteBytes), "application/json", 413, protocol.RefusedTooLarge},
			"no JSON":  {"x", "application/json", 400, protocol.RefusedInvalid},
			"two docs": {body + body, "application/json", 400, protocol.RefusedInvalid},
		} {
			status, out := e.send(path, tc.body, "Authorization", "Bearer "+full, "Content-Type", tc.contentType)
			e.outcome(name+" "+path, status, out, tc.status, tc.code, before)
		}
	}
}

// What the store could not take is refused as another shape before it, not as a
// failure of the dispatcher.
func TestMalformedValuesOfAWriteAreRefusedAsInvalid(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	token := e.access("owner", "boss", "hand")
	before := e.events()
	for name, tc := range map[string]struct{ path, body string }{
		"pause without slash":     {protocol.PathPause, `{"repo":"foo"}`},
		"pause with a space":      {protocol.PathPause, `{"repo":"a b/c"}`},
		"pause with NUL":          {protocol.PathPause, `{"repo":"a/b\u0000"}`},
		"pause with three parts":  {protocol.PathPause, `{"repo":"a/b/c"}`},
		"NUL in the reason":       {protocol.PathPause, `{"reason":"x\u0000y"}`},
		"unpause without slash":   {protocol.PathUnpause, `{"repo":"foo"}`},
		"unpause with NUL":        {protocol.PathUnpause, `{"repo":"a/b\u0000"}`},
		"NUL in the user":         {protocol.PathSlots, `{"user":"owner\u0000","worker":"box","slots":1}`},
		"NUL in the worker":       {protocol.PathSlots, `{"user":"owner","worker":"box\u0000","slots":1}`},
		"NUL in a removal":        {protocol.PathSlots, `{"user":"owner","worker":"box\u0000","slots":null}`},
		"give-back without slash": {protocol.PathGiveBack, `{"repo":"foo","number":7}`},
		"give-back with NUL":      {protocol.PathGiveBack, `{"repo":"a/b\u0000","number":7}`},
		"dismissal without slash": {protocol.PathDismissTask, `{"repo":"foo","number":7}`},
		"an update to a version":  {protocol.PathUpdateWorkers, `{"version":"1.1.0"}`},
		"an update with a target": {protocol.PathUpdateWorkers, `{"command":"x"}`},
		"a check of a version":    {protocol.PathCheckUpdate, `{"version":"1.1.0"}`},
		"dismissal with NUL":      {protocol.PathDismissTask, `{"repo":"a/b\u0000","number":7}`},
	} {
		status, body := e.write(token, tc.path, tc.body)
		e.outcome(name, status, body, http.StatusBadRequest, protocol.RefusedInvalid, before)
	}
	// A reason of more than one line stays allowed.
	if status, body := e.write(token, protocol.PathPause, `{"reason":"upgrade\nof the server"}`); status != http.StatusOK {
		t.Errorf("a reason of two lines: %d %s", status, body)
	}
}

func TestAPauseFromTheWebStopsNewItemsOnlyOrEverything(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	admin := e.access("owner", "boss")
	for _, step := range []struct{ body, changed, kind string }{
		{`{"kind":"new_items","reason":"drain"}`, `"changed":true`, store.PauseNewItems},
		{`{"kind":"all","reason":"update"}`, `"changed":true,"replaced":true`, ""},
		{`{"kind":"new_items"}`, `"changed":false`, ""},
	} {
		status, body := e.write(admin, protocol.PathPause, step.body)
		if status != http.StatusOK || !strings.Contains(body, step.changed) {
			t.Errorf("%s: %d %s", step.body, status, body)
		}
		if err := protocol.ValidatePauseResponse([]byte(body)); err != nil {
			t.Errorf("%s: %v in %s", step.body, err, body)
		}
		pauses, err := e.store.Pauses(e.ctx)
		if err != nil || len(pauses) != 1 || pauses[0].Kind != step.kind {
			t.Errorf("%s: %+v %v", step.body, pauses, err)
		}
	}
	if status, body := e.write(admin, protocol.PathPause, `{"kind":"some"}`); status != http.StatusBadRequest {
		t.Errorf("an unknown kind: %d %s", status, body)
	}
	// A request without a kind is one for everything.
	if status, body := e.write(admin, protocol.PathPause, `{"repo":"`+repo+`"}`); status != http.StatusOK || strings.Contains(body, `"replaced"`) {
		t.Errorf("without a kind: %d %s", status, body)
	}
	pauses, err := e.store.Pauses(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, all := pauses.Covering(repo); !all || len(pauses) != 2 {
		t.Errorf("without a kind: %+v", pauses)
	}
}
