package github

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

// The copy of the sandbox is refreshed with an installation token of the app of
// PARTITION_GITHUB_APP_ID and PARTITION_GITHUB_APP_KEY_FILE. It needs pinax on PATH and writes only below a temporary
// directory.
func TestLivePinaxRefreshesTheSandbox(t *testing.T) {
	if os.Getenv("PARTITION_LIVE") != "1" {
		t.Skip("live test: set PARTITION_LIVE=1; it needs the GitHub App and pinax on PATH")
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
	const sandbox = "GravionLabs/delivery-sandbox"
	out := &syncBuffer{}
	s, err := NewSource(checksOf(client), issuesOf(client), &memory{}, []string{sandbox}, slog.New(slog.NewTextHandler(out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UsePinax(Pinax{Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.copyCandidates(context.Background(), sandbox); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "outcome=full") {
		t.Errorf("the first refresh was not full:\n%s", out.String())
	}
}
