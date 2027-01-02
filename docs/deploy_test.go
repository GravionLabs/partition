package docs_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestTheWebAppHasOneDefaultPort(t *testing.T) {
	t.Parallel()
	published := regexp.MustCompile(`\$\{PARTITION_WEB_PORT-(\d+)\}:(\d+)"`).
		FindStringSubmatch(read(t, "../deploy/compose.dispatcher.web.yaml"))
	if published == nil {
		t.Fatal("compose.dispatcher.web.yaml publishes no web port")
	}
	port := published[1]
	named := regexp.MustCompile(`--web-listen[= ](?:<[^>]*>|[\w.]+):(\d+)` +
		`|--web https://<dispatcher host>:(\d+)` +
		`|https://<dispatcher host>:(\d+)/(?:items/|` + "`" + `, the address of)` +
		`|PARTITION_WEB_PORT=(\d+)`)
	count := 0
	for _, path := range append([]string{
		"../deploy/compose.dispatcher.web.yaml", "../deploy/compose.demo.yaml",
		"../deploy/.env.example", "../deploy/service.env.example", "running.md", "services.md", "container.md", "web-setup.md",
	}, manualPages(t)...) {
		for _, m := range named.FindAllStringSubmatch(read(t, path), -1) {
			// The guide says how to keep the port the default was before.
			if m[4] == "8444" && path == "container.md" {
				continue
			}
			count++
			if found := m[1] + m[2] + m[3] + m[4]; found != port {
				t.Errorf("%s gives the web app port %s, not %s: %s", path, found, port, m[0])
			}
		}
	}
	if count < 7 {
		t.Errorf("only %d places name the port of the web app", count)
	}
	if published[2] != port {
		t.Errorf("the web app listens on port %s in its container, not %s", published[2], port)
	}
	upstreams := regexp.MustCompile(`dispatcher:\d+`).FindAllString(read(t, "../deploy/demo/nginx.conf"), -1)
	if !slices.Contains(upstreams, "dispatcher:"+port) {
		t.Errorf("demo/nginx.conf does not reach the web app on port %s", port)
	}
}

func TestTheEnvExampleHasEveryOptionalVariableOfTheGuide(t *testing.T) {
	t.Parallel()
	// The variables of Keycloak stand with the sign-in.
	var guide string
	for _, page := range []string{"running.md", "container.md", "logs.md", "web-setup.md"} {
		guide += read(t, page)
	}
	example := read(t, "../deploy/.env.example")
	files, err := filepath.Glob("../deploy/compose*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Optional is what a compose file of operation has a default for.
	variable := regexp.MustCompile(`\$\{([A-Z_]+):?-`)
	seen := map[string]bool{}
	for _, file := range files {
		// The demo and the stand-in do not read deploy/.env of an operator.
		if name := filepath.Base(file); name == "compose.demo.yaml" || name == "compose.standin.yaml" {
			continue
		}
		for _, m := range variable.FindAllStringSubmatch(read(t, file), -1) {
			name := m[1]
			if seen[name] || !regexp.MustCompile(`\b`+name+`\b`).MatchString(guide) {
				continue
			}
			seen[name] = true
			if !strings.Contains(example, "\n# "+name+"=") {
				t.Errorf("deploy/.env.example lacks the optional %s as a comment", name)
			}
		}
	}
	// The guide names those of Keycloak's providers and of the container.
	if len(seen) < 15 {
		t.Errorf("only %d optional variables found", len(seen))
	}
}

func TestTheGuideNamesTheVariablesOfTheServices(t *testing.T) {
	t.Parallel()
	guide := read(t, "services.md")
	variables := regexp.MustCompile(`(?m)^([A-Z_]+)=`).FindAllStringSubmatch(read(t, "../deploy/service.env.example"), -1)
	if len(variables) == 0 {
		t.Fatal("service.env.example sets no variable")
	}
	for _, m := range variables {
		if !strings.Contains(guide, "| `"+m[1]+"` |") {
			t.Errorf("docs/services.md has no line for %s of service.env", m[1])
		}
	}
}
