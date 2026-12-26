package config

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Web is the web section of partition.yaml: who the people are that sign in to
// the web app (ADR 0007). It holds no secret.
type Web struct {
	// Issuer is the iss of the access tokens, Audience the aud they must
	// contain.
	Issuer   string `yaml:"issuer"`
	Audience string `yaml:"audience"`
	// ClientID is the public client the app signs in with.
	ClientID string `yaml:"client_id"`
	// CLIClientID is the public client partition login signs in with, with
	// the device flow; without it nobody signs in at the command line.
	CLIClientID string `yaml:"cli_client_id"`
	// KeysURL is the address of the key set of the issuer.
	KeysURL string `yaml:"keys_url"`
	// CAFile holds the certificates that verify KeysURL; without it the roots
	// of the system do.
	CAFile string `yaml:"ca_file"`
	// RolesClaim names the claim that lists the roles, AdminRole and
	// OperatorRole the two roles in it.
	RolesClaim   string `yaml:"roles_claim"`
	AdminRole    string `yaml:"admin_role"`
	OperatorRole string `yaml:"operator_role"`
	// PromptEditorRole is the role that changes prompts; without the key it is
	// DefaultPromptEditorRole.
	PromptEditorRole string `yaml:"prompt_editor_role"`
	// LogViewerURL is the address of the pages of the log viewer, which the web
	// app links into; without a slash at its end once checked, empty without
	// the key.
	LogViewerURL string `yaml:"log_viewer_url"`
	// DocsURLKey is web.docs_url as written: a missing key and an empty value
	// mean different things.
	DocsURLKey yaml.Node `yaml:"docs_url"`

	// DocsURL is the address of the documentation the web app links into,
	// without a slash at its end; empty switches the links off.
	DocsURL string `yaml:"-"`

	// Roots are the certificates of CAFile; nil without one.
	Roots *x509.CertPool `yaml:"-"`
}

// DefaultPromptEditorRole is the name of the role of web.prompt_editor_role
// without the key.
const DefaultPromptEditorRole = "partition-prompt-editor"

// DefaultDocsURL is web.docs_url without the key: the public site.
const DefaultDocsURL = "https://gravionlabs.github.io/partition"

// hostAndPort is a host that may stand in a content security policy.
var hostAndPort = regexp.MustCompile(`^([A-Za-z0-9_.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?$`)

// Origin is the scheme, host and port of the issuer.
func (w *Web) Origin() string {
	u, err := url.Parse(w.Issuer)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// check checks the web section and reads the CA file; file is partition.yaml.
func (w *Web) check(file string) error {
	for _, f := range []struct{ key, value string }{
		{"issuer", w.Issuer}, {"audience", w.Audience}, {"client_id", w.ClientID}, {"keys_url", w.KeysURL},
		{"roles_claim", w.RolesClaim}, {"admin_role", w.AdminRole}, {"operator_role", w.OperatorRole},
	} {
		if f.value == "" {
			return fmt.Errorf("web.%s: is required", f.key)
		}
	}
	for _, f := range []struct{ key, value string }{{"issuer", w.Issuer}, {"keys_url", w.KeysURL}, {"log_viewer_url", w.LogViewerURL}} {
		// Only the log viewer can be empty here: it is optional.
		if f.value == "" {
			continue
		}
		u, err := url.Parse(f.value)
		// An empty query or fragment is one too.
		if err != nil || u.Scheme != "https" || !hostAndPort.MatchString(u.Host) ||
			u.User != nil || strings.ContainsAny(f.value, "?#") {
			// The value is not repeated: it may hold a password.
			return fmt.Errorf("web.%s: is not an https address without user, query and fragment", f.key)
		}
	}
	if w.AdminRole == w.OperatorRole {
		return errors.New("web.operator_role: is the same as web.admin_role")
	}
	if w.PromptEditorRole == "" {
		w.PromptEditorRole = DefaultPromptEditorRole
	}
	// Neither role alone changes a prompt.
	if w.PromptEditorRole == w.AdminRole || w.PromptEditorRole == w.OperatorRole {
		return errors.New("web.prompt_editor_role: is the same as web.admin_role or web.operator_role")
	}
	w.LogViewerURL = strings.TrimRight(w.LogViewerURL, "/")
	var err error
	if w.DocsURL, err = docsURL(w.DocsURLKey); err != nil {
		return err
	}
	if w.CAFile == "" {
		return nil
	}
	w.CAFile = expandHome(w.CAFile, file)
	data, err := os.ReadFile(w.CAFile)
	if err != nil {
		return fmt.Errorf("web.ca_file: %w", err)
	}
	w.Roots = x509.NewCertPool()
	if !w.Roots.AppendCertsFromPEM(data) {
		return fmt.Errorf("web.ca_file: %s holds no certificate in PEM", w.CAFile)
	}
	return nil
}

// docsURL reads web.docs_url: the default without the key, and empty for an
// empty value.
func docsURL(key yaml.Node) (string, error) {
	if key.Kind == 0 {
		return DefaultDocsURL, nil
	}
	if key.Kind == yaml.ScalarNode && (key.Tag == "!!null" || key.Value == "") {
		return "", nil
	}
	u, err := url.Parse(key.Value)
	// An empty query or fragment is one too.
	if key.Kind != yaml.ScalarNode || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || strings.ContainsAny(key.Value, "?#") {
		// The value is not repeated: it may hold a password.
		return "", errors.New("web.docs_url: is not an http or https address without user, query and fragment")
	}
	return strings.TrimRight(key.Value, "/"), nil
}
