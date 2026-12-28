package dispatcher

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheStateShowsAUserOnlyTheirOwnUnreadableRepositories(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	entry := func(of string) store.UnreadableRepo {
		return store.UnreadableRepo{Repo: of, Code: protocol.UnreadableBaseBranchMissing,
			Reason: "the base branch does not exist", Branch: "release/next", Since: at}
	}
	var failing []store.UnreadableRepo
	opts := readOptions()
	opts.UnreadableOf = func([]string) []store.UnreadableRepo { return failing }
	e := newEnv(t, opts)
	e.worker("owner", "owner-box", 1, repo)
	e.worker("guest", "guest-box", 1, otherRepo)

	// Without any failure the state has no such field.
	token := e.readToken("owner", true)
	if _, body := e.get("/v1/state", token); strings.Contains(body, "unreadable_repos") {
		t.Errorf("state: %s", body)
	}

	failing = []store.UnreadableRepo{entry(otherRepo), entry(repo)}
	for name, tt := range map[string]struct {
		user  string
		all   bool
		repos []string
	}{
		"owner": {user: "owner", repos: []string{repo}},
		"guest": {user: "guest", repos: []string{otherRepo}},
		"all":   {user: "owner", all: true, repos: []string{otherRepo, repo}},
	} {
		var repos []string
		for _, r := range e.state(e.readToken(tt.user, tt.all)).UnreadableRepos {
			repos = append(repos, r.Repo)
			want := protocol.ReadUnreadableRepo{Repo: r.Repo, Code: protocol.UnreadableBaseBranchMissing,
				Reason: "the base branch does not exist", Branch: "release/next", Since: at}
			if r != want {
				t.Errorf("%s: %+v", name, r)
			}
		}
		if !slices.Equal(repos, tt.repos) {
			t.Errorf("%s: %v", name, repos)
		}
	}
}

func TestAChangeOfTheRepositoriesIsHeard(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.token("owner", "mac", repo)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  default: {flow: default}\nroutes:\n  - {policy: default}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := NewStoredRepositories(e.ctx, e.store, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	var heard [][]string
	stored.OnChange(func(f *config.File) { heard = append(heard, f.Repositories()) })

	_, _, err = ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		r.Base, r.User = "release/next", "owner"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stored.Current()
	stored.Current()
	if err := RemoveRepository(e.ctx, e.store, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	stored.Current()

	want := [][]string{{}, {repo}, {}}
	if !slices.EqualFunc(heard, want, slices.Equal[[]string]) {
		t.Errorf("heard %v, want %v", heard, want)
	}
}
