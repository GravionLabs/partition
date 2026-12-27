package dispatcher

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// flowsFile is a partition.yaml with a prompt file, secret files and routes of
// two repositories and of one that is not configured. The routes name otherRepo
// in another spelling.
func flowsFile(t *testing.T) *config.File {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"prompt-marker.md": "SECRET PROMPT TEXT",
		"partition.yaml": `
github:
  app_id: "1"
  app_key_file: /keys/secret-app-key.pem
  webhook_secret_file: /keys/secret-webhook
flows:
  standard: {flow: default}
  careful:
    flow: default
    version: 8
    steps: {review: "off"}
    gates: [approved-commit]
    roles: {implement: {prompt: prompt-marker.md}}
  draft: {flow: draft}
routes:
  - {repo: ` + repo + `, label: careful, policy: careful}
  - {repo: ` + strings.ToUpper(otherRepo) + `, policy: draft}
  - {repo: GravionLabs/gone, policy: draft}
  - {label: docs, policy: draft}
  - {policy: standard}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := config.Load(filepath.Join(dir, "partition.yaml"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	f, err = f.WithStored(config.Stored{Repos: []config.Repo{
		{Repo: repo, Base: "main", User: "owner"}, {Repo: otherRepo, Base: "main", User: "guest"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// flowsOf checks an answer against its schema and that it holds nothing of the
// files.
func flowsOf(t *testing.T, status int, body string) protocol.ReadFlows {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("flows: %d %s", status, body)
	}
	if err := protocol.ValidateReadFlows([]byte(body)); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	for _, hidden := range []string{"SECRET PROMPT TEXT", "prompt-marker", "secret-app-key", "secret-webhook", "/keys/", "partition.yaml"} {
		if strings.Contains(body, hidden) {
			t.Errorf("the answer holds %q", hidden)
		}
	}
	var out protocol.ReadFlows
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// routeNames is each route as repo/label:policy.
func routeNames(routes []protocol.ReadRoute) []string {
	out := []string{}
	for _, r := range routes {
		out = append(out, r.Repo+"|"+r.Label+"|"+r.Policy)
	}
	return out
}

func TestFlowsNameEveryVersionAndTheRoutesAReaderMaySee(t *testing.T) {
	file := flowsFile(t)
	e := newWebEnvWith(t, Options{Repositories: func() ReadRepositories { return file }})
	for _, user := range []string{"owner", "guest", "other"} {
		if err := e.store.CreateUser(e.ctx, user, store.OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	ofWorkers := func(token string) protocol.ReadFlows {
		t.Helper()
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+protocol.PathFlows, token)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return flowsOf(t, resp.StatusCode, string(body))
	}
	ofWeb := func(account string, roles ...string) protocol.ReadFlows {
		t.Helper()
		token := e.issuer.Token(account, e.clock.Now(), map[string]any{"roles": roles})
		resp, body := e.request(http.MethodGet, protocol.PathFlows, "Bearer "+token)
		return flowsOf(t, resp.StatusCode, body)
	}
	for account, user := range map[string]string{"account-1": "owner", "account-2": "guest"} {
		if err := e.store.LinkAccount(e.ctx, user, account, store.OnServer("")); err != nil {
			t.Fatal(err)
		}
	}

	all := ofWorkers(e.readToken("other", true))
	registry := flow.Builtin()
	versions := 0
	for _, f := range all.Flows {
		var got []int
		for _, v := range f.Versions {
			got = append(got, v.Version)
			versions++
			registered, ok := registry.Get(f.Name, v.Version)
			if !ok {
				t.Fatalf("%s v%d is not registered", f.Name, v.Version)
			}
			// The description is that of the flow, field by field: both have
			// the same JSON.
			want, err := json.Marshal(registered.(flow.Describer).Describe())
			if err != nil {
				t.Fatal(err)
			}
			have, err := json.Marshal(struct {
				Steps       []protocol.ReadFlowStep       `json:"steps"`
				Transitions []protocol.ReadFlowTransition `json:"transitions"`
			}{v.Steps, v.Transitions})
			if err != nil {
				t.Fatal(err)
			}
			if string(have) != string(want) {
				t.Errorf("%s v%d: %s, want %s", f.Name, v.Version, have, want)
			}
		}
		latest, _ := registry.Latest(f.Name)
		if !slices.Equal(got, registry.Versions(f.Name)) || f.Latest != latest.Version() {
			t.Errorf("%s: versions %v latest %d", f.Name, got, f.Latest)
		}
	}
	if versions != len(registry.All()) {
		t.Errorf("%d versions, %d are registered", versions, len(registry.All()))
	}

	latest, _ := registry.Latest("default")
	careful := protocol.ReadRoute{Repo: repo, Label: "careful", Policy: "careful", Flow: "default", Version: 8,
		StepsOff: []string{"review"}, Gates: []string{"approved-commit"}}
	standard := protocol.ReadRoute{Policy: "standard", Flow: "default", Version: latest.Version(),
		StepsOff: []string{}, Gates: []string{}}
	owner := []string{repo + "|careful|careful", "|docs|draft", "||standard"}
	guest := []string{strings.ToUpper(otherRepo) + "||draft", "|docs|draft", "||standard"}
	every := []string{owner[0], guest[0], "GravionLabs/gone||draft", "|docs|draft", "||standard"}
	if got := routeNames(all.Routes); !slices.Equal(got, every) {
		t.Errorf("every user: %v, want %v", got, every)
	}
	for i, want := range map[int]protocol.ReadRoute{0: careful, len(all.Routes) - 1: standard} {
		have, _ := json.Marshal(all.Routes[i])
		expected, _ := json.Marshal(want)
		if string(have) != string(expected) {
			t.Errorf("route %d: %s, want %s", i, have, expected)
		}
	}
	for name, c := range map[string]struct {
		got  protocol.ReadFlows
		want []string
	}{
		"token of owner":   {ofWorkers(e.readToken("owner", false)), owner},
		"token of guest":   {ofWorkers(e.readToken("guest", false)), guest},
		"token of nobody":  {ofWorkers(e.readToken("other", false)), []string{"|docs|draft", "||standard"}},
		"person owner":     {ofWeb("account-1"), owner},
		"person guest":     {ofWeb("account-2", "hand"), guest},
		"person who reads": {ofWeb("account-1", "boss"), every},
	} {
		if got := routeNames(c.got.Routes); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if len(e.log.lines("exchange=flows", "outcome=ok")) == 0 {
		t.Error("the read is not logged as flows")
	}
}

func TestFlowsNeedAReader(t *testing.T) {
	e := newWebEnv(t)
	worker := e.worker("alice", "w", 1)
	for _, token := range []string{"", "nonsense", worker} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+protocol.PathFlows, token)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("token %q on the worker listener: %d", token, resp.StatusCode)
		}
		authorization := ""
		if token != "" {
			authorization = "Bearer " + token
		}
		if resp, body := e.request(http.MethodGet, protocol.PathFlows, authorization); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("token %q on the web listener: %d %s", token, resp.StatusCode, body)
		}
	}
	// Without routes, as with Options alone, the answer is still valid.
	read, err := e.store.CreateReadToken(e.ctx, "alice", true)
	if err != nil {
		t.Fatal(err)
	}
	resp := get(t, e.ctx, e.http.Client(), e.http.URL+protocol.PathFlows, read)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if out := flowsOf(t, resp.StatusCode, string(body)); out.Routes == nil || len(out.Routes) != 0 {
		t.Errorf("routes: %v", out.Routes)
	}
}
