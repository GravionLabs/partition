package docs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// The command of the guide writes a dated file with mode 0600 and keeps the
// newest 7, and a failed dump leaves the old ones as they are.
func TestTheBackupCommandOfTheGuide(t *testing.T) {
	page, err := os.ReadFile("configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(page), "\n## Backup\n\n```yaml\n")
	block, _, ok := strings.Cut(after, "\n```")
	var file struct {
		Backup struct {
			Command string `yaml:"command"`
		} `yaml:"backup"`
	}
	if err := yaml.Unmarshal([]byte(block), &file); err != nil || !ok || file.Backup.Command == "" {
		t.Fatalf("no command under ## Backup: %v", err)
	}

	dir, bin := t.TempDir(), t.TempDir()
	run := func(docker string) error {
		if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\n"+docker+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", "-c", file.Backup.Command)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		return cmd.Run()
	}
	other := "partition-before-update.dump"
	old := []string{other}
	for _, day := range []string{"01", "02", "03", "04", "05", "06", "07", "08"} {
		old = append(old, "partition-2020-01-"+day+"-030000.dump")
	}
	for _, name := range old {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := func() []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}

	before := strings.Join(files(), " ")
	if err := run("echo half; exit 1"); err == nil {
		t.Error("a failed dump ends with status 0")
	}
	if got := strings.Join(files(), " "); got != before {
		t.Errorf("after a failed dump: %s", got)
	}

	if err := run("echo dumped"); err != nil {
		t.Fatal(err)
	}
	names := files()
	// The newest 7 of the command, and the file that is not of it.
	if len(names) != 8 || names[0] != old[3] || names[len(names)-1] != other {
		t.Fatalf("files: %v", names)
	}
	newest := filepath.Join(dir, names[len(names)-2])
	data, err := os.ReadFile(newest)
	info, statErr := os.Stat(newest)
	if err != nil || statErr != nil || string(data) != "dumped\n" || info.Mode().Perm() != 0o600 {
		t.Errorf("%s: %q %v %v", newest, data, info, err)
	}
}
