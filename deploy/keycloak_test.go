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
		ProtocolMappers           []struct {
			ProtocolMapper string            `json:"protocolMapper"`
			Config         map[string]string `json:"config"`
		} `json:"protocolMappers"`
	}
	var realm struct {
		Realm                     string   `json:"realm"`
		SSLRequired               string   `json:"sslRequired"`
		RegistrationAllowed       bool     `json:"registrationAllowed"`
		BruteForceProtected       bool     `json:"bruteForceProtected"`
		FailureFactor             int      `json:"failureFactor"`
		DefaultSignatureAlgorithm string   `json:"defaultSignatureAlgorithm"`
		Clients                   []client `json:"clients"`
		Roles                     struct {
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
	if want := []string{"partition-admin", "partition-operator"}; !slices.Equal(roles, want) {
		t.Errorf("roles %q, want %q", roles, want)
	}

	clients := map[string]client{}
	for _, c := range realm.Clients {
		clients[c.ClientID] = c
		if c.DirectAccessGrantsEnabled || c.ImplicitFlowEnabled || c.ServiceAccountsEnabled {
			t.Errorf("%s allows a grant other than the code flow", c.ClientID)
		}
	}
	if len(clients) != 2 {
		t.Fatalf("clients %v, want partition-web and admin-cli", clients)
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
