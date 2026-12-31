package deploy

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

type releaseJob struct {
	If, Uses        string
	Needs           []string
	Permissions     map[string]string
	Outputs         map[string]string
	ContinueOnError bool `yaml:"continue-on-error"`
	Steps           []struct {
		Name, ID, If, Uses, Run string
		ContinueOnError         bool `yaml:"continue-on-error"`
		With                    map[string]any
	}
}

func releaseJobs(t *testing.T) map[string]releaseJob {
	t.Helper()
	var w struct{ Jobs map[string]releaseJob }
	if err := yaml.Unmarshal([]byte(readFile(t, "../.github/workflows/release.yml")), &w); err != nil {
		t.Fatal(err)
	}
	return w.Jobs
}

func stepScript(t *testing.T, job releaseJob, name string) string {
	t.Helper()
	for _, s := range job.Steps {
		if s.Name == name {
			return s.Run
		}
	}
	t.Fatalf("no step %q", name)
	return ""
}

// runStep runs the script of a step as the runner does, with stubs on the PATH.
func runStep(t *testing.T, dir, script string, stubs map[string]string, env ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	bin := t.TempDir()
	for name, text := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH")), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The pictures are taken by a job that may only read, a release does not wait
// for them, a job after it attaches them with no other right to write, and the
// website is deployed once the release has them.
func TestReleaseWorkflowTakesThePictures(t *testing.T) {
	jobs := releaseJobs(t)
	pictures := jobs["pictures"]
	if !maps.Equal(pictures.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("permissions of pictures: %v", pictures.Permissions)
	}
	for _, s := range pictures.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") && (s.With["persist-credentials"] != false || s.With["ref"] != nil) {
			t.Errorf("checkout of pictures: %v", s.With)
		}
		if s.Name == "Take the pictures" && !s.ContinueOnError {
			t.Error("a failure to take the pictures fails the run")
		}
	}
	if !pictures.ContinueOnError {
		t.Error("a failed job pictures fails the run")
	}
	release := jobs["release"]
	if !slices.Equal(release.Needs, []string{"gate", "build", "image"}) || !strings.Contains(release.If, "!cancelled()") {
		t.Errorf("release: %v if %s", release.Needs, release.If)
	}
	attach := jobs["attach"]
	if !slices.Equal(attach.Needs, []string{"build", "release", "pictures"}) || !maps.Equal(attach.Permissions, map[string]string{"contents": "write"}) ||
		attach.If != "${{ !cancelled() && github.event_name == 'push' && needs.release.result == 'success' }}" {
		t.Errorf("attach: %v with %v if %s", attach.Needs, attach.Permissions, attach.If)
	}
	for _, s := range attach.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") {
			t.Error("the job that may write to the release checks out the repository")
		}
		if strings.HasPrefix(s.Uses, "actions/download-artifact@") && (s.If != "needs.pictures.outputs.uploaded == 'success'" || s.ContinueOnError) {
			t.Errorf("the pictures are downloaded if %q", s.If)
		}
	}
	if got := pictures.Outputs["uploaded"]; got != "${{ steps.upload.outcome }}" {
		t.Errorf("pictures says %q", got)
	}
	website := jobs["website"]
	if website.Uses != "./.github/workflows/pages.yml" || !slices.Equal(website.Needs, []string{"attach"}) ||
		!strings.Contains(website.If, "!cancelled()") || !strings.Contains(website.If, "needs.attach.outputs.pictures == 'true'") ||
		website.Permissions["pages"] != "write" || attach.Outputs["pictures"] == "" {
		t.Errorf("website: %+v", website)
	}
}

func TestReleaseTakesThePicturesIntoOneArchive(t *testing.T) {
	script := stepScript(t, releaseJobs(t)["pictures"], "Take the pictures")
	for name, fails := range map[string]bool{"taken": false, "failed": true} {
		t.Run(name, func(t *testing.T) {
			dir, temp := t.TempDir(), t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			stub := "#!/bin/sh\nmkdir -p \"$PARTITION_SCREENSHOTS_DIR\"\necho p >\"$PARTITION_SCREENSHOTS_DIR/board-light.png\"\n"
			if fails {
				stub = "#!/bin/sh\necho 'screenshots: no Chrome, 100% sure'\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts/screenshots.sh"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := runStep(t, dir, script, map[string]string{"sha256sum": "echo \"sum  $1\"\n"},
				"RUNNER_TEMP="+temp, "PARTITION_SCREENSHOTS_DIR="+filepath.Join(temp, "pictures"), "VERSION=1.2.3")
			archive := filepath.Join(temp, "archive/partition-pictures-1.2.3.tar.gz")
			if fails {
				if err == nil || !strings.Contains(out, "::warning title=No pictures of the web app::Taking them failed: screenshots: no Chrome, 100%25 sure%0A") {
					t.Errorf("%v\n%s", err, out)
				}
				if _, err := os.Stat(archive); !os.IsNotExist(err) {
					t.Errorf("an archive of a failed run: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			list, err := exec.Command("tar", "-tzf", archive).Output()
			if err != nil || string(list) != "board-light.png\n" {
				t.Errorf("archive: %q, %v", list, err)
			}
			if sum := readFile(t, archive+".sha256"); sum != "sum  partition-pictures-1.2.3.tar.gz\n" {
				t.Errorf("sum: %q", sum)
			}
		})
	}
}

// The pictures are added to the published release, also by a run that is run
// again: what is there stays, and half of it is replaced as a whole.
func TestThePicturesAreAttachedToTheRelease(t *testing.T) {
	script := stepScript(t, releaseJobs(t)["attach"], "Attach the pictures")
	const gh = `echo "$*" >>"$STUB/calls"
case "$*" in
"release view v1.2.3 --json assets"*) [ -z "$DOWN" ] || exit 1; cat "$STUB/assets" ;;
"release upload v1.2.3 "*" --clobber") [ "${4##*/}" != "$REFUSED" ] || exit 1; echo "${4##*/}" >>"$STUB/uploaded" ;;
*) exit 1 ;;
esac
`
	const archive, sum = "partition-pictures-1.2.3.tar.gz", "partition-pictures-1.2.3.tar.gz.sha256"
	both := []string{archive, sum}
	for name, c := range map[string]struct {
		taken, assets, uploaded []string
		env                     string
		output                  string
		fails                   bool
	}{
		"taken":                        {taken: both, uploaded: both, output: "pictures=true\n"},
		"not taken":                    {output: "pictures=false\n"},
		"attached by an earlier run":   {taken: both, assets: both, output: "pictures=true\n"},
		"attached, and now not taken":  {assets: both, output: "pictures=true\n"},
		"half attached":                {taken: both, assets: both[:1], uploaded: both, output: "pictures=true\n"},
		"half attached, and not taken": {assets: both[:1], output: "pictures=false\n"},
		"without its sum":              {taken: both[:1], output: "pictures=false\n"},
		"a wrong sum":                  {taken: both, env: "SUM_STATUS=1", fails: true},
		"an upload that fails":         {taken: both, env: "REFUSED=" + sum, uploaded: both[:1], fails: true},
		"a release that is not read":   {taken: both, env: "DOWN=1", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, lines := range map[string][]string{"assets": append([]string{"partition-1.2.3-linux-amd64.tar.gz"}, c.assets...), "uploaded": nil, "output": nil} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(strings.Join(append(lines, ""), "\n")), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(dir, "pictures"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, file := range c.taken {
				if err := os.WriteFile(filepath.Join(dir, "pictures", file), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, err := runStep(t, dir, script, map[string]string{"gh": gh, "sha256sum": "exit ${SUM_STATUS:-0}\n"}, "STUB="+dir, "RUNNER_TEMP="+dir,
				"TAG=v1.2.3", "VERSION=1.2.3", "GITHUB_OUTPUT="+filepath.Join(dir, "output"), c.env)
			if (err != nil) != c.fails {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := readFile(t, filepath.Join(dir, "output")); got != c.output {
				t.Errorf("output %q", got)
			}
			if got := strings.Fields(readFile(t, filepath.Join(dir, "uploaded"))); !slices.Equal(got, c.uploaded) {
				t.Errorf("uploaded %q", got)
			}
			if warned := strings.Contains(out, "::warning title=Release without pictures::"); warned != (c.output == "pictures=false\n") {
				t.Errorf("warned %v:\n%s", warned, out)
			}
		})
	}
}
