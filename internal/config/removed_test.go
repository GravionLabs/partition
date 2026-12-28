package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestARemovedKeyIsRefusedWithItsNameAndThePage(t *testing.T) {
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
