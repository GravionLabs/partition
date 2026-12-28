package dispatcher

import (
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

func TestTheStateShowsAUserOnlyTheirOwnBlockedIssues(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	blocked := func(of string) store.BlockedIssue {
		return store.BlockedIssue{Ref: store.ItemRef{Repo: of, Number: 7}, Title: "of " + of,
			Blockers: []string{of + "#3"}, ReadAt: at}
	}
	opts := readOptions()
	opts.RepoUsers["GravionLabs/new"] = "guest"
	opts.Blocked = func() ([]store.BlockedIssue, []string) {
		return []store.BlockedIssue{blocked(otherRepo), blocked(repo)}, []string{"GravionLabs/new"}
	}
	e := newEnv(t, opts)
	e.worker("owner", "owner-box", 1, repo)
	e.worker("guest", "guest-box", 1, otherRepo)

	for name, tt := range map[string]struct {
		user          string
		all           bool
		repos, unread []string
	}{
		"owner": {user: "owner", repos: []string{repo}, unread: []string{}},
		"guest": {user: "guest", repos: []string{otherRepo}, unread: []string{"GravionLabs/new"}},
		"all":   {user: "owner", all: true, repos: []string{otherRepo, repo}, unread: []string{"GravionLabs/new"}},
	} {
		state := e.state(e.readToken(tt.user, tt.all))
		repos := []string{}
		for _, i := range state.BlockedIssues {
			repos = append(repos, i.Repo)
			wantUser := map[string]string{repo: "owner", otherRepo: "guest"}[i.Repo]
			if i.User != wantUser || i.Title != "of "+i.Repo || !i.ReadAt.Equal(at) ||
				!slices.Equal(i.Blockers, []string{i.Repo + "#3"}) {
				t.Errorf("%s: %+v", name, i)
			}
		}
		if !slices.Equal(repos, tt.repos) || !slices.Equal(state.UnreadRepos, tt.unread) {
			t.Errorf("%s: blocked in %v, unread %v", name, repos, state.UnreadRepos)
		}
		if len(state.Items) != 0 || len(state.WaitingJobs) != 0 {
			t.Errorf("%s: items %+v, jobs %+v", name, state.Items, state.WaitingJobs)
		}
	}
}

func TestWithoutAReaderEveryRepositoryIsUnread(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "owner-box", 1, repo)

	state := e.state(e.readToken("owner", true))

	if len(state.BlockedIssues) != 0 || !slices.Equal(state.UnreadRepos, []string{otherRepo, repo}) {
		t.Errorf("blocked %+v, unread %v", state.BlockedIssues, state.UnreadRepos)
	}
}
