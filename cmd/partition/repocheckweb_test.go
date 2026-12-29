package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

// The endpoint gives what the command prints for the same repository.
// Not parallel: it sets environment variables and the address of GitHub.
func TestTheWebListenerGivesTheLinesOfRepoCheck(t *testing.T) {
	s := database(t)
	h := newCheckHub(t)
	path, keyFile, key := appConfig(t)
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	gh, err := loadGitHub(*settings.GitHub, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	issuer := webauthtest.New(t)
	verifier, err := webauth.New(webauth.Options{
		Issuer: issuer.URL, Audience: webauthtest.Audience, KeysURL: issuer.KeysURL, Roots: issuer.Roots(),
		RolesClaim: "roles", AdminRole: "boss",
	})
	if err != nil {
		t.Fatal(err)
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, RepositoryCheck: repositoryCheckSource(gh, settings),
		Web: &dispatcher.WebOptions{Verifier: verifier, Issuer: issuer.URL, IssuerOrigin: "https://idp.test", ClientID: "app"},
	})
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewTLSServer(server.WebHandler())
	t.Cleanup(web.Close)
	if err := s.LinkAccount(context.Background(), "alice", "a-alice"); err != nil {
		t.Fatal(err)
	}

	compare := func(args ...string) {
		t.Helper()
		_, printed := repoCheck(t, path, keyFile, key, append(args, "o/r")...)
		req, err := http.NewRequest(http.MethodGet, web.URL+protocol.PathRepositoryCheck+"?repo=o/r&refresh=true", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+issuer.Token("a-alice", time.Now(), map[string]any{"roles": []string{"boss"}}))
		resp, err := web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %s %v", resp.StatusCode, body, err)
		}
		var answer protocol.RepositoryCheck
		if err := json.Unmarshal(body, &answer); err != nil {
			t.Fatal(err)
		}
		lines := make([]dispatcher.RepositoryLine, len(answer.Lines))
		for i, l := range answer.Lines {
			lines[i] = dispatcher.RepositoryLine{Name: l.Requirement, Required: l.Required, State: l.State, Reason: l.Reason, Do: l.Do, Doc: l.Doc}
		}
		var out bytes.Buffer
		printRepoCheck(&out, config.Repo{Repo: answer.Repo, Base: answer.Base}, lines)
		if out.String() != printed {
			t.Errorf("the endpoint\n%s\nthe command\n%s", out.String(), printed)
		}
	}

	// Not in the store: the endpoint takes the default branch.
	compare("--base", "main")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	compare()
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--release", "--candidate-workflow", "c.yml", "--release-workflow", "r.yml", "--by", "alice"})
	h.refuse["/repos/o/r/labels"] = true
	compare()
	h.permissions = map[string]string{"metadata": "read"}
	compare()
}
