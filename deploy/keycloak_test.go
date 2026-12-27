package deploy

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var keycloakVariables = []string{
	"KEYCLOAK_BIND_ADDRESS",
	"KEYCLOAK_HOSTNAME",
	"KEYCLOAK_CERT_FILE",
	"KEYCLOAK_KEY_FILE",
	"KEYCLOAK_DB_PASSWORD",
	"KEYCLOAK_ADMIN_PASSWORD",
	"PARTITION_WEB_URL",
}

// keycloakServices splits compose.keycloak.yaml into the text of each service.
func keycloakServices(t *testing.T) map[string]string {
	t.Helper()
	_, rest, found := strings.Cut(readFile(t, "compose.keycloak.yaml"), "\nservices:\n")
	rest, _, end := strings.Cut(rest, "\nnetworks:\n")
	if !found || !end {
		t.Fatal("no services or networks")
	}
	services, name := map[string]string{}, ""
	for _, line := range strings.Split(rest, "\n") {
		if m := regexp.MustCompile(`^  ([a-z-]+):$`).FindStringSubmatch(line); m != nil {
			name = m[1]
		}
		services[name] += line + "\n"
	}
	delete(services, "")
	return services
}

func TestKeycloakRunsByHandAtPinnedVersionsWithLimits(t *testing.T) {
	services := keycloakServices(t)
	images := map[string]string{
		"check":       `nginx:\d+\.\d+\.\d+-alpine`,
		"keycloak-db": `postgres:18`, // the version of the store
		"keycloak":    `quay\.io/keycloak/keycloak:\d+\.\d+\.\d+`,
		"proxy":       `nginx:\d+\.\d+\.\d+-alpine`,
		"provider":    `quay\.io/keycloak/keycloak:\d+\.\d+\.\d+`,
		// A person runs these two for a realm that exists.
		"realm-backup":  `postgres:18`,
		"second-factor": `quay\.io/keycloak/keycloak:\d+\.\d+\.\d+`,
	}
	if len(services) != len(images) {
		t.Fatalf("%d services, want %d", len(services), len(images))
	}
	for name, image := range images {
		text := services[name]
		if !regexp.MustCompile(`(?m)^    image: ` + image + `$`).MatchString(text) {
			t.Errorf("%s: no image %s", name, image)
		}
		for _, want := range []string{"\n    restart: \"no\"\n", "\n    mem_limit: "} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
		if published := strings.Contains(text, "ports:"); published != (name == "proxy") {
			t.Errorf("%s: publishes a port = %v", name, published)
		}
	}
	compose := readFile(t, "compose.keycloak.yaml")
	if n := strings.Count(compose, "restart:"); n != len(images) {
		t.Errorf("%d restart policies, want %d times no", n, len(images))
	}
	for _, banned := range []string{"start-dev", "KC_HOSTNAME_ADMIN", "0.0.0.0", "network_mode: host"} {
		if strings.Contains(compose, banned) {
			t.Errorf("compose.keycloak.yaml names %s", banned)
		}
	}
	for _, want := range []string{
		`command: ["start", "--import-realm"]`,
		"KC_DB_URL: jdbc:postgresql://postgres:5432/keycloak\n",
		"KC_DB_USERNAME: keycloak\n",
		"KC_DB_PASSWORD: ${KEYCLOAK_DB_PASSWORD:?",
		"KC_HOSTNAME: https://${KEYCLOAK_HOSTNAME:?",
		"condition: service_completed_successfully",
	} {
		if !strings.Contains(services["keycloak"], want) {
			t.Errorf("keycloak lacks %q", want)
		}
	}
	if !strings.Contains(services["proxy"], `- "${KEYCLOAK_BIND_ADDRESS:?set KEYCLOAK_BIND_ADDRESS in deploy/.env}:${KEYCLOAK_PORT:-8445}:8443"`) {
		t.Error("the proxy does not publish on the given address only")
	}
	if !strings.Contains(compose, "name: ${PARTITION_NETWORK:-deploy_default}\n    external: true") {
		t.Error("not on the network of the project of compose.yaml")
	}
}

func TestKeycloakHasADatabaseAndAUserOfItsOwn(t *testing.T) {
	script := readFile(t, "keycloak/db.sh")
	for _, want := range []string{
		"CREATE ROLE keycloak LOGIN PASSWORD",
		"WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'keycloak')",
		"CREATE DATABASE keycloak OWNER keycloak",
		"WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'keycloak')",
		"REVOKE CONNECT, TEMPORARY ON DATABASE partition FROM PUBLIC;",
		`\getenv password KEYCLOAK_DB_PASSWORD`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("db.sh lacks %q", want)
		}
	}
	for _, banned := range []string{"SUPERUSER", "GRANT ", "ALTER ROLE", "DROP "} {
		if strings.Contains(script, banned) {
			t.Errorf("db.sh names %q", banned)
		}
	}
}

type protocolMapper struct {
	ProtocolMapper string            `json:"protocolMapper"`
	Config         map[string]string `json:"config"`
}

func TestTheRealmHasNoUserAndNoSecretAndASafeClient(t *testing.T) {
	raw := readFile(t, "keycloak/realm-partition.json")

	var document map[string]any
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for key, value := range v {
				switch strings.ToLower(key) {
				case "users", "secret", "credentials", "clientsecret", "privatekey", "smtpserver", "identityproviders", "components":
					t.Errorf("the realm file has %q", key)
				}
				walk(value)
			}
		case []any:
			for _, value := range v {
				walk(value)
			}
		}
	}
	walk(document)

	type client struct {
		ClientID                  string            `json:"clientId"`
		Enabled                   bool              `json:"enabled"`
		PublicClient              bool              `json:"publicClient"`
		StandardFlowEnabled       bool              `json:"standardFlowEnabled"`
		ImplicitFlowEnabled       bool              `json:"implicitFlowEnabled"`
		DirectAccessGrantsEnabled bool              `json:"directAccessGrantsEnabled"`
		ServiceAccountsEnabled    bool              `json:"serviceAccountsEnabled"`
		RedirectURIs              []string          `json:"redirectUris"`
		WebOrigins                []string          `json:"webOrigins"`
		Attributes                map[string]string `json:"attributes"`
		ProtocolMappers           []protocolMapper  `json:"protocolMappers"`
	}
	var realm struct {
		Realm                     string   `json:"realm"`
		SSLRequired               string   `json:"sslRequired"`
		RegistrationAllowed       bool     `json:"registrationAllowed"`
		BruteForceProtected       bool     `json:"bruteForceProtected"`
		FailureFactor             int      `json:"failureFactor"`
		DefaultSignatureAlgorithm string   `json:"defaultSignatureAlgorithm"`
		Clients                   []client `json:"clients"`
		BrowserFlow               string   `json:"browserFlow"`
		AuthenticationFlows       []struct {
			Alias      string `json:"alias"`
			Executions []struct {
				Authenticator string `json:"authenticator"`
				FlowAlias     string `json:"flowAlias"`
				Requirement   string `json:"requirement"`
			} `json:"authenticationExecutions"`
		} `json:"authenticationFlows"`
		Roles struct {
			Realm []struct {
				Name string `json:"name"`
			} `json:"realm"`
		} `json:"roles"`
	}
	if err := json.Unmarshal([]byte(raw), &realm); err != nil {
		t.Fatal(err)
	}
	if realm.Realm != "partition" || realm.SSLRequired != "external" || realm.RegistrationAllowed {
		t.Errorf("realm %q, sslRequired %q, registration %v", realm.Realm, realm.SSLRequired, realm.RegistrationAllowed)
	}
	if !realm.BruteForceProtected || realm.FailureFactor < 1 || realm.FailureFactor > 10 {
		t.Errorf("guessing passwords: protected %v after %d failures", realm.BruteForceProtected, realm.FailureFactor)
	}
	if realm.DefaultSignatureAlgorithm != "RS256" {
		t.Errorf("signature algorithm %q", realm.DefaultSignatureAlgorithm)
	}
	var roles []string
	for _, role := range realm.Roles.Realm {
		roles = append(roles, role.Name)
	}
	if want := []string{"partition-admin", "partition-operator", "partition-prompt-editor"}; !slices.Equal(roles, want) {
		t.Errorf("roles %q, want %q", roles, want)
	}

	// Every account signs in with its password and then a one-time password.
	if realm.BrowserFlow != "partition browser" {
		t.Errorf("browser flow %q", realm.BrowserFlow)
	}
	executions := map[string][]string{}
	for _, flow := range realm.AuthenticationFlows {
		for _, e := range flow.Executions {
			executions[flow.Alias] = append(executions[flow.Alias], e.Authenticator+e.FlowAlias+" "+e.Requirement)
		}
	}
	for alias, want := range map[string][]string{
		"partition browser": {"auth-cookie ALTERNATIVE", "identity-provider-redirector ALTERNATIVE",
			"partition browser forms ALTERNATIVE"},
		"partition browser forms": {"auth-username-password-form REQUIRED", "auth-otp-form REQUIRED"},
	} {
		if !slices.Equal(executions[alias], want) {
			t.Errorf("flow %s: %q, want %q", alias, executions[alias], want)
		}
	}

	clients := map[string]client{}
	for _, c := range realm.Clients {
		clients[c.ClientID] = c
		if c.DirectAccessGrantsEnabled || c.ImplicitFlowEnabled || c.ServiceAccountsEnabled {
			t.Errorf("%s allows a grant other than the code flow", c.ClientID)
		}
	}
	if len(clients) != 3 {
		t.Fatalf("clients %v, want partition-web, partition-cli and admin-cli", clients)
	}
	// The command line signs in with the device flow only.
	cli := clients["partition-cli"]
	if !cli.Enabled || !cli.PublicClient || cli.StandardFlowEnabled || cli.DirectAccessGrantsEnabled ||
		cli.Attributes["oauth2.device.authorization.grant.enabled"] != "true" {
		t.Errorf("partition-cli is no public client with the device flow only: %+v", cli)
	}
	if !slices.ContainsFunc(cli.ProtocolMappers, func(m protocolMapper) bool {
		return m.ProtocolMapper == "oidc-audience-mapper" &&
			m.Config["included.custom.audience"] == "partition-dispatcher" && m.Config["access.token.claim"] == "true"
	}) {
		t.Error("partition-cli does not set the audience of the dispatcher")
	}
	// Keycloak makes admin-cli with the password grant unless the file has it.
	if c, ok := clients["admin-cli"]; !ok || c.Enabled {
		t.Errorf("admin-cli is not switched off: %+v", c)
	}
	web := clients["partition-web"]
	if !web.Enabled || !web.PublicClient || !web.StandardFlowEnabled {
		t.Errorf("partition-web is no public client with the code flow: %+v", web)
	}
	if method := web.Attributes["pkce.code.challenge.method"]; method != "S256" {
		t.Errorf("PKCE %q, want S256", method)
	}
	if want := []string{"${PARTITION_WEB_URL}/"}; !slices.Equal(web.RedirectURIs, want) {
		t.Errorf("redirect addresses %q, want %q", web.RedirectURIs, want)
	}
	if want := []string{"${PARTITION_WEB_URL}"}; !slices.Equal(web.WebOrigins, want) {
		t.Errorf("web origins %q, want %q", web.WebOrigins, want)
	}
	if after := web.Attributes["post.logout.redirect.uris"]; after != "+" {
		t.Errorf("addresses after logout %q, want those of the sign-in", after)
	}
	audience := false
	for _, m := range web.ProtocolMappers {
		audience = audience || m.ProtocolMapper == "oidc-audience-mapper" &&
			m.Config["included.custom.audience"] == "partition-dispatcher" && m.Config["access.token.claim"] == "true"
	}
	if !audience {
		t.Error("partition-web does not set the audience of the dispatcher")
	}
}

// The demo prints a password to sign in with, so its realm, and only that one,
// asks for no second factor.
func TestOnlyTheDemoSignsInWithoutASecondFactor(t *testing.T) {
	if !strings.Contains(readFile(t, "demo/account.sh"), "\nkc update realms/partition -s browserFlow=browser\n") {
		t.Error("the printed password of the demo does not sign in alone")
	}
	for _, file := range []string{"compose.keycloak.yaml", "keycloak/provider.sh", "keycloak/second-factor.sh"} {
		if strings.Contains(readFile(t, file), "browserFlow=browser") {
			t.Errorf("%s switches the second factor off", file)
		}
	}
}

// The patterns of the map in nginx.conf are applied here as nginx does: the
// first that matches the path as sent decides.
func TestTheProxyPassesTheSignInOnly(t *testing.T) {
	conf := readFile(t, "keycloak/nginx.conf")
	_, block, found := strings.Cut(conf, "map $request_uri $allowed {\n")
	block, _, end := strings.Cut(block, "\n}\n")
	if !found || !end {
		t.Fatal("no map of the allowed paths")
	}
	type rule struct {
		pattern *regexp.Regexp
		allowed bool
	}
	var rules []rule
	for _, m := range regexp.MustCompile(`(?m)^    "~(\*?)(.*)" ([01]);$`).FindAllStringSubmatch(block, -1) {
		flags := ""
		if m[1] == "*" {
			flags = "(?i)"
		}
		rules = append(rules, rule{regexp.MustCompile(flags + m[2]), m[3] == "1"})
	}
	if len(rules) != strings.Count(block, `"~`) || !strings.Contains(block, "default 0;") {
		t.Fatalf("the map is not read whole:\n%s", block)
	}
	allowed := func(uri string) bool {
		for _, r := range rules {
			if r.pattern.MatchString(uri) {
				return r.allowed
			}
		}
		return false
	}
	for uri, want := range map[string]bool{
		"/realms/partition/.well-known/openid-configuration":       true,
		"/realms/partition/protocol/openid-connect/auth?a=%2F;/..": true,
		"/realms/partition/account/":                               true,
		"/resources/abc12/login/keycloak.v2/css/styles.css":        true,
		"/.well-known/oauth-authorization-server/realms/partition": true,
		"/realms/masterful/account/":                               true,

		"/":                      false,
		"/admin/":                false,
		"/admin/master/console/": false,
		"/metrics":               false,
		"/health":                false,
		"/health/ready":          false,
		"/realms":                false,
		"/realms/master":         false,
		"/realms/master/":        false,
		"/realms/MASTER/":        false,
		"/realms/master?x=1":     false,
		"/.well-known/oauth-authorization-server/realms/master": false,
		"/realms/master;x=1/":            false,
		"/realms/%6daster/":              false,
		"/realms//master/":               false,
		"//realms/master/":               false,
		"/realms/./master/":              false,
		"/realms/partition/../master/":   false,
		"/realms/partition/%2e%2e/admin": false,
		"/resources/../admin/":           false,
		"/resources/..;/admin/":          false,
		"/resources/..":                  false,
		"/resources\\..\\admin":          false,
	} {
		if got := allowed(uri); got != want {
			t.Errorf("%s: passed = %v, want %v", uri, got, want)
		}
	}
	for _, want := range []string{"listen 8443 ssl;", "if ($allowed = 0) {\n            return 404;", "proxy_pass $keycloak;"} {
		if !strings.Contains(conf, want) {
			t.Errorf("nginx.conf lacks %q", want)
		}
	}
	// One way in, and it forwards the path as sent.
	for word, want := range map[string]int{"listen ": 1, "location ": 1, "proxy_pass ": 1, "rewrite ": 0} {
		if n := strings.Count(conf, word); n != want {
			t.Errorf("%q %d times, want %d", word, n, want)
		}
	}
}

// The check runs here as it does in its container, with the sh of this machine.
func TestKeycloakRefusesValuesThatOpenTooMuch(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	good := map[string]string{
		"KEYCLOAK_BIND_ADDRESS": "192.168.1.10",
		"KEYCLOAK_HOSTNAME":     "server.lan",
		"PARTITION_WEB_URL":     "https://server.lan:8446",
	}
	for name, values := range map[string]map[string]bool{
		"KEYCLOAK_BIND_ADDRESS": {"10.0.0.5": true, "127.0.0.1": true, "0.0.0.0": false, "203.0.113.7": false, "": false, "server": false},
		"KEYCLOAK_HOSTNAME":     {"192.168.1.10": true, "": false, "*": false, "https://server.lan": false, "server.lan/x": false},
		"PARTITION_WEB_URL": {
			"https://server.lan": true, "": false, "http://server.lan": false, "https://*": false,
			"https://*.lan": false, "https://server.lan*": false, "https://server.lan/": false,
			"https://server.lan:*": false, "https://user@server.lan": false, "https://a\nhttps://b": false,
		},
	} {
		for value, want := range values {
			cmd := exec.Command("sh", "keycloak/check.sh")
			cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
			for other, v := range good {
				if other == name {
					v = value
				}
				cmd.Env = append(cmd.Env, other+"="+v)
			}
			if err := cmd.Run(); (err == nil) != want {
				t.Errorf("%s=%q: accepted = %v, want %v", name, value, err == nil, want)
			}
		}
	}
}

// `docker compose config` reads the file and starts nothing.
func TestKeycloakRefusesToStartWithoutItsValues(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker Compose is not available")
	}
	variables := append([]string{"POSTGRES_PASSWORD"}, keycloakVariables...)
	config := func(t *testing.T, without string) (string, error) {
		var env strings.Builder
		for _, name := range variables {
			value := "/x"
			if name == "KEYCLOAK_BIND_ADDRESS" {
				value = "192.168.1.10"
			}
			if name != without {
				env.WriteString(name + "=" + value + "\n")
			}
		}
		file := filepath.Join(t.TempDir(), "env")
		if err := os.WriteFile(file, []byte(env.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("docker", "compose", "--env-file", file, "--file", "compose.keycloak.yaml", "config", "--quiet")
		// A value of the caller's environment would win over the file.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
			return strings.HasPrefix(v, "KEYCLOAK_") || strings.HasPrefix(v, "PARTITION_WEB_URL=") || strings.HasPrefix(v, "POSTGRES_PASSWORD=")
		})
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := config(t, ""); err != nil {
		t.Fatalf("with every value: %v\n%s", err, out)
	}
	for _, name := range variables {
		if out, err := config(t, name); err == nil || !strings.Contains(out, name) {
			t.Errorf("without %s: err = %v, output:\n%s", name, err, out)
		}
	}
}

func TestTheEnvExampleNamesTheKeycloakVariablesWithoutValues(t *testing.T) {
	example := readFile(t, ".env.example")
	for _, name := range keycloakVariables {
		if !strings.Contains(example, "\n"+name+"=\n") {
			t.Errorf(".env.example should name %s without a value", name)
		}
	}
}

var providerVariables = []string{
	"ENTRA_TENANT_ID", "ENTRA_CLIENT_ID", "ENTRA_CLIENT_SECRET", "ENTRA_ADMIN_GROUP", "ENTRA_OPERATOR_GROUP",
	"OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_CLIENT_AUTH_METHOD", "OIDC_NAME", "OIDC_SCOPES",
	"OIDC_GROUPS_CLAIM", "OIDC_ADMIN_GROUP", "OIDC_OPERATOR_GROUP",
}

// The settings are outside the repository and reach the realm by one step that a
// person runs.
func TestTheProviderStepGetsTheSettingsAndUpDoesNotRunIt(t *testing.T) {
	services := keycloakServices(t)
	provider := services["provider"]
	if !strings.Contains(provider, `profiles: ["provider"]`) {
		t.Error("`up` would run the provider step")
	}
	example := readFile(t, ".env.example")
	for _, name := range providerVariables {
		if !strings.Contains(provider, "      "+name+": ${"+name+":-}\n") {
			t.Errorf("the provider step does not get %s", name)
		}
		if !strings.Contains(example, "\n# "+name+"=\n") {
			t.Errorf(".env.example should name %s, optional, as a comment without a value", name)
		}
		for service, text := range services {
			if service != "provider" && strings.Contains(text, name) {
				t.Errorf("%s gets %s", service, name)
			}
		}
	}
}

func TestTheStandInIsNotPartOfTheSetupForOperation(t *testing.T) {
	compose := readFile(t, "compose.keycloak.yaml")
	for _, banned := range []string{"standin", "entra-stub", "PARTITION_PROVIDER_STANDIN"} {
		if strings.Contains(compose, banned) {
			t.Errorf("compose.keycloak.yaml names %s", banned)
		}
	}
	standIn := readFile(t, "compose.standin.yaml")
	if !strings.Contains(standIn, `"127.0.0.1:${STANDIN_PORT:-18480}:`) || strings.Count(standIn, "ports:") != 1 {
		t.Error("the stand-in is not on the loopback address only")
	}
	var realm struct {
		Realm   string `json:"realm"`
		Clients []struct {
			Secret string `json:"secret"`
		} `json:"clients"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "standin/realm-entra-stub.json")), &realm); err != nil {
		t.Fatal(err)
	}
	if realm.Realm != "entra-stub" || len(realm.Clients) != 1 || realm.Clients[0].Secret != "${STANDIN_CLIENT_SECRET}" {
		t.Errorf("the stand-in realm: %+v", realm)
	}
}

func TestTheCheckRefusesIncompleteProviderSettings(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	const tenant = "0a1b2c3d-0000-4000-8000-0123456789ab"
	entra := []string{"ENTRA_TENANT_ID=" + tenant, "ENTRA_CLIENT_ID=id", "ENTRA_CLIENT_SECRET=not-to-be-printed"}
	other := func(issuer string) []string {
		return []string{"OIDC_ISSUER=" + issuer, "OIDC_CLIENT_ID=id", "OIDC_CLIENT_SECRET=not-to-be-printed"}
	}
	const stub = "http://localhost:18480/realms/entra-stub"
	standIn := "PARTITION_PROVIDER_STANDIN=1"
	type values struct {
		env  []string
		want bool
	}
	cases := map[string]values{
		"nothing":                   {nil, true},
		"Entra ID":                  {entra, true},
		"another provider":          {other("https://id.example.com/realms/a"), true},
		"both":                      {append(other("https://id.example.com/"), entra...), true},
		"any tenant":                {[]string{"ENTRA_TENANT_ID=common", "ENTRA_CLIENT_ID=id", "ENTRA_CLIENT_SECRET=s"}, false},
		"a group alone":             {[]string{"ENTRA_ADMIN_GROUP=g"}, false},
		"a name alone":              {[]string{"OIDC_NAME=n"}, false},
		"a quote in a group":        {append([]string{`OIDC_ADMIN_GROUP=a"b`}, other("https://id.example.com")...), false},
		"http":                      {other("http://id.example.com"), false},
		"no scheme":                 {other("id.example.com"), false},
		"a user":                    {other("https://u@id.example.com"), false},
		"a query":                   {other("https://id.example.com?a=1"), false},
		"two lines":                 {other("https://a\nhttps://b"), false},
		"the secret as basic":       {append(other("https://id.example.com"), "OIDC_CLIENT_AUTH_METHOD=client_secret_basic"), true},
		"the secret as post":        {append(other("https://id.example.com"), "OIDC_CLIENT_AUTH_METHOD=client_secret_post"), true},
		"another method":            {append(other("https://id.example.com"), "OIDC_CLIENT_AUTH_METHOD=none"), false},
		"a method alone":            {[]string{"OIDC_CLIENT_AUTH_METHOD=client_secret_post"}, false},
		"the stand-in in operation": {other(stub), false},
		"the stand-in":              {append(other(stub), standIn), true},
		"http beside the stand-in":  {append(other("http://id.example.com/realms/entra-stub"), standIn), false},
	}
	for _, set := range [][]string{entra, other("https://id.example.com")} {
		for i := range set {
			without := slices.Delete(slices.Clone(set), i, i+1)
			name, _, _ := strings.Cut(set[i], "=")
			cases["without "+name] = values{without, false}
		}
	}
	for name, c := range cases {
		cmd := exec.Command("sh", "keycloak/check.sh", "provider")
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, c.env...)
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.want {
			t.Errorf("%s: accepted = %v, want %v: %s", name, err == nil, c.want, out)
		}
		if strings.Contains(string(out), "not-to-be-printed") {
			t.Errorf("%s: the secret is in the error", name)
		}
	}
}

// A kcadm.sh that fails at the provider and repeats all it was given, as a
// careless error would.
func TestAnErrorOfTheProviderStepHidesTheSecret(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "kcadm.sh")
	script := `#!/bin/sh
case "$1 $2" in
"create identity-provider/import-config")
	for name in issuer authorizationUrl tokenUrl jwksUrl; do
		echo "  \"$name\" : \"https://id.example.com\","
	done ;;
"create identity-provider/instances")
	echo "arguments: $*" >>"` + dir + `/arguments"
	echo "refused:" >&2
	cat >&2
	exit 1 ;;
*) echo "$*" >>"` + dir + `/arguments" ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	const secret = `s3cr3t-"quoted"-\value*`
	cmd := exec.Command("bash", "keycloak/provider.sh", "admin")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "KCADM=" + fake, "CHECK=keycloak/check.sh", "ADMIN=keycloak/admin.sh",
		"OIDC_ISSUER=https://id.example.com", "OIDC_CLIENT_ID=id", "OIDC_CLIENT_SECRET=" + secret}
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "refused:") {
		t.Fatalf("the step did not fail at the provider: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "s3cr3t") || !strings.Contains(string(out), `"clientSecret": "***"`) {
		t.Errorf("the secret is in the error:\n%s", out)
	}
	arguments, err := os.ReadFile(filepath.Join(dir, "arguments"))
	if err != nil || strings.Contains(string(arguments), "s3cr3t") {
		t.Errorf("the secret is in the arguments of kcadm.sh: %v", err)
	}
}

// A provider may accept only one way of sending the secret: the default of
// OpenID Connect unless the setting names the other; Entra ID takes it in the
// body.
func TestTheProviderStepSendsTheSecretAsSet(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	const issuer = "https://id.example.com"
	const tenant = "0a1b2c3d-0000-4000-8000-0123456789ab"
	other := []string{"OIDC_ISSUER=" + issuer, "OIDC_CLIENT_ID=id", "OIDC_CLIENT_SECRET=not-to-be-printed"}
	for name, c := range map[string]struct {
		env          []string
		issuer, want string
	}{
		"default": {other, issuer, "client_secret_basic"},
		"post":    {append(slices.Clone(other), "OIDC_CLIENT_AUTH_METHOD=client_secret_post"), issuer, "client_secret_post"},
		"Entra ID": {[]string{"ENTRA_TENANT_ID=" + tenant, "ENTRA_CLIENT_ID=id", "ENTRA_CLIENT_SECRET=not-to-be-printed"},
			"https://login.microsoftonline.com/" + tenant + "/v2.0", "client_secret_post"},
	} {
		// A kcadm.sh that stops at the provider and repeats what it was given.
		fake := filepath.Join(t.TempDir(), "kcadm.sh")
		script := `#!/bin/sh
case "$1 $2" in
"create identity-provider/import-config")
	echo '  "issuer" : "` + c.issuer + `",'
	for name in authorizationUrl tokenUrl jwksUrl; do
		echo "  \"$name\" : \"https://id.example.com\","
	done ;;
"create identity-provider/instances")
	cat >&2
	exit 1 ;;
esac
`
		if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "keycloak/provider.sh", "admin")
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "KCADM=" + fake, "CHECK=keycloak/check.sh", "ADMIN=keycloak/admin.sh"}, c.env...)
		out, _ := cmd.CombinedOutput()
		if want := `"clientAuthMethod": "` + c.want + `"`; !strings.Contains(string(out), want) {
			t.Errorf("%s: no %s:\n%s", name, want, out)
		}
	}
}
