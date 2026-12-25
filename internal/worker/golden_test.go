package worker

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/GravionLabs/partition/internal/logs/logstest"
)

var updateGolden = flag.Bool("update", false, "write the golden files of this package")

// testdata/claude-stream.jsonl is a recorded stream of Claude Code 2.1.358,
// with paths, ids and facts of the account removed. Replayed, it gives the
// events, the result message and the course in claude-stream.golden.json.
func TestARecordedStreamOfClaudeCodeGivesTheGoldenEventsAndResult(t *testing.T) {
	recorded, err := filepath.Abs(filepath.Join("testdata", "claude-stream.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	viewer := logstest.New(t)
	f := newFixture(t)
	t.Setenv("COURSE", recorded)
	flush := viewerLog(t, f, viewer)
	f.run(job("course"))
	flush()

	events := f.dispatcher.events()
	for _, e := range events {
		// The time and the id of a run differ from run to run.
		delete(e, "ts")
		delete(e, "run")
	}
	result := f.result()
	if result.Usage == nil || result.Usage.DurationMS == nil || result.Usage.CommandMS == nil {
		t.Fatalf("usage = %+v", result.Usage)
	}
	result.Usage.DurationMS, result.Usage.CommandMS = nil, nil
	course := []map[string]any{}
	for _, message := range courseMessages {
		for _, line := range viewer.Lines(message) {
			kept := map[string]any{"message": message}
			for _, key := range []string{"tool", "call", "input", "output", "text", "failed", "outcome", "summary"} {
				if v, ok := line[key]; ok {
					kept[key] = v
				}
			}
			course = append(course, kept)
		}
	}
	got, err := json.MarshalIndent(map[string]any{
		"events": events,
		"result": map[string]any{
			"outcome": result.Outcome, "result": result.Result, "summary": result.Summary, "usage": result.Usage,
		},
		"course": course,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	golden := filepath.Join("testdata", "claude-stream.golden.json")
	if *updateGolden {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
