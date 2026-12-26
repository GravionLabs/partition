package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// maxMerges bounds how many merges of a session are done again, the latest
// ones.
const maxMerges = "20"

// conflictFiles are the files that conflicted in the merges a session made: it
// does each merge commit on the first parents between the start and the head of
// the session again, without touching anything, and takes what git names. A
// session that made no merge, or rewrote the history, has none. What fails is
// logged and names none: it must not cost the session its result.
func (r *repositories) conflictFiles(ctx context.Context, w *worktree, result json.RawMessage, log *slog.Logger) []string {
	var named struct {
		Head string `json:"head_commit"`
	}
	// The head of the result is the pushed one; the worktree may be elsewhere.
	head := "HEAD"
	if json.Unmarshal(result, &named) == nil && commitPattern.MatchString(named.Head) && r.has(ctx, w.Path, named.Head) {
		head = named.Head
	}
	if _, err := r.in(ctx, w.Path, "merge-base", "--is-ancestor", w.Start, head); err != nil {
		return nil
	}
	merges, err := r.in(ctx, w.Path, "rev-list", "--merges", "--first-parent", "--parents", "--max-count="+maxMerges, w.Start+".."+head)
	if err != nil {
		log.Warn("merges of the session not read", "error", err)
		return nil
	}
	var files []string
	for line := range strings.Lines(merges) {
		// The commit and its parents; git merges no more than two this way.
		commits := strings.Fields(line)
		if len(commits) != 3 {
			continue
		}
		out, err := r.in(ctx, w.Path, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", commits[1], commits[2])
		var exit *exec.ExitError
		switch {
		case err == nil:
			continue
		// 1 says that there are conflicts. Git before 2.38 does not know the
		// form and fails otherwise.
		case !errors.As(err, &exit) || exit.ExitCode() != 1:
			log.Warn("a merge of the session not done again", "commit", commits[0], "error", err)
			continue
		}
		// The first field is the tree.
		names := strings.Split(out, "\x00")
		for _, name := range names[1:] {
			if name != "" {
				files = append(files, name)
			}
		}
	}
	slices.Sort(files)
	files = slices.Compact(files)
	return files[:min(len(files), protocol.MaxConflictFiles)]
}
