package config

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// withRelease gives the first repository of validFile a release section.
func withRelease(t *testing.T, section string) string {
	t.Helper()
	const first = "base: release/next, user: owner}"
	if !strings.Contains(validFile, first) {
		t.Fatal("validFile has changed")
	}
	return strings.Replace(validFile, first, "base: release/next, user: owner, release: "+section+"}", 1)
}

func TestTheReleaseSectionGivesTheSettingsOfARelease(t *testing.T) {
	f, err := LoadMoved(writeFile(t, withRelease(t, "{candidate_workflow: candidate.yml, release_workflow: release.yaml, test: false, test_needs: [browser], faults: propose}")), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	with := f.Repos[0].Repo
	if got := f.ReleaseRepositories(); !slices.Equal(got, []string{with}) {
		t.Errorf("repositories %v", got)
	}
	p, err := f.ReleasePolicy(strings.ToUpper(with))
	want := flow.ReleaseSettings{CandidateWorkflow: "candidate.yml", ReleaseWorkflow: "release.yaml", TestNeeds: []string{"browser"}, Faults: "propose"}
	if err != nil || p.Release == nil || !reflect.DeepEqual(*p.Release, want) || p.User != f.Repos[0].User || p.Base != f.Repos[0].Base {
		t.Errorf("policy %+v, %v", p, err)
	}
	if _, err := f.ReleasePolicy("a/b"); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("unlisted: %v", err)
	}
	// An empty section: the commit is the candidate, and it is tried.
	f, err = LoadMoved(writeFile(t, withRelease(t, "{}")), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if p, err := f.ReleasePolicy(with); err != nil || !reflect.DeepEqual(*p.Release, flow.ReleaseSettings{Test: true, Faults: "propose"}) {
		t.Errorf("empty section: %+v, %v", p.Release, err)
	}
	f, err = LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ReleasePolicy(with); !errors.Is(err, flow.ErrRepoNotConfigured) || len(f.ReleaseRepositories()) != 0 {
		t.Errorf("without a section: %v", err)
	}
}

func TestAReleaseSectionIsRefusedWithAReason(t *testing.T) {
	for section, want := range map[string]string{
		"{faults: release}":                  "release is not built yet",
		"{faults: all}":                      `"all" is not propose`,
		"{candidate_workflow: ci/build.yml}": "release.candidate_workflow",
		"{release_workflow: release}":        "release.release_workflow",
		"{candidate: candidate.yml}":         "field candidate not found",
	} {
		if _, err := LoadMoved(writeFile(t, withRelease(t, section)), flow.Builtin()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", section, err, want)
		}
	}
	path := writeFile(t, strings.Replace(validFile, "flow: default", "flow: release", 1))
	if _, err := LoadMoved(path, flow.Builtin()); err == nil || !strings.Contains(err.Error(), "the flow of releases") {
		t.Errorf("err = %v", err)
	}
}

func TestAReleaseStartsByAMilestoneOnlyWhenAsked(t *testing.T) {
	for start, want := range map[string]bool{"": false, StartPerson: false, StartMilestone: true} {
		f := &File{Repos: []Repo{{Repo: "o/r", Release: &ReleaseSpec{Start: start}}}}
		if err := f.Repos[0].Release.check("release"); err != nil || f.StartsByMilestone("O/R") != want {
			t.Errorf("start %q: %v, %v", start, f.StartsByMilestone("o/r"), err)
		}
		f.Repos[0].Off = true
		if f.StartsByMilestone("o/r") {
			t.Errorf("start %q of a repository that is switched off", start)
		}
	}
	if err := (&ReleaseSpec{Start: "weekly"}).check("release"); err == nil {
		t.Error("an unknown start was taken")
	}
}
