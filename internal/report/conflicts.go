package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// mostConflictFiles is how many files a report lists.
const mostConflictFiles = 20

// ConflictFile is a file that conflicted in sessions of the period.
type ConflictFile struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	// Sessions are the sessions whose result names the file, Items the items
	// and tasks they belong to.
	Sessions int `json:"sessions"`
	Items    int `json:"items"`
}

// buildConflictFiles counts per file the results that name it, the most first.
func buildConflictFiles(evs []store.Event) ([]ConflictFile, error) {
	type file struct{ repo, path string }
	sessions := map[file]int{}
	items := map[file]map[store.ItemRef]bool{}
	for _, ev := range evs {
		var p struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		named := protocol.ConflictFilesOf(p.Result)
		slices.Sort(named)
		for _, path := range slices.Compact(named) {
			f := file{ev.Item.Repo, path}
			if items[f] == nil {
				items[f] = map[store.ItemRef]bool{}
			}
			sessions[f]++
			items[f][*ev.Item] = true
		}
	}
	out := []ConflictFile{}
	for f, n := range sessions {
		out = append(out, ConflictFile{Repo: f.repo, Path: f.path, Sessions: n, Items: len(items[f])})
	}
	slices.SortFunc(out, func(a, b ConflictFile) int {
		return cmp.Or(cmp.Compare(b.Sessions, a.Sessions), cmp.Compare(b.Items, a.Items),
			cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Path, b.Path))
	})
	return out[:min(len(out), mostConflictFiles)], nil
}
