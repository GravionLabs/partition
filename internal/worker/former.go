package worker

// The paths that were in force are kept beside worker.yaml, so the worker can
// name what is left at them, also after the next start. Nothing there is moved
// or deleted.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// formerSuffix ends the name of the record beside the configuration file.
const formerSuffix = ".paths"

// recorded reads the record; a worker whose configuration came from no file
// has none.
func (w *Worker) recorded() ([]places, error) {
	return readRecord(w.config.source)
}

// readRecord reads the record beside the configuration file source.
func readRecord(source string) ([]places, error) {
	if source == "" {
		return nil, nil
	}
	data, err := os.ReadFile(source + formerSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []places
	err = json.Unmarshal(data, &out)
	return out, err
}

func (w *Worker) writeRecord(all []places) {
	data, err := json.Marshal(all)
	if err == nil {
		err = replaceFile(w.config.source+formerSuffix, data)
	}
	if err != nil {
		w.log.Warn("former paths not recorded, what is left at them is not named after the next start", "error", err)
	}
}

// remember records now and the paths of the file. The caller holds the lock of
// the settings.
func (w *Worker) remember(now places) {
	if w.config.source == "" {
		return
	}
	all, err := w.recorded()
	if err != nil {
		// Writing over it would lose what it holds.
		w.log.Warn("former paths not read, the new ones are not recorded", "error", err)
		return
	}
	file := w.config.fromFile().places
	// A worker that never had paths of the dispatcher keeps no record.
	if len(all) == 0 && now.same(file) {
		return
	}
	for _, p := range []places{file, now} {
		if !slices.ContainsFunc(all, p.same) {
			all = append(all, p)
		}
	}
	w.writeRecord(all)
}

// logLeft names the worktrees and kept branches at the recorded paths that are
// not those of now. With forget, at the start, paths with nothing left are
// dropped from the record.
func (w *Worker) logLeft(ctx context.Context, now places, forget bool) {
	w.settings.mu.Lock()
	all, err := w.recorded()
	w.settings.mu.Unlock()
	if err != nil {
		w.log.Warn("former paths not read", "error", err)
		return
	}
	current := existingClones(now.Repositories)
	var empty []places
	for _, p := range all {
		if p.same(now) {
			continue
		}
		left := false
		for _, clone := range existingClones(p.Repositories) {
			used := slices.Contains(current, clone)
			var worktrees []string
			if !used || filepath.Join(clone, p.WorktreeDir) != filepath.Join(clone, now.WorktreeDir) {
				found, _ := filepath.Glob(filepath.Join(clone, p.WorktreeDir, worktreePrefix+"*"))
				for _, path := range found {
					info, err := os.Stat(path)
					if err != nil || !info.IsDir() {
						continue
					}
					// The worktree of a running session is not left yet.
					if w.repos.isActive(path) {
						left = true
						continue
					}
					worktrees = append(worktrees, path)
				}
			}
			var branches []string
			if !used || len(worktrees) > 0 {
				out, err := w.repos.in(ctx, clone, "for-each-ref", "--format=%(refname:short)", "refs/heads/"+strings.TrimSuffix(keptPrefix, "/"))
				if err != nil {
					w.log.Warn("kept branches not listed", "clone", clone, "error", err)
					left = true
				}
				branches = strings.Fields(out)
			}
			if len(worktrees) == 0 && len(branches) == 0 {
				continue
			}
			left = true
			w.log.Warn("left at a former path, not moved or deleted", "clone", clone,
				"worktrees", strings.Join(worktrees, " "), "kept_branches", strings.Join(branches, " "))
		}
		if !left {
			empty = append(empty, p)
		}
	}
	if !forget || len(empty) == 0 || ctx.Err() != nil {
		return
	}
	w.settings.mu.Lock()
	defer w.settings.mu.Unlock()
	all, err = w.recorded()
	if err != nil {
		return
	}
	// What came into force meanwhile stays.
	held := w.held().places
	w.writeRecord(slices.DeleteFunc(all, func(p places) bool {
		return !p.same(held) && slices.ContainsFunc(empty, p.same)
	}))
}
