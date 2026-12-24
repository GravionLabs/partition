package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestBackup(t *testing.T) {
	const valid = "repos: [{repo: a/b, base: main, user: owner}]\nflows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	for name, tc := range map[string]struct{ section, command, want string }{
		"none":    {"", "", ""},
		"command": {"backup: {command: pg_dump > dump}\n", "pg_dump > dump", ""},
		"empty":   {"backup: {command: ' '}\n", "", "backup.command"},
		"unknown": {"backup: {cmd: x}\n", "", "field cmd not found"},
	} {
		path := filepath.Join(t.TempDir(), "partition.yaml")
		if err := os.WriteFile(path, []byte(valid+tc.section), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := LoadMoved(path, flow.Builtin())
		switch {
		case tc.want != "":
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: %v", name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", name, err)
		case (f.Backup == nil) != (tc.command == "") || f.Backup != nil && f.Backup.Command != tc.command:
			t.Errorf("%s: %+v", name, f.Backup)
		case f.Dir() != filepath.Dir(path):
			t.Errorf("%s: directory %s", name, f.Dir())
		}
	}
}
