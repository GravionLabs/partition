// The texts a flow adds to the prompt of a role, and those of a special case:
// prompts with a name of their own beside the roles. A person changes them in
// the web app like the prompt of a role (promptedit.go).

package flow

import (
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

// The prompts beside those of the roles.
const (
	partBreakdownAgain            = "breakdown-again"
	partCheck                     = "check"
	partConflict                  = "conflict"
	partEvidence                  = "evidence"
	partEvidenceAgain             = "evidence-again"
	partKind                      = "kind"
	partPictures                  = "pictures"
	partPicturesAgain             = "pictures-again"
	partPicturesReview            = "pictures-review"
	partRepeatReview              = "repeat-review"
	partReportAgain               = "report-again"
	partReproduction              = "reproduction"
	partReproductionAfterConflict = "reproduction-after-conflict"
	partReproductionAgain         = "reproduction-again"
	partReproductionMissing       = "reproduction-missing"
	partReproductionReview        = "reproduction-review"
	partReviewAfterConflict       = "review-after-conflict"
	partReviewConflict            = "review-conflict"
)

// PromptPart is a prompt that is of no role: a text a flow adds to the
// prompt of a role, or uses in place of it.
type PromptPart struct {
	Name string
	// Roles are those whose sessions get the text.
	Roles []string
	// When says which of their sessions, for a person.
	When string
	// Replaces is the role whose prompt the text stands in for; empty for one
	// that is added.
	Replaces string
	// Fields are those of the result the flow reads and only this text asks
	// for, so it has to name them.
	Fields []string
}

// promptParts are in the order in which the sessions of an item meet them, first
// those of the flow default, then those of the flows with a check of a report or
// of proposals.
var promptParts = []PromptPart{
	{Name: partCheck, Roles: []string{RoleImplement}, When: "every session, before the push"},
	{Name: partReproduction, Roles: []string{RoleImplement}, When: "a policy that asks for the reproduction of a bug",
		Fields: []string{"reproduction", "test", "command", "failure", "no_test"}},
	{Name: partReproductionAgain, Roles: []string{RoleImplement}, When: "the session after one that named no reproduction"},
	{Name: partPictures, Roles: []string{RoleImplement, RoleFix}, When: "a policy that asks for pictures"},
	{Name: partConflict, Roles: []string{RoleFix}, Replaces: RoleFix, When: "a session that only solves a conflict"},
	{Name: partReviewConflict, Roles: []string{RoleReview}, When: "every session"},
	{Name: partReviewAfterConflict, Roles: []string{RoleReview}, When: "the review of an approved pull request after its conflict was solved"},
	{Name: partEvidence, Roles: []string{RoleReview}, When: "every session",
		Fields: []string{"evidence", "criterion", "met", "test", "path"}},
	{Name: partEvidenceAgain, Roles: []string{RoleReview}, When: "the review after an approval whose evidence did not count"},
	{Name: partKind, Roles: []string{RoleReview}, When: "every session", Fields: []string{"kind"}},
	{Name: partReproductionReview, Roles: []string{RoleReview}, When: "a policy that asks for the reproduction of a bug"},
	{Name: partReproductionAfterConflict, Roles: []string{RoleReview}, When: "the review after a solved conflict, with a policy that asks for the reproduction of a bug"},
	{Name: partReproductionMissing, Roles: []string{RoleReview}, When: "a review that was told no reproduction, with a policy that asks for one"},
	{Name: partRepeatReview, Roles: []string{RoleReview}, When: "the review after a fix, with a policy that narrows it"},
	{Name: partPicturesReview, Roles: []string{RoleReview}, When: "a policy that asks for pictures", Fields: []string{"pictures", "evidence"}},
	{Name: partPicturesAgain, Roles: []string{RoleReview}, When: "the review after an approval that did not name every picture"},
	{Name: partReportAgain, Roles: []string{RoleResearch, RoleReviewApp, KindProjectReview}, When: "the session after a check that did not confirm a finding"},
	{Name: partBreakdownAgain, Roles: []string{KindBreakdown}, When: "the session after a check that found faults in the proposals"},
}

// PromptParts are the prompts beside those of the roles.
func PromptParts() []PromptPart { return slices.Clone(promptParts) }

func partOf(name string) (PromptPart, bool) {
	i := slices.IndexFunc(promptParts, func(p PromptPart) bool { return p.Name == name })
	if i < 0 {
		return PromptPart{}, false
	}
	return promptParts[i], true
}

// BuiltInPrompt is the text of a prompt that comes with the running version, of
// a role or a part; "" for a name without one.
func BuiltInPrompt(name string) string {
	data, err := fs.ReadFile(promptFiles, "prompts/"+name+".md")
	if err != nil {
		return ""
	}
	return string(data)
}

// part is the text of a prompt part: the stored one, else the built-in one. An
// item with a copy of its prompts has none of a part, so it gets that too.
func (p Policy) part(name string) string {
	if text := p.Prompts[name]; text != "" {
		return text
	}
	return BuiltInPrompt(name)
}

// part fills a prompt part for a job of the item. more are placeholders of this
// part with their values.
func (d *decider) part(job *Job, name string, more ...string) string {
	pull := ""
	if d.st.Pull > 0 {
		pull = strconv.Itoa(d.st.Pull)
	}
	return d.policy.fill(job, name, append(more, d.placeholders(pull)...)...)
}

// fill replaces the placeholders of a prompt part by their values and records
// the version of a stored one with the job.
func (p Policy) fill(job *Job, name string, values ...string) string {
	if v := p.PromptVersions[name]; v != 0 {
		if job.PartVersions == nil {
			job.PartVersions = map[string]int64{}
		}
		job.PartVersions[name] = v
	}
	return strings.NewReplacer(values...).Replace(strings.TrimSpace(p.part(name)))
}

// taskBranch is the branch of the sessions of a task.
func taskBranch(item Item) string { return "agent/task-" + strconv.Itoa(item.Number) }

// taskPlaceholders are those every prompt of a task with a check may hold, with
// their values.
func taskPlaceholders(item Item, policy Policy) []string {
	return []string{
		"{repo}", item.Repo, "{item}", "task-" + strconv.Itoa(item.Number), "{base}", policy.Base, "{ref}", taskBranch(item),
	}
}
