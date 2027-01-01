package dispatcher

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func figuresPath(setting string, since, until time.Time, repo string) string {
	q := url.Values{"setting": {setting}, "since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}}
	if repo != "" {
		q.Set("repo", repo)
	}
	return protocol.PathSettingFigures + "?" + q.Encode()
}

// The web listener over the log of the report: owner and guest have items of
// their own, boss is the role of an admin.
func TestTheFiguresBySettingAreOfWhatThePersonSees(t *testing.T) {
	t.Parallel()
	e := newWebEnvWith(t, Options{RepoUsers: readOptions().RepoUsers})
	w := reportWorldOn(e.env)
	w.scenario()
	for _, user := range []string{"owner", "guest"} {
		w.must(w.store.LinkAccount(w.ctx, user, "a-"+user))
	}
	// The sessions of the scenario report no start tokens.
	cost, startTokens := 3.0, int64(1200)
	job := w.claim("owner", ownHandedOver, flow.RoleImplement)
	w.must(w.store.Complete(w.ctx, w.workers["owner"], job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "s",
		Usage:  &protocol.Usage{CostUSD: &cost, StartTokens: &startTokens},
		Result: []byte(`{"number":12,"head_commit":"abc"}`),
	}))

	read := func(token, path string) (protocol.ReadSettingFigures, string) {
		t.Helper()
		resp, body := e.request(http.MethodGet, path, "Bearer "+token)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
		}
		if err := protocol.ValidateReadSettingFigures([]byte(body)); err != nil {
			t.Fatalf("%v in %s", err, body)
		}
		var out protocol.ReadSettingFigures
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out, body
	}
	since, until := start, start.Add(time.Hour)
	path := figuresPath(protocol.SettingLeanSessions, since, until, "")
	command, err := report.Read(w.ctx, w.store, since, until, "")
	if err != nil {
		t.Fatal(err)
	}
	command.GroupBy(protocol.SettingLeanSessions)
	all, body := read(e.access("owner", "boss"), path)
	// The report of the command names its fields as the answer does, so the
	// groups are compared without the mapping of the handler.
	groups := func(data []byte) (out struct{ Items, Sessions []map[string]any }) {
		t.Helper()
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	encoded, err := json.Marshal(command.Groups)
	if err != nil {
		t.Fatal(err)
	}
	want, got := groups(encoded), groups([]byte(body))
	if len(want.Items) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("admin: %s, want the groups of the command %s", body, encoded)
	}
	if !slices.ContainsFunc(all.Sessions, func(s protocol.ReadSettingSessions) bool {
		return s.StartTokens != nil && *s.StartTokens == float64(startTokens)
	}) {
		t.Errorf("admin, no session with start tokens: %s", body)
	}
	for _, i := range all.Items {
		if !i.SaysLittle {
			t.Errorf("admin, a group of fewer than 10 merged items: %s", body)
		}
	}

	items := func(f protocol.ReadSettingFigures) (n, sessions int) {
		for _, i := range f.Items {
			n += i.Items
		}
		for _, s := range f.Sessions {
			sessions += s.Sessions
		}
		return n, sessions
	}
	allItems, allSessions := items(all)
	owner, body := read(e.access("owner"), path)
	n, sessions := items(owner)
	// Two of the items are those of the owner, as in the report.
	if n != 2 || n >= allItems || sessions == 0 || sessions >= allSessions {
		t.Errorf("owner: %d of %d items, %d of %d sessions: %s", n, allItems, sessions, allSessions, body)
	}
	other, body := read(e.access("guest"), figuresPath(protocol.SettingLeanSessions, since, until, repo))
	if len(other.Items)+len(other.Sessions) != 0 {
		t.Errorf("guest, a repository of another: %s", body)
	}
}

func TestTheFiguresBySettingRefuseWhatTheyCannotAnswer(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	token := e.access("owner")
	good := figuresPath("budget", start, start.Add(time.Hour), "")
	for name, c := range map[string]struct {
		path, authorization string
		status              int
	}{
		"ok":               {good, "Bearer " + token, http.StatusOK},
		"unknown setting":  {figuresPath("slots", start, start.Add(time.Hour), ""), "Bearer " + token, http.StatusBadRequest},
		"no setting":       {figuresPath("", start, start.Add(time.Hour), ""), "Bearer " + token, http.StatusBadRequest},
		"too long":         {figuresPath("budget", start, start.Add(91*24*time.Hour), ""), "Bearer " + token, http.StatusBadRequest},
		"ends before":      {figuresPath("budget", start, start, ""), "Bearer " + token, http.StatusBadRequest},
		"no token":         {good, "", http.StatusUnauthorized},
		"a wrong token":    {good, "Bearer nonsense", http.StatusUnauthorized},
		"not a linked one": {good, "Bearer " + e.issuer.Token("account-9", e.clock.Now(), nil), http.StatusForbidden},
	} {
		if resp, body := e.request(http.MethodGet, c.path, c.authorization); resp.StatusCode != c.status {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, body, c.status)
		}
	}
}
