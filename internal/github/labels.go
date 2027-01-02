package github

// The changeover of the labels of a repository on GitHub, from agent:<action>
// to partition:<action> or back (#600). Every step follows from what GitHub
// holds, so a run that was interrupted is finished by the next one. No label is
// deleted and none is taken off an issue.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
)

// The kinds of a LabelStep.
const (
	StepRename = "rename"
	StepCreate = "create"
	StepAdd    = "add"
)

// labelColor is that of a label partition creates.
const labelColor = "5319e7"

// LabelStep is one write of the changeover: the label From is renamed to To,
// the label To is created, or the issue gets To beside From.
type LabelStep struct {
	Kind, From, To string
	Issue          int
}

func (s LabelStep) String() string {
	switch s.Kind {
	case StepRename:
		return fmt.Sprintf("rename the label %s to %s", s.From, s.To)
	case StepCreate:
		return fmt.Sprintf("create the label %s", s.To)
	}
	return fmt.Sprintf("add %s to #%d, which has %s", s.To, s.Issue, s.From)
}

// LabelSteps returns what changes the labels of a repository over to the new
// names, or with back to the old ones. A label that only has the name to leave
// is renamed. With both, each issue with the one to leave that lacks the other
// gets it, also a closed one, as a rename would give it. A new name that has
// neither is created; back creates none.
func (is *Issues) LabelSteps(ctx context.Context, repo string, back bool) ([]LabelStep, error) {
	found, err := list[label](ctx, is.client, repo, "/labels", "/labels?per_page=100")
	if err != nil {
		return nil, err
	}
	// GitHub compares the names of labels without case.
	exists := func(name string) bool {
		return slices.ContainsFunc(found, func(l label) bool { return strings.EqualFold(l.Name, name) })
	}
	var steps []LabelStep
	for _, pair := range config.RenamedLabels() {
		from, to := pair[1], pair[0]
		if back {
			from, to = to, from
		}
		switch {
		case exists(from) && exists(to):
			issues, err := is.labeled(ctx, repo, from, "all")
			if err != nil {
				return nil, err
			}
			for _, i := range issues {
				if !i.hasLabel(to) {
					steps = append(steps, LabelStep{Kind: StepAdd, From: from, To: to, Issue: i.Number})
				}
			}
		case exists(from):
			steps = append(steps, LabelStep{Kind: StepRename, From: from, To: to})
		case !exists(to) && !back:
			steps = append(steps, LabelStep{Kind: StepCreate, To: to})
		}
	}
	return steps, nil
}

// labeled reads the issues, without pull requests, with a label.
func (is *Issues) labeled(ctx context.Context, repo, name, state string) ([]issue, error) {
	found, err := list[issue](ctx, is.client, repo, "/issues",
		"/issues?state="+state+"&labels="+url.QueryEscape(name)+"&per_page=100")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(found, func(i issue) bool { return i.PullRequest != nil }), nil
}

// DoLabelStep does one step and reports whether it wrote. An issue is read
// again first: one that lost the label since, or has the other by now, is left
// as it is, so that nothing gives back what was taken off meanwhile.
func (is *Issues) DoLabelStep(ctx context.Context, repo string, step LabelStep) (bool, error) {
	switch step.Kind {
	case StepRename:
		return true, is.client.write(ctx, http.MethodPatch, repo, "/labels/{name}", "/labels/"+url.PathEscape(step.From),
			map[string]any{"new_name": step.To})
	case StepCreate:
		return true, is.client.post(ctx, repo, "/labels", "/labels", map[string]any{"name": step.To, "color": labelColor})
	case StepAdd:
		i, err := is.client.issue(ctx, repo, step.Issue)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !i.hasLabel(step.From) || i.hasLabel(step.To) {
			return false, nil
		}
		return true, is.client.post(ctx, repo, "/issues/{n}/labels", "/issues/"+strconv.Itoa(step.Issue)+"/labels",
			map[string]any{"labels": []string{step.To}})
	}
	return false, fmt.Errorf("github: unknown label step %q", step.Kind)
}

// OldLabeled is an open issue with an old name of a label.
type OldLabeled struct {
	Issue int
	Label string
	// Without says that it lacks the new name, so only the old one holds.
	Without bool
}

// OldLabeledIssues returns the open issues that have an old name of a label.
func (is *Issues) OldLabeledIssues(ctx context.Context, repo string) ([]OldLabeled, error) {
	var out []OldLabeled
	for _, pair := range config.RenamedLabels() {
		issues, err := is.labeled(ctx, repo, pair[1], "open")
		if err != nil {
			return nil, err
		}
		for _, i := range issues {
			out = append(out, OldLabeled{Issue: i.Number, Label: pair[1], Without: !i.hasLabel(pair[0])})
		}
	}
	return out, nil
}
