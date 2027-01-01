// The texts a flow adds to the prompt of a role, and those of a special case:
// prompts with a name of their own beside the roles. A person changes them in
// the web app like the prompt of a role (promptedit.go).

package flow

import (
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The prompts beside those of the roles.
const (
	partBreakdownAgain      = "breakdown-again"
	partCheck               = "check"
	partConflict            = "conflict"
	partEvidence            = "evidence"
	partEvidenceAgain       = "evidence-again"
	partKind                = "kind"
	partRepeatReview        = "repeat-review"
	partReportAgain         = "report-again"
	partReviewAfterConflict = "review-after-conflict"
	partReviewConflict      = "review-conflict"
	partWait                = "wait"
	partSolve               = "solve"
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
	{Name: partConflict, Roles: []string{RoleFix}, Replaces: RoleFix, When: "a session that only solves a conflict"},
	{Name: partReviewConflict, Roles: []string{RoleReview}, When: "every session"},
	{Name: partReviewAfterConflict, Roles: []string{RoleReview}, When: "the review of an approved pull request after its conflict was solved"},
	{Name: partEvidence, Roles: []string{RoleReview}, When: "every session",
		Fields: []string{"evidence", "criterion", "met", "test", "path"}},
	{Name: partEvidenceAgain, Roles: []string{RoleReview}, When: "the review after an approval whose evidence did not count"},
	{Name: partKind, Roles: []string{RoleReview}, When: "every session", Fields: []string{"kind"}},
	{Name: partRepeatReview, Roles: []string{RoleReview}, When: "the review after a fix, with a policy that narrows it"},
	{Name: partWait, Roles: []string{RoleReview, RoleFix}, When: "every review and every fix of findings or checks", Fields: []string{"until", "wait", "cause"}},
	{Name: partSolve, Roles: []string{RoleRepair}, Replaces: RoleRepair, When: "the session a person asked for with Try to solve"},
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

// sharedText is the mark of a text several default prompts share: in a file of
// prompts/, "{shared:<name>}" stands for prompts/shared/<name>.md. So a sentence
// has one wording, and a prompt is still whole where a person reads or stores it.
var sharedText = regexp.MustCompile(`\{shared:([a-z-]+)\}`)

// builtIn reads the default prompt of a name with the texts it shares put in. A
// shared text holds no mark itself; one that is not there stays a mark.
func builtIn(files fs.FS, name string) (string, error) {
	data, err := fs.ReadFile(files, "prompts/"+name+".md")
	if err != nil {
		return "", err
	}
	return sharedText.ReplaceAllStringFunc(string(data), func(mark string) string {
		shared, err := fs.ReadFile(files, "prompts/shared/"+sharedText.FindStringSubmatch(mark)[1]+".md")
		if err != nil {
			return mark
		}
		return strings.TrimSpace(string(shared))
	}), nil
}

// BuiltInPrompt is the text of a prompt that comes with the running version, of
// a role or a part; "" for a name without one.
func BuiltInPrompt(name string) string {
	text, err := builtIn(promptFiles, name)
	if err != nil {
		return ""
	}
	return text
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
