package deploy

import (
	"path/filepath"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v3"
)

// defaultOfVariable replaces ${NAME:-value} and ${NAME-value} by value.
var defaultOfVariable = regexp.MustCompile(`\$\{[A-Z_]+:?-([^}]*)\}`)

// publishedPorts returns the host ports a compose file publishes without any
// variable set. A free port and one that has to be set are none.
func publishedPorts(t *testing.T, path string) []string {
	t.Helper()
	var compose struct {
		Services map[string]struct {
			Ports []string `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, path)), &compose); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	// The address may hold a variable without a default, with colons.
	hostPort := regexp.MustCompile(`(\d+):\d+$`)
	var ports []string
	for _, service := range compose.Services {
		for _, port := range service.Ports {
			if m := hostPort.FindStringSubmatch(defaultOfVariable.ReplaceAllString(port, "$1")); m != nil {
				ports = append(ports, m[1])
			}
		}
	}
	return ports
}

func TestNoTwoComposeFilesPublishTheSameDefaultPort(t *testing.T) {
	files, err := filepath.Glob("compose*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, file := range files {
		for _, port := range publishedPorts(t, file) {
			if other, ok := by[port]; ok && other != file {
				t.Errorf("%s and %s both publish port %s", other, file, port)
			}
			by[port] = file
		}
	}
	for _, port := range []string{"5432", "8443", "8444", "8445", "8446", "8449", "45341"} {
		if by[port] == "" {
			t.Errorf("no compose file was read to publish port %s", port)
		}
	}
}
