package deploy

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/signin"
)

var (
	setsUp = []string{"password", "otp setup"}
	enters = []string{"password", "otp"}
)

// decoded reads the JSON of an answer of kcadm.sh.
func (s standIn) decoded(into any, args ...string) {
	s.t.Helper()
	out := s.kc(args...)
	start := strings.IndexAny(out, "[{")
	if start < 0 {
		s.t.Fatalf("%v: %s", args, out)
	}
	if err := json.Unmarshal([]byte(out[start:]), into); err != nil {
		s.t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func (s standIn) account(name string) *person {
	s.t.Helper()
	who := &person{username: name, password: "password-of-" + name}
	s.kc("create", "users", "-r", "partition", "-s", "username="+name, "-s", "enabled=true",
		"-s", "email="+name+"@partition.invalid", "-s", "firstName="+name, "-s", "lastName=Account")
	s.kc("set-password", "-r", "partition", "--username", name, "--new-password", who.password)
	s.kc("add-roles", "-r", "partition", "--uusername", name, "--rolename", "partition-operator")
	return who
}

// signsIn signs in with a password and expects to be asked for exactly that,
// and to get in with the role of an operator.
func signsIn(t *testing.T, who *person, want []string) {
	t.Helper()
	claims, page, asked := signInAs(t, "", who)
	if !slices.Equal(asked, want) {
		t.Fatalf("%s was asked for %q, want %q:\n%s", who.username, asked, want, page)
	}
	if claims == nil || !slices.Equal(rights(claims), []string{"partition-operator"}) {
		t.Fatalf("%s is not signed in as an operator: %v\n%s", who.username, claims, page)
	}
}

// refused: without a fitting second factor there is no code for the app.
func refused(t *testing.T, who person, want []string) {
	t.Helper()
	claims, page, asked := signInAs(t, "", &who)
	if claims != nil || !slices.Equal(asked, want) {
		t.Fatalf("%s: signed in = %v, asked for %q, want no sign-in and %q:\n%s",
			who.username, claims != nil, asked, want, page)
	}
}

// secondFactor runs second-factor.sh as the compose service does, without the
// backup, which has a test of its own.
func (s standIn) secondFactor() {
	s.t.Helper()
	out, err := s.compose("", "exec", "-T", "-e", "KC_CLI_PASSWORD=standin-admin", "-e", "KC_SERVER="+standInAddress,
		"keycloak", "bash", "/second-factor.sh", "standin-admin")
	if err != nil || !strings.Contains(out, "needs a one-time password") {
		s.t.Fatalf("second-factor.sh: %v\n%s", err, out)
	}
}

// oldRealm replaces the realm with one of the file as it was: without a flow of
// its own.
func (s standIn) oldRealm() {
	s.t.Helper()
	var realm map[string]any
	raw := strings.ReplaceAll(readFile(s.t, "keycloak/realm-partition.json"), "${PARTITION_WEB_URL}",
		strings.TrimSuffix(standInWeb, "/"))
	if err := json.Unmarshal([]byte(raw), &realm); err != nil {
		s.t.Fatal(err)
	}
	delete(realm, "browserFlow")
	delete(realm, "authenticationFlows")
	old, err := json.Marshal(realm)
	if err != nil {
		s.t.Fatal(err)
	}
	s.kc("delete", "realms/partition")
	out, err := s.compose(string(old), "exec", "-T", "keycloak", "bash", "-c",
		"KC_CLI_PASSWORD=standin-admin /opt/keycloak/bin/kcadm.sh create realms -f - --no-config --server "+
			standInAddress+" --realm master --user standin-admin")
	if err != nil {
		s.t.Fatalf("the old realm: %v\n%s", err, out)
	}
}

// kept is what the change to a second factor must not touch: the accounts with
// their roles and links.
func (s standIn) kept() string {
	s.t.Helper()
	var users []map[string]any
	s.decoded(&users, "get", "users", "-r", "partition")
	var all strings.Builder
	for _, user := range users {
		id, _ := user["id"].(string)
		var roles, links any
		s.decoded(&roles, "get", "users/"+id+"/role-mappings", "-r", "partition")
		s.decoded(&links, "get", "users/"+id+"/federated-identity", "-r", "partition")
		line, err := json.Marshal([]any{id, user["username"], user["enabled"], roles, links})
		if err != nil {
			s.t.Fatal(err)
		}
		all.Write(append(line, '\n'))
	}
	return all.String()
}

// flows is the sign-in of the realm, which a second run must not change.
func (s standIn) flows() string {
	s.t.Helper()
	var all strings.Builder
	for _, path := range []string{"authentication/flows", "authentication/flows/partition%20browser/executions",
		"authentication/required-actions"} {
		var answer any
		s.decoded(&answer, "get", path, "-r", "partition")
		line, err := json.Marshal(answer)
		if err != nil {
			s.t.Fatal(err)
		}
		all.WriteString(path + " " + string(line) + "\n")
	}
	var realm struct {
		BrowserFlow string `json:"browserFlow"`
	}
	s.decoded(&realm, "get", "realms/partition")
	return all.String() + realm.BrowserFlow
}

// login runs `partition login` against the realm: the dispatcher is a server
// that names the issuer, and before the realm it is the proxy that ends TLS. The
// person signs in where the command says.
func (s standIn) login(t *testing.T, who *person) []string {
	t.Helper()
	keycloak, err := url.Parse(standInAddress)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(keycloak)
		r.Out.Host = r.In.Host
		r.SetXForwarded()
	}}
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config.json" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer": server.URL + "/realms/partition", "cli_client_id": "partition-cli"})
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.crt")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, certificate, 0o600); err != nil {
		t.Fatal(err)
	}

	var said strings.Builder
	var asked []string
	var last string
	complete := regexp.MustCompile(`or open (\S+)`)
	polls := 0
	wait := func(context.Context, time.Duration) error {
		if polls++; polls > 1 {
			// The provider answers at once when the person is done.
			if polls > 3 {
				return errors.New("the sign-in in the browser did not finish")
			}
			time.Sleep(5 * time.Second)
			return nil
		}
		address := complete.FindStringSubmatch(said.String())
		if address == nil {
			t.Fatalf("no address to open: %s", said.String())
		}
		b := newBrowser(t, nil, "")
		b.client.Transport = server.Client().Transport
		var page string
		page, asked = b.walk(b.open(address[1]), who)
		last = page
		return nil
	}
	file := filepath.Join(dir, "login.json")
	options := signin.LoginOptions{Web: server.URL, CAFile: ca, File: file, Out: &said, Wait: wait}
	if err := signin.Login(context.Background(), options); err != nil {
		t.Fatalf("partition login, asked for %q: %v\n%s", asked, err, last)
	}
	session, err := signin.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if token, err := session.AccessToken(context.Background()); err != nil || token == "" {
		t.Fatalf("no access token from the sign-in: %v", err)
	}
	return asked
}

// A realm of the file, as a new installation imports it.
func TestKeycloakAsksEveryAccountOfANewRealmForAOneTimePassword(t *testing.T) {
	s := startStandIn(t)
	alice := s.account("alice")

	// Without setting one up there is no sign-in; after it, one is asked for.
	without := *alice
	without.stops = true
	refused(t, without, setsUp)
	signsIn(t, alice, setsUp)
	signsIn(t, alice, enters)
	without = *alice
	without.stops = true
	refused(t, without, enters)
	wrong := *alice
	wrong.wrong = true
	refused(t, wrong, enters)
	alice.counter = max(alice.counter, wrong.counter)

	// partition login takes the same flow.
	if asked := s.login(t, alice); !slices.Equal(asked, []string{"password", "otp", "consent"}) {
		t.Errorf("partition login of an account with a second factor asked for %q", asked)
	}
	bob := s.account("bob")
	if asked := s.login(t, bob); !slices.Equal(asked, []string{"password", "otp setup", "consent"}) {
		t.Errorf("partition login of a new account asked for %q", asked)
	}
	signsIn(t, bob, enters)

	// A lost device: the admin removes the second factor, as docs/web-setup.md
	// says, and the account sets up a new one.
	id := s.id("partition", "alice")
	var credentials []struct{ ID, Type string }
	s.decoded(&credentials, "get", "users/"+id+"/credentials", "-r", "partition")
	removed := 0
	for _, credential := range credentials {
		if credential.Type == "otp" {
			s.kc("delete", "users/"+id+"/credentials/"+credential.ID, "-r", "partition")
			removed++
		}
	}
	if removed != 1 {
		t.Fatalf("%d second factors, want 1: %v", removed, credentials)
	}
	s.kc("create", "users/"+id+"/logout", "-r", "partition")
	alice.otp = ""
	signsIn(t, alice, setsUp)
	signsIn(t, alice, enters)
}

// A realm made before: second-factor.sh brings it to the same state, with and
// without the further providers that provider.sh adds.
func TestKeycloakBringsARealmThatExistsToTheSecondFactor(t *testing.T) {
	s := startStandIn(t)
	settings := map[string]string{
		"OIDC_ISSUER": standInAddress + "/realms/entra-stub", "OIDC_CLIENT_ID": "partition-broker",
		"OIDC_CLIENT_SECRET": s.secret, "OIDC_OPERATOR_GROUP": operatorGroup,
	}
	provider := func() {
		t.Helper()
		if out, err := s.provider(settings); err != nil {
			t.Fatalf("provider.sh: %v\n%s", err, strings.ReplaceAll(out, s.secret, "***"))
		}
	}
	throughProvider := func() {
		t.Helper()
		claims, page, asked := signInAs(t, "oidc", &person{username: "emil", password: "emil"})
		if claims == nil || !slices.Equal(asked, []string{"password"}) {
			t.Fatalf("emil through the provider: asked for %q\n%s", asked, page)
		}
	}

	for name, providerFirst := range map[string]bool{"provider afterwards": false, "provider before": true} {
		t.Log(name)
		s.oldRealm()
		if providerFirst {
			provider()
			throughProvider()
		}
		old := s.account("old")
		signsIn(t, old, []string{"password"})

		// A default required action would reach new accounts only.
		s.kc("update", "authentication/required-actions/CONFIGURE_TOTP", "-r", "partition", "-s", "defaultAction=true")
		signsIn(t, old, []string{"password"})
		s.kc("update", "authentication/required-actions/CONFIGURE_TOTP", "-r", "partition", "-s", "defaultAction=false",
			// Switched off, it would lock out who has no one-time password.
			"-s", "enabled=false")

		before := s.kept()
		s.secondFactor()
		flows := s.flows()
		s.secondFactor()
		if after := s.flows(); after != flows {
			t.Errorf("a second run changed the sign-in:\n%s\n---\n%s", flows, after)
		}
		if after := s.kept(); after != before {
			t.Errorf("accounts, roles or links changed:\n%s\n---\n%s", before, after)
		}

		// Not set up yet: asked at the next sign-in, and not locked out.
		signsIn(t, old, setsUp)
		signsIn(t, old, enters)

		if !providerFirst {
			provider()
			signsIn(t, old, enters)
		}
		throughProvider()
		// An account of the provider still has no way in with a password here.
		s.kc("set-password", "-r", "partition", "--username", "emil", "--new-password", "a-password-of-my-own")
		if claims, _, _ := signInAs(t, "", &person{username: "emil", password: "a-password-of-my-own"}); claims != nil {
			t.Error("emil signed in with a password")
		}
	}
}
