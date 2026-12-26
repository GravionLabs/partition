package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// fileOnly is a partition.yaml as it is after the import.
const fileOnly = `flows: {standard: {flow: default}}
routes: [{repo: o/a, policy: standard}, {policy: standard}]
repositories:
  o/b: {release: {faults: propose}}
`

func TestTheKeysOfTheRepositoriesAreRefused(t *testing.T) {
	for section, key := range map[string]string{
		"repos: [{repo: o/a, base: main, user: u}]\n": "repos",
		"github: {accept_label: go}\n":                "github.accept_label",
		"github: {skip_labels: []}\n":                 "github.skip_labels",
	} {
		path := writeFile(t, fileOnly+section)
		if _, err := Load(path, flow.Builtin()); err == nil || !strings.Contains(err.Error(), key) ||
			!strings.Contains(err.Error(), "partition config import") {
			t.Errorf("%q: err = %v", section, err)
		}
		f, err := LoadMoved(path, flow.Builtin())
		if err != nil || !slices.Equal(f.MovedKeys(), []string{key}) {
			t.Errorf("%q: %v", section, err)
		}
	}
}

func TestTheSectionPerRepository(t *testing.T) {
	for section, want := range map[string]string{
		"  o/c: {release: {faults: release}}\n": "repositories.o/c.release.faults",
		"  o/c: {release: {faults: all}}\n":     "repositories.o/c.release.faults",
		"  o: {}\n":                             "not a repository",
		"  O/B: {}\n":                           "listed twice",
		"  o/c: {base: main}\n":                 "base",
	} {
		if _, err := Load(writeFile(t, fileOnly+section), flow.Builtin()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", section, err, want)
		}
	}
}

func TestANameTheStoreDoesNotHoldIsAWarning(t *testing.T) {
	f, err := Load(writeFile(t, fileOnly), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	warnings := f.UnknownNames()
	if len(warnings) != 2 || !strings.Contains(warnings[0], "routes[0] names o/a") || !strings.Contains(warnings[1], "o/b") {
		t.Errorf("warnings %q", warnings)
	}
	held, err := f.WithStored(Stored{Repos: []Repo{
		{Repo: "O/A", Base: "main", User: "u"}, {Repo: "o/b", Base: "main", User: "u", Off: true, Release: &ReleaseSpec{}},
	}})
	if err != nil || len(held.UnknownNames()) != 0 {
		t.Fatalf("%v", err)
	}
	// Without a say of the file, the faults are left to a person.
	if len(f.Repos) != 0 || held.Accepting("o/b") || !held.Accepting("o/a") {
		t.Errorf("repositories %+v", held.Repos)
	}
}

func TestWithStoredChecksAsTheFileDoes(t *testing.T) {
	f, err := Load(writeFile(t, fileOnly), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	label, repo := "go", Repo{Repo: "o/a", Base: "main", User: "u"}
	held, err := f.WithStored(Stored{AcceptLabel: &label, SkipLabels: []string{}, Repos: []Repo{repo}})
	if err != nil {
		t.Fatal(err)
	}
	if l := held.Labels("o/a"); l.Accept != "go" || len(l.Skip) != 0 {
		t.Errorf("labels %+v", l)
	}
	empty := " "
	for want, stored := range map[string]Stored{
		"accept_label: is empty":           {AcceptLabel: &empty},
		"repository o/a.base: is required": {Repos: []Repo{{Repo: "o/a", User: "u"}}},
		"also a skip label":                {SkipLabels: []string{"ready"}, Repos: []Repo{repo}},
		"is listed twice":                  {Repos: []Repo{repo, repo}},
		"release.candidate_workflow":       {Repos: []Repo{{Repo: "o/a", Base: "main", User: "u", Release: &ReleaseSpec{CandidateWorkflow: "x"}}}},
	} {
		if _, err := f.WithStored(stored); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

func TestARepositoryNamesProtectedPaths(t *testing.T) {
	f, err := Load(writeFile(t, fileOnly+"  o/c: {protected_paths: [secret/, Makefile]}\n"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	// The list stays when the repositories come from the store.
	held, err := f.WithStored(Stored{Repos: []Repo{{Repo: "O/C", Base: "main", User: "u"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []*File{f, held} {
		if got := file.ProtectedPaths("O/C"); !slices.Equal(got, []string{"secret/", "Makefile"}) {
			t.Errorf("paths %q", got)
		}
		if got := file.ProtectedPaths("o/a"); got != nil {
			t.Errorf("a repository without a list has %q", got)
		}
	}
	for value, want := range map[string]string{
		"[]":           "protected_paths: names no path",
		"['.']":        "protected_paths[0]",
		"[a, ../b]":    "protected_paths[1]",
		"['*.go']":     "patterns are not read",
		"['/scripts']": "protected_paths[0]",
		"['']":         "protected_paths[0]",
	} {
		_, err := Load(writeFile(t, fileOnly+"  o/c: {protected_paths: "+value+"}\n"), flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "repositories.o/c.") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", value, err, want)
		}
	}
}

func TestARepositoryWaitsOnlyForTheRequiredChecks(t *testing.T) {
	f, err := Load(writeFile(t, fileOnly+"  o/c: {required_checks_only: true}\n  o/d: {required_checks_only: false}\n"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	// The setting stays when the repositories come from the store.
	held, err := f.WithStored(Stored{Repos: []Repo{{Repo: "O/C", Base: "main", User: "u"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []*File{f, held} {
		if !file.RequiredChecksOnly("O/C") {
			t.Error("the repository waits for every check")
		}
		if file.RequiredChecksOnly("o/d") || file.RequiredChecksOnly("o/a") {
			t.Error("it is on for a repository that does not ask for it")
		}
	}
}
