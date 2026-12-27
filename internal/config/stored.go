package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Stored is what the store holds of the settings of partition.yaml that moved
// there (ADR 0010, ADR 0018): the labels of the instance, the repositories and
// the limits of the policies of flows and of the kinds of task. A nil label is
// the default.
type Stored struct {
	AcceptLabel *string
	SkipLabels  []string
	Repos       []Repo
	// Limits are by policy.
	Limits map[string]protocol.FlowLimits
	// Tasks are by kind.
	Tasks map[string]protocol.TaskLimits
}

// RepoFile is one entry of the section repositories of partition.yaml: what
// stays in the file of a repository that the store holds.
type RepoFile struct {
	// ProtectedPaths are the folders and files of the repository whose change
	// the dispatcher merges only when the accepted text names them (ADR 0009).
	// They add to the list the binary has, if it has one for the repository.
	ProtectedPaths []string `yaml:"protected_paths"`
	// RequiredChecksOnly makes the merge of the pull request of an item wait
	// only for the checks the rulesets of its base require. It is in the file
	// because it decides what is merged without a person (ADR 0010).
	RequiredChecksOnly bool `yaml:"required_checks_only"`
	Release            struct {
		// Faults says who releases the issues of faults; only propose so far,
		// which also holds without an entry.
		Faults string `yaml:"faults"`
	} `yaml:"release"`
}

func (f *File) checkPerRepo() error {
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(f.PerRepo)) {
		key := "repositories." + name
		if !validRepository(name) {
			return fmt.Errorf("repositories: %q is not a repository (owner/name)", name)
		}
		if seen[strings.ToLower(name)] {
			return fmt.Errorf("%s: is listed twice", key)
		}
		seen[strings.ToLower(name)] = true
		release := ReleaseSpec{Faults: f.PerRepo[name].Release.Faults}
		if err := release.check(key + ".release"); err != nil {
			return err
		}
		if err := checkPaths(key+".protected_paths", f.PerRepo[name].ProtectedPaths, "protect nothing more"); err != nil {
			return err
		}
	}
	return nil
}

// RequiredChecksOnly reports whether a merge in a repository waits only for the
// required checks; false for one the file does not say it for.
func (f *File) RequiredChecksOnly(repo string) bool {
	for name, r := range f.PerRepo {
		if strings.EqualFold(name, repo) {
			return r.RequiredChecksOnly
		}
	}
	return false
}

// ProtectedPaths are the paths the file protects in a repository, none for one
// it names none for.
func (f *File) ProtectedPaths(repo string) []string {
	for name, r := range f.PerRepo {
		if strings.EqualFold(name, repo) {
			return slices.Clone(r.ProtectedPaths)
		}
	}
	return nil
}

// WithStored is the file with the labels, repositories and limits of the store,
// the first two checked as those of a file are. The file itself is not changed.
func (f *File) WithStored(stored Stored) (*File, error) {
	next := *f
	next.stored = true
	next.limits = maps.Clone(stored.Limits)
	next.taskLimits = maps.Clone(stored.Tasks)
	next.accept, next.skip = clonePointer(stored.AcceptLabel), slices.Clone(stored.SkipLabels)
	next.Repos = make([]Repo, len(stored.Repos))
	for i, r := range stored.Repos {
		next.Repos[i] = r.clone()
	}
	if _, err := next.checkRepos(); err != nil {
		return nil, err
	}
	return &next, nil
}

// UnknownNames says, per name of routes and repositories that no repository of
// f has, that the file names it, and which limits of the store have no effect. It is a warning, not an error: a change in the
// store must not keep the dispatcher from starting.
func (f *File) UnknownNames() []string {
	var warnings []string
	unknown := func(key, name string) {
		if _, ok := f.Name(name); !ok {
			warnings = append(warnings, fmt.Sprintf("%s names %s, which the store does not hold", key, name))
		}
	}
	for i, route := range f.Routes {
		if route.Repo != "" {
			unknown(fmt.Sprintf("routes[%d]", i), route.Repo)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(f.PerRepo)) {
		unknown("repositories", name)
	}
	return append(warnings, f.idleLimits()...)
}
