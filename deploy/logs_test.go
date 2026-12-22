package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var logsVariables = []string{
	"SEQ_BIND_ADDRESS",
	"SEQ_ACCEPT_EULA",
	"SEQ_ADMIN_PASSWORD_HASH",
	"SEQ_CERT_FILE",
	"SEQ_KEY_FILE",
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestComposeRunsSeqByHandWithLimits(t *testing.T) {
	compose := readFile(t, "compose.logs.yaml")

	images := regexp.MustCompile(`(?m)^    image: (.+)$`).FindAllStringSubmatch(compose, -1)
	if len(images) != 2 {
		t.Fatalf("want 2 services with an image, got %d", len(images))
	}
	pinned := regexp.MustCompile(`^datalust/seq:\d+\.\d+\.\d+$`)
	for _, image := range images {
		if !pinned.MatchString(image[1]) || image[1] != images[0][1] {
			t.Errorf("image %q is not the one pinned version", image[1])
		}
	}
	for _, key := range []string{`restart: "no"`, "mem_limit: "} {
		if n := strings.Count(compose, "\n    "+key); n != len(images) {
			t.Errorf("%q in %d of %d services", key, n, len(images))
		}
	}
	if n := strings.Count(compose, "restart:"); n != len(images) {
		t.Errorf("%d restart policies, want %d times no", n, len(images))
	}
	for _, want := range []string{
		"- seq-data:/data\n",
		"\nvolumes:\n  seq-data:\n",
		"SEQ_FIRSTRUN_ADMINPASSWORDHASH: ${SEQ_ADMIN_PASSWORD_HASH:?",
		`SEQ_FIRSTRUN_REQUIREAUTHENTICATIONFORHTTPINGESTION: "true"`,
		"/data/Certificates/443.pem",
		"/data/Certificates/45341.pem",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose.logs.yaml lacks %q", want)
		}
	}
	if strings.Contains(compose, "0.0.0.0") {
		t.Error("compose.logs.yaml names 0.0.0.0")
	}
}

func TestSeqPublishesOnlyTLSOnTheGivenAddress(t *testing.T) {
	compose := readFile(t, "compose.logs.yaml")
	var ports []string
	for _, m := range regexp.MustCompile(`(?m)^      - "(\$\{SEQ_BIND_ADDRESS.*)"`).FindAllStringSubmatch(compose, -1) {
		ports = append(ports, regexp.MustCompile(`^\$\{SEQ_BIND_ADDRESS:\?[^}]*\}`).ReplaceAllString(m[1], "address"))
	}
	if want := []string{"address:8444:443", "address:45341:45341"}; !slices.Equal(ports, want) {
		t.Errorf("published ports = %q, want %q", ports, want)
	}
	if n := strings.Count(compose, "ports:"); n != 1 {
		t.Errorf("%d port lists, want 1", n)
	}
}

// The check runs here as it does in its container, with the sh of this machine.
func TestSeqRefusesAnAddressOutsideTheLAN(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	compose := readFile(t, "compose.logs.yaml")
	_, script, found := strings.Cut(compose, "      - |\n")
	script, _, end := strings.Cut(script, "\n\n")
	if !found || !end {
		t.Fatal("no script of the address check")
	}
	script = strings.ReplaceAll(script, "$$", "$")

	for address, want := range map[string]bool{
		"192.168.1.10": true,
		"10.0.0.5":     true,
		"172.16.0.1":   true,
		"172.31.9.9":   true,
		"127.0.0.1":    true,
		"0.0.0.0":      false,
		"0":            false,
		"":             false,
		"::":           false,
		"[::]":         false,
		"*":            false,
		"172.32.0.1":   false,
		"203.0.113.7":  false,
		"server":       false,
	} {
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = []string{"SEQ_BIND_ADDRESS=" + address}
		if err := cmd.Run(); (err == nil) != want {
			t.Errorf("address %q: accepted = %v, want %v", address, err == nil, want)
		}
	}
}

// `docker compose config` reads the file and starts nothing.
func TestComposeRefusesToStartWithoutItsValues(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker Compose is not available")
	}
	config := func(t *testing.T, without string) (string, error) {
		var env strings.Builder
		for _, name := range logsVariables {
			value := "/x"
			if name == "SEQ_BIND_ADDRESS" {
				value = "192.168.1.10" // Compose checks that it is an address
			}
			if name != without {
				env.WriteString(name + "=" + value + "\n")
			}
		}
		file := filepath.Join(t.TempDir(), "env")
		if err := os.WriteFile(file, []byte(env.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("docker", "compose", "--env-file", file, "--file", "compose.logs.yaml", "config", "--quiet")
		// A value of the caller's environment would win over the file.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "SEQ_") })
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := config(t, ""); err != nil {
		t.Fatalf("with every value: %v\n%s", err, out)
	}
	for _, name := range logsVariables {
		out, err := config(t, name)
		if err == nil || !strings.Contains(out, name) {
			t.Errorf("without %s: err = %v, output:\n%s", name, err, out)
		}
	}
}

func TestTheEnvExampleNamesTheLogVariablesWithoutValues(t *testing.T) {
	example := readFile(t, ".env.example")
	for _, name := range logsVariables {
		if !strings.Contains(example, "\n"+name+"=\n") {
			t.Errorf(".env.example should name %s without a value", name)
		}
	}
}
