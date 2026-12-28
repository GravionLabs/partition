package report

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// solve runs a session of an item whose result names the files that
// conflicted.
func (w *world) solve(m int, item store.ItemRef, result string) {
	w.t.Helper()
	job := w.start(m, item, flow.RoleFix)
	w.done(job, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "s", Result: json.RawMessage(result),
	})
	w.inConflicts()
}

func TestTheFilesWithTheMostConflicts(t *testing.T) {
	w := newWorld(t)
	one := store.ItemRef{Repo: repo, Number: 1}
	two := store.ItemRef{Repo: repo, Number: 2}
	other := store.ItemRef{Repo: "GravionLabs/other", Number: 3}
	for _, item := range []store.ItemRef{one, two} {
		w.accept(0, item)
	}
	w.solve(1, one, `{"conflict_files":["b.md","a|b.md","a|b.md"]}`)
	w.solve(2, one, `{"conflict_files":["b.md"]}`)
	w.solve(3, two, `{"conflict_files":["b.md","c.md"]}`)
	// The result of an older worker names no file: it is no conflict.
	w.end(4, w.start(4, two, flow.RoleFix), protocol.OutcomeSucceeded, -1)

	// So far the records are those of one repository.
	got := w.report(0, 40, repo)
	want := []ConflictFile{
		{Repo: repo, Path: "b.md", Sessions: 3, Items: 2},
		{Repo: repo, Path: "a|b.md", Sessions: 1, Items: 1},
		{Repo: repo, Path: "c.md", Sessions: 1, Items: 1},
	}
	if !reflect.DeepEqual(got.ConflictFiles, want) {
		t.Errorf("files %+v, want %+v", got.ConflictFiles, want)
	}
	w.accept(0, other)
	w.solve(5, other, `{"conflict_files":["c.md"]}`)
	w.periodEndsHere(40)
	w.solve(50, one, `{"conflict_files":["late.md"]}`)
	if all := w.report(0, 40, "").ConflictFiles; len(all) != 4 {
		t.Errorf("files of every repository %+v", all)
	}
	var markdown bytes.Buffer
	w.must(got.Markdown(&markdown))
	for _, line := range []string{"| Conflicting file | Repository | Sessions | Items |", "| `b.md` | " + repo + " | 3 | 2 |", `a\|b.md`} {
		if !strings.Contains(markdown.String(), line) {
			t.Errorf("the report lacks %q:\n%s", line, markdown.String())
		}
	}
	records, err := ofReader(w.ledger.(*memory).records(minute(40)), map[store.ItemRef]bool{}, func(string) bool { return false })
	w.must(err)
	seen, err := build(records, minute(0), minute(40), "")
	w.must(err)
	if len(seen.ConflictFiles) != 0 {
		t.Errorf("a reader who sees nothing gets %+v", seen.ConflictFiles)
	}
	if none := newWorld(t).report(60, 70, "").ConflictFiles; none == nil || len(none) != 0 {
		t.Errorf("without a conflict: %#v", none)
	}
}
