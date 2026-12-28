package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The realm changes only after its database is saved.
func TestKeycloakIsSavedBeforeTheSecondFactorIsRequired(t *testing.T) {
	services := keycloakServices(t)
	if !strings.Contains(services["second-factor"], "realm-backup:\n        condition: service_completed_successfully\n") {
		t.Error("the change does not wait for the backup")
	}
	for _, name := range []string{"realm-backup", "second-factor"} {
		if !strings.Contains(services[name], `profiles: ["second-factor"]`) {
			t.Errorf("`up` would run %s", name)
		}
	}
	if !strings.Contains(services["realm-backup"], "create_host_path: false") {
		t.Error("a missing directory of the backup would be made by Docker")
	}
	if !strings.Contains(readFile(t, ".env.example"), "\n# KEYCLOAK_BACKUP_DIR=\n") {
		t.Error(".env.example should name KEYCLOAK_BACKUP_DIR")
	}
}

// The script runs here with a pg_dump that stands for the one of its container.
func TestKeycloakBackupRefusesWithoutADump(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the script uses the tools of its Linux container")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	const write = `for a; do case $a in --file=*) echo dump >"${a#--file=}" ;; esac; done`
	for name, c := range map[string]struct {
		pgDump string
		dir    string
		want   bool
	}{
		"a dump":                  {write, "", true},
		"pg_dump fails":           {write + "; exit 1", "", false},
		"an empty dump":           {"exit 0", "", false},
		"a directory that is not": {write, "missing", false},
	} {
		bin, dir := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "pg_dump"), []byte("#!/bin/sh\n"+c.pgDump+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		run := func() (string, error) {
			cmd := exec.Command("sh", "keycloak/realm-backup.sh")
			cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "BACKUP_DIR=" + filepath.Join(dir, c.dir)}
			out, err := cmd.CombinedOutput()
			return string(out), err
		}
		out, err := run()
		if (err == nil) != c.want {
			t.Errorf("%s: succeeded = %v, want %v: %s", name, err == nil, c.want, out)
		}
		if c.want {
			// A second backup keeps the first.
			if out, err := run(); err != nil {
				t.Errorf("%s, again: %v: %s", name, err, out)
			}
		}
		files, err := filepath.Glob(filepath.Join(dir, "*"))
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 2}[c.want]; len(files) != want {
			t.Errorf("%s: files %q, want %d", name, files, want)
		}
		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil || !strings.HasSuffix(file, ".dump") || info.Mode().Perm() != 0o600 || info.Size() == 0 {
				t.Errorf("%s: %s is no dump of mode 0600: %v", name, file, err)
			}
		}
	}
}
