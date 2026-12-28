package template

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

var input = Input{Repo: "acme/greet-tool", Idea: "\nGreets {{.Name}} by name.\n\n", Version: "1.2.3"}

// adr has the table of the files of the template.
const adr = "../../docs/adr/0019-a-new-product-starts-from-a-template.md"

// later are the files of the table that the candidate and release workflows
// bring.
var later = []string{
	".github/workflows/candidate.yml", "scripts/candidate.sh", ".github/workflows/release.yml",
	"scripts/release-archives.sh", "GitVersion.yml", "cliff.toml",
}

func rendered(t *testing.T, in Input) map[string]File {
	t.Helper()
	files, err := Render("cli", in)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]File{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	return byPath
}

func TestTheTemplateHasTheFilesOfTheTableOfTheADR(t *testing.T) {
	data, err := os.ReadFile(adr)
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(data), "#### Files of the first template")
	table, _, _ = strings.Cut(table, "The first issues lie in the template")
	if !found {
		t.Fatal("the ADR has no table of files")
	}
	var want []string
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 3 {
			continue
		}
		for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(cells[1], -1) {
			if path := strings.ReplaceAll(m[1], "<name>", "greet-tool"); !slices.Contains(later, path) {
				want = append(want, path)
			}
		}
	}
	var got []string
	for path := range rendered(t, input) {
		got = append(got, path)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rendered %q\nthe table %q", got, want)
	}
}

func TestNoPlaceholderIsLeft(t *testing.T) {
	// An idea without braces, so that every brace left is one of the template.
	in := input
	in.Idea = "Greets people."
	// ${{ }} is an expression of GitHub.
	placeholder := regexp.MustCompile(`(^|[^$])\{\{|<name>|cmd/name\b`)
	for path, f := range rendered(t, in) {
		if placeholder.Match(f.Data) || placeholder.MatchString(path) || strings.HasSuffix(path, ".tmpl") {
			t.Errorf("%s has a placeholder:\n%s", path, f.Data)
		}
	}
}

func TestTheFilesAreThoseOfTheRepositoryAndTheIdea(t *testing.T) {
	files := rendered(t, input)
	for path, want := range map[string]string{
		"go.mod":                 "module github.com/acme/greet-tool\n",
		"README.md":              "# greet-tool\n\nGreets {{.Name}} by name.\n\n## Build and start\n",
		".gitignore":             "\n/greet-tool\n",
		"cmd/greet-tool/main.go": "Usage: greet-tool <command>",
		"AGENTS.md":              "The gate is `scripts/verify.sh`",
		".agents/config.json":    `"gate": "scripts/verify.sh"`,
	} {
		if !strings.Contains(string(files[path].Data), want) {
			t.Errorf("%s lacks %q:\n%s", path, want, files[path].Data)
		}
	}
}

func TestTheProductSaysWhereItCameFrom(t *testing.T) {
	for _, version := range []string{"1.2.3", "dev", `a "quoted" one`} {
		in := input
		in.Version = version
		var got map[string]string
		if err := json.Unmarshal(rendered(t, in)[".partition/template.json"].Data, &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got["kind"] != "cli" || got["partition"] != version {
			t.Errorf("template.json of %q: %v", version, got)
		}
	}
}

func TestTheWorkflowHasTheCheckVerifyThatRunsTheGate(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(rendered(t, input)[".github/workflows/ci.yml"].Data, &workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs["verify"].Steps {
		if step.Run == "scripts/verify.sh" {
			return
		}
	}
	t.Errorf("no job verify runs the gate: %+v", workflow.Jobs)
}

func TestWhatCannotNameAProductIsRefused(t *testing.T) {
	with := func(change func(*Input)) Input {
		in := input
		change(&in)
		return in
	}
	repo := func(name string) Input { return with(func(in *Input) { in.Repo = name }) }
	for name, in := range map[string]Input{
		"no repository":     repo(""),
		"no owner":          repo("greet"),
		"a path":            repo("acme/greet/more"),
		"a dot folder":      repo("acme/.github"),
		"an underscore":     repo("acme/_greet"),
		"a trailing dot":    repo("acme/greet."),
		"a space":           repo("acme/greet tool"),
		"a folder of tests": repo("acme/testdata"),
		"vendor":            repo("acme/vendor"),
		"no idea":           with(func(in *Input) { in.Idea = " \n" }),
		"no version":        with(func(in *Input) { in.Version = "" }),
	} {
		if files, err := Render("cli", in); err == nil {
			t.Errorf("%s: %d files rendered", name, len(files))
		}
	}
	for _, kind := range []string{"", ".", "web", "cli/cmd"} {
		if files, err := Render(kind, input); err == nil {
			t.Errorf("kind %q: %d files rendered", kind, len(files))
		}
	}
}

// write puts the rendered files into an empty folder.
func write(t *testing.T, in Input) string {
	t.Helper()
	dir := t.TempDir()
	for path, f := range rendered(t, in) {
		full := filepath.Join(dir, filepath.FromSlash(path))
		mode := os.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, f.Data, mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// in runs a command in the product, which gets no module and no newer Go from
// the network.
func in(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestTheGateOfTheProductPasses(t *testing.T) {
	dir := write(t, input)
	// The gate is the file itself, as CI and a session start it.
	out, err := in(dir, "./scripts/verify.sh")
	if err != nil {
		t.Fatalf("the gate: %v\n%s", err, out)
	}
	if !strings.Contains(out, "ok") || !strings.Contains(out, "github.com/acme/greet-tool/cmd/greet-tool") {
		t.Errorf("the gate ran no test of the command:\n%s", out)
	}
	for args, want := range map[string]string{"version": "4.5.6\n", "help": "Usage: greet-tool <command>"} {
		out, err := in(dir, "go", "run", "-ldflags", "-X main.version=4.5.6", "./cmd/greet-tool", args)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s", args, err, out)
		}
	}
	// And it is a gate: it fails on a file that is not formatted.
	if err := os.WriteFile(filepath.Join(dir, "cmd", "greet-tool", "other.go"), []byte("package main\nvar  other int\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := in(dir, "./scripts/verify.sh"); err == nil || !strings.Contains(out, "not formatted") {
		t.Errorf("the gate passed an unformatted file: %v\n%s", err, out)
	}
}
