package dispatcher

import (
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheItemsAtMergeTakeNoPlace(t *testing.T) {
	t.Parallel()
	if got := InWork().Merging; got != "merge" {
		t.Errorf("merging is %q", got)
	}
}

func TestTheLimitOfOpenItemsHoldsFromTheNextPull(t *testing.T) {
	t.Parallel()
	live := config.NewLive(new(config.File))
	limit := func(n *int) {
		t.Helper()
		if err := live.Apply(config.Stored{Repos: []config.Repo{
			{Repo: repo, Base: "main", User: "owner", OpenItemsLimit: n},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	limit(new(0))
	e := newEnv(t, Options{Repositories: func() ReadRepositories { return live.Current() }})
	token := e.worker("owner", "mac", 3, repo)
	read := e.readToken("owner", true)
	e.enqueue(1)

	if job := e.pull(token, 3); job != nil {
		t.Fatalf("a limit of 0 gave %+v", job)
	}
	if jobs := e.state(read).WaitingJobs; len(jobs) != 1 || jobs[0].Reason != protocol.WaitOpenItemsLimit ||
		jobs[0].OpenItemsBound != protocol.OpenItemsPlaces {
		t.Errorf("waiting %+v", jobs)
	}

	limit(nil)
	if e.pull(token, 3) == nil {
		t.Error("without the limit no job was given out")
	}
}
