package github

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The app of PARTITION_GITHUB_APP_ID and PARTITION_GITHUB_APP_KEY_FILE is
// installed on the sandbox.
func TestLiveTheSandboxIsReachable(t *testing.T) {
	if os.Getenv("PARTITION_LIVE") != "1" {
		t.Skip("live test: set PARTITION_LIVE=1; it needs the GitHub App")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	app, err := config.LoadApp(os.Getenv, home, config.GitHub{})
	if err != nil {
		t.Fatal(err)
	}
	key, err := app.ReadKey()
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(ClientOptions{AppID: app.ID, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := client.ReachableRepositories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Repositories, func(r protocol.ReachableRepository) bool {
		return r.Repo == "GravionLabs/delivery-sandbox" && r.DefaultBranch != ""
	}) {
		t.Errorf("the sandbox is not listed; unread %+v", list.Unread)
	}
	list.Version, list.ReadAt = protocol.ReadVersion, time.Now().UTC()
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.ValidateReachableRepositories(data); err != nil {
		t.Error(err)
	}
}
