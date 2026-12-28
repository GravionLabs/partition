package github

// The repositories whose last read by the reader failed, and why. Nothing is
// appended for this list: it is what the last reads found.

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// unreadableReasons are the only texts of an entry: nothing of an error, which
// can hold the text of GitHub or of the transport, is part of one.
var unreadableReasons = map[string]string{
	protocol.UnreadableBaseBranchMissing: "the base branch does not exist",
	protocol.UnreadableNotReachable:      "the repository is gone or the GitHub App is not installed for it",
	protocol.UnreadableNoPermission:      "the GitHub App may not read the repository",
	protocol.UnreadableReadFailed:        "the last read failed; the log of the dispatcher says why",
}

// ErrForbidden matches a refusal a repeat does not change, as for lack of a
// permission. A rate limit, which GitHub also answers with 403, is a
// RateLimitError and none of these.
var ErrForbidden = errors.New("github: forbidden")

func (e *statusError) Is(target error) bool {
	return target == ErrForbidden && e.status == http.StatusForbidden
}

func (e *graphqlError) Is(target error) bool { return target == ErrForbidden && e.refused() }

// unreachableError is a not found that says that the repository itself is not
// there for the app.
type unreachableError struct{ error }

func (e unreachableError) Unwrap() error { return e.error }

// missingBaseError is a base branch that is not there.
type missingBaseError struct {
	branch string
	error
}

func (e missingBaseError) Unwrap() error { return e.error }

// unreadableCode names why a read failed, and the branch for a missing base.
// The errors of the four reads of a repository are joined, so the order of the
// cases says which of them counts.
func unreadableCode(err error) (code, branch string) {
	var unreachable unreachableError
	var base missingBaseError
	switch {
	case errors.As(err, &unreachable):
		return protocol.UnreadableNotReachable, ""
	case errors.Is(err, ErrForbidden):
		return protocol.UnreadableNoPermission, ""
	case errors.As(err, &base):
		return protocol.UnreadableBaseBranchMissing, base.branch
	}
	return protocol.UnreadableReadFailed, ""
}

// noteRead records how a read of the repository ended: a failure adds its
// entry or renews it with the time of the first one, a success removes it. A
// read that ctx canceled says nothing, and a repository that accepts no new
// items has no entry. The caller leaves out a rate limit.
func (s *Source) noteRead(ctx context.Context, repo string, err error) {
	if ctx.Err() != nil {
		return
	}
	// The state of the repositories of the pass: it asks for them once.
	_, set := s.pin(ctx)
	accepting := set.Accepting(repo)
	key := strings.ToLower(repo)
	s.mu.Lock()
	defer s.mu.Unlock()
	// Switched off or removed while it was read.
	if s.changed != nil && !s.changed.Accepting(repo) {
		accepting = false
	}
	if err == nil || !accepting {
		delete(s.unreadable, key)
		return
	}
	entry, failing := s.unreadable[key]
	if !failing {
		entry.Since = s.client.now().UTC()
	}
	entry.Repo = repo
	entry.Code, entry.Branch = unreadableCode(err)
	entry.Reason = unreadableReasons[entry.Code]
	s.unreadable[key] = entry
}

// KeepUnreadable drops the entries of the repositories that set does not
// accept new items of, those switched off or removed, so that one that is
// added again starts without. It is called when the repositories change.
func (s *Source) KeepUnreadable(set Repositories) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = set
	for key, entry := range s.unreadable {
		if !set.Accepting(entry.Repo) {
			delete(s.unreadable, key)
		}
	}
}

// UnreadableOf returns the entries of the repositories the caller names, by
// repository: those whose last read failed. It asks for no repositories, so an
// answer comes from the state the caller holds.
func (s *Source) UnreadableOf(repos []string) []store.UnreadableRepo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []store.UnreadableRepo{}
	for _, repo := range repos {
		if entry, ok := s.unreadable[strings.ToLower(repo)]; ok {
			entry.Repo = repo
			out = append(out, entry)
		}
	}
	slices.SortFunc(out, func(a, b store.UnreadableRepo) int { return cmp.Compare(a.Repo, b.Repo) })
	return out
}
