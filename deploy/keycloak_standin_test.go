package deploy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/leftovers"
)

const (
	standInAddress = "http://localhost:18480"
	standInWeb     = "https://partition.invalid/"
	adminGroup     = "11111111-1111-4111-8111-111111111111"
	operatorGroup  = "22222222-2222-4222-8222-222222222222"
)

// standIn is the Keycloak of compose.standin.yaml.
type standIn struct {
	t               *testing.T
	project, secret string
}

func (s standIn) compose(stdin string, args ...string) (string, error) {
	args = append([]string{"compose", "--project-name", s.project, "--file", "compose.standin.yaml"}, args...)
	cmd := exec.Command("docker", args...)
	cmd.Env = append(os.Environ(), "STANDIN_CLIENT_SECRET="+s.secret, "STANDIN_PORT=18480")
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// kc runs kcadm.sh as the administrator of the stand-in.
func (s standIn) kc(args ...string) string {
	s.t.Helper()
	script := `export KC_CLI_PASSWORD=standin-admin
/opt/keycloak/bin/kcadm.sh config credentials --config /tmp/test.config --server ` + standInAddress + ` --realm master --user standin-admin >/dev/null 2>&1
exec /opt/keycloak/bin/kcadm.sh "$@" --config /tmp/test.config`
	out, err := s.compose("", append([]string{"exec", "-T", "keycloak", "bash", "-c", script, "kc"}, args...)...)
	if err != nil {
		s.t.Fatalf("kcadm %v: %v\n%s", args, err, out)
	}
	return out
}

// provider runs provider.sh as a person does, with the settings.
func (s standIn) provider(settings map[string]string) (string, error) {
	args := []string{"exec", "-T", "-e", "KC_CLI_PASSWORD=standin-admin", "-e", "KC_SERVER=" + standInAddress}
	for name, value := range settings {
		args = append(args, "-e", name+"="+value)
	}
	return s.compose("", append(args, "keycloak", "bash", "/provider.sh", "standin-admin")...)
}

// id is the id of the account of the realm with the user name.
func (s standIn) id(realm, username string) string {
	s.t.Helper()
	var users []struct {
		ID string `json:"id"`
	}
	out := s.kc("get", "users", "-r", realm, "-q", "username="+username, "-q", "exact=true", "--fields", "id")
	if err := json.Unmarshal([]byte(out[strings.Index(out, "["):]), &users); err != nil {
		s.t.Fatal(err)
	}
	if len(users) == 0 {
		return ""
	}
	return users[0].ID
}

// configuration is what a second run of provider.sh must not change.
func (s standIn) configuration() string {
	s.t.Helper()
	var all strings.Builder
	for _, path := range []string{
		"realms/partition", "roles", "users", "identity-provider/instances",
		"identity-provider/instances/oidc/mappers", "authentication/flows",
		"authentication/flows/partition%20browser/executions",
		"authentication/flows/partition%20first%20broker%20login/executions",
	} {
		args := []string{"get", path, "-r", "partition"}
		if strings.HasPrefix(path, "realms/") {
			args = []string{"get", path}
		}
		// Encoded anew, since the output of `docker compose exec` has blank
		// lines here and there.
		var answer any
		out := s.kc(args...)
		if err := json.Unmarshal([]byte(out), &answer); err != nil {
			s.t.Fatalf("%s: %v\n%s", path, err, out)
		}
		encoded, err := json.Marshal(answer)
		if err != nil {
			s.t.Fatal(err)
		}
		all.WriteString(path + " " + string(encoded) + "\n")
	}
	return all.String()
}

// plainCookies sends the Secure cookies of Keycloak over the HTTP of the
// stand-in, as a browser does on localhost.
type plainCookies struct{ *cookiejar.Jar }

func (j plainCookies) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		c.Secure = false
	}
	j.Jar.SetCookies(u, cookies)
}

var formAction = regexp.MustCompile(`(?s)<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// signIn signs in to the realm partition as the app does, through the provider
// when one is named. It returns the claims of the access token, or nil and the
// last page when the sign-in gave no code.
func signIn(t *testing.T, provider, username, password string) (map[string]any, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	var code string
	client := &http.Client{Jar: plainCookies{jar}, Timeout: 30 * time.Second,
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			if strings.HasPrefix(r.URL.String(), standInWeb) {
				code = r.URL.Query().Get("code")
				return http.ErrUseLastResponse
			}
			return nil
		}}
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {"partition-web"}, "response_type": {"code"}, "scope": {"openid"},
		"redirect_uri": {standInWeb}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	if provider != "" {
		query.Set("kc_idp_hint", provider)
	}
	read := func(response *http.Response, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	const realm = standInAddress + "/realms/partition/protocol/openid-connect"
	page := read(client.Get(realm + "/auth?" + query.Encode()))
	form := formAction.FindStringSubmatch(page)
	if form == nil {
		t.Fatalf("no sign-in form:\n%s", page)
	}
	page = read(client.PostForm(html.UnescapeString(form[1]), url.Values{"username": {username}, "password": {password}}))
	if code == "" {
		return nil, page
	}
	var tokens struct {
		Access string `json:"access_token"`
	}
	answer := read(client.PostForm(realm+"/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"partition-web"}, "code": {code},
		"redirect_uri": {standInWeb}, "code_verifier": {verifier},
	}))
	if err := json.Unmarshal([]byte(answer), &tokens); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tokens.Access, ".")
	if len(parts) != 3 {
		t.Fatalf("no access token: %s", answer)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims, page
}

// rights are the roles of partition in the claims.
func rights(claims map[string]any) []string {
	roles := []string{}
	access, _ := claims["realm_access"].(map[string]any)
	all, _ := access["roles"].([]any)
	for _, role := range all {
		if name, _ := role.(string); name == "partition-admin" || name == "partition-operator" {
			roles = append(roles, name)
		}
	}
	slices.Sort(roles)
	return roles
}

func TestSignInThroughTheStandIn(t *testing.T) {
	if os.Getenv("PARTITION_STANDIN") != "1" {
		t.Skip("set PARTITION_STANDIN=1 to start a Keycloak and sign in against the stand-in")
	}
	s := standIn{t: t, project: "partition-standin-test-" + strconv.Itoa(os.Getpid()), secret: rand.Text()}
	leftovers.Remove(context.Background(), os.Stderr)
	t.Cleanup(func() {
		if out, err := s.compose("", "down", "--volumes"); err != nil {
			t.Errorf("down: %v\n%s", err, out)
		}
	})
	if out, err := s.compose("", "up", "--detach"); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	issuer := standInAddress + "/realms/entra-stub"
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(2 * time.Second) {
		response, err := http.Get(issuer + "/.well-known/openid-configuration")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			logs, _ := s.compose("", "logs")
			t.Fatalf("Keycloak did not start:\n%s", logs)
		}
	}
	buttons := func() bool {
		response, err := http.Get(standInAddress + "/realms/partition/protocol/openid-connect/auth?client_id=partition-web" +
			"&response_type=code&code_challenge_method=S256&code_challenge=" + strings.Repeat("a", 43) +
			"&redirect_uri=" + url.QueryEscape(standInWeb))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		page, _ := io.ReadAll(response.Body)
		return strings.Contains(string(page), "/broker/")
	}

	// A local account, with the email of a person of the provider.
	s.kc("create", "users", "-r", "partition", "-s", "username=local", "-s", "enabled=true",
		"-s", "email=doris@entra.invalid", "-s", "firstName=Local", "-s", "lastName=Account")
	s.kc("set-password", "-r", "partition", "--username", "local", "--new-password", "a-local-password")
	s.kc("add-roles", "-r", "partition", "--uusername", "local", "--rolename", "partition-operator")

	if out, err := s.provider(nil); err != nil || !strings.Contains(out, "nothing was changed") {
		t.Fatalf("without settings: %v\n%s", err, out)
	}
	if buttons() {
		t.Fatal("a button of a provider without settings")
	}

	settings := map[string]string{
		"OIDC_ISSUER": issuer, "OIDC_CLIENT_ID": "partition-broker", "OIDC_CLIENT_SECRET": s.secret,
		"OIDC_ADMIN_GROUP": adminGroup, "OIDC_OPERATOR_GROUP": operatorGroup,
	}
	run := func() {
		t.Helper()
		out, err := s.provider(settings)
		if strings.Contains(out, s.secret) {
			t.Fatal("the secret is in the output of provider.sh")
		}
		if err != nil {
			t.Fatalf("provider.sh: %v\n%s", err, out)
		}
	}
	run()
	if !buttons() {
		t.Fatal("no button of the provider")
	}

	// A group gives its role, and no group gives none.
	want := map[string][]string{
		"erika": {"partition-admin", "partition-operator"},
		"emil":  {"partition-operator"},
		"nora":  {},
	}
	subs := map[string]any{}
	for name, roles := range want {
		claims, page := signIn(t, "oidc", name, name)
		if claims == nil {
			t.Fatalf("%s was not signed in:\n%s", name, page)
		}
		if got := rights(claims); !slices.Equal(got, roles) {
			t.Errorf("%s: roles %q, want %q", name, got, roles)
		}
		subs[name] = claims["sub"]
		if claims["sub"] != s.id("partition", name) {
			t.Errorf("%s: the sub is not the id of the account", name)
		}
	}

	// The email of a local account joins nothing.
	if claims, _ := signIn(t, "oidc", "doris", "doris"); claims != nil {
		t.Errorf("doris was signed in as %v with %q", claims["sub"], rights(claims))
	}
	if s.id("partition", "doris") != "" {
		t.Error("an account was made for doris")
	}
	if out := s.kc("get", "users/"+s.id("partition", "local")+"/federated-identity", "-r", "partition"); strings.Contains(out, "oidc") {
		t.Errorf("the local account was joined: %s", out)
	}
	if claims, page := signIn(t, "", "local", "a-local-password"); claims == nil {
		t.Errorf("the local account cannot sign in:\n%s", page)
	}

	// An account of the provider has no way in with a password of Keycloak.
	s.kc("set-password", "-r", "partition", "--username", "erika", "--new-password", "a-password-of-my-own")
	if claims, _ := signIn(t, "", "erika", "a-password-of-my-own"); claims != nil {
		t.Errorf("erika signed in with a password, roles %q", rights(claims))
	}

	// Linked before the first sign-in: a person makes the account.
	s.kc("delete", "users/"+s.id("partition", "nora"), "-r", "partition")
	s.kc("create", "users", "-r", "partition", "-s", "username=nora", "-s", "enabled=true",
		"-s", "email=nora@entra.invalid", "-s", "firstName=Nora", "-s", "lastName=Niemand")
	before := s.id("partition", "nora")
	s.kc("create", "users/"+before+"/federated-identity/oidc", "-r", "partition",
		"-s", "userId="+s.id("entra-stub", "nora"), "-s", "userName=nora")
	if claims, page := signIn(t, "oidc", "nora", "nora"); claims == nil || claims["sub"] != before {
		t.Errorf("nora is not the account made before: %v\n%s", claims, page)
	}

	// Running it again changes nothing.
	// Compared as ids, since the output of `docker compose exec` has blank lines
	// here and there.
	sessions := func() []string {
		t.Helper()
		var answer []struct {
			ID string `json:"id"`
		}
		out := s.kc("get", "users/"+s.id("partition", "erika")+"/sessions", "-r", "partition", "--fields", "id")
		if err := json.Unmarshal([]byte(out), &answer); err != nil {
			t.Fatalf("sessions: %v\n%s", err, out)
		}
		ids := []string{}
		for _, session := range answer {
			ids = append(ids, session.ID)
		}
		slices.Sort(ids)
		return ids
	}
	configuration, open := s.configuration(), sessions()
	run()
	if after := s.configuration(); after != configuration {
		t.Errorf("a second run changed the realm:\n%s\n---\n%s", configuration, after)
	}
	if after := sessions(); len(open) == 0 || !slices.Equal(after, open) {
		t.Errorf("sessions %q, were %q", after, open)
	}

	// The other way of sending the secret signs in too; the first run used the
	// default, client_secret_basic.
	settings["OIDC_CLIENT_AUTH_METHOD"] = "client_secret_post"
	run()
	if claims, page := signIn(t, "oidc", "emil", "emil"); claims == nil {
		t.Errorf("emil with client_secret_post:\n%s", page)
	}
	delete(settings, "OIDC_CLIENT_AUTH_METHOD")
	run()

	// Who has left a group loses its role at the next sign-in.
	s.kc("update", "users/"+s.id("entra-stub", "erika"), "-r", "entra-stub", "-s", `attributes.groups=["`+operatorGroup+`"]`)
	claims, page := signIn(t, "oidc", "erika", "erika")
	if claims == nil {
		t.Fatalf("erika was not signed in:\n%s", page)
	}
	if got := rights(claims); !slices.Equal(got, []string{"partition-operator"}) || claims["sub"] != subs["erika"] {
		t.Errorf("erika after leaving the group: %q", got)
	}

	// A group that is no longer named gives its role no longer.
	delete(settings, "OIDC_OPERATOR_GROUP")
	run()
	if claims, page := signIn(t, "oidc", "emil", "emil"); claims == nil || len(rights(claims)) != 0 {
		t.Errorf("emil without a named group: %q\n%s", rights(claims), page)
	}

	// A wrong secret fails the sign-in; neither secret is in the log.
	wrong := rand.Text()
	settings["OIDC_CLIENT_SECRET"] = wrong
	if out, err := s.provider(settings); err != nil || strings.Contains(out, wrong) {
		t.Fatalf("with a wrong secret: %v", err)
	}
	if claims, _ := signIn(t, "oidc", "emil", "emil"); claims != nil {
		t.Error("signed in although the secret is wrong")
	}
	logs, err := s.compose("", "logs")
	if err != nil || strings.Contains(logs, s.secret) || strings.Contains(logs, wrong) {
		t.Error("a secret is in the log of Keycloak, or the log cannot be read")
	}
}
