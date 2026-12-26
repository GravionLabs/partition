package config

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
)

// Who starts a release of a repository, ReleaseSpec.Start.
const (
	StartPerson    = "person"
	StartMilestone = "milestone"
)

// ReleaseSpec is the section release of a repository.
type ReleaseSpec struct {
	// Start says whether a done milestone starts a release too; empty is
	// StartPerson.
	Start string `yaml:"release_start" json:"release_start,omitempty"`
	// CandidateWorkflow builds a candidate; empty takes the commit as one.
	CandidateWorkflow string `yaml:"candidate_workflow" json:"candidate_workflow"`
	// ReleaseWorkflow is followed after the merge; empty ends there.
	ReleaseWorkflow string `yaml:"release_workflow" json:"release_workflow"`
	// Test says that a session tries the candidate; nil is true.
	Test *bool `yaml:"test" json:"test"`
	// TestNeeds are the tags a worker that tries a candidate must have.
	TestNeeds []string `yaml:"test_needs" json:"test_needs"`
	// Faults says who releases the issues of faults; only propose so far.
	Faults string `yaml:"faults" json:"-"`
	// Check is the file of the repository with the instructions of the check
	// after a release; empty checks nothing.
	Check string `yaml:"release_check" json:"release_check,omitempty"`
}

// FaultsPropose leaves the release of the issue of a fault to a person.
const FaultsPropose = "propose"

func (r *ReleaseSpec) check(key string) error {
	for _, w := range []struct{ name, file string }{
		{"candidate_workflow", r.CandidateWorkflow}, {"release_workflow", r.ReleaseWorkflow},
	} {
		if w.file != "" && (strings.ContainsAny(w.file, "/\\ ") ||
			!(strings.HasSuffix(w.file, ".yml") || strings.HasSuffix(w.file, ".yaml"))) {
			return fmt.Errorf("%s.%s: %q is not the name of a workflow file, such as release.yml", key, w.name, w.file)
		}
	}
	if r.Start != "" && r.Start != StartPerson && r.Start != StartMilestone {
		return fmt.Errorf("%s.release_start: %q is not %s or %s", key, r.Start, StartPerson, StartMilestone)
	}
	if r.Check != "" && !validCheckFile(r.Check) {
		return fmt.Errorf("%s.release_check: %q is not the path of a file in the repository, such as docs/release-check.md", key, r.Check)
	}
	switch r.Faults {
	case "", FaultsPropose:
		return nil
	case "release":
		return fmt.Errorf("%s.faults: release is not built yet: partition does not release the issues of faults by itself; set %s",
			key, FaultsPropose)
	}
	return fmt.Errorf("%s.faults: %q is not %s", key, r.Faults, FaultsPropose)
}

// checkFileForm keeps out of a path what would not stand in a prompt as it is.
var checkFileForm = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)

// validCheckFile reports whether file names a file below the root of a
// repository.
func validCheckFile(file string) bool {
	return checkFileForm.MatchString(file) && !strings.HasSuffix(file, "/") && path.Clean(file) == file &&
		!path.IsAbs(file) && file != "." && file != ".." && !strings.HasPrefix(file, "../")
}

// ReleasePolicy returns the policy of a release of a repository;
// flow.ErrRepoNotConfigured for one without a release section.
func (f *File) ReleasePolicy(repo string) (flow.Policy, error) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || f.Repos[i].Release == nil || f.Repos[i].Off {
		return flow.Policy{}, fmt.Errorf("config %s: %s has no release section: %w", f.path, repo, flow.ErrRepoNotConfigured)
	}
	r := f.Repos[i]
	p := flow.DefaultPolicy(r.User, r.Base)
	p.Prompts = map[string]string{}
	p.Release = &flow.ReleaseSettings{
		CandidateWorkflow: r.Release.CandidateWorkflow, ReleaseWorkflow: r.Release.ReleaseWorkflow,
		Test: r.Release.Test == nil || *r.Release.Test, TestNeeds: r.Release.TestNeeds, Faults: FaultsPropose, Check: r.Release.Check,
	}
	return p, nil
}

// ReleaseRepositories returns the names of the repositories with a release
// section.
func (f *File) ReleaseRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.Release != nil && !r.Off {
			names = append(names, r.Repo)
		}
	}
	return names
}

// StartsByMilestone reports whether a done milestone starts a release of the
// repository.
func (f *File) StartsByMilestone(repo string) bool {
	return slices.ContainsFunc(f.Repos, func(r Repo) bool {
		return strings.EqualFold(r.Repo, repo) && !r.Off && r.Release != nil && r.Release.Start == StartMilestone
	})
}
