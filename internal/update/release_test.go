package update

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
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
