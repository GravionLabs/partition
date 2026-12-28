package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// candidateRepo is a clone at the head of the base with origin/main and the tag
// of the last release on main, as the candidate workflow has it, and a gh that
// answers from releases.json and writes its calls to calls.
type candidateRepo struct {
	t             *testing.T
	script        string
	dir, gh       string
	released      string // the commit of the base in v0.2.0
	plain, latest string // commits of the base after it; latest is its head
	workflow      string // a commit of the base that changes a workflow file
}

const fakeGh = `#!/usr/bin/env bash
set -euo pipefail
echo "${*//$'\n'/ }" >>"$FAKE_GH/calls"
case "$*" in
"api --paginate "*) jq -r "${@: -1}" "$FAKE_GH/releases.json" ;;
"api repos/acme/tool/git/ref/tags/"*) cat "$FAKE_GH/tagged" ;;
"api --method DELETE "* | "release "*) ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac
`

func newCandidateRepo(t *testing.T) *candidateRepo {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("the fake gh needs jq")
	}
	script, err := filepath.Abs("../../scripts/candidate.sh")
	if err != nil {
		t.Fatal(err)
	}
	r := &candidateRepo{t: t, script: script, dir: t.TempDir(), gh: t.TempDir()}
	r.write(filepath.Join(r.gh, "gh"), fakeGh, 0o755)
	r.releases("[]")
	r.git("init", "-q", "-b", "base")
	r.commit(".github/workflows/ci.yml", "one")
	r.released = r.commit("a", "feat: one")
	r.git("checkout", "-q", "-b", "main")
	r.git("commit", "-q", "--allow-empty", "-m", "Merge the release")
	r.git("tag", "v0.2.0")
	r.git("tag", "v0.10.0-rc001", r.released)
	r.git("update-ref", "refs/remotes/origin/main", "main")
	r.git("checkout", "-q", "base")
	r.plain = r.commit("a", "fix: two")
	r.workflow = r.commit(".github/workflows/ci.yml", "changed")
	r.commit(".github/workflows/ci.yml", "one")
	r.latest = r.commit("a", "feat: three")
	return r
}

func (r *candidateRepo) write(path, text string, mode os.FileMode) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := writeProgram(path, []byte(text), mode); err != nil {
		r.t.Fatal(err)
	}
}

func (r *candidateRepo) releases(json string) {
	r.write(filepath.Join(r.gh, "releases.json"), json, 0o644)
}

func (r *candidateRepo) command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Dir = r.dir
	for _, kv := range os.Environ() {
		// A hook sets GIT_DIR and the like for the repository it runs in.
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "GITHUB_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost",
		"GITHUB_REPOSITORY=acme/tool", "FAKE_GH="+r.gh, "PATH="+r.gh+string(os.PathListSeparator)+os.Getenv("PATH"))
	return cmd
}

func (r *candidateRepo) git(args ...string) string {
	r.t.Helper()
	out, err := r.command("git", args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the text, which is also the message, to a file.
func (r *candidateRepo) commit(file, text string) string {
	r.t.Helper()
	r.write(filepath.Join(r.dir, file), text, 0o644)
	r.git("add", "--", file)
	r.git("commit", "-q", "-m", text)
	return r.git("rev-parse", "HEAD")
}

// run runs the script and returns what it printed and the calls of gh.
func (r *candidateRepo) run(args ...string) (out, calls string, err error) {
	r.t.Helper()
	log := filepath.Join(r.gh, "calls")
	r.write(log, "", 0o644)
	text, err := r.command(r.script, args...).CombinedOutput()
	made, readErr := os.ReadFile(log)
	if readErr != nil {
		r.t.Fatal(readErr)
	}
	return string(text), string(made), err
}

// archives makes the files of a candidate.
func (r *candidateRepo) archives(version string) string {
	r.t.Helper()
	dir := r.t.TempDir()
	for _, platform := range []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"} {
		name := "partition-" + version + "-" + platform + ".tar.gz"
		r.write(filepath.Join(dir, name), platform, 0o644)
		r.write(filepath.Join(dir, name+".sha256"), fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(platform)), name), 0o644)
	}
	return dir
}

func candidateRelease(id int, tag string, draft bool, published string) string {
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"prerelease":true,"draft":%v,"published_at":%s,"assets":[{}]}`, id, tag, draft, published)
}

func TestCandidateCheck(t *testing.T) {
	t.Parallel()
	r := newCandidateRepo(t)
	r.git("tag", "candidate/0.3.0-rc001", r.plain)
	r.git("tag", "candidate/0.3.0-rc004", r.latest)
	r.releases("[" + candidateRelease(1, "candidate/0.3.0-rc001", false, `"2026-12-01T00:00:00Z"`) + "," +
		candidateRelease(2, "candidate/0.3.0-rc004", true, "null") + "]")

	for name, tc := range map[string]struct{ commit, want string }{
		"built already":           {r.plain, "workflows=false\nexists=true\nrange=v0.2.0.." + r.plain},
		"a draft is no candidate": {r.latest, "workflows=false\nexists=false\nrange=v0.2.0.." + r.latest},
		"changes workflow files":  {r.workflow, "workflows=true\nexists=false\nrange=v0.2.0.." + r.workflow},
	} {
		t.Run(name, func(t *testing.T) {
			out, _, err := r.run("check", tc.commit)
			if err != nil || !strings.Contains(out, tc.want+"\n") {
				t.Errorf("check = %v\n%s\nwant %s", err, out, tc.want)
			}
		})
	}
}

func TestCandidateCheckRefusesACommitThatIsNotOnTheBase(t *testing.T) {
	t.Parallel()
	r := newCandidateRepo(t)
	for name, commit := range map[string]string{
		"main only": r.git("rev-parse", "main"),
		"unknown":   strings.Repeat("a", 40),
		"a branch":  "base",
		"short":     r.plain[:12],
		"an option": "--all",
	} {
		t.Run(name, func(t *testing.T) {
			out, _, err := r.run("check", commit)
			if err == nil || !strings.Contains(out, "::error::") || strings.Contains(out, "exists=") {
				t.Errorf("check %s = %v\n%s", commit, err, out)
			}
		})
	}
}

// The version comes from this commit: only there the tag of the last release is
// an ancestor.
func TestCandidateMergeIsTheReleaseOfTheCommit(t *testing.T) {
	t.Parallel()
	r := newCandidateRepo(t)
	if out, _, err := r.run("merge", r.plain); err != nil {
		t.Fatalf("merge: %v\n%s", err, out)
	}
	if got, want := r.git("log", "-1", "--format=%P"), r.git("rev-parse", "main")+" "+r.plain; got != want {
		t.Errorf("parents = %s, want %s", got, want)
	}
	if got, want := r.git("rev-parse", "HEAD^{tree}"), r.git("rev-parse", r.plain+"^{tree}"); got != want {
		t.Errorf("tree = %s, want %s", got, want)
	}
	if got := r.git("describe", "--tags", "--match", "v0.2.0", "--abbrev=0"); got != "v0.2.0" {
		t.Errorf("the last release is %q", got)
	}
}

func TestCandidatePublish(t *testing.T) {
	t.Parallel()
	const version, tag = "0.3.0-rc002", "candidate/0.3.0-rc002"
	r := newCandidateRepo(t)
	r.write(filepath.Join(r.gh, "tagged"), r.plain+"\n", 0o644)
	r.releases("[" + candidateRelease(7, tag, true, "null") + `,{"id":8,"tag_name":"v0.3.0","prerelease":false,"draft":true,"assets":[]}]`)

	out, calls, err := r.run("publish", r.plain, version, r.archives(version), "notes.md")
	if err != nil {
		t.Fatalf("publish: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(calls), "\n")
	if len(lines) != 5 {
		t.Fatalf("calls:\n%s", calls)
	}
	if lines[1] != "api --method DELETE repos/acme/tool/releases/7" {
		t.Errorf("the unfinished draft: %s", lines[1])
	}
	for _, want := range []string{"release create " + tag + " ", "--draft ", "--prerelease ", "--latest=false ", "--target " + r.plain + " ", "linux-arm64.tar.gz.sha256 "} {
		if !strings.Contains(lines[2], want) {
			t.Errorf("create has no %q: %s", want, lines[2])
		}
	}
	if want := "release edit " + tag + " --repo acme/tool --draft=false --prerelease --latest=false"; lines[3] != want {
		t.Errorf("publish = %s, want %s", lines[3], want)
	}

	t.Run("a second time", func(t *testing.T) {
		r.git("tag", tag, r.plain)
		r.releases("[" + candidateRelease(9, tag, false, `"2026-12-01T00:00:00Z"`) + "]")
		out, calls, err := r.run("publish", r.plain, version, r.archives(version), "notes.md")
		if err != nil || strings.Contains(calls, "\nrelease ") {
			t.Errorf("publish = %v\n%s\ncalls:\n%s", err, out, calls)
		}
	})
	t.Run("the tag is on another commit", func(t *testing.T) {
		out, calls, err := r.run("publish", r.latest, version, r.archives(version), "notes.md")
		if err == nil || calls != "" {
			t.Errorf("publish = %v\n%s\ncalls:\n%s", err, out, calls)
		}
	})
}

func TestCandidatePublishRefusesWrongFiles(t *testing.T) {
	t.Parallel()
	const version = "0.3.0-rc002"
	r := newCandidateRepo(t)
	for name, tc := range map[string]struct {
		version string
		spoil   func(dir string)
	}{
		"a release version": {"0.3.0", func(string) {}},
		"a file too much":   {version, func(dir string) { r.write(filepath.Join(dir, "more"), "", 0o644) }},
		"a file missing": {version, func(dir string) {
			if err := os.Remove(filepath.Join(dir, "partition-"+version+"-linux-amd64.tar.gz.sha256")); err != nil {
				t.Fatal(err)
			}
		}},
		"another content": {version, func(dir string) {
			r.write(filepath.Join(dir, "partition-"+version+"-linux-amd64.tar.gz"), "other", 0o644)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := r.archives(tc.version)
			tc.spoil(dir)
			out, calls, err := r.run("publish", r.plain, tc.version, dir, "notes.md")
			if err == nil || calls != "" {
				t.Errorf("publish = %v\n%s\ncalls:\n%s", err, out, calls)
			}
		})
	}
}

func TestCandidatePruneKeepsTheLastFiveAndEveryRelease(t *testing.T) {
	t.Parallel()
	r := newCandidateRepo(t)
	list := []string{
		`{"id":1,"tag_name":"v0.1.0","prerelease":false,"draft":false,"published_at":"2026-01-01T00:00:00Z","assets":[{}]}`,
		`{"id":2,"tag_name":"v0.2.0-rc.1","prerelease":true,"draft":false,"published_at":"2026-01-01T00:00:00Z","assets":[{}]}`,
	}
	for _, day := range []int{3, 7, 1, 5, 2, 6, 4} {
		list = append(list, candidateRelease(10+day, fmt.Sprintf("candidate/0.3.0-rc00%d", day), false, fmt.Sprintf(`"2026-12-0%dT00:00:00Z"`, day)))
	}
	r.releases("[" + strings.Join(list, ",") + "]")

	out, calls, err := r.run("prune")
	if err != nil {
		t.Fatalf("prune: %v\n%s", err, out)
	}
	_, deleted, _ := strings.Cut(calls, "release delete")
	want := " candidate/0.3.0-rc002 --repo acme/tool --yes --cleanup-tag\nrelease delete candidate/0.3.0-rc001 --repo acme/tool --yes --cleanup-tag\n"
	if deleted != want {
		t.Errorf("deleted:%s\nwant:%s", deleted, want)
	}
}
