package dispatcher

import (
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// SeenProposals is what the routine of the proposals last read of each since the
// start, which the web app shows. The zero value has seen none.
type SeenProposals struct {
	mu sync.Mutex
	// byRepo has the repository in lower case, then the number.
	byRepo map[string]map[int]SeenProposal
}

// Of returns what was read of a proposal since the start.
func (s *SeenProposals) Of(repo string, number int) (SeenProposal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen, ok := s.byRepo[strings.ToLower(repo)][number]
	return seen, ok
}

// saw replaces what was read of the proposals of a repository.
func (s *SeenProposals) saw(repo string, existing []events.ProposalIssue, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byRepo == nil {
		s.byRepo = map[string]map[int]SeenProposal{}
	}
	s.byRepo[strings.ToLower(repo)] = seenProposals(existing, now)
}

// SeenProposal is what the last read of a proposal found beyond its state. It
// is kept in memory only: the log has no text of an issue.
type SeenProposal struct {
	Title     string
	CreatedAt time.Time
	ReadAt    time.Time
	// Refining says that a refine run collects it.
	Refining bool
}

func seenProposals(existing []events.ProposalIssue, now time.Time) map[int]SeenProposal {
	out := map[int]SeenProposal{}
	for _, p := range existing {
		out[p.Number] = SeenProposal{Title: p.IssueTitle, CreatedAt: p.CreatedAt, ReadAt: now.UTC(), Refining: p.Refining}
	}
	return out
}
