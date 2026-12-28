// What a person may change of the prompts in the web app, and the check of it.
// The prompts are those of the roles and the parts a flow adds to them
// (promptpart.go).

package flow

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// MaxPromptBytes is the largest text of a prompt a person stores.
const MaxPromptBytes = 32 << 10

var placeholderPattern = regexp.MustCompile(`\{[a-z]+\}`)

// appendedPlaceholders are those a flow appends the text of to a prompt that
// leaves them out, so no prompt needs them.
var appendedPlaceholders = map[string][]string{
	KindProjectReview:      {"{input}", "{findings}"},
	RoleProjectReviewCheck: {"{input}", "{findings}"},
	RoleCheckReport:        {"{findings}"},
	KindBreakdown:          {"{input}", "{findings}"},
	RoleBreakdownCheck:     {"{input}", "{findings}"},
}

// PromptRoles are the roles of the flows of r that have a prompt, sorted.
func PromptRoles(r *Registry) []string {
	var out []string
	for _, f := range r.All() {
		out = append(out, f.Roles()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// PromptNames are the names a person changes a prompt by: the roles of the flows
// of r and the parts beside them.
func PromptNames(r *Registry) []string {
	out := PromptRoles(r)
	for _, part := range promptParts {
		out = append(out, part.Name)
	}
	return out
}

// Placeholders are those a prompt of the role or part needs: the ones its default
// holds, without those the flow appends by itself.
func Placeholders(role string) []string {
	data, err := fs.ReadFile(prompts, "prompts/"+role+".md")
	if err != nil {
		return nil
	}
	found := placeholderPattern.FindAllString(string(data), -1)
	slices.Sort(found)
	found = slices.Compact(found)
	return slices.DeleteFunc(found, func(p string) bool { return slices.Contains(appendedPlaceholders[role], p) })
}

// CheckPrompt says why a text cannot be the prompt of a role or part.
func CheckPrompt(role, text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return errors.New("the prompt is empty")
	case len(text) > MaxPromptBytes:
		return fmt.Errorf("the prompt has more than %d bytes", MaxPromptBytes)
	case strings.ContainsRune(text, 0):
		return errors.New("the prompt has a NUL character")
	}
	var missing []string
	for _, p := range Placeholders(role) {
		if !strings.Contains(text, p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the prompt of %s lacks %s", role, strings.Join(missing, ", "))
	}
	part, _ := partOf(role)
	for _, field := range part.Fields {
		if !strings.Contains(text, `"`+field+`"`) && !strings.Contains(text, "`"+field+"`") {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the prompt of %s does not ask for %s of the result, which the flow reads; name each in quotes or backticks",
			role, strings.Join(missing, ", "))
	}
	return nil
}
