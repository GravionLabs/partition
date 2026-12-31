package update

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// The release has to make what Install checks, before it is published.
func TestTheReleaseAttestsWhatUpdateChecks(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../" + releaseSigner.workflow)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Permissions map[string]string
			Steps       []struct {
				Name, Uses, Run string
				With            map[string]any
			}
		}
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	for name, job := range workflow.Jobs {
		if got := job.Permissions["attestations"] == "write"; got != (name == "release") {
			t.Errorf("job %s may write attestations: %v", name, got)
		}
	}
	release := workflow.Jobs["release"]
	if release.Permissions["id-token"] != "write" {
		t.Error("the job that attests has no identity")
	}
	var order []string
	for _, step := range release.Steps {
		switch {
		case strings.HasPrefix(step.Uses, "actions/attest-build-provenance@"):
			subjects, _ := step.With["subject-path"].(string)
			for _, want := range []string{"/dist/*.tar.gz", "/binaries/*"} {
				if !strings.Contains(subjects, want) {
					t.Errorf("subject-path %q has no %s", subjects, want)
				}
			}
			order = append(order, "attest")
		case strings.Contains(step.Run, `/dist/partition-$VERSION.sigstore.jsonl"`):
			order = append(order, "attach")
		case strings.Contains(step.Run, "--draft=false"):
			order = append(order, "publish")
		}
	}
	if !slices.Equal(order, []string{"attest", "attach", "publish"}) {
		t.Errorf("steps = %v", order)
	}
}

// A cache can be written by another run, so what it holds would be signed too.
func TestWhatIsSignedIsBuiltWithoutACache(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"release.yml", "candidate.yml"} {
		data, err := os.ReadFile("../../.github/workflows/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var workflow struct {
			Jobs map[string]struct {
				Steps []struct {
					Uses string
					With map[string]any
				}
			}
		}
		if err := yaml.Unmarshal(data, &workflow); err != nil {
			t.Fatal(err)
		}
		found := 0
		for job, j := range workflow.Jobs {
			for _, step := range j.Steps {
				action, _, _ := strings.Cut(step.Uses, "@")
				option := map[string]string{"actions/setup-go": "cache", "actions/setup-node": "package-manager-cache"}[action]
				if strings.HasPrefix(action, "actions/cache") {
					t.Errorf("%s: job %s uses %s", name, job, action)
				}
				if option == "" {
					continue
				}
				found++
				if step.With[option] != false {
					t.Errorf("%s: job %s: %s without %s: false", name, job, action, option)
				}
			}
		}
		if found == 0 {
			t.Errorf("%s sets up no toolchain", name)
		}
	}
}
