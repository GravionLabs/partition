package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

const validFile = `request_timeout: 45s
github:
  app_config: app.json
  webhook_secret_file: ~/secret
  reconcile: 1m
repos:
  - {repo: GravionLabs/delivery-sandbox, base: release/next, user: owner}
  - {repo: GravionLabs/other, base: main, user: second}
flows:
  standard:
    flow: default
  careful:
    flow: default
    roles:
      implement: {prompt: prompts/implement.md, tier: strong}
      review: {harness: codex}
      fix: {}
    budget: 3
    gates: [checks-green]
    merge_method: rebase
    checks_timeout_minutes: 15
    base_timeout_minutes: 45
routes:
  - {repo: gravionlabs/OTHER, policy: careful}
  - {policy: standard}
`

// reposFile has repos as its only moved key.
const reposFile = `repos: [{repo: owner/repo, base: main, user: owner}]
flows: {standard: {flow: default}}
routes: [{policy: standard}]
`

// writeFile writes partition.yaml and the prompt it names.
func writeFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "prompts", "implement.md"), "Do {repo}#{item}.", 0o600)
	write(t, filepath.Join(dir, "prompts", "empty.md"), "\n", 0o600)
	return write(t, filepath.Join(dir, "partition.yaml"), content, 0o600)
}

func TestLoad(t *testing.T) {
	path := writeFile(t, validFile)
	f, err := LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(f.RequestTimeout) != 45*time.Second || time.Duration(f.GitHub.Reconcile) != time.Minute {
		t.Errorf("durations %v %v", f.RequestTimeout, f.GitHub.Reconcile)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if f.GitHub.AppConfig != filepath.Join(filepath.Dir(path), "app.json") || f.GitHub.WebhookSecretFile != filepath.Join(home, "secret") {
		t.Errorf("github %+v", f.GitHub)
	}
	if got := f.Repositories(); !slices.Equal(got, []string{"GravionLabs/delivery-sandbox", "GravionLabs/other"}) {
		t.Errorf("repositories %v", got)
	}

	name, _, p, err := f.Route("GravionLabs/delivery-sandbox", nil)
	if err != nil {
		t.Fatal(err)
	}
	if name != "default" || p.User != "owner" || p.Base != "release/next" || p.Budget != 5 || p.MergeMethod != "squash" ||
		p.ChecksTimeoutMinutes != 60 || p.BaseTimeoutMinutes != 120 || p.Roles != nil || p.Prompt("implement") != flow.DefaultPrompts()["implement"] {
		t.Errorf("default route %s %+v", name, p)
	}
	_, _, p, err = f.Route("GravionLabs/other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.User != "second" || p.Base != "main" || p.Budget != 3 || p.MergeMethod != "rebase" || p.ChecksTimeoutMinutes != 15 || p.BaseTimeoutMinutes != 45 ||
		p.Prompt("implement") != "Do {repo}#{item}." || p.Prompt("review") != flow.DefaultPrompts()["review"] ||
		!slices.Equal(p.Gates, []string{"checks-green"}) || len(p.Roles) != 2 ||
		p.Roles["implement"] != (flow.RoleOverride{Tier: "strong"}) || p.Roles["review"] != (flow.RoleOverride{Harness: "codex"}) {
		t.Errorf("first matching route %+v", p)
	}
	if _, _, _, err := f.Route("GravionLabs/unlisted", nil); err == nil {
		t.Error("an unlisted repository has a route")
	}
}

func TestGitHubReader(t *testing.T) {
	for value, want := range map[string]string{"": "rest", "rest": "rest", "pinax": "pinax"} {
		content := validFile
		if value != "" {
			content = strings.Replace(validFile, "  reconcile: 1m\n", "  reconcile: 1m\n  reader: "+value+"\n", 1)
		}
		f, err := LoadMoved(writeFile(t, content), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		if f.GitHub.Reader != want {
			t.Errorf("reader %q gives %q, want %q", value, f.GitHub.Reader, want)
		}
	}
}

func TestStepsOff(t *testing.T) {
	for value, want := range map[string][]string{"off": {"review"}, "on": nil} {
		content := strings.Replace(validFile, "    budget: 3\n", "    budget: 3\n    steps: {review: "+value+"}\n", 1)
		f, err := LoadMoved(writeFile(t, content), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		_, _, p, err := f.Route("GravionLabs/other", nil)
		if err != nil || !slices.Equal(p.StepsOff, want) {
			t.Errorf("review: %s gives %v, %v; want %v", value, p.StepsOff, err, want)
		}
		if _, _, p, err := f.Route("GravionLabs/delivery-sandbox", nil); err != nil || p.StepsOff != nil {
			t.Errorf("another policy has steps off: %v, %v", p.StepsOff, err)
		}
	}
}

// The step and the role repair are set like the others.
func TestTheRepairIsConfigured(t *testing.T) {
	file := writeFile(t, strings.Replace(validFile, "    budget: 3\n", "    budget: 3\n    steps: {repair: off}\n", 1))
	f, err := LoadMoved(file, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, p, err := f.Route("GravionLabs/other", nil); err != nil || !slices.Equal(p.StepsOff, []string{"repair"}) {
		t.Errorf("steps off %v, %v", p.StepsOff, err)
	}
	if _, _, p, err := f.Route("GravionLabs/delivery-sandbox", nil); err != nil || p.StepsOff != nil || !strings.Contains(p.Prompt("repair"), "gh run rerun") {
		t.Errorf("policy %+v, %v, want the repair with its prompt", p, err)
	}

	content := strings.Replace(validFile, "    roles:\n", "    roles:\n      repair: {prompt: repair.md, tier: standard}\n", 1)
	file = writeFile(t, content)
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "repair.md"), []byte("Look at {findings}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err = LoadMoved(file, flow.Builtin()); err != nil {
		t.Fatal(err)
	}
	if _, _, p, err := f.Route("GravionLabs/other", nil); err != nil || p.Prompt("repair") != "Look at {findings}" || p.Roles["repair"].Tier != "standard" {
		t.Errorf("policy %+v, %v", p, err)
	}
}

func TestTheFirstRouteWins(t *testing.T) {
	f, err := LoadMoved(writeFile(t, strings.Replace(validFile, "  - {repo: gravionlabs/OTHER", "  - {policy: standard}\n  - {repo: gravionlabs/OTHER", 1)), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, p, err := f.Route("GravionLabs/other", nil); err != nil || p.Budget != 5 {
		t.Errorf("policy %+v, %v; want that of the first route", p, err)
	}
}

// A route with a label applies to an item whose issue has the label at
// acceptance, compared without case, and the first matching route wins.
func TestRouteByLabel(t *testing.T) {
	content := strings.Replace(validFile, "routes:\n", "routes:\n  - {policy: careful, label: Bug}\n", 1)
	f, err := LoadMoved(writeFile(t, content), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		repo   string
		labels []string
		budget int
	}{
		{"labelled", "GravionLabs/delivery-sandbox", []string{"ready", "bug"}, 3},
		{"other case", "GravionLabs/delivery-sandbox", []string{"BUG"}, 3},
		{"unlabelled", "GravionLabs/delivery-sandbox", []string{"ready"}, 5},
		{"no labels", "GravionLabs/delivery-sandbox", nil, 5},
		{"other repository without the label", "GravionLabs/other", nil, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, p, err := f.Route(tt.repo, tt.labels)
			if err != nil || p.Budget != tt.budget {
				t.Errorf("budget %d, %v; want %d", p.Budget, err, tt.budget)
			}
		})
	}
}

func TestRouteByLabelNeedsADefault(t *testing.T) {
	content := strings.Replace(validFile, "  - {policy: standard}\n", "  - {policy: standard, label: bug}\n", 1)
	if _, err := LoadMoved(writeFile(t, content), flow.Builtin()); err == nil || !strings.Contains(err.Error(), "a default") {
		t.Errorf("err = %v, want the default route still required", err)
	}
}

// A route may name the second flow; its policy has only what that flow has.
func TestRouteToDraft(t *testing.T) {
	draft := func(extra string) string {
		content := strings.Replace(validFile, "routes:\n", "  sketch:\n    flow: draft\n"+extra+"routes:\n  - {label: draft, policy: sketch}\n", 1)
		return writeFile(t, content)
	}
	f, err := LoadMoved(draft("    budget: 2\n    roles:\n      implement: {tier: strong}\n"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	name, _, p, err := f.Route("GravionLabs/delivery-sandbox", []string{"ready", "Draft"})
	if err != nil || name != "draft" || p.Budget != 2 || p.User != "owner" || p.Roles["implement"].Tier != "strong" {
		t.Errorf("labelled: %s %+v, %v", name, p, err)
	}
	if name, _, _, err := f.Route("GravionLabs/delivery-sandbox", []string{"ready"}); err != nil || name != "default" {
		t.Errorf("unlabelled: %s, %v", name, err)
	}
	for _, tt := range []struct{ name, extra, want string }{
		{"step", "    steps: {review: off}\n", `flows.sketch.steps.review: flow draft has no optional step "review"`},
		{"role", "    roles:\n      review: {tier: strong}\n", `flows.sketch.roles.review: flow draft has no role "review"; its roles are [implement]`},
		{"gate", "    gates: [checks-green]\n", `flows.sketch.gates[0]: flow draft has no gate "checks-green"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := LoadMoved(draft(tt.extra), flow.Builtin()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestLoadRefuses(t *testing.T) {
	// Each case replaces the first occurrence of old in the valid file.
	tests := []struct {
		name, old, new, want string
	}{
		{"unknown field", "request_timeout", "request_timeot", "field request_timeot not found"},
		{"duration", "45s", "soon", "a duration is a string"},
		{"unknown ingress", "reconcile: 1m", "ingress: webhook", `github.ingress: "webhook" is not reader or deliveries`},
		{"ingress and a webhook", "reconcile: 1m", "ingress: deliveries", "github.ingress: is not allowed together with github.webhook_secret_file"},
		{"an interval without the log", "reconcile: 1m", "deliveries_every: 5s", "github.deliveries_every: needs github.ingress: deliveries"},
		{"unknown reader", "reconcile: 1m", "reader: graphql", `github.reader: "graphql" is not rest or pinax`},
		{"negative duration", "45s", "-1s", "is not positive"},
		{"two documents", "request_timeout: 45s", "request_timeout: 45s\n---", "more than one YAML document"},
		{"steps as a list", "    flow: default\n    roles", "    flow: default\n    steps: [review]\n    roles", "cannot unmarshal"},
		{"a step that is not optional", "    flow: default\n    roles", "    flow: default\n    steps: {implement: off}\n    roles", `flows.careful.steps.implement: flow default has no optional step "implement"; its optional steps are [review repair]`},
		{"a step neither on nor off", "    flow: default\n    roles", "    flow: default\n    steps: {review: maybe}\n    roles", `flows.careful.steps.review: "maybe" is not on or off; the optional steps are [review repair]`},
		{"unknown flow", "flow: default", "flow: waterfall", `.flow: no flow "waterfall"`},
		{"no flow", "    flow: default\n  careful", "    budget: 1\n  careful", `flows.standard.flow: no flow ""`},
		{"unknown role", "fix: {}", "deploy: {}", `flows.careful.roles.deploy: flow default has no role "deploy"`},
		{"unknown gate", "[checks-green]", "[checks-green, tests]", `flows.careful.gates[1]: no gate "tests"`},
		{"missing prompt", "prompts/implement.md", "prompts/none.md", "flows.careful.roles.implement.prompt: open"},
		{"empty prompt", "prompts/implement.md", "prompts/empty.md", "flows.careful.roles.implement.prompt:"},
		{"budget", "budget: 3", "budget: 0", "flows.careful.budget: 0 is not from 1"},
		{"conflict budget", "budget: 3", "conflict_budget: 0", "flows.careful.conflict_budget: 0 is not from 1"},
		{"merge method", "rebase", "octopus", `flows.careful.merge_method: "octopus"`},
		{"checks timeout", "checks_timeout_minutes: 15", "checks_timeout_minutes: -1", "flows.careful.checks_timeout_minutes: -1"},
		{"base timeout", "base_timeout_minutes: 45", "base_timeout_minutes: 0", "flows.careful.base_timeout_minutes: 0 is not from 1"},
		{"repository", "GravionLabs/other,", "other,", `repos[1].repo: "other" is not a repository`},
		{"dot repository", "GravionLabs/other,", "../other,", "repos[1].repo"},
		{"repository twice", "GravionLabs/other,", "gravionlabs/Delivery-Sandbox,", "is listed twice"},
		{"no base", "base: main, ", "", "repos[1].base: is required"},
		{"no user", ", user: second", "", "repos[1].user: is required"},
		{"unknown policy", "policy: careful", "policy: fast", `routes[0].policy: no entry "fast" in flows`},
		{"no default", "  - {policy: standard}\n", "", "routes: a default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(validFile, tt.old) {
				t.Fatalf("the valid file lacks %q", tt.old)
			}
			path := writeFile(t, strings.Replace(validFile, tt.old, tt.new, 1))
			_, err := LoadMoved(path, flow.Builtin())
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Errorf("err = %v, want the file and %q", err, tt.want)
			}
		})
	}
	for name, content := range map[string]string{"empty": "", "no flows": "repos: [{repo: a/b, base: main, user: u}]\n"} {
		if _, err := LoadMoved(writeFile(t, content), flow.Builtin()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := LoadMoved(filepath.Join(t.TempDir(), "none.yaml"), flow.Builtin()); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestCheckUsers(t *testing.T) {
	path := writeFile(t, validFile)
	f, err := LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	all := func(context.Context, string) (bool, error) { return true, nil }
	if err := f.CheckUsers(ctx, all); err != nil {
		t.Error(err)
	}
	err = f.CheckUsers(ctx, func(_ context.Context, name string) (bool, error) { return name == "owner", nil })
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), `repos[1].user: there is no user "second"`) {
		t.Errorf("unknown user: %v", err)
	}
	down := errors.New("database down")
	if err := f.CheckUsers(ctx, func(context.Context, string) (bool, error) { return false, down }); !errors.Is(err, down) {
		t.Errorf("err = %v", err)
	}
}

func TestTheExampleFileLoads(t *testing.T) {
	f, err := Load("../../deploy/partition.example.yaml", flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	// The repositories are in the store.
	if f, err = f.WithStored(Stored{Repos: []Repo{{Repo: "acme/shop", Base: "release/next", User: "alice"}}}); err != nil {
		t.Fatal(err)
	}
	name, _, p, err := f.Route("acme/shop", nil)
	if err != nil || name != "default" || p.User != "alice" || p.Base != "release/next" {
		t.Errorf("route %s %+v, %v", name, p, err)
	}
	// The limits are in the store, so the file sets none.
	if len(f.FlowLimits()) != 0 || p.Pictures != nil {
		t.Errorf("limits %+v, pictures %q; want none", f.FlowLimits(), p.Pictures)
	}
}

func TestLoadGitHubApp(t *testing.T) {
	const rest = "repos: [{repo: a/b, base: main, user: owner}]\nflows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// The app id may be written as a number.
	path := writeFile(t, rest+"github: {app_id: 123456, app_key_file: keys/app.pem}\n")
	f, err := LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if f.GitHub.AppID != "123456" || f.GitHub.AppKeyFile != filepath.Join(filepath.Dir(path), "keys", "app.pem") {
		t.Errorf("github %+v", f.GitHub)
	}
	f, err = LoadMoved(writeFile(t, rest+"github: {app_id: \"1\", app_key_file: ~/app.pem}\n"), flow.Builtin())
	if err != nil || f.GitHub.AppKeyFile != filepath.Join(home, "app.pem") {
		t.Errorf("home: %+v, %v", f, err)
	}
	for _, keys := range []string{"app_id: 1", "app_key_file: k", "app_id: 1, app_key_file: k"} {
		_, err := LoadMoved(writeFile(t, rest+"github: {app_config: app.json, "+keys+"}\n"), flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "github.app_config") {
			t.Errorf("app_config with %s: %v", keys, err)
		}
	}
}

// Both labels of a report route to the flow, whose roles take a prompt, tier
// and harness like those of any other.
func TestRouteToReport(t *testing.T) {
	entry := func(extra string) string {
		content := strings.Replace(validFile, "routes:\n", "  answers:\n    flow: report\n"+extra+
			"routes:\n  - {label: flow:research, policy: answers}\n  - {label: flow:review, policy: answers}\n", 1)
		return writeFile(t, content)
	}
	f, err := LoadMoved(entry("    roles:\n      check-report: {tier: standard}\n"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"flow:research", "flow:review"} {
		name, _, p, err := f.Route("GravionLabs/delivery-sandbox", []string{label})
		if err != nil || name != "report" || p.Prompt("research") == "" || p.Prompt("review-app") == "" ||
			p.Prompt("check-report") == "" || p.Roles["check-report"].Tier != "standard" {
			t.Errorf("%s: %s %+v, %v", label, name, p.Roles, err)
		}
	}
	want := `flows.answers.roles.implement: flow report has no role "implement"`
	if _, err := LoadMoved(entry("    roles:\n      implement: {tier: strong}\n"), flow.Builtin()); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}
