package flow

import "strings"

// pushHeading starts the section of a prompt that ends its work: the push, the
// pull request and the result. What the flow adds to a prompt that has it stands
// before it, in the order a session works in; else it stands at the end.
const pushHeading = "\n## Push"

// withAdded fills the prompt of a role and adds what this version and the
// policy of the item ask of a session that writes code. The place is found in
// the text of the prompt, before a finding fills it.
func (d *decider) withAdded(role, text string, replace *strings.Replacer) string {
	added := ""
	if d.version >= 9 && role == RoleImplement {
		added += checkScope()
	}
	if d.reproduces() && role == RoleImplement {
		added += d.implementReproduction()
	}
	if d.needsPictures() && (role == RoleImplement || role == RoleFix) {
		added += "\n" + replace.Replace(strings.TrimSpace(picturesPrompt)) + "\n"
	}
	work, push := text, ""
	if at := strings.LastIndex(text, pushHeading); at >= 0 && added != "" {
		work, push = text[:at], text[at:]
	}
	return replace.Replace(work) + added + replace.Replace(push)
}
