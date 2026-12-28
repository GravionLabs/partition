package flow_test

import (
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// acceptedWith is a run whose item was accepted with the payload.
func acceptedWith(t *testing.T, f flow.Flow, policy flow.Policy, payload string) (*run, flow.Decision) {
	t.Helper()
	r := &run{t: t, flow: f, policy: policy, item: flow.Item{Repo: "o/r", Number: 7, Step: flow.StepNew}}
	return r, r.event(flow.EventItemAccepted, payload)
}

// onTier fails unless the decision starts a session of the role on the tier.
func onTier(t *testing.T, d flow.Decision, role, tier string) {
	t.Helper()
	if j := job(t, d, role); j.Tier != tier {
		t.Errorf("%s runs on %q, want %q", role, j.Tier, tier)
	}
}

func TestTheTierOfTheIssueIsThatOfItsFirstSession(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	for payload, want := range map[string]string{
		`{"tier":"fast"}`: "fast", `{"tier":"standard"}`: "standard", `{"tier":"strong"}`: "strong",
		// An item accepted before the event carried a tier, and a value no source writes.
		`{}`: "standard", `{"tier":"huge"}`: "standard",
	} {
		for _, f := range []flow.Flow{flow.Default{}, flow.DefaultV18{}, flow.DefaultV17{}, flow.DraftV2{}} {
			_, d := acceptedWith(t, f, policy, payload)
			onTier(t, d, flow.RoleImplement, want)
		}
	}
}

func TestTheTierOfTheIssueHoldsUntilTheStrongOneTakesOver(t *testing.T) {
	r, d := acceptedWith(t, flow.Default{}, flow.DefaultPolicy("owner", "main"), `{"tier":"fast"}`)
	onTier(t, d, flow.RoleImplement, "fast")
	r.implemented()
	onTier(t, r.reviewedAt(commitA), flow.RoleReview, "strong")
	heads := []string{commitB, commitA, commitB}
	reviewed := commitA
	// The sessions 2 and 3 are the fixes before strong_from, 4 is the first on it.
	for i, want := range []string{"fast", "fast", "strong"} {
		onTier(t, r.result(changesAt(reviewed)), flow.RoleFix, want)
		r.result(`{"head_commit":"` + heads[i] + `"}`)
		reviewed = heads[i]
		onTier(t, r.reviewedAt(reviewed), flow.RoleReview, "strong")
	}
}

func TestARepairOfAnIssueOnFastRunsOnStrong(t *testing.T) {
	r, _ := acceptedWith(t, flow.Default{}, flow.DefaultPolicy("owner", "main"), `{"tier":"fast"}`)
	failed := `{"outcome":"failed","summary":"no result"}`
	onTier(t, r.event(flow.EventJobResult, failed), flow.RoleImplement, "fast")
	onTier(t, r.event(flow.EventJobResult, failed), flow.RoleRepair, "strong")
}

func TestATierOfTheRoleWinsOverThatOfTheIssue(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Roles = map[string]flow.RoleOverride{flow.RoleImplement: {Tier: "standard"}}
	r, d := acceptedWith(t, flow.Default{}, policy, `{"tier":"fast"}`)
	onTier(t, d, flow.RoleImplement, "standard")
	r.implemented()
	r.reviewedAt(commitA)
	// The role fix has none.
	onTier(t, r.result(changesAt(commitA)), flow.RoleFix, "fast")
}

func TestOnlyANewAcceptanceBringsAnotherTier(t *testing.T) {
	r, _ := acceptedWith(t, flow.Default{}, flow.DefaultPolicy("owner", "main"), `{"tier":"fast"}`)
	// The session is lost: the next one is on the tier of the accepted text.
	onTier(t, r.event(flow.EventJobLeaseLost, `{}`), flow.RoleImplement, "fast")
	r.event(flow.EventItemWithdrawn, `{}`)
	r.event(flow.EventJobDropped, `{}`)
	onTier(t, r.event(flow.EventItemAccepted, `{"tier":"strong"}`), flow.RoleImplement, "strong")

	r, _ = acceptedWith(t, flow.Default{}, flow.DefaultPolicy("owner", "main"), `{"tier":"strong"}`)
	r.item.Step = flow.StepClosed
	onTier(t, r.event(flow.EventItemAccepted, `{}`), flow.RoleImplement, "standard")
}

func TestAReportDoesNotFollowTheTierOfTheIssue(t *testing.T) {
	r, d := acceptedWith(t, flow.ReportV2{}, flow.DefaultPolicy("owner", "main"), `{"tier":"fast"}`)
	onTier(t, d, flow.RoleResearch, "standard")
	onTier(t, r.result(`{"report":{"summary":"s","findings":[]}}`), flow.RoleCheckReport, "strong")
}

// A role may have a tier and a harness of its own; from strong_from on a session
// that writes code is on the strong tier all the same.
func TestARoleReplacesTheTierAndHarnessOfItsSessions(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.StrongFrom = 2
	policy.Roles = map[string]flow.RoleOverride{
		flow.RoleImplement: {Tier: "fast"}, flow.RoleReview: {Tier: "careful", Harness: "opencode"}, flow.RoleFix: {Tier: "fast"},
	}
	r, d := newRunOf(t, flow.Default{}, policy)
	onTier(t, d, flow.RoleImplement, "fast")
	r.implemented()
	d = r.reviewed()
	onTier(t, d, flow.RoleReview, "careful")
	if got := d.Jobs[0].Harness; got != "opencode" {
		t.Errorf("the review runs on %s", got)
	}
	d = r.result(changesAt(commitA))
	onTier(t, d, flow.RoleFix, "strong")
	if got := d.Jobs[0].Harness; got != flow.DefaultHarness {
		t.Errorf("the fix runs on %s", got)
	}
}
