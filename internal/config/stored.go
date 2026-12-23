package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Stored is what the store holds of the settings of partition.yaml that moved
// there (ADR 0010): the labels of the instance and the repositories. A nil
// label is the default.
type Stored struct {
	AcceptLabel *string
	SkipLabels  []string
	Repos       []Repo
}

// RepoFile is one entry of the section repositories of partition.yaml: what
// stays in the file of a repository that the store holds.
type RepoFile struct {
	Release struct {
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
	}
	return nil
}

// WithStored is the file with the labels and repositories of the store, checked
// as those of a file are. The file itself is not changed.
func (f *File) WithStored(stored Stored) (*File, error) {
	next := *f
	next.stored = true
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
// f has, that the file names it. It is a warning, not an error: a change in the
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
	return warnings
}
