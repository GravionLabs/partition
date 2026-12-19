package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidate(t *testing.T) {
	if err := (GitHub{Repositories: []string{"GravionLabs/partition", "a/b.c"}}).Validate(); err != nil {
		t.Error(err)
	}
	for _, repos := range [][]string{nil, {"partition"}, {"a/b/c"}, {"../b"}, {"a/b c"}, {"a/b", "A/B"}} {
		if err := (GitHub{Repositories: repos}).Validate(); err == nil {
			t.Errorf("%q was accepted", repos)
		}
	}
}

func TestReadSecret(t *testing.T) {
	dir := t.TempDir()
	secret, err := ReadSecret(write(t, filepath.Join(dir, "ok"), "s3cret\n", 0o600))
	if err != nil || string(secret) != "s3cret" {
		t.Errorf("secret = %q, %v", secret, err)
	}
	_, err = ReadSecret(write(t, filepath.Join(dir, "open"), "s3cret", 0o640))
	if err == nil || !strings.Contains(err.Error(), "want 0600") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("group readable: %v", err)
	}
	if _, err := ReadSecret(write(t, filepath.Join(dir, "empty"), "\n", 0o600)); err == nil {
		t.Error("an empty secret was accepted")
	}
	if _, err := ReadSecret(filepath.Join(dir, "none")); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestLoadApp(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	if _, err := LoadApp(getenv, home); err == nil {
		t.Error("no file and no variable was accepted")
	}
	file := filepath.Join(home, ".config", "gravionlabs", "deliver.json")
	write(t, file, `{"sessions":2,"app":{"appId":123,"keyFile":"~/k.pem"}}`, 0o600)
	app, err := LoadApp(getenv, home)
	if err != nil || app.ID != "123" || app.KeyFile != filepath.Join(home, "k.pem") {
		t.Errorf("app = %+v, %v", app, err)
	}
	write(t, filepath.Join(home, "xdg", "gravionlabs", "deliver.json"), `{"app":{"appId":"9","keyFile":"/k"}}`, 0o600)
	env["XDG_CONFIG_HOME"] = filepath.Join(home, "xdg")
	if app, err = LoadApp(getenv, home); err != nil || app != (App{ID: "9", KeyFile: "/k"}) {
		t.Errorf("XDG app = %+v, %v", app, err)
	}
	env["DELIVER_APP_ID"], env["DELIVER_APP_KEY_FILE"] = "7", "/env.pem"
	if app, err = LoadApp(getenv, home); err != nil || app != (App{ID: "7", KeyFile: "/env.pem"}) {
		t.Errorf("env app = %+v, %v", app, err)
	}
	delete(env, "DELIVER_APP_ID")
	for _, content := range []string{`{}`, `{"app":{"appId":"9","keyCommand":"cat k"}}`, `{`} {
		write(t, filepath.Join(home, "xdg", "gravionlabs", "deliver.json"), content, 0o600)
		if _, err := LoadApp(getenv, home); err == nil {
			t.Errorf("%s was accepted", content)
		}
	}
}
