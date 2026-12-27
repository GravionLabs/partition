// GET /v1/intake (docs/read.md): the open proposals and the issues with the
// accept label that are not accepted, each with the reason. It asks GitHub
// nothing: it gives what the reader and the reaction loop have read.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (s *Server) intake(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeIntake(w, r, reader)
	}
}

// writeIntake answers GET /v1/intake for a reader, on either listener.
func (s *Server) writeIntake(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	out, err := s.readIntake(r.Context(), reader)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	data, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// readIntake asks for nothing of a repository the reader may not see, or that
// accepts nothing: each belongs to the user of its repository.
func (s *Server) readIntake(ctx context.Context, reader store.Reader) (protocol.ReadIntake, error) {
	out := protocol.ReadIntake{
		Version: protocol.ReadVersion, ReadAt: s.now().UTC(),
		Issues: []protocol.ReadIntakeIssue{}, UnreadRepos: []string{},
	}
	set := s.repositories()
	users := set.Users()
	userOf := func(repo string) string {
		for name, user := range users {
			if strings.EqualFold(name, repo) {
				return user
			}
		}
		return ""
	}
	visible := slices.DeleteFunc(slices.Sorted(slices.Values(set.Accepted())), func(repo string) bool {
		return !reader.All && userOf(repo) != reader.User
	})

	var held []store.HeldIssue
	unread := visible
	if s.held != nil {
		held, unread = s.held(visible)
	}
	out.UnreadRepos = append(out.UnreadRepos, unread...)
	listed := map[store.ItemRef]bool{}
	for _, i := range held {
		listed[store.ItemRef{Repo: strings.ToLower(i.Ref.Repo), Number: i.Ref.Number}] = true
		created := i.CreatedAt.UTC()
		out.Issues = append(out.Issues, protocol.ReadIntakeIssue{
			Repo: i.Ref.Repo, Number: i.Ref.Number, User: userOf(i.Ref.Repo), Code: i.Code,
			Title: i.Title, CreatedAt: &created, ReadAt: i.ReadAt.UTC(),
		})
	}

	log, err := proposalEvents(ctx, s.store)
	if err != nil {
		return out, err
	}
	for _, repo := range visible {
		open, err := openProposals(log, repo)
		if err != nil {
			return out, err
		}
		if len(open) == 0 {
			continue
		}
		// One that is accepted, or whose issue was closed as an item since it
		// was last seen open, waits for nobody.
		latest, err := s.store.LatestPerSubject(ctx, events.SourceGitHub, repo,
			events.ItemAccepted, events.ItemWithdrawn, events.ItemClosed)
		if err != nil {
			return out, err
		}
		for number, seenOpen := range open {
			if listed[store.ItemRef{Repo: strings.ToLower(repo), Number: number}] {
				continue
			}
			if ev, ok := latest[number]; ok && (ev.Type == events.ItemAccepted ||
				ev.Type == events.ItemClosed && ev.Position > seenOpen.Position) {
				continue
			}
			entry := protocol.ReadIntakeIssue{
				Repo: repo, Number: number, User: userOf(repo), Code: store.IntakeProposal,
				// The log knows when it was last seen to open.
				ReadAt: seenOpen.Time.UTC(),
			}
			if s.seenProposal != nil {
				if seen, ok := s.seenProposal(repo, number); ok {
					if seen.Refining {
						continue
					}
					entry.Title, entry.ReadAt = seen.Title, seen.ReadAt.UTC()
					if !seen.CreatedAt.IsZero() {
						created := seen.CreatedAt.UTC()
						entry.CreatedAt = &created
					}
				}
			}
			out.Issues = append(out.Issues, entry)
		}
	}
	slices.SortFunc(out.Issues, func(a, b protocol.ReadIntakeIssue) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	return out, nil
}

// openProposals returns the proposals of a repository the log holds as open,
// each with the event that last said so.
func openProposals(log []store.Event, repo string) (map[int]store.Event, error) {
	open := map[int]store.Event{}
	for _, ev := range log {
		var p proposalRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(p.Repo, repo) {
			continue
		}
		switch {
		case ev.Type == events.ProposalWritten || ev.Type == events.ProposalState && (p.Open == nil || *p.Open):
			open[p.Issue] = ev
		case ev.Type == events.ProposalState:
			delete(open, p.Issue)
		}
	}
	return open, nil
}
