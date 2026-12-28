package worker

// Where the clones and the worktrees are: a matter of the machine, so only
// worker.yaml says it.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// places are where the clones and the worktrees are.
type places struct {
	Repositories string
	WorktreeDir  string
}

func (c Config) places() places {
	return places{Repositories: c.Repositories, WorktreeDir: c.WorktreeDir}
}

func (p places) clone(owner, repo string) string {
	return strings.NewReplacer("{owner}", owner, "{repo}", repo).Replace(p.Repositories)
}

// resolve returns path with its symbolic links resolved, as far as it exists,
// and the deepest part of it that exists.
func resolve(path string) (resolved, existing string, err error) {
	var rest []string
	path = filepath.Clean(path)
	for {
		_, err := os.Lstat(path)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
			return "", "", err
		}
		rest = append([]string{filepath.Base(path)}, rest...)
		path = filepath.Dir(path)
	}
	// A link to nothing is an error here.
	existing, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(append([]string{existing}, rest...)...), existing, nil
}

// below reports whether path, resolved, lies below root, resolved.
func below(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// existingClones are the clones pattern names that are on this machine.
func existingClones(pattern string) []string {
	found, _ := filepath.Glob(places{Repositories: pattern}.clone("*", "*"))
	return slices.DeleteFunc(found, func(clone string) bool {
		_, err := os.Stat(filepath.Join(clone, ".git"))
		return err != nil
	})
}
