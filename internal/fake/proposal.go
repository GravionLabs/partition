package fake

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// WriteProposal is the write of a proposal; the item is the issue, the text its
// title.
const WriteProposal = "proposal"

// Proposal is one proposal issue of the tracker.
type Proposal struct {
	Repo string
	events.NewProposal
	events.ProposalIssue
}

// Proposals returns the proposals of a repository: those with one of the names
// of the label and the mark, and those of known.
func (t *Tracker) Proposals(_ context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return nil, t.fail
	}
	var out []events.ProposalIssue
	for _, p := range t.proposals {
		named := slices.ContainsFunc(p.Labels, func(l string) bool {
			return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, l) })
		})
		if p.Repo == repo && (named && p.Mark.Entry != "" || slices.Contains(known, p.Number)) {
			out = append(out, p.ProposalIssue)
		}
	}
	return out, nil
}

// CreateProposal keeps the issue, numbered from 500.
func (t *Tracker) CreateProposal(_ context.Context, repo string, p events.NewProposal) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return 0, t.fail
	}
	number := 500 + len(t.proposals)
	mark, _ := events.ParseProposalMark(p.Body)
	t.proposals = append(t.proposals, Proposal{Repo: repo, NewProposal: p,
		ProposalIssue: events.ProposalIssue{Number: number, Open: true, Mark: mark,
			IssueTitle: p.Title, CreatedAt: time.Now().UTC()}})
	t.writes = append(t.writes, Write{Item: store.ItemRef{Repo: repo, Number: number}, Kind: WriteProposal, Text: p.Title})
	return number, nil
}

// CommentProposal keeps the comment, once per mark.
func (t *Tracker) CommentProposal(_ context.Context, repo string, number int, mark, body string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	text := mark + "\n" + body
	if slices.ContainsFunc(t.comments[number], func(c string) bool { return strings.HasPrefix(c, mark) }) {
		return nil
	}
	if t.comments == nil {
		t.comments = map[int][]string{}
	}
	t.comments[number] = append(t.comments[number], text)
	return nil
}

// ProposalComments returns the comments on a proposal.
func (t *Tracker) ProposalComments(number int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.comments[number])
}

// Created returns the proposals so far, in order.
func (t *Tracker) Created() []Proposal {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.proposals)
}

// UnmarkProposal changes the body of a proposal so that it has no mark.
func (t *Tracker) UnmarkProposal(number int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.proposals {
		if t.proposals[i].Number == number {
			t.proposals[i].Mark = events.ProposalMark{}
			return
		}
	}
	panic("fake: no proposal #" + strconv.Itoa(number))
}

// CloseProposal closes a proposal as a person does, for the reason and at the
// time.
func (t *Tracker) CloseProposal(number int, reason string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.proposals {
		if t.proposals[i].Number != number {
			continue
		}
		t.proposals[i].Open, t.proposals[i].StateReason, t.proposals[i].ClosedAt = false, reason, at
		return
	}
	panic("fake: no proposal #" + strconv.Itoa(number))
}

// ReopenProposal opens a closed proposal again, as a person does.
func (t *Tracker) ReopenProposal(number int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.proposals {
		if t.proposals[i].Number != number {
			continue
		}
		t.proposals[i].Open, t.proposals[i].StateReason, t.proposals[i].ClosedAt = true, "", time.Time{}
		return
	}
	panic("fake: no proposal #" + strconv.Itoa(number))
}

// FindRedRepair returns the created issue whose body starts with mark.
func (t *Tracker) FindRedRepair(_ context.Context, repo, mark string) (int, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return 0, false, t.fail
	}
	for _, p := range t.proposals {
		if p.Repo == repo && strings.HasPrefix(p.Body, mark+"\n") {
			return p.Number, p.Open, nil
		}
	}
	return 0, false, nil
}

// WithdrawRedRepair closes the created issue as not planned and keeps the
// comment.
func (t *Tracker) WithdrawRedRepair(_ context.Context, repo string, number int, comment string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	for i := range t.proposals {
		if p := &t.proposals[i]; p.Repo == repo && p.Number == number && p.Open {
			p.Open, p.StateReason = false, "not_planned"
			if t.comments == nil {
				t.comments = map[int][]string{}
			}
			t.comments[number] = append(t.comments[number], comment)
		}
	}
	return nil
}
