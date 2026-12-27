package deploy

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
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
// for them, and the website is deployed once it has them.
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
	if !slices.Contains(release.Needs, "pictures") || !strings.Contains(release.If, "!cancelled()") ||
		strings.Contains(release.If, "needs.pictures") {
		t.Errorf("release: %v if %s", release.Needs, release.If)
	}
	website := jobs["website"]
	if website.Uses != "./.github/workflows/pages.yml" || !slices.Equal(website.Needs, []string{"release"}) ||
		!strings.Contains(website.If, "!cancelled()") || !strings.Contains(website.If, "needs.release.outputs.pictures == 'true'") ||
		website.Permissions["pages"] != "write" || release.Outputs["pictures"] == "" {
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

// A draft of an earlier attempt is completed, a published release stays, and the
// step says whether the release has the pictures.
func TestReleaseIsPublishedWithAndWithoutPictures(t *testing.T) {
	script := stepScript(t, releaseJobs(t)["release"], "Attach the archives and publish")
	const gh = `echo "$*" >>"$STUB/calls"
case "$*" in
*isDraft*) echo "$DRAFT" ;;
*"json assets"*) cat "$STUB/assets" 2>/dev/null || true ;;
"release upload"*) shift 3; for f in "$@"; do [ "$f" = --clobber ] || basename "$f" >>"$STUB/assets"; done ;;
esac
`
	archive := []string{"partition-pictures-1.2.3.tar.gz", "partition-pictures-1.2.3.tar.gz.sha256"}
	for name, c := range map[string]struct {
		draft        string
		dist, assets []string
		pictures     string
	}{
		"a draft with pictures":       {"true", archive, nil, "true"},
		"a draft without them":        {"true", []string{"partition-1.2.3-linux-amd64.tar.gz"}, nil, "false"},
		"published with them":         {"false", nil, archive, "true"},
		"published without their sum": {"false", nil, archive[:1], "false"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(file, text string) {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("scripts/publish-image.sh", "")
			if err := os.Chmod(filepath.Join(dir, "scripts/publish-image.sh"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range c.dist {
				write("dist/"+f, "x")
			}
			if c.assets != nil {
				write("assets", strings.Join(c.assets, "\n")+"\n")
			}
			out, err := runStep(t, dir, script, map[string]string{"gh": gh}, "STUB="+dir, "RUNNER_TEMP="+dir,
				"DRAFT="+c.draft, "TAG=v1.2.3", "VERSION=1.2.3", "GITHUB_OUTPUT="+filepath.Join(dir, "output"))
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := readFile(t, filepath.Join(dir, "output")); got != "pictures="+c.pictures+"\n" {
				t.Errorf("output %q", got)
			}
			if warned := strings.Contains(out, "::warning title=Release without pictures::"); warned != (c.pictures == "false") {
				t.Errorf("warned %v:\n%s", warned, out)
			}
			if published := strings.Contains(readFile(t, filepath.Join(dir, "calls")), "--draft=false"); published != (c.draft == "true") {
				t.Errorf("published %v", published)
			}
		})
	}
}
