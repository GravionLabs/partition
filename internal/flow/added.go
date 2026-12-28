package flow

import "strings"

// pushHeading starts the section of a prompt that ends its work: the push, the
// pull request and the result. What the flow adds to a prompt that has it stands
// before it, in the order a session works in; else it stands at the end.
const pushHeading = "\n## Push"

// withAdded fills the prompt of a role and adds what the flow and the policy of
// the item ask of a session that writes code. An implement session is asked to
// check its work before the push: the criteria and what reviews find, by the kinds
// of protocol.FindingKinds; no decision depends on it. The place is found in
// the text of the prompt, before a finding fills it.
func (d *decider) withAdded(job *Job, role, text string, replace *strings.Replacer) string {
	added := ""
	if d.delivers && role == RoleImplement {
		added += "\n" + d.part(job, partCheck) + "\n"
	}
	if d.reproduces() && role == RoleImplement {
		added += d.implementReproduction(job)
	}
	if d.needsPictures() && (role == RoleImplement || role == RoleFix) {
		added += "\n" + d.part(job, partPictures) + "\n"
	}
	work, push := text, ""
	if at := strings.LastIndex(text, pushHeading); at >= 0 && added != "" {
		work, push = text[:at], text[at:]
	}
	return replace.Replace(work) + added + replace.Replace(push)
}
