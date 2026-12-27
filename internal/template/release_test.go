package template

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/GravionLabs/partition/internal/workflowcheck"
)

type job struct {
	If          string            `yaml:"if"`
	Needs       any               `yaml:"needs"`
	Permissions map[string]string `yaml:"permissions"`
	Outputs     map[string]string `yaml:"outputs"`
	Steps       []struct {
		ID  string `yaml:"id"`
		Run string `yaml:"run"`
	} `yaml:"steps"`
}

func jobs(t *testing.T, name string) map[string]job {
	t.Helper()
	var workflow struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(rendered(t, input)[".github/workflows/"+name].Data, &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow.Jobs
}

func TestTheCandidateWorkflowTakesWhatPartitionSends(t *testing.T) {
	workflow := rendered(t, input)[".github/workflows/candidate.yml"]
	if problems := workflowcheck.CandidateProblems(workflow.Data); len(problems) > 0 {
		t.Errorf("repo check would say: %s", strings.Join(problems, "; "))
	}
}

// commit makes an empty commit in the repository.
func commit(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: a commit")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// A hook sets GIT_DIR and the like for the repository it runs in.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestTheFirstCommitIsNotReleased(t *testing.T) {
	all := jobs(t, "release.yml")
	build, release := all["build"], all["release"]
	if build.Outputs["release"] != "${{ steps.history.outputs.release }}" ||
		release.If != "github.event_name == 'push' && needs.build.outputs.release == 'true'" {
		t.Fatalf("the job release does not ask: %q, %v", release.If, build.Outputs)
	}
	// No other job may write, so none releases.
	for name, j := range all {
		if name != "release" && slices.Contains([]string{j.Permissions["contents"], j.Permissions["packages"]}, "write") {
			t.Errorf("the job %s may write", name)
		}
	}
	var script string
	for _, step := range build.Steps {
		if step.ID == "history" {
			script = step.Run
		}
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	for _, want := range []string{"release=false\n", "release=true\n"} {
		commit(t, dir)
		output := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+output, "GIT_DIR="+filepath.Join(dir, ".git"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, err := os.ReadFile(output); err != nil || string(got) != want {
			t.Errorf("%q, %v; want %q", got, err, want)
		}
	}
}

func TestNoVersionTagMatchesACandidate(t *testing.T) {
	files := rendered(t, input)
	var gitVersion struct {
		TagPrefix string `yaml:"tag-prefix"`
	}
	if err := yaml.Unmarshal(files["GitVersion.yml"].Data, &gitVersion); err != nil || gitVersion.TagPrefix == "" {
		t.Fatalf("tag-prefix %q: %v", gitVersion.TagPrefix, err)
	}
	m := regexp.MustCompile(`(?m)^tag_pattern = "(.*)"$`).FindSubmatch(files["cliff.toml"].Data)
	if m == nil {
		t.Fatal("cliff.toml has no tag_pattern")
	}
	for tool, pattern := range map[string]*regexp.Regexp{
		// GitVersion reads a version behind the prefix, at the start of the tag.
		"GitVersion": regexp.MustCompile(`^(?:` + gitVersion.TagPrefix + `)\d+\.\d+`),
		// A basic string of TOML: \\ is one backslash.
		"git-cliff": regexp.MustCompile(strings.ReplaceAll(string(m[1]), `\\`, `\`)),
	} {
		if !pattern.MatchString("v1.2.3") {
			t.Errorf("%s does not read the tag of a release", tool)
		}
		for _, tag := range []string{"candidate/1.2.3", "candidate/1.2.3-rc001", "candidate/v1.2.3"} {
			if pattern.MatchString(tag) {
				t.Errorf("%s reads %s as a version", tool, tag)
			}
		}
	}
}

// The tests of cmd/partition hold what scripts/candidate.sh of partition does;
// the script of a product is the same but for the name of the command.
func TestTheCandidateScriptIsThatOfPartition(t *testing.T) {
	data, err := os.ReadFile("../../scripts/candidate.sh")
	if err != nil {
		t.Fatal(err)
	}
	code := func(script string) string {
		var lines []string
		for line := range strings.Lines(script) {
			if !strings.HasPrefix(strings.TrimSpace(line), "#") {
				lines = append(lines, line)
			}
		}
		return strings.Join(lines, "")
	}
	// What a product names differently.
	want := strings.NewReplacer(
		"\nkeep=5\n", "\nname=greet-tool\nkeep=5\n",
		`echo "partition-$version`, `echo "$name-$version`,
		"read -r id name draft _", "read -r id found draft _",
		`unfinished draft $name."`, `unfinished draft $found."`,
		`"$name" == "$tag"`, `"$found" == "$tag"`,
	).Replace(code(string(data)))
	if got := code(string(rendered(t, input)["scripts/candidate.sh"].Data)); got != want {
		t.Errorf("the scripts differ:\n%s\nwant\n%s", got, want)
	}
}

func TestTheScriptsOfTheProductBuildItsArchives(t *testing.T) {
	dir := write(t, input)
	const version = "1.2.3-rc001"
	out, err := in(dir, "./scripts/release-archives.sh", version, "dist")
	if err != nil {
		t.Fatalf("release-archives.sh: %v\n%s", err, out)
	}
	// candidate.sh takes exactly the four archives with their SHA-256 files.
	if out, err := in(dir, "./scripts/candidate.sh", "files", version, "dist"); err != nil {
		t.Fatalf("candidate.sh files: %v\n%s", err, out)
	}
	archive := "dist/greet-tool-" + version + "-linux-amd64.tar.gz"
	if out, err := in(dir, "tar", "-tzf", archive); err != nil || out != "greet-tool\nREADME.md\n" {
		t.Errorf("%s holds %q: %v", archive, out, err)
	}
	// A license is packed once there is one.
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("a license\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("./scripts/release-archives.sh", version, "licensed")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RELEASE_PLATFORMS=linux/amd64", "GOPROXY=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("with a license: %v\n%s", err, out)
	}
	archive = "licensed/greet-tool-" + version + "-linux-amd64.tar.gz"
	if out, err := in(dir, "tar", "-tzf", archive); err != nil || out != "greet-tool\nREADME.md\nLICENSE\n" {
		t.Errorf("%s holds %q: %v", archive, out, err)
	}
}

// A candidate runs the gate of the commit it builds, and a push to main runs it
// from release.yml only.
func TestTheGateOfTheProductRunsTheCommitOfACandidate(t *testing.T) {
	var workflow struct {
		On struct {
			Push struct {
				Branches []string `yaml:"branches"`
			} `yaml:"push"`
			Call struct {
				Inputs map[string]any `yaml:"inputs"`
			} `yaml:"workflow_call"`
		} `yaml:"on"`
		Jobs map[string]struct {
			Steps []struct {
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(rendered(t, input)[".github/workflows/ci.yml"].Data, &workflow); err != nil {
		t.Fatal(err)
	}
	on := workflow.On
	if _, ok := on.Call.Inputs["ref"]; !ok || slices.Contains(on.Push.Branches, "main") ||
		!slices.Contains(on.Push.Branches, "release/next") {
		t.Errorf("workflow_call %v, push %v", on.Call.Inputs, on.Push.Branches)
	}
	if steps := workflow.Jobs["verify"].Steps; len(steps) == 0 || steps[0].With["ref"] != "${{ inputs.ref }}" {
		t.Errorf("the checkout does not take the input ref: %+v", steps)
	}
}
