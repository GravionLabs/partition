package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Live gives the current repositories with their settings. A state it gave is
// never changed: whoever needs several answers that fit together asks Current
// once and keeps it for as long as that work takes, and no longer.
type Live struct {
	// mu serializes the changes.
	mu      sync.Mutex
	current atomic.Pointer[File]
}

// NewLive returns the repositories of a loaded file.
func NewLive(f *File) *Live {
	l := &Live{}
	l.current.Store(f)
	return l
}

// Current is the file with the repositories as they are now.
func (l *Live) Current() *File { return l.current.Load() }

// SetRepos makes repos the repositories of the dispatcher, checked as those of
// the file are; a refused list changes nothing. A repository that is left out
// stays, switched off: it accepts no new item and starts no new task, and its
// items in work go on. The other sections of the file stay as loaded.
func (l *Live) SetRepos(repos []Repo) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	before := l.current.Load()
	next := *before
	next.Repos = make([]Repo, len(repos))
	for i, r := range repos {
		next.Repos[i] = r.clone()
	}
	listed, err := next.checkRepos()
	if err != nil {
		return fmt.Errorf("config %s: %w", next.path, err)
	}
	for _, r := range before.Repos {
		if !listed[strings.ToLower(r.Repo)] {
			r.Off = true
			next.Repos = append(next.Repos, r)
		}
	}
	l.current.Store(&next)
	return nil
}

// Apply makes stored the repositories and labels of the dispatcher, checked as
// those of the file are; a refused state changes nothing.
func (l *Live) Apply(stored Stored) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	next, err := l.current.Load().WithStored(stored)
	if err != nil {
		return err
	}
	l.current.Store(next)
	return nil
}

// clone is a copy that shares nothing with r.
func (r Repo) clone() Repo {
	r.AcceptLabel, r.PlanLabel = clonePointer(r.AcceptLabel), clonePointer(r.PlanLabel)
	r.BreakdownLabel = clonePointer(r.BreakdownLabel)
	r.AcceptByLabel, r.AcceptedLabel = clonePointer(r.AcceptByLabel), clonePointer(r.AcceptedLabel)
	r.RefineLabel, r.RefineLimit = clonePointer(r.RefineLabel), clonePointer(r.RefineLimit)
	r.ReviewProposalsLimit = clonePointer(r.ReviewProposalsLimit)
	r.OpenItemsLimit = clonePointer(r.OpenItemsLimit)
	r.DeleteBranches = clonePointer(r.DeleteBranches)
	r.RefineAt = clonePointer(r.RefineAt)
	r.RefineWrite, r.RefineSplit = clonePointer(r.RefineWrite), clonePointer(r.RefineSplit)
	r.SkipLabels = slices.Clone(r.SkipLabels)
	r.RefineClears = slices.Clone(r.RefineClears)
	r.Rhythms = maps.Clone(r.Rhythms)
	if r.Release != nil {
		release := *r.Release
		release.Test, release.TestNeeds = clonePointer(release.Test), slices.Clone(release.TestNeeds)
		r.Release = &release
	}
	return r
}

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Name returns the configured spelling of a repository, also of one that is
// switched off.
func (f *File) Name(repo string) (string, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return "", false
	}
	return f.Repos[i].Repo, true
}

// Accepting reports whether a repository accepts new items and starts new
// tasks: it is listed and not switched off.
func (f *File) Accepting(repo string) bool {
	return slices.ContainsFunc(f.Repos, func(r Repo) bool { return !r.Off && strings.EqualFold(r.Repo, repo) })
}

// Accepted returns the names of the repositories that accept new items.
func (f *File) Accepted() []string {
	var names []string
	for _, r := range f.Repos {
		if !r.Off {
			names = append(names, r.Repo)
		}
	}
	return names
}

// OpenItemsLimits returns, by repository in lower case, how many items may be in
// work before no new one is started. A repository without a limit is left out.
func (f *File) OpenItemsLimits() map[string]int {
	limits := map[string]int{}
	for _, r := range f.Repos {
		if r.OpenItemsLimit != nil {
			limits[strings.ToLower(r.Repo)] = *r.OpenItemsLimit
		}
	}
	return limits
}

// Users maps each repository to its user, also one that is switched off: its
// user still sees its items.
func (f *File) Users() map[string]string {
	users := make(map[string]string, len(f.Repos))
	for _, r := range f.Repos {
		users[r.Repo] = r.User
	}
	return users
}
