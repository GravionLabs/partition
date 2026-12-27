package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSessionApp(t *testing.T) {
	app, err := LoadSessionApp("/home/x", GitHub{})
	if app != nil || err != nil {
		t.Errorf("without one: %v, %v", app, err)
	}
	app, err = LoadSessionApp("/home/x", GitHub{SessionAppID: "2", SessionAppKeyFile: "~/s.pem"})
	if err != nil || app.ID != "2" || app.KeyFile != filepath.Join("/home/x", "s.pem") {
		t.Errorf("app %v, %v", app, err)
	}
	for _, c := range []GitHub{
		{SessionAppID: "2"}, {SessionAppKeyFile: "/s.pem"},
		{SessionAppID: "2", SessionAppKeyFile: "-----BEGIN MIIsecret"},
	} {
		if _, err := LoadSessionApp("/home/x", c); err == nil || strings.Contains(err.Error(), "MIIsecret") {
			t.Errorf("%+v: %v", c.SessionAppID, err)
		}
	}
}
