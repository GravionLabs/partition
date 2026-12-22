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
	shared := write(t, filepath.Join(home, "shared.json"), `{"sessions":2,"app":{"appId":123,"keyFile":"~/k.pem"}}`, 0o600)
	keys := GitHub{AppID: "5", AppKeyFile: "/keys.pem"}

	for name, tt := range map[string]struct {
		env    map[string]string
		github GitHub
		want   App
	}{
		"keys":        {nil, keys, App{"5", "/keys.pem", "github.app_key_file"}},
		"shared file": {nil, GitHub{AppConfig: shared}, App{"123", filepath.Join(home, "k.pem"), "github.app_config"}},
		"variables":   {map[string]string{EnvAppID: "7", EnvAppKeyFile: "~/env.pem"}, keys, App{"7", filepath.Join(home, "env.pem"), EnvAppKeyFile}},
		"variables without the shared file": {map[string]string{EnvAppID: "7", EnvAppKeyFile: "/env.pem"},
			GitHub{AppConfig: "/none"}, App{"7", "/env.pem", EnvAppKeyFile}},
		"one variable": {map[string]string{EnvAppID: "7"}, keys, App{"7", "/keys.pem", "github.app_key_file"}},
	} {
		env = tt.env
		if app, err := LoadApp(getenv, home, tt.github); err != nil || app != tt.want {
			t.Errorf("%s: %+v, %v; want %+v", name, app, err, tt.want)
		}
	}
}

func TestLoadAppHasNoDefault(t *testing.T) {
	home := t.TempDir()
	// Neither the old default file nor the old variables count.
	write(t, filepath.Join(home, ".config", "gravionlabs", "deliver.json"), `{"app":{"appId":"9","keyFile":"/k"}}`, 0o600)
	env := map[string]string{"DELIVER_APP_ID": "9", "DELIVER_APP_KEY_FILE": "/k", "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	getenv := func(k string) string { return env[k] }
	for _, c := range []GitHub{{}, {AppID: "1"}, {AppKeyFile: "/k"}} {
		_, err := LoadApp(getenv, home, c)
		if err == nil {
			t.Errorf("%+v was accepted", c)
			continue
		}
		for _, key := range []string{"github.app_id", "github.app_key_file", EnvAppID, EnvAppKeyFile} {
			if !strings.Contains(err.Error(), key) {
				t.Errorf("%+v: %v does not name %s", c, err, key)
			}
		}
	}
	for _, content := range []string{`{}`, `{"app":{"appId":null,"keyFile":"/k"}}`, `{"app":{"appId":"9","keyCommand":"cat k"}}`, `{`} {
		file := write(t, filepath.Join(home, "bad.json"), content, 0o600)
		if _, err := LoadApp(getenv, home, GitHub{AppConfig: file}); err == nil {
			t.Errorf("%s was accepted", content)
		}
	}
}

func TestLoadAppNeverShowsAKey(t *testing.T) {
	const key = "-----BEGIN RSA PRIVATE KEY-----\nMIIsecret\n-----END RSA PRIVATE KEY-----\n"
	for _, value := range []string{key, strings.ReplaceAll(key, "\n", " "), "MIIsecret\nMIIsecret"} {
		_, err := LoadApp(func(string) string { return "" }, t.TempDir(), GitHub{AppID: "1", AppKeyFile: value})
		if err == nil || strings.Contains(err.Error(), "MIIsecret") || !strings.Contains(err.Error(), "github.app_key_file") {
			t.Errorf("a key as a path: %v", err)
		}
	}
}

func TestReadKey(t *testing.T) {
	dir := t.TempDir()
	app := App{KeyFile: write(t, filepath.Join(dir, "ok"), "MIIsecret\n", 0o600)}
	if key, err := app.ReadKey(); err != nil || string(key) != "MIIsecret\n" {
		t.Errorf("key = %q, %v", key, err)
	}
	for _, mode := range []os.FileMode{0o640, 0o604} {
		app.KeyFile = write(t, filepath.Join(dir, "open"), "MIIsecret", mode)
		_, err := app.ReadKey()
		if err == nil || !strings.Contains(err.Error(), "want 0600") || strings.Contains(err.Error(), "MIIsecret") {
			t.Errorf("mode %04o: %v", mode, err)
		}
	}
}
