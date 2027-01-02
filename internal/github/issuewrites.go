// What the dispatcher asks GitHub before and for a write of the web app on an
// issue (ADR 0014): what holds the issue back, whether a ready mark stands for
// a text, and the refine label.

package github

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/store"
)

// IssueHolds returns the open issues that block the issue and what its
// Requires: lines, and those of its Feature, name and is not met.
func (is *Issues) IssueHolds(ctx context.Context, repo string, number int) (blockers, requires []string, err error) {
	i, err := is.client.issue(ctx, repo, number)
	if err != nil {
		return nil, nil, err
	}
	open, err := is.openBlockers(ctx, repo, number)
	if err != nil {
		return nil, nil, err
	}
	for _, b := range open {
		of := b.repo()
		if of == "" {
			of = repo
		}
		blockers = append(blockers, of+"#"+strconv.Itoa(b.Number))
	}
	// Each requirement counts as met here, so that all are asked.
	_, err = is.requirements.requires(ctx, repo, i, func(ctx context.Context, r named) (bool, error) {
		met, err := is.requirements.askMet(ctx, r)
		if errors.Is(err, ErrNotFound) {
			met, err = false, nil
		}
		if err != nil || met {
			return true, err
		}
		name := r.repo + "@" + r.milestone
		if r.feature != 0 {
			name = r.repo + "#" + strconv.Itoa(r.feature)
		}
		if !slices.Contains(requires, name) {
			requires = append(requires, name)
		}
		return true, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return blockers, requires, nil
}

// MarkStands reports whether the ready mark that counts for the issue is that
// of the text with the hash. released says which marks of the app count: those
// whose release is in the log.
func (is *Issues) MarkStands(ctx context.Context, item store.ItemRef, bodySHA256 string, released func(bodySHA256 string) (bool, error)) (bool, error) {
	return is.markHolds(ctx, item.Repo, item.Number, bodySHA256, released)
}

// AddIssueLabel adds a label to an issue with the app; one that is there stays.
func (is *Issues) AddIssueLabel(ctx context.Context, repo string, number int, label string) error {
	return is.client.post(ctx, repo, "/issues/{n}/labels", "/issues/"+strconv.Itoa(number)+"/labels",
		map[string]any{"labels": []string{label}})
}
