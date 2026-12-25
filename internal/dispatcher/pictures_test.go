package dispatcher

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// The paths of the policy reach the merge through the log, and a pull request
// without pictures goes to a fix session with the reason.
func TestAPullRequestWithoutPicturesIsSentBackAndMergedOnceItHasThem(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Pictures = []string{"web/"}
	e := newReactEnv(t, ReactorOptions{
		Route: func(string, []string) (string, int, flow.Policy, error) { return "default", 0, policy, nil },
	})
	// The accepted text names web/, a protected path of this repository.
	review := e.toReview("web/")
	if err := e.host.SetPull(repo, 12, "Closes #7", "web/home.ts"); err != nil {
		t.Fatal(err)
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepFix || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	fix := e.take()
	if !strings.Contains(fix.Session.Prompt, "`web/home.ts`, which needs pictures, and links none") {
		t.Errorf("the fix session is told:\n%s", fix.Session.Prompt)
	}
	if err := e.host.SetPull(repo, 12, "https://github.com/"+repo+"/blob/partition/pictures/home.png", "web/home.ts"); err != nil {
		t.Fatal(err)
	}
	result, err := json.Marshal(map[string]any{"branch": "agent/7-delivery", "head_commit": headA})
	if err != nil {
		t.Fatal(err)
	}
	e.finish(fix, string(result))
	e.react()
	e.approve(e.take(), headA)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}
