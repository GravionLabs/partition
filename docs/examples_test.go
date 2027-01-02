package docs_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/worker"
	"go.yaml.in/yaml/v4"
)

// A block of YAML; one in a list is indented as its fence is.
var yamlBlock = regexp.MustCompile("(?ms)^([ \t]*)```ya?ml[ \t]*\n(.*?)^[ \t]*```[ \t]*$")

// publishedYAML returns the YAML examples of the pages the site publishes, by
// page and line.
func publishedYAML(t *testing.T) map[string]string {
	t.Helper()
	blocks := map[string]string{}
	for _, name := range publishedPages(t) {
		page := read(t, name)
		for _, m := range yamlBlock.FindAllStringSubmatchIndex(page, -1) {
			indent := page[m[2]:m[3]]
			var block strings.Builder
			for line := range strings.Lines(page[m[4]:m[5]]) {
				block.WriteString(strings.TrimPrefix(line, indent))
			}
			at := filepath.Base(name) + " line " + strconv.Itoa(1+strings.Count(page[:m[0]], "\n"))
			blocks[at] = block.String()
		}
	}
	return blocks
}

// loadSchedule and loadSettings check a file as partition settings schedule and
// partition settings worker do.
func loadSchedule(text string) error {
	var entry config.Worker
	if err := known(text, &entry); err != nil {
		return err
	}
	return entry.WorkerSchedule.Check()
}

func loadSettings(text string) error {
	var values protocol.WorkerValues
	if err := known(text, &values); err != nil {
		return err
	}
	return config.CheckWorkerValues(values)
}

func known(text string, into any) error {
	decoder := yaml.NewDecoder(strings.NewReader(text))
	decoder.KnownFields(true)
	return decoder.Decode(into)
}

// loadExample loads an example as the file it is of and returns which that is.
// A part of partition.yaml is completed to a whole file.
func loadExample(t *testing.T, dir, text string) (string, error) {
	t.Helper()
	var document map[string]any
	if err := yaml.Unmarshal([]byte(text), &document); err != nil {
		return "", err
	}
	has := func(keys ...string) bool {
		return slices.ContainsFunc(keys, func(k string) bool { _, ok := document[k]; return ok })
	}
	only := func(keys ...string) bool {
		return !slices.ContainsFunc(slices.Collect(maps.Keys(document)), func(k string) bool { return !slices.Contains(keys, k) })
	}
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	switch {
	case has("issues"):
		_, err := config.LoadReplaySet(write("set.yaml", text))
		return "replay set", err
	case has("on"):
		return "workflow", nil // of GitHub, which partition does not load
	case has("harnesses", "dispatcher_fingerprint"):
		_, err := worker.LoadConfig(write("worker.yaml", text))
		return "worker.yaml", err
	case only("inherit", "follow_version", "deploy"):
		_, err := worker.LoadConfig(write("worker.yaml", text+"slots: 1\nrepositories: /clones/{owner}/{repo}\n"+
			"dispatcher_fingerprint: sha256:"+strings.Repeat("0", 64)+"\nharnesses: [{harness: claude, accounts: [personal]}]\n"))
		return "worker.yaml", err
	case has("schedule"):
		return "schedule", loadSchedule(text)
	case only("slots", "shares", "lend", "lean_sessions", "time_limit", "grace", "remove_kept_after", "repositories", "worktree_dir", "tiers") && !isRepositoriesSection(document):
		return "worker settings", loadSettings(text)
	}
	flows, _ := document["flows"].(map[string]any)
	if flows == nil {
		flows = map[string]any{}
		document["flows"] = flows
	}
	if _, ok := flows["standard"]; !ok {
		flows["standard"] = map[string]any{"flow": "default"}
	}
	if !has("routes") {
		document["routes"] = []any{map[string]any{"policy": "standard"}}
	}
	// A certificate authority that web.ca_file names relative to the file.
	if web, ok := document["web"].(map[string]any); ok {
		if ca, ok := web["ca_file"].(string); ok && !strings.HasPrefix(ca, "~/") && !filepath.IsAbs(ca) {
			certificate(t, filepath.Join(dir, ca))
		}
	}
	// The prompt files an example names.
	for _, m := range regexp.MustCompile(`prompt:\s*([^\s,}]+)`).FindAllStringSubmatch(text, -1) {
		write(m[1], "Do the work.")
	}
	whole, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	_, err = config.Load(write("partition.yaml", string(whole)), flow.Builtin())
	return "partition.yaml", err
}

// isRepositoriesSection tells the section repositories of partition.yaml from
// the key of that name of a worker, which is a path.
func isRepositoriesSection(document map[string]any) bool {
	_, ok := document["repositories"].(map[string]any)
	return ok
}

func TestEveryYAMLExampleOfThePublishedPagesLoads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	certificate(t, filepath.Join(home, ".config", "partition", "ca.pem"))
	// A placeholder such as <dispatcher host> stands for what a reader fills in.
	placeholder := regexp.MustCompile(`<[^<>\n]+>`)
	found := map[string]int{}
	for at, text := range publishedYAML(t) {
		text = placeholder.ReplaceAllString(text, "server")
		kind, err := loadExample(t, t.TempDir(), text)
		if err != nil {
			t.Errorf("%s (%s): %v", at, kind, err)
		}
		found[kind]++
	}
	for _, kind := range []string{"partition.yaml", "replay set", "schedule", "worker settings"} {
		if found[kind] == 0 {
			t.Errorf("no example of %s was found", kind)
		}
	}
}

func TestLoadExampleRefusesAWrongOne(t *testing.T) {
	t.Parallel()
	for _, wrong := range []string{
		"flows:\n  bug:\n    flow: nothing\n",
		"request_timeout: 30s\nunknown: 1\n",
		"slots: 0\n",
		"time_zone: Local\nschedule: []\n",
		"harnesses: []\n",
	} {
		if kind, err := loadExample(t, t.TempDir(), wrong); err == nil {
			t.Errorf("%q passes as %s", wrong, kind)
		}
	}
}

// certificate writes the certificate of a certificate authority to the path.
func certificate(t *testing.T, path string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
}
