package github

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// RequiredChecks is the conclusion of the checks of the head for a repository
// whose merges wait only for the required ones, see PullState.required. It is
// empty when head is no longer the head. When the rulesets of the base cannot
// be read or require no check, every check counts, as in Conclusion. It costs
// one GraphQL query, and one REST request that GitHub does not count while the
// rules are unchanged.
func (cs *Checks) RequiredChecks(ctx context.Context, repo string, number int, head string) (string, error) {
	p, err := NewPulls(cs).PullState(ctx, repo, number)
	if err != nil {
		return "", err
	}
	if p.Head != head {
		return "", nil
	}
	names, err := cs.requiredNames(ctx, repo, p.BaseRef)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		cs.client.log.Warn("reading the required checks failed, every check counts", "repo", repo, "base", p.BaseRef, "error", err)
	}
	if err != nil || len(names) == 0 {
		return p.Conclusion(), nil
	}
	out := p.required(p.withLight(names))
	if out == events.ConclusionSuccess && p.stepped && p.Gate == "" {
		// Only a commit status says verify, and no step of CI tested the head.
		return "", nil
	}
	return out, nil
}

// withLight are the required checks with the light one in place of the whole
// gate, for a head CI has given only the light check: the merge train runs the
// gate, and the dispatcher sets the required status right before the merge.
func (p PullState) withLight(names []string) []string {
	reported := slices.ContainsFunc(p.Checks, func(c Check) bool { return c.Name == events.CheckFull })
	if p.Gate != events.GateLight || reported {
		return names
	}
	out := slices.Clone(names)
	for i, name := range out {
		if name == events.CheckFull {
			out[i] = events.CheckLight
		}
	}
	return out
}

// requiredNames are the names of the checks the active rulesets of a branch
// require. A classic branch protection is not read.
func (cs *Checks) requiredNames(ctx context.Context, repo, branch string) ([]string, error) {
	type rule struct {
		Type       string `json:"type"`
		Parameters struct {
			Checks []struct {
				Context string `json:"context"`
			} `json:"required_status_checks"`
		} `json:"parameters"`
	}
	parts := strings.Split(branch, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	rules, err := list[rule](ctx, cs.client, repo, "/rules/branches/{branch}", "/rules/branches/"+strings.Join(parts, "/")+"?per_page=100")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rules {
		if r.Type != "required_status_checks" {
			continue
		}
		for _, check := range r.Parameters.Checks {
			if !slices.Contains(names, check.Context) {
				names = append(names, check.Context)
			}
		}
	}
	return names, nil
}

// required is Conclusion with only the named checks to wait for: it is
// events.ConclusionFailure as soon as any check has failed, named or not,
// events.ConclusionSuccess when every named one is there, has finished and
// passed, and empty otherwise. A named check that has not reported counts as
// running.
func (p PullState) required(names []string) string {
	seen := map[string]bool{}
	running := false
	for _, check := range p.Checks {
		if check.Status == "COMPLETED" && !passed[check.Conclusion] {
			return events.ConclusionFailure
		}
		if slices.Contains(names, check.Name) {
			seen[check.Name] = true
			running = running || check.Status != "COMPLETED"
		}
	}
	if running || slices.ContainsFunc(names, func(name string) bool { return !seen[name] }) {
		return ""
	}
	return events.ConclusionSuccess
}
