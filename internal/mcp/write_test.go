package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/mcp"
	"github.com/GravionLabs/partition/internal/signin"
	"github.com/GravionLabs/partition/internal/signin/signintest"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

func toolNames(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	var out bytes.Buffer
	if err := server.Serve(t.Context(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var message struct {
		Result struct {
			Tools []struct {
				Name        string          `json:"name"`
				Annotations map[string]bool `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range message.Result.Tools {
		names = append(names, tool.Name)
		reads := slices.Contains([]string{"state", "workers", "item", "figures"}, tool.Name)
		if tool.Annotations["readOnlyHint"] != reads || tool.Annotations["destructiveHint"] == reads {
			t.Errorf("%s: annotations %v", tool.Name, tool.Annotations)
		}
	}
	return names
}

func TestOnlyASignedInPersonHasToolsThatChange(t *testing.T) {
	reading := []string{"state", "workers", "item", "figures"}
	if got := toolNames(t, mcp.New(mcp.Options{})); !slices.Equal(got, reading) {
		t.Errorf("without a person %v", got)
	}
	// These are all of the tools: none adds a repository, approves a release,
	// merges, marks an issue or gives it to the refinement (ADR 0014), and none
	// changes a prompt.
	want := append(reading, "pause", "unpause", "set_slots", "give_back", "set_cost_limit", "set_schedule")
	if got := toolNames(t, mcp.New(mcp.Options{Person: &signin.Session{}})); !slices.Equal(got, want) {
		t.Errorf("with a person %v, want %v", got, want)
	}
}

func TestTheToolsChangeWhatThePersonMayChange(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := store.Connect(ctx, database)
	must(err)
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	must(err)

	provider := signintest.New(t)
	verifier, err := webauth.New(webauth.Options{Issuer: provider.URL, Audience: webauthtest.Audience,
		KeysURL: provider.Keys.KeysURL, Roots: provider.Keys.Roots(), RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand"})
	must(err)
	server, err := dispatcher.New(dispatcher.Options{Store: s, Web: &dispatcher.WebOptions{
		Verifier: verifier, Issuer: provider.URL, IssuerOrigin: provider.URL,
		ClientID: "app", CLIClientID: signintest.ClientID,
	}})
	must(err)
	web := httptest.NewTLSServer(server.WebHandler())
	t.Cleanup(web.Close)

	must(s.CreateUser(ctx, "alice", store.OnServer("")))
	must(s.LinkAccount(ctx, "alice", "account-1", store.OnServer("")))
	must(s.GrantRepo(ctx, "alice", "o/r", store.OnServer("")))
	_, err = s.CreateToken(ctx, "alice", "laptop")
	must(err)

	// The sign-in is at the stand-in, the web listener is the dispatcher.
	file := filepath.Join(t.TempDir(), "login.json")
	must(signin.Login(ctx, signin.LoginOptions{Web: provider.URL, CAFile: provider.Keys.CAFile(), File: file, Out: &bytes.Buffer{}}))
	data, err := os.ReadFile(file)
	must(err)
	must(os.WriteFile(file, bytes.Replace(data, []byte(`"web":"`+provider.URL+`"`), []byte(`"web":"`+web.URL+`"`), 1), 0o600))

	// run calls one tool as a person with the role.
	run := func(role, tool, arguments string) (string, bool) {
		t.Helper()
		provider.Set(func(s *signintest.State) { s.Claims = map[string]any{"roles": []string{role}} })
		person, err := signin.Open(file)
		must(err)
		var out bytes.Buffer
		server := mcp.New(mcp.Options{Token: secret, Person: person})
		must(server.Serve(ctx, strings.NewReader(call(1, tool, arguments)+"\n"), &out))
		if strings.Contains(out.String(), "SECRET") || strings.Contains(out.String(), "eyJ") {
			t.Fatalf("a token is in the output: %s", out.String())
		}
		var message map[string]any
		must(json.Unmarshal(out.Bytes(), &message))
		return result(t, message)
	}
	for _, step := range []struct {
		role, tool, arguments string
		failed                bool
		want                  []string
	}{
		{"boss", "pause", `{"reason":"night"}`, false, []string{`"before":{"pauses":[]}`, `"reason":"night"`, `"changed":true`}},
		{"boss", "unpause", `{}`, false, []string{`"after":{"pauses":[]}`, `"reason":"night"`}},
		{"hand", "pause", `{}`, true, []string{"no right", "no_right"}},
		{"boss", "pause", `{"kind":"new_items"}`, false, []string{`"kind":"new_items"`, `"changed":true`}},
		{"boss", "pause", `{}`, false, []string{`"changed":true`, `"replaced":true`}},
		{"boss", "unpause", `{}`, false, []string{`"after":{"pauses":[]}`}},
		{"hand", "set_slots", `{"user":"alice","worker":"laptop","slots":0}`, false, []string{`"before":`, `"after":`, `"slots":0`}},
		{"hand", "set_slots", `{"user":"alice","worker":"laptop","slots":null}`, false, []string{`"limit":null`}},
		{"hand", "set_slots", `{"user":"alice","worker":"laptop"}`, true, []string{"slots is required"}},
		{"hand", "set_slots", `{"user":"bob","worker":"x","slots":1}`, true, []string{"no_right"}},
		{"hand", "give_back", `{"repo":"o/r","number":7}`, true, []string{"404", "no_item"}},
		{"boss", "set_cost_limit", `{"usd":5}`, false, []string{`"before":null`, `"usd":5`, `"time_zone":"UTC"`}},
		{"boss", "set_cost_limit", `{"usd":null}`, false, []string{`"after":null`, `"usd":5`}},
		{"boss", "set_cost_limit", `{}`, true, []string{"usd is required"}},
		{"hand", "set_cost_limit", `{"usd":500}`, true, []string{"no_right"}},
		{"hand", "set_schedule", `{"user":"alice","worker":"laptop","time_zone":"UTC","schedule":[{"days":["mon"],"from":"08:00","to":"18:00","slots":1}]}`,
			false, []string{`"before":null`, `"from":"08:00"`}},
		{"hand", "set_schedule", `{"user":"alice","worker":"laptop","schedule":null}`, false, []string{`"after":null`, `"from":"08:00"`}},
		{"hand", "set_schedule", `{"user":"alice","worker":"laptop","time_zone":"nowhere","schedule":[]}`, true, []string{"invalid_value"}},
	} {
		text, failed := run(step.role, step.tool, step.arguments)
		if failed != step.failed {
			t.Errorf("%s %s: failed %v: %s", step.tool, step.arguments, failed, text)
		}
		for _, want := range step.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s %s: %q is missing in %s", step.tool, step.arguments, want, text)
			}
		}
	}

	provider.EndSessions()
	if text, failed := run("boss", "pause", `{}`); !failed || !strings.Contains(text, "partition login") {
		t.Errorf("ended: %v %s", failed, text)
	}
}
