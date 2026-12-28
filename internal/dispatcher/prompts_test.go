package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// implementText and reviewText are prompts that hold what their role needs.
func implementText(word string) string { return word + " {repo} {item} {base} {branch}" }

func reviewText(word string) string { return word + " {repo} {item} {pull} {head}" }

func (e *webEnv) changePrompt(token, role string, revision int64, text *string) (int, string) {
	e.t.Helper()
	body, err := json.Marshal(protocol.PromptChange{Role: role, Revision: revision, Text: text})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.send(protocol.PathPrompts, string(body),
		"Authorization", "Bearer "+token, "Content-Type", "application/json")
}

// prompted changes a prompt, which must be taken.
func (e *webEnv) prompted(token, role string, revision int64, text *string) protocol.Prompt {
	e.t.Helper()
	status, out := e.changePrompt(token, role, revision, text)
	if status != http.StatusOK {
		e.t.Fatalf("%s: %d %s", role, status, out)
	}
	if err := protocol.ValidatePromptChangeResponse([]byte(out)); err != nil {
		e.t.Fatalf("%v in %s", err, out)
	}
	var response protocol.PromptChangeResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		e.t.Fatal(err)
	}
	return response.Prompt
}

// prompts reads the prompts, those of one role when it is named.
func (e *webEnv) prompts(token, role string) protocol.Prompts {
	e.t.Helper()
	path := protocol.PathPrompts
	if role != "" {
		path += "?role=" + role
	}
	resp, body := e.request(http.MethodGet, path, "Bearer "+token)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if err := protocol.ValidatePrompts([]byte(body)); err != nil {
		e.t.Fatalf("%v in %s", err, body)
	}
	var out protocol.Prompts
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestOnlyThePromptEditorRoleChangesAPrompt(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	text := implementText("Stored")
	for name, token := range map[string]string{
		"no role":            e.access("owner"),
		"admin":              e.access("owner", "boss"),
		"operator":           e.access("owner", "hand"),
		"admin and operator": e.access("owner", "boss", "hand"),
		// A program may keep such a token in a file a session can read.
		"another client": e.issuer.Token("a-owner", e.clock.Now(),
			map[string]any{"roles": []string{"quill"}, "azp": "cli"}),
	} {
		if status, body := e.changePrompt(token, "implement", 0, &text); status != http.StatusForbidden || body != `{"error":"no_right"}` {
			t.Errorf("%s: %d %s", name, status, body)
		}
		if got := e.prompts(token, ""); got.MayChange || got.RequiredRole != "quill" {
			t.Errorf("%s reads may_change %v, role %q", name, got.MayChange, got.RequiredRole)
		}
	}
	// Neither a token of a worker nor a read token signs in here.
	worker := e.env.token("owner", "box", repo)
	for name, token := range map[string]string{"worker": worker, "no token": "x"} {
		if status, body := e.changePrompt(token, "implement", 0, &text); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if n := e.settingEvents(); n != 0 {
		t.Fatalf("%d changes after refusals", n)
	}
	// The role alone is enough, with the token of the web app.
	editor := e.issuer.Token("a-owner", e.clock.Now(), map[string]any{"roles": []string{"quill"}, "azp": "app"})
	if got := e.prompts(editor, ""); !got.MayChange {
		t.Error("the editor may not change")
	}
	if p := e.prompted(editor, "implement", 0, &text); p.Source != protocol.PromptStored || p.By != "owner" {
		t.Errorf("stored: %+v", p)
	}
}

func TestAPromptHasVersionsAndAFormerOneComesBack(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	editor := e.access("owner", "quill")
	list := e.prompts(editor, "")
	i := slices.IndexFunc(list.Prompts, func(p protocol.Prompt) bool { return p.Role == "implement" })
	before := list.Prompts[i]
	if before.Source != protocol.PromptDefault || before.Revision != 0 || len(before.Texts) != 1 ||
		before.Texts[0].Text != flow.DefaultPrompts()["implement"] || !slices.Contains(before.Placeholders, "{branch}") {
		t.Fatalf("before: %+v", before)
	}

	one, two := implementText("One"), implementText("Two")
	first := e.prompted(editor, "implement", 0, &one)
	// The same text again is no version.
	if same := e.prompted(editor, "implement", first.Revision, &one); same.Revision != first.Revision || len(same.Versions) != 1 {
		t.Errorf("the same text: %+v", same)
	}
	second := e.prompted(editor, "implement", first.Revision, &two)
	status, body := e.changePrompt(editor, "implement", first.Revision, &one)
	if status != http.StatusConflict || !strings.Contains(body, protocol.RefusedChangedSince) || !strings.Contains(body, "Two") {
		t.Errorf("a change from an old state: %d %s", status, body)
	}
	removed := e.prompted(editor, "implement", second.Revision, nil)
	if removed.Source != protocol.PromptDefault || removed.Texts[0].Text != before.Texts[0].Text {
		t.Errorf("removed: %+v", removed)
	}
	back := e.prompted(editor, "implement", removed.Revision, &one)
	if back.Source != protocol.PromptStored || back.Texts[0].Text != one || back.Otherwise[0].Text != before.Texts[0].Text {
		t.Errorf("brought back: %+v", back)
	}
	versions := e.prompts(editor, "implement").Prompts[0].Versions
	var got []string
	for _, v := range versions {
		text := "removed"
		if v.Text != nil {
			text = strings.Fields(*v.Text)[0]
		}
		if v.By != "owner" || v.At.IsZero() || v.Version == 0 {
			t.Errorf("version %+v", v)
		}
		got = append(got, text)
	}
	if want := []string{"One", "removed", "Two", "One"}; !slices.Equal(got, want) {
		t.Errorf("versions %v, want %v", got, want)
	}
	// Removing what was never stored writes nothing.
	n := e.settingEvents()
	e.prompted(editor, "review", 0, nil)
	if e.settingEvents() != n {
		t.Error("a removal of nothing is an event")
	}
}

func TestAPromptThatCannotServeIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	editor := e.access("owner", "quill")
	empty, lacking := " ", "Work on {item}."
	for _, c := range []struct {
		role string
		text *string
		want string
	}{
		{"implement", &empty, "the prompt is empty"},
		{"implement", &lacking, "lacks {base}, {branch}, {repo}"},
		{"nothing", &lacking, "there is no prompt of this name"},
		// What a flow adds asks for what the flow reads.
		{"evidence", &lacking, "does not ask for evidence, criterion, met, test, path of the result"},
		{"repeat-review", &lacking, "lacks {base}, {commit}"},
	} {
		status, body := e.changePrompt(editor, c.role, 0, c.text)
		if status != http.StatusBadRequest || !strings.Contains(body, protocol.RefusedInvalidValue) || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want %q", c.role, status, body, c.want)
		}
	}
	if n := e.settingEvents(); n != 0 {
		t.Errorf("%d changes after refusals", n)
	}
}

// A stored prompt reaches the jobs made after it, also of an item accepted
// before with a copy of its prompts, and the job names its version.
func TestAStoredPromptReachesTheNextJob(t *testing.T) {
	t.Parallel()
	e := newWebEnv(t)
	// An item as accepted before prompts were read when a job is made.
	policy := flow.DefaultPolicy("owner", "main")
	policy.PromptsAtJob, policy.Prompts = false, flow.DefaultPrompts()
	loop := newReactOn(t, e.env, ReactorOptions{Route: fixedRoute("default", policy)})
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	editor := e.access("owner", "quill")
	if err := loop.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	loop.react()
	first := loop.take()
	if strings.HasPrefix(first.Session.Prompt, "Stored") {
		t.Fatalf("before the change: %s", first.Session.Prompt)
	}

	text := reviewText("Stored")
	stored := e.prompted(editor, "review", 0, &text)
	if err := loop.host.Push(loop.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	loop.finish(first, `{"number":12,"head_commit":"`+headA+`"}`)
	loop.react()
	review := loop.take()
	want := "Stored " + repo + " 7 12 " + headA
	if review.Session.Role != "review" || !strings.HasPrefix(review.Session.Prompt, want) {
		t.Errorf("the review got %s: %.80s", review.Session.Role, review.Session.Prompt)
	}
	// The flow still appends its parts.
	if len(review.Session.Prompt) <= len(want) {
		t.Error("nothing was appended to the stored prompt")
	}
	version := strconv.FormatInt(stored.Revision, 10)
	if n := e.count(`SELECT count(*) FROM river_job WHERE id = $1 AND args->>'prompt_version' = $2`, review.JobID, version); n != 1 {
		t.Error("the job does not record the version")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'job.leased' AND payload->>'prompt_version' = $1`, version); n != 1 {
		t.Error("the lease event does not record the version")
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE id = $1 AND args ? 'prompt_version'`, first.JobID); n != 0 {
		t.Error("the job with the default records a version")
	}
	// The item keeps the policy it was accepted with.
	if n := e.count(`SELECT count(*) FROM items WHERE policy->'prompts'->>'review' LIKE 'Stored%' OR policy ? 'prompt_versions'`); n != 0 {
		t.Error("the stored prompt is written into the item")
	}
}

// What the flow adds is stored like the prompt of a role and reaches the next
// job of an item accepted before, which names its version.
func TestAStoredPartReachesTheNextJob(t *testing.T) {
	t.Parallel()
	e := newWebEnv(t)
	loop := newReactOn(t, e.env, ReactorOptions{Route: fixedRoute("default", flow.DefaultPolicy("owner", "main"))})
	if err := e.store.LinkAccount(e.ctx, "owner", "a-owner"); err != nil {
		t.Fatal(err)
	}
	editor := e.access("owner", "quill")
	if err := loop.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	loop.react()
	first := loop.take()
	text := "Stored: give `kind`."
	stored := e.prompted(editor, "kind", 0, &text)
	if stored.Part == nil || !slices.Equal(stored.Part.Roles, []string{"review"}) || !slices.Equal(stored.Fields, []string{"kind"}) {
		t.Errorf("the part %+v", stored)
	}
	if err := loop.host.Push(loop.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	loop.finish(first, `{"number":12,"head_commit":"`+headA+`"}`)
	loop.react()
	review := loop.take()
	if !strings.Contains(review.Session.Prompt, "\nStored: give `kind`.\n") || strings.Contains(review.Session.Prompt, "## Kind of a finding") {
		t.Errorf("the review got:\n%s", review.Session.Prompt)
	}
	version := strconv.FormatInt(stored.Revision, 10)
	if n := e.count(`SELECT count(*) FROM river_job WHERE id = $1 AND args->'part_versions'->>'kind' = $2 AND NOT args ? 'prompt_version'`,
		review.JobID, version); n != 1 {
		t.Error("the job does not record the version")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'job.leased' AND payload->'part_versions'->>'kind' = $1`, version); n != 1 {
		t.Error("the lease event does not record the version")
	}
}

func TestAPromptSaysWhetherTheBuiltInTextChangedSinceItWasStored(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	editor := e.access("owner", "quill")
	text := implementText("Stored")
	now := e.prompted(editor, "implement", 0, &text)
	if now.DefaultChanged == nil || *now.DefaultChanged || now.Default != flow.DefaultPrompts()["implement"] {
		t.Errorf("stored over the text of now: changed %v", now.DefaultChanged)
	}
	// Stored by a version with another built-in text.
	newer := implementText("Newer")
	if err := e.store.SetPrompt(e.ctx, "implement", &newer, "another", "owner", nil); err != nil {
		t.Fatal(err)
	}
	list := e.prompts(editor, "")
	i := slices.IndexFunc(list.Prompts, func(p protocol.Prompt) bool { return p.Role == "implement" })
	if p := list.Prompts[i]; p.DefaultChanged == nil || !*p.DefaultChanged || p.Default != "" {
		t.Errorf("stored over another text: %+v", p)
	}
	// A version from before did not record what it stored over.
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, store.PromptSetting("implement"), []byte(`"Old {repo}"`), "owner", nil); err != nil {
		t.Fatal(err)
	}
	old := e.prompts(editor, "implement").Prompts[0]
	if old.DefaultChanged != nil || old.Texts[0].Text != "Old {repo}" {
		t.Errorf("stored before: %+v", old)
	}
	if removed := e.prompted(editor, "implement", old.Revision, nil); removed.DefaultChanged != nil {
		t.Errorf("removed: %+v", removed)
	}
}

// The text for a conflict is not used while fix has a text of its own and none
// is stored for the conflict.
func TestTheTextOfAConflictSaysWhenThatOfFixIsUsed(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	editor := e.access("owner", "quill")
	yields := func() bool { return e.prompts(editor, "conflict").Prompts[0].Part.Yields }
	if yields() {
		t.Error("without a stored text")
	}
	fix := "Fix {repo} {item} {base} {branch} {pull} {findings}"
	stored := e.prompted(editor, "fix", 0, &fix)
	if !yields() {
		t.Error("with a stored text of fix the conflict still has its own")
	}
	e.prompted(editor, "conflict", 0, &fix)
	if yields() {
		t.Error("the stored text of the conflict is not used")
	}
	e.prompted(editor, "conflict", e.prompts(editor, "conflict").Prompts[0].Revision, nil)
	e.prompted(editor, "fix", stored.Revision, nil)
	if yields() {
		t.Error("after the text of fix was removed")
	}
}
