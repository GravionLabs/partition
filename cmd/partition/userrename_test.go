package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestUserRenameSaysWhatIsLeftToChangeByHand(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewDatabase(t))
	ran(t, 0, []string{"db", "migrate"})
	ran(t, 0, []string{"user", "create", "alice"})
	ran(t, 0, []string{"user", "create", "bob"})
	ran(t, 0, []string{"settings", "repo", "add", "acme/shop", "--base", "main", "--user", "alice", "--by", "alice"})

	ran(t, 1, []string{"user", "rename", "alice", "bob", "--by", "alice"}, `user "bob"`, "already exists")
	ran(t, 1, []string{"user", "rename", "nobody", "alicia", "--by", "alice"}, `user "nobody"`, "not found")

	ran(t, 0, []string{"user", "rename", "--by", "alice", "alice", "alicia"},
		"Renamed user alice to alicia.", "Change alice to alicia by hand", "partition.yaml", "worker configurations", "--by")

	ran(t, 0, []string{"settings", "repo", "show"}, "alicia")
	// The repository is changed as before, now by the new name.
	ran(t, 0, []string{"user", "grant", "alicia", "acme/shop"})
	ran(t, 0, []string{"settings", "repo", "on", "acme/shop", "--by", "alicia"})
	ran(t, 1, []string{"settings", "repo", "off", "acme/shop", "--by", "alice"}, "not found")
}
