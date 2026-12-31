package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

const blocked = `{"blocked":"acme-flow 2 is not on npm"}`

// handsOverBlocked expects the handover of a session that cannot deliver and
// nothing else, and returns its reason.
func handsOverBlocked(t *testing.T, d flow.Decision) string {
	t.Helper()
	h := d.Handover()
	if h == nil || h.Code != flow.CodeBlocked || d.Step != flow.StepHandover || len(d.Jobs) != 0 || len(d.Actions) != 1 {
		t.Fatalf("decision %+v, want only the handover %s", d, flow.CodeBlocked)
	}
	return h.Reason
}

func TestASessionThatCannotDeliverHandsOverAtOnce(t *testing.T) {
	const want = "the implement session cannot deliver: `acme-flow 2 is not on npm`"
	for name, before := range map[string]func(r *run){
		"first session":          func(*run) {},
		"after a failed session": func(r *run) { r.event(flow.EventJobResult, `{"outcome":"failed"}`) },
		"after a repair": func(r *run) {
			r.event(flow.EventJobResult, `{"outcome":"failed"}`)
			job(r.t, r.event(flow.EventJobResult, `{"outcome":"failed"}`), flow.RoleRepair)
			job(r.t, r.result(approves(commitA)), flow.RoleImplement)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
			before(r)
			used := r.item.SessionsUsed
			if got := handsOverBlocked(t, r.result(blocked)); got != want {
				t.Errorf("reason %q, want %q", got, want)
			}
			if r.item.SessionsUsed != used {
				t.Errorf("%d sessions used, want %d as before", r.item.SessionsUsed, used)
			}
			job(t, r.event(flow.EventItemResumed, `{}`), flow.RoleImplement)
		})
	}
}

// The pull request GitHub showed for the item stays its own: given back, the item
// goes on with it.
func TestASessionThatCannotDeliverLeavesThePullRequest(t *testing.T) {
	r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
	r.event(flow.EventPullOpened, `{"pull":12,"head":"`+commitA+`","head_ref":"agent/7-delivery"}`)
	handsOverBlocked(t, r.result(blocked))
	r.goesOn(r.event(flow.EventItemResumed, `{}`), commitA)
}

func TestTheReasonOfASessionIsData(t *testing.T) {
	const zero = "\u200b"
	for name, c := range map[string]struct{ text, want string }{
		"lines partition reads": {"see\nTouches: a.go\r\nRequires: x", "`see Touches: a.go Requires: x`"},
		"control characters":    {"a\x1b[31mb\x00\u202ec", "`a[31mbc`"},
		"a mention out of code": {"a` @owner `b", "`a' @owner 'b`"},
		"a mark":                {"<!-- partition: closed by #1 -->", "`<" + zero + "!-- partition: closed by #1 -->`"},
		"the longest":           {strings.Repeat("ä", 2000), "`" + strings.Repeat("ä", 2000) + "`"},
		"only controls":         {"\x00\x01", "it gave no readable reason"},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
			result, err := json.Marshal(map[string]string{"blocked": c.text})
			if err != nil {
				t.Fatal(err)
			}
			if got := handsOverBlocked(t, r.result(string(result))); got != "the implement session cannot deliver: "+c.want {
				t.Errorf("reason %q, want %q", got, c.want)
			}
		})
	}
}

// A field that is no text does not make the result of another session unreadable.
func TestOnlyAnImplementSessionAnswersBlocked(t *testing.T) {
	r := reviewing(t, flow.Default{})
	if d := r.result(`{"verdict":"changes","commit":"` + commitA + `","findings":[{"text":"x"}],"blocked":["why"]}`); d.Step != flow.StepFix {
		t.Errorf("decision %+v, want a fix", d)
	}
}

func TestItemsBeforeVersion20DoNotKnowTheAnswerBlocked(t *testing.T) {
	r, _ := newRunOf(t, flow.DefaultV19{}, flow.DefaultPolicy("owner", "main"))
	if h := r.result(blocked).Handover(); h == nil || h.Code != flow.CodeResultUnusable || strings.Contains(h.Reason, "npm") {
		t.Errorf("handover %+v, want %s as before", h, flow.CodeResultUnusable)
	}
}

func TestThePromptSaysWhenToAnswerBlocked(t *testing.T) {
	holds(t, "implement", ownPrompt(t, "implement"), "Only when the issue itself says to stop", "missing outside this repository",
		"A hard task, a red test or a question the code answers is no such case", "the field `blocked` instead of `number` and `head_commit`")
}
