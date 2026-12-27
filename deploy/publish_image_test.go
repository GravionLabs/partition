package deploy

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Only the job that releases may write packages, it runs on a push alone, and it
// waits for the job that built and ran the image without that right.
func TestReleaseWorkflowPublishesTheImage(t *testing.T) {
	jobs := releaseJobs(t)
	for name, job := range jobs {
		if _, ok := job.Permissions["packages"]; ok != (name == "release") {
			t.Errorf("permissions of %s: %v", name, job.Permissions)
		}
	}
	image := jobs["image"]
	if !maps.Equal(image.Permissions, map[string]string{"contents": "read"}) || image.If != "" {
		t.Errorf("image: %v if %q", image.Permissions, image.If)
	}
	if got := stepScript(t, image, "Build and check the image"); !strings.HasPrefix(got, "scripts/publish-image.sh check ") {
		t.Errorf("image runs %q", got)
	}
	release := jobs["release"]
	if !slices.Contains(release.Needs, "image") || !strings.Contains(release.If, "needs.image.result == 'success'") ||
		!strings.Contains(release.If, "github.event_name == 'push'") {
		t.Errorf("release: %v if %s", release.Needs, release.If)
	}
	// The released commit is checked out after the action of the draft.
	var names []string
	for _, s := range release.Steps {
		names = append(names, s.Name)
	}
	order := []string{"Create the draft release", "Check out the released commit", "Attach the archives and publish"}
	at := -1
	for _, name := range order {
		i := slices.Index(names, name)
		if i <= at {
			t.Fatalf("steps %q are not in the order %q", names, order)
		}
		at = i
	}
	workflow := readFile(t, "../.github/workflows/release.yml")
	for _, path := range []string{"Dockerfile", "scripts/build-image.sh", "scripts/publish-image.sh"} {
		if !strings.Contains(workflow, "\n      - "+path+"\n") {
			t.Errorf("a pull request that changes %s does not build the image", path)
		}
	}
}

// The image is pushed before the draft is published, latest moves only to the
// highest stable version, and a published release is left as it is.
func TestReleasePushesTheImageBeforeItPublishes(t *testing.T) {
	script := stepScript(t, releaseJobs(t)["release"], "Attach the archives and publish")
	const gh = `echo "gh $*" >>"$STUB/calls"
case "$*" in
*isDraft*) echo "$DRAFT" ;;
*isPrerelease*) echo "$PRE" ;;
"release list"*) printf 'v1.2.0\nv1.10.0\ncandidate/9.0.0-rc001\n' ;;
esac
`
	for name, c := range map[string]struct {
		version, draft, pre string
		pushFails           bool
		push                string
	}{
		"the highest version":          {version: "1.11.0", draft: "true", pre: "false", push: "1.11.0 ghcr.io/gravionlabs/partition --latest"},
		"a lower one, run again":       {version: "1.9.0", draft: "true", pre: "false", push: "1.9.0 ghcr.io/gravionlabs/partition"},
		"a pre-release version":        {version: "2.0.0-rc1", draft: "true", pre: "false", push: "2.0.0-rc1 ghcr.io/gravionlabs/partition"},
		"a release marked pre-release": {version: "2.0.0", draft: "true", pre: "true", push: "2.0.0 ghcr.io/gravionlabs/partition"},
		"a failed push":                {version: "1.11.0", draft: "true", pre: "false", pushFails: true, push: "1.11.0 ghcr.io/gravionlabs/partition --latest"},
		"published already":            {version: "1.11.0", draft: "false", pre: "false"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, temp := t.TempDir(), t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			stub := "#!/bin/sh\necho \"image $1 $2 $4${5:+ $5}\" >>\"$STUB/calls\"\n"
			if c.pushFails {
				stub += "exit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts/publish-image.sh"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := runStep(t, dir, script, map[string]string{"gh": gh}, "STUB="+temp, "DRAFT="+c.draft, "PRE="+c.pre,
				"VERSION="+c.version, "TAG=v"+c.version, "RUNNER_TEMP="+temp, "GITHUB_OUTPUT="+filepath.Join(temp, "output"))
			calls := readFile(t, filepath.Join(temp, "calls"))
			if (err != nil) != c.pushFails {
				t.Fatalf("%v\n%s", err, out)
			}
			published := strings.Contains(calls, "gh release edit v"+c.version+" --draft=false")
			if want := c.draft == "true" && !c.pushFails; published != want {
				t.Errorf("published %t, want %t:\n%s", published, want, calls)
			}
			if c.push == "" {
				if strings.Contains(calls, "image ") {
					t.Errorf("an image of a published release:\n%s", calls)
				}
				return
			}
			at := strings.Index(calls, "image push "+c.push+"\n")
			if at < 0 || published && at > strings.Index(calls, "--draft=false") {
				t.Errorf("want the push of %q before the release is published:\n%s", c.push, calls)
			}
		})
	}
}

// publish-image.sh with a stub for Docker: what it builds, checks and pushes.
func TestPublishImage(t *testing.T) {
	const docker = `echo "$*" >>"$STUB/calls"
case "$1 $2" in
"run --rm") echo "partition $PRINTS" ;;
"create --platform") echo "c-${3#linux/}" ;;
"cp c-"*) arch=${2#c-}; printf '%s' "${IN_IMAGE:-binary of ${arch%%:*}}" >"$3" ;;
"buildx inspect") exit 1 ;;
esac
`
	script, err := filepath.Abs("../scripts/publish-image.sh")
	if err != nil {
		t.Fatal(err)
	}
	archives := t.TempDir()
	out, err := runStep(t, archives, `for arch in amd64 arm64; do
		printf 'binary of %s' "$arch" >partition
		tar -czf "partition-1.2.3-linux-$arch.tar.gz" partition
		if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
		$sum "partition-1.2.3-linux-$arch.tar.gz" >"partition-1.2.3-linux-$arch.tar.gz.sha256"
	done`, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := func(args string, env ...string) (string, string, error) {
		t.Helper()
		temp := t.TempDir()
		out, err := runStep(t, archives, "bash "+script+" "+args, map[string]string{"docker": docker},
			append([]string{"STUB=" + temp, "PRINTS=1.2.3", "IN_IMAGE="}, env...)...)
		calls, _ := os.ReadFile(filepath.Join(temp, "calls"))
		return string(calls), out, err
	}

	calls, out, err := run("check 1.2.3 .")
	if err != nil || strings.Contains(calls, "push") || strings.Count(calls, "run --rm --network none") != 2 ||
		!strings.Contains(calls, "build --platform linux/arm64 ") || !strings.Contains(calls, "build --platform linux/amd64 ") {
		t.Errorf("check: %v\n%s%s", err, out, calls)
	}
	if _, out, err := run("check 1.2.3 .", "PRINTS=1.2.2"); err == nil || !strings.Contains(out, `not "partition 1.2.3"`) {
		t.Errorf("another version: %v\n%s", err, out)
	}
	if _, out, err := run("check 1.2.3 .", "IN_IMAGE=another"); err == nil || !strings.Contains(out, "not that of the archive") {
		t.Errorf("another binary: %v\n%s", err, out)
	}

	calls, out, err = run("push 1.2.3 . reg/p")
	if err != nil || !strings.Contains(calls, "--platform linux/amd64,linux/arm64 ") ||
		!strings.Contains(calls, "--tag reg/p:1.2.3 ") || strings.Contains(calls, "latest") {
		t.Errorf("push: %v\n%s%s", err, out, calls)
	}
	calls, out, err = run("push 1.2.3 . reg/p --latest")
	latest := "buildx imagetools create --tag reg/p:latest reg/p:1.2.3\n"
	if err != nil || !strings.HasSuffix(calls, latest) {
		t.Errorf("push --latest: %v\n%s%s", err, out, calls)
	}
	if calls, out, err = run("push 1.2.3 . reg/p --latest", "IN_IMAGE=another"); err == nil || strings.Contains(calls, "latest") {
		t.Errorf("latest moved to another binary: %v\n%s%s", err, out, calls)
	}

	for _, args := range []string{"", "check 1.2.3", "push 1.2.3 .", "push 1.2.3 . reg/p --newest", "pull 1.2.3 ."} {
		if calls, out, err := run(args); err == nil || calls != "" {
			t.Errorf("%q: %v\n%s%s", args, err, out, calls)
		}
	}
	if err := os.Remove(filepath.Join(archives, "partition-1.2.3-linux-arm64.tar.gz")); err != nil {
		t.Fatal(err)
	}
	if calls, out, err := run("push 1.2.3 . reg/p"); err == nil || calls != "" {
		t.Errorf("a missing archive: %v\n%s%s", err, out, calls)
	}
}
