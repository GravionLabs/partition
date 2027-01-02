package dispatcher

import (
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// blockedReads is what was read on GitHub of the issues that wait for open
// blockers, for the state and for the idle time. The functions are those of
// Options and may be nil.
type blockedReads struct {
	issues       func() ([]store.BlockedIssue, []string)
	issuesOf     func(repos []string) ([]store.BlockedIssue, []string)
	unreadableOf func(repos []string) []store.UnreadableRepo
	flows        *flow.Registry
}

// addTo adds to the state what the reader may see of the blocked issues, the
// unread repositories and those that cannot be read: each belongs to the user
// of its repository.
func (b blockedReads) addTo(out *protocol.ReadState, reader store.Reader, set ReadRepositories,
	users map[string]string) {
	var issues []store.BlockedIssue
	var unread []string
	switch {
	case b.issuesOf != nil:
		issues, unread = b.issuesOf(set.Accepted())
	case b.issues != nil:
		issues, unread = b.issues()
	default:
		unread = slices.Sorted(slices.Values(set.Accepted()))
	}
	// An item is shown with what it waits for, also to a reader who owns the
	// item and not its repository.
	listed := map[string]bool{}
	blockers := map[string][]string{}
	for _, i := range issues {
		blockers[strings.ToLower(i.Ref.String())] = i.Blockers
	}
	for n, item := range out.Items {
		ref := strings.ToLower(store.ItemRef{Repo: item.Repo, Number: item.Number}.String())
		if item.Step == flow.StepHandover && item.Inactive == "" && len(blockers[ref]) > 0 &&
			startsAnew(b.flows, item.Flow.Name, item.Flow.Version) {
			out.Items[n].WaitsForBlockers = blockers[ref]
			listed[ref] = true
		}
	}
	userOf := func(repo string) string {
		for name, user := range users {
			if strings.EqualFold(name, repo) {
				return user
			}
		}
		return ""
	}
	visible := func(repo string) bool { return reader.All || userOf(repo) == reader.User }
	out.BlockedIssues, out.UnreadRepos = []protocol.ReadBlockedIssue{}, []string{}
	for _, i := range issues {
		if visible(i.Ref.Repo) || listed[strings.ToLower(i.Ref.String())] {
			out.BlockedIssues = append(out.BlockedIssues, protocol.ReadBlockedIssue{
				Repo: i.Ref.Repo, Number: i.Ref.Number, Title: i.Title, User: userOf(i.Ref.Repo),
				Blockers: i.Blockers, ReadAt: i.ReadAt.UTC(),
			})
		}
	}
	for _, repo := range unread {
		if visible(repo) {
			out.UnreadRepos = append(out.UnreadRepos, repo)
		}
	}
	if b.unreadableOf == nil {
		return
	}
	for _, r := range b.unreadableOf(set.Accepted()) {
		if visible(r.Repo) {
			out.UnreadableRepos = append(out.UnreadableRepos, protocol.ReadUnreadableRepo{
				Repo: r.Repo, Code: r.Code, Reason: r.Reason, Branch: r.Branch, Since: r.Since.UTC(),
			})
		}
	}
}
