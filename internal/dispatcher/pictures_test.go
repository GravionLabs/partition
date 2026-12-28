package dispatcher

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// picturesEnv is an item of a policy that needs pictures of web/, on a worker
// with the tags, up to its first review.
func picturesEnv(t *testing.T) *reactEnv {
	t.Helper()
	policy := flow.DefaultPolicy("owner", "main")
	policy.Pictures = []string{"web/"}
	return newReactEnv(t, ReactorOptions{
		Route: func(string, []string) (string, int, flow.Policy, error) { return "default", 0, policy, nil },
	}, flow.BrowserTag)
}

const pictureLink = "https://github.com/" + repo + "/blob/partition/pictures/7/home.png?raw=true"

// approveNaming ends a review that approves the head and names the pictures.
func (e *reactEnv) approveNaming(pictures ...string) {
	e.t.Helper()
	named, err := json.Marshal(pictures)
	if err != nil {
		e.t.Fatal(err)
	}
	review := e.take()
	if !strings.Contains(review.Session.Prompt, "## Look at the pictures") {
		e.t.Errorf("the review is told:\n%s", review.Session.Prompt)
	}
	e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],"evidence":[{"criterion":"1","met":true,"test":"TestA","pictures":`+
		string(named)+`}]}`)
	e.react()
}

// reviewOfPictures takes an item to the step where its review waits, on the
// pull request with the description.
func (e *reactEnv) reviewOfPictures(body string) {
	e.t.Helper()
	// The accepted text names web/, a protected path of this repository.
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), "web/"); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if !strings.Contains(implement.Session.Prompt, "## Pictures of the change") {
		e.t.Errorf("the implement session is told:\n%s", implement.Session.Prompt)
	}
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.SetPull(repo, 12, body, "web/home.ts"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	e.checks(events.ConclusionSuccess)
}

// The paths of the policy reach the merge through the log, and a pull request
// without pictures goes to a fix session with the reason.
func TestAPullRequestWithoutPicturesIsSentBackAndMergedOnceItHasThem(t *testing.T) {
	t.Parallel()
	e := picturesEnv(t)
	e.reviewOfPictures("Closes #7")
	e.approveNaming()
	if e.step() != flow.StepFix || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	fix := e.take()
	if !strings.Contains(fix.Session.Prompt, "`web/home.ts`, which needs pictures, and links none") {
		t.Errorf("the fix session is told:\n%s", fix.Session.Prompt)
	}
	if err := e.host.SetPull(repo, 12, pictureLink, "web/home.ts"); err != nil {
		t.Fatal(err)
	}
	e.finish(fix, `{"branch":"agent/7-delivery","head_commit":"`+headA+`"}`)
	e.react()
	e.approveNaming(pictureLink)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// An approval that does not name the picture is not counted: the review runs
// again, and the second such approval hands the item over.
func TestAnApprovalThatNamesNoPictureIsNotCounted(t *testing.T) {
	t.Parallel()
	e := picturesEnv(t)
	e.reviewOfPictures(pictureLink)
	e.approveNaming()
	if e.step() != flow.StepReview || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	e.approveNaming("7/other.png")
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// A pull request that carries the branch of the pictures is left to a person.
func TestAPullRequestThatCarriesThePicturesIsHandedOver(t *testing.T) {
	t.Parallel()
	e := picturesEnv(t)
	e.reviewOfPictures(pictureLink)
	if err := e.host.CarryPictures(repo, 12, "it carries the branch of the pictures"); err != nil {
		t.Fatal(err)
	}
	e.approveNaming(pictureLink)
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// The job of such an item waits for a worker with a browser.
func TestAWorkerWithoutABrowserGetsNoJobOfAPictureItem(t *testing.T) {
	t.Parallel()
	policy := flow.DefaultPolicy("owner", "main")
	policy.Pictures = []string{"web/"}
	e := newReactEnv(t, ReactorOptions{
		Route: func(string, []string) (string, int, flow.Policy, error) { return "default", 0, policy, nil },
	})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
}
