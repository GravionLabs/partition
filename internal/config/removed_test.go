package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestARemovedKeyIsRefusedWithItsNameAndThePage(t *testing.T) {
	flowWith := func(keys string) string {
		return "flows: {standard: {flow: default, " + keys + "}}\nroutes: [{policy: standard}]\n"
	}
	const rest = "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	for name, tt := range map[string]struct{ content, key string }{
		"of a repository that stays in the file": {fileOnly + "  o/c: {release: {faults: propose}}\n", "repositories.o/c.release.faults"},
		"without a value":                        {fileOnly + "  o/c: {release: {faults: }}\n", "repositories.o/c.release.faults"},
		"the section that held only it":          {fileOnly + "  o/c: {release: {}}\n", "repositories.o/c.release:"},
		"of a repository to import":              {withRelease(t, "{faults: release}"), "repos[0].release.faults"},
		"the kind of task":                       {validFile + "tasks:\n  answer: {prompt: prompts/implement.md}\n", "tasks.answer"},
		"code scanning of the list": {
			"repos: [{repo: a/b, base: main, user: u, code_scanning: {days: 3}}]\n" + rest,
			"repos[0].code_scanning:",
		},
		"secret scanning without a value": {
			"repos:\n  - {repo: a/b, base: main, user: u}\n  - {repo: a/c, base: main, user: u, secret_scanning: }\n" + rest,
			"repos[1].secret_scanning:",
		},
		"secret scanning of the section repositories": {
			"repositories: {a/b: {secret_scanning: true}}\n" + rest,
			"repositories.a/b.secret_scanning:",
		},
		"gates of a flow":   {flowWith("gates: [checks-green]"), "flows.standard.gates:"},
		"steps of a flow":   {flowWith("steps: {review: off}"), "flows.standard.steps:"},
		"no value":          {flowWith("steps: "), "flows.standard.steps:"},
		"pictures":          {flowWith("pictures: [web/]"), "flows.standard.pictures:"},
		"reproduction":      {flowWith("reproduction: required"), "flows.standard.reproduction:"},
		"several of a flow": {flowWith("reproduction: required, gates: []"), "flows.standard.gates, flows.standard.reproduction:"},
		"the revert of a red base": {
			"repos: [{repo: a/b, base: main, user: u, red_base_revert: true, red_base_revert_after: 90}]\n" + rest,
			"repos[0].red_base_revert, repos[0].red_base_revert_after:",
		},
		"the revert of a red base of the section repositories": {
			"repositories: {a/b: {red_base_revert: false}}\n" + rest, "repositories.a/b.red_base_revert:",
		},
		"the client of the command line": {validFile + "web:\n  cli_client_id: partition-cli\n", "web.cli_client_id"},
	} {
		path := writeFile(t, tt.content)
		for load, read := range map[string]func(string, *flow.Registry) (*File, error){"Load": Load, "LoadMoved": LoadMoved} {
			_, err := read(path, flow.Builtin())
			if err == nil || !strings.Contains(err.Error(), tt.key) || !strings.Contains(err.Error(), "docs/updating.md") {
				t.Errorf("%s of a key %s: err = %v", load, name, err)
			}
		}
	}
}

// What the store still holds of a removed part has no effect and refuses
// nothing.
func TestTheStoredLimitsOfARemovedKindOfTaskAreIgnored(t *testing.T) {
	f, err := Load(writeFile(t, fileOnly), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	budget := 2
	held, err := f.WithStored(Stored{
		Repos: []Repo{{Repo: "o/a", Base: "main", User: "u"}},
		Tasks: map[string]protocol.TaskLimits{"answer": {Budget: &budget}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := held.TaskPolicy("o/a", flow.KindAcceptance)
	if err != nil || p.Budget != flow.DefaultTaskBudget {
		t.Errorf("budget %d, %v", p.Budget, err)
	}
}

// The settings of the store are read without the removed keys, and what is
// handed out does not have them.
func TestARemovedKeyOfAStoredSettingIsIgnored(t *testing.T) {
	var limits protocol.FlowLimits
	stored := json.RawMessage(`{"budget":3,"gates":[],"steps":{},"pictures":["web/"],"reproduction":"required"}`)
	if err := json.Unmarshal(stored, &limits); err != nil {
		t.Fatal(err)
	}
	f := withLimits(t, map[string]protocol.FlowLimits{"standard": limits})
	if _, _, p, err := f.Route("acme/shop", nil); err != nil || p.Budget != 3 {
		t.Errorf("policy %+v, %v", p, err)
	}
	if got := DropRemovedLimits(stored); string(got) != `{"budget":3}` {
		t.Errorf("handed out %s", got)
	}

	var held Repo
	repo := json.RawMessage(`{"base":"main","red_base_issues":true,"red_base_revert":true,"red_base_revert_after":90}`)
	if err := json.Unmarshal(repo, &held); err != nil || held.Base != "main" || !held.RedBaseIssues {
		t.Errorf("repository %+v, %v", held, err)
	}
	if got := DropRemovedKeys(repo); string(got) != `{"base":"main","red_base_issues":true}` {
		t.Errorf("handed out %s", got)
	}
}
