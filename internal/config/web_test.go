package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

func TestTheWebSection(t *testing.T) {
	example, err := os.ReadFile("../../deploy/partition.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const web = `
web:
  issuer: https://server:8443/realms/partition
  audience: partition
  client_id: app
  keys_url: https://server:8443/keys
  roles_claim: realm_access.roles
  admin_role: boss
  operator_role: hand
`
	load := func(section string) (*File, error) {
		return LoadMoved(writeFile(t, string(example)+section), flow.Builtin())
	}

	f, err := load("")
	if err != nil || f.Web != nil {
		t.Fatalf("without the section: %v %+v", err, f)
	}
	f, err = load(web)
	if err != nil {
		t.Fatal(err)
	}
	if f.Update != nil {
		t.Errorf("the update in the web app is on by itself: %+v", f.Update)
	}
	if on, err := load("\nupdate:\n  web: true\n"); err != nil || on.Update == nil || !on.Update.Web || on.Update.Auto {
		t.Errorf("update.web: %v", err)
	}
	if on, err := load("\nupdate:\n  auto: true\n"); err != nil || on.Update == nil || !on.Update.Auto || on.Update.Web {
		t.Errorf("update.auto: %v", err)
	}
	if off, err := load("\nupdate:\n  auto: false\n"); err != nil || off.Update == nil || off.Update.Auto {
		t.Errorf("update.auto false: %v", err)
	}
	if f.Web.Origin() != "https://server:8443" || f.Web.Roots != nil {
		t.Errorf("web = %+v, origin %q", f.Web, f.Web.Origin())
	}
	if f.Web.DocsURL != "https://gravionlabs.github.io/partition" {
		t.Errorf("docs url without the key = %q", f.Web.DocsURL)
	}
	if f.Web.PromptEditorRole != DefaultPromptEditorRole {
		t.Errorf("prompt editor role = %q", f.Web.PromptEditorRole)
	}
	ca := webauthtest.New(t).CAFile()
	if f, err = load(web + "  ca_file: " + ca + "\n"); err != nil || f.Web.Roots == nil {
		t.Fatalf("with a CA file: %v", err)
	}

	notPEM := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(notPEM, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := map[string]string{
		"web.ca_file":       web + "  ca_file: " + notPEM + "\n",
		"ca_file":           web + "  ca_file: missing.pem\n",
		"web.issuer":        strings.Replace(web, "issuer: https", "issuer: http", 1),
		"web.keys_url":      strings.Replace(web, "keys_url: https://server:8443", "keys_url: https://u:p@server", 1),
		"issuer":            strings.Replace(web, "server:8443/realms/partition\n", "server;x/\n", 1),
		"web.operator_role": strings.Replace(web, "operator_role: hand", "operator_role: boss", 1),
		"field secret":      web + "  secret: x\n",
		// Neither role alone changes a prompt.
		"web.prompt_editor_role": web + "  prompt_editor_role: boss\n",
	}
	for _, key := range []string{"issuer", "audience", "client_id", "keys_url", "roles_claim", "admin_role", "operator_role"} {
		lines := strings.SplitAfter(web, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "  "+key+":") {
				lines[i] = ""
			}
		}
		refused["web."+key+": is required"] = strings.Join(lines, "")
	}
	for want, section := range refused {
		if _, err := load(section); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestTheAddressOfTheDocumentation(t *testing.T) {
	example, err := os.ReadFile("../../deploy/partition.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(value string) (*File, error) {
		return LoadMoved(writeFile(t, string(example)+`
web:
  issuer: https://server:8443/realms/partition
  audience: partition
  client_id: app
  keys_url: https://server:8443/keys
  roles_claim: realm_access.roles
  admin_role: boss
  operator_role: hand
  docs_url:`+value+"\n"), flow.Builtin())
	}
	for value, want := range map[string]string{
		// An empty value switches the links off, however it is written.
		"": "", ` ""`: "", " ~": "",
		// With and without a slash at the end it is the same address.
		" https://docs.example/p": "https://docs.example/p", " https://docs.example/p/": "https://docs.example/p",
		" http://server:8080/": "http://server:8080",
	} {
		f, err := load(value)
		if err != nil || f.Web.DocsURL != want {
			t.Errorf("docs_url:%s: %v, want %q", value, err, want)
		}
	}
	for _, value := range []string{
		" javascript:alert(1)", " ftp://secret.example", " secret.example/p", " https:secret", " https://",
		" https://u:secret@docs.example", " https://docs.example/?secret", " https://docs.example/?",
		" https://docs.example/#secret", " https://docs.example/#", ` "https://docs.example/\x00secret"`,
		" [https://secret.example]", " {a: secret}",
	} {
		_, err := load(value)
		if err == nil || !strings.Contains(err.Error(), "web.docs_url:") {
			t.Errorf("docs_url:%s: %v", value, err)
		} else if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "alert") {
			t.Errorf("docs_url:%s: the message repeats the value: %v", value, err)
		}
	}
}

func TestTheAddressOfTheLogViewer(t *testing.T) {
	example, err := os.ReadFile("../../deploy/partition.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(line string) (*File, error) {
		return LoadMoved(writeFile(t, string(example)+`
web:
  issuer: https://server:8443/realms/partition
  audience: partition
  client_id: app
  keys_url: https://server:8443/keys
  roles_claim: realm_access.roles
  admin_role: boss
  operator_role: hand
`+line+"\n"), flow.Builtin())
	}
	for line, want := range map[string]string{
		"": "", `  log_viewer_url: ""`: "",
		"  log_viewer_url: https://server:8444":    "https://server:8444",
		"  log_viewer_url: https://server:8444/":   "https://server:8444",
		"  log_viewer_url: https://server/seq/":    "https://server/seq",
		"  log_viewer_url: https://[fd00::1]:8444": "https://[fd00::1]:8444",
	} {
		f, err := load(line)
		if err != nil || f.Web.LogViewerURL != want {
			t.Errorf("%q: %v, want %q", line, err, want)
		}
	}
	for _, value := range []string{
		"javascript:alert(1)", "http://server:8444", "secret.example", "https://",
		"https://u:secret@server", "https://server/?secret", "https://server/?",
		"https://server/#secret", "https://server/#", "https://secret host",
	} {
		_, err := load("  log_viewer_url: '" + value + "'")
		if err == nil || !strings.Contains(err.Error(), "web.log_viewer_url:") {
			t.Errorf("%q: %v", value, err)
		} else if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "alert") {
			t.Errorf("%q: the message repeats the value: %v", value, err)
		}
	}
}
