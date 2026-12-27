package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestAFileWithARemovedKeyIsRefused(t *testing.T) {
	t.Parallel()
	const rest = "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	for name, c := range map[string]struct{ content, want string }{
		"code scanning": {
			"repos: [{repo: a/b, base: main, user: u, code_scanning: {days: 3}}]\n" + rest,
			"repos[0].code_scanning: partition no longer has this key",
		},
		"secret scanning without a value": {
			"repos:\n  - {repo: a/b, base: main, user: u}\n  - {repo: a/c, base: main, user: u, secret_scanning: }\n" + rest,
			"repos[1].secret_scanning: partition no longer has this key",
		},
		"the section repositories": {
			"repositories: {a/b: {secret_scanning: true}}\n" + rest,
			"repositories.a/b.secret_scanning: partition no longer has this key",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, c.content)
			for _, load := range []func(string, *flow.Registry) (*File, error){Load, LoadMoved} {
				_, err := load(path, flow.Builtin())
				if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "docs/updating.md") {
					t.Errorf("err = %v, want %q and docs/updating.md", err, c.want)
				}
			}
		})
	}
}
