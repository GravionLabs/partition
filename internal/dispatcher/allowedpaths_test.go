package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

const (
	textA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	textB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// allow gives item 7 the permission, or takes it back.
func (e *reactEnv) allow(allow bool) {
	e.t.Helper()
	if _, _, err := allowPaths(e.ctx, e.store, ref(7),
		protocol.AllowPathsRequest{Allow: allow, BodySHA256: "fake-7"}, "owner", e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
}

func TestThePermissionMergesProtectedPathsOutsideTheLine(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	// The permission is there before the work.
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), "internal/flow/"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.allow(true)
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, 12, "internal/flow/a.go", "internal/store/a.go", "go.mod", "docs/flow.md"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	// The review and the checks are asked for as without it.
	if len(e.host.Merges()) != 0 {
		t.Fatal("merged before the review")
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Fatalf("step %s, handovers %q", e.step(), e.handovers())
	}
	var shown strings.Builder
	if err := ShowItem(e.ctx, e.store, ref(7), &shown); err != nil {
		t.Fatal(err)
	}
	if want := "merged by the permission of owner, not named in `Touches:`:\n- internal/store/a.go\n- go.mod\n"; !strings.Contains(shown.String(), want) {
		t.Errorf("item show:\n%s\nwant %s", shown.String(), want)
	}
}

func TestThePermissionStillNeedsGreenChecks(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.allow(true)
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, 12, "go.mod"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	e.checks(events.ConclusionFailure)
	e.approve(review, headA)
	if len(e.host.Merges()) != 0 || e.step() == flow.StepMerged {
		t.Errorf("merged with red checks: step %s", e.step())
	}
}

// After a handover the approved head is merged without another session.
func TestThePermissionAfterAHandoverGoesOnWithTheMerge(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approveChanging(nil, "internal/store/a.go")
	if e.step() != flow.StepHandover {
		t.Fatalf("step %s", e.step())
	}
	e.allow(true)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Fatalf("step %s, handovers %q", e.step(), e.handovers())
	}
	e.none()
}

func TestSomePathsStayWithAPersonAlsoWithThePermission(t *testing.T) {
	for _, name := range []string{"docs/adr/0009-x.md", "internal/dispatcher/protected.go", "scripts/verify.sh", ".github/workflows/ci.yml"} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.approveChanging(nil, "go.mod", name)
			e.allow(true)
			e.react()
			if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
				t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
			}
			if got := e.handovers(); len(got) != 2 || !strings.Contains(got[1], events.Code(name)) {
				t.Errorf("handovers %q", got)
			}
		})
	}
}

func TestThePermissionTakenBackMergesNothing(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.allowThenApprove(func() { e.allow(false) })
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// A label, a comment or a worker's event is no permission.
func TestAnEventOfAnotherSourceIsNoPermission(t *testing.T) {
	for _, source := range []string{store.WorkerSource("owner", "box"), events.SourceGitHub} {
		e := newReactEnv(t, ReactorOptions{})
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.allowThenApprove(func() {
			e.allow(false)
			if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: source, Key: "forged", Type: flow.EventPathsAllowed,
				Item: new(ref(7)), Payload: json.RawMessage(`{"by":"owner","via":"web","body_sha256":"fake-7"}`)}); err != nil {
				t.Fatal(err)
			}
		})
		if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
			t.Errorf("%s: step %s, merges %+v", source, e.step(), e.host.Merges())
		}
	}
}

// allowThenApprove gives the accepted item 7 the permission, does what comes
// between, and brings a pull request that changes go.mod to its approval.
func (e *reactEnv) allowThenApprove(between func()) {
	e.t.Helper()
	e.react()
	e.allow(true)
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, 12, "go.mod"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	e.checks(events.ConclusionSuccess)
	between()
	e.approve(review, headA)
}

func TestAPermissionHoldsForItsTextOnly(t *testing.T) {
	event := func(source, typ, sha string) store.Event {
		return store.Event{Source: source, Type: typ, Payload: json.RawMessage(`{"by":"owner","body_sha256":"` + sha + `"}`)}
	}
	accept := func(sha string) store.Event { return event(events.SourceGitHub, events.ItemAccepted, sha) }
	allow := func(sha string) store.Event { return event(store.SourceDispatcher, flow.EventPathsAllowed, sha) }
	back := event(store.SourceDispatcher, flow.EventPathsDisallowed, "a")
	withdraw := event(events.SourceGitHub, events.ItemWithdrawn, "a")
	for name, c := range map[string]struct {
		events []store.Event
		holds  bool
	}{
		"given":                     {[]store.Event{accept("a"), allow("a")}, true},
		"none":                      {[]store.Event{accept("a")}, false},
		"taken back":                {[]store.Event{accept("a"), allow("a"), back}, false},
		"given anew":                {[]store.Event{accept("a"), allow("a"), back, allow("a")}, true},
		"another text":              {[]store.Event{accept("a"), allow("a"), withdraw, accept("b")}, false},
		"the first text again":      {[]store.Event{accept("a"), allow("a"), accept("b"), accept("a")}, false},
		"withdrawn":                 {[]store.Event{accept("a"), allow("a"), withdraw}, false},
		"accepted again, same text": {[]store.Event{accept("a"), allow("a"), withdraw, accept("a")}, true},
		"no hash":                   {[]store.Event{accept(""), allow("")}, false},
	} {
		p, err := permissionOf(c.events)
		if err != nil || (p.allowed != nil) != c.holds {
			t.Errorf("%s: %+v, %v", name, p.allowed, err)
		}
	}
}

func allowBody(number int, allow bool, sha string) string {
	body, _ := json.Marshal(protocol.AllowPathsRequest{Repo: repo, Number: number, Allow: allow, BodySHA256: sha})
	return string(body)
}

func (e *webEnv) allowed(token string, number string) protocol.AllowedPaths {
	e.t.Helper()
	res, body := e.request(http.MethodGet, protocol.PathAllowedPaths+"?repo="+repo+"&number="+number, "Bearer "+token)
	if res.StatusCode != http.StatusOK {
		e.t.Fatalf("%d %s", res.StatusCode, body)
	}
	if err := protocol.ValidateAllowedPaths([]byte(body)); err != nil {
		e.t.Fatalf("%v in %s", err, body)
	}
	var out protocol.AllowedPaths
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestOnlyAnAdminInTheWebAppAllowsPaths(t *testing.T) {
	e := settingsEnv(t)
	e.item(repo, 7, "owner", "default", 14, flow.StepImplement)
	e.append(events.SourceGitHub, "accept/7", events.ItemAccepted, repo, 7, `{"body_sha256":"`+textA+`"}`)
	signIn := func(client any, roles ...string) string {
		claims := map[string]any{"roles": roles}
		if client != nil {
			claims["azp"] = client
		}
		return e.issuer.Token("a-owner", e.clock.Now(), claims)
	}
	for name, token := range map[string]string{
		"no role":       signIn("app"),
		"operator":      signIn("app", "hand"),
		"prompt editor": signIn("app", "quill"),
		// What partition login keeps in a file, for the command line and MCP.
		"the client of the command line": signIn("cli", "boss", "hand"),
		"no client":                      signIn(nil, "boss", "hand"),
	} {
		before := e.events()
		status, body := e.write(token, protocol.PathAllowedPaths, allowBody(7, true, textA))
		e.outcome(name, status, body, http.StatusForbidden, protocol.RefusedNoRight, before)
		if e.allowed(token, "7").MayChange {
			t.Errorf("%s reads may_change", name)
		}
	}
	for name, token := range map[string]string{"worker": e.env.token("owner", "box", repo), "read token": e.readToken("owner", true)} {
		if status, body := e.write(token, protocol.PathAllowedPaths, allowBody(7, true, textA)); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}

	admin := signIn("app", "boss")
	if got := e.allowed(admin, "7"); !got.MayChange || got.Allowed || got.BodySHA256 != textA || !slices.Equal(got.Never, neverMergedPaths) {
		t.Fatalf("before: %+v", got)
	}
	before := e.events()
	status, body := e.write(admin, protocol.PathAllowedPaths, allowBody(7, true, textB))
	e.outcome("another text", status, body, http.StatusConflict, protocol.RefusedIssueChanged, before)
	for range 2 {
		// The second time changes nothing.
		if status, body := e.write(admin, protocol.PathAllowedPaths, allowBody(7, true, textA)); status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
	}
	if got := e.allowed(admin, "7"); !got.Allowed || got.By != "owner" || got.Since == nil {
		t.Errorf("allowed: %+v", got)
	}
	given := e.payloads(flow.EventPathsAllowed)
	if len(given) != 1 || given[0]["by"] != "owner" || given[0]["via"] != "web" || given[0]["body_sha256"] != textA || given[0]["at"] == nil {
		t.Errorf("events: %v", given)
	}
	if status, body := e.write(admin, protocol.PathAllowedPaths, allowBody(7, false, "")); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if got := e.allowed(admin, "7"); got.Allowed || len(e.payloads(flow.EventPathsDisallowed)) != 1 {
		t.Errorf("taken back: %+v", got)
	}
}

func TestThePermissionIsRefusedWhereItMeansNothing(t *testing.T) {
	e := settingsEnv(t)
	admin := e.issuer.Token("a-owner", e.clock.Now(), map[string]any{"roles": []string{"boss"}, "azp": "app"})
	e.item(repo, 8, "owner", "default", 14, flow.StepMerged)
	e.append(events.SourceGitHub, "accept/8", events.ItemAccepted, repo, 8, `{"body_sha256":"`+textA+`"}`)
	e.item(repo, 9, "owner", "default", 14, flow.StepHandover)
	e.append(events.SourceGitHub, "accept/9", events.ItemAccepted, repo, 9, `{"body_sha256":"`+textA+`"}`)
	e.append(events.SourceGitHub, "withdraw/9", events.ItemWithdrawn, repo, 9, `{}`)
	for name, c := range map[string]struct {
		number, status int
		code           string
	}{
		"merged":    {8, http.StatusConflict, protocol.RefusedNoPermission},
		"withdrawn": {9, http.StatusConflict, protocol.RefusedWithdrawn},
		"no item":   {99, http.StatusNotFound, "no_item"},
	} {
		before := e.events()
		status, body := e.write(admin, protocol.PathAllowedPaths, allowBody(c.number, true, textA))
		e.outcome(name, status, body, c.status, c.code, before)
	}
}

func TestTheListOfAnotherRepositoryTakesNoPermission(t *testing.T) {
	if takesPermission(store.Item{Ref: store.ItemRef{Repo: "GravionLabs/sandbox", Number: 1, Kind: store.KindIssue}, Step: flow.StepHandover}) {
		t.Error("another repository takes the permission")
	}
	if fromWebApp(webauth.Account{Client: "app"}, &WebOptions{ClientID: "app", CLIClientID: "app"}) {
		t.Error("one client for both is taken for the web app")
	}
}
