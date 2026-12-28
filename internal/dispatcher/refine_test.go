package dispatcher

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestARefinementRunsIsShownAndWritesNothing(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindRefine, Repo: repo, Input: "#12"})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	s := job.Session
	if s.Role != flow.KindRefine || s.ResultSchema != protocol.ResultRefinement || s.Tier != "strong" ||
		!strings.Contains(s.Prompt, "Refine issue #12 of "+repo) {
		t.Fatalf("session %+v", s)
	}
	body := "## Acceptance criteria\r\n\r\n1. It\u200b works.\r\n\r\nTests: a test\r\n\r\nTouches: a.go\r\n\r\n## Risk\r\n\r\nLow.\r\n\r\n## Out of scope\r\n\r\nThe rest."
	part := protocol.RefinementPart{Title: "First half", Body: body, Blockers: []string{}}
	second := protocol.RefinementPart{Title: "Second half", Body: body, Blockers: []string{"part 1"}}
	result, err := json.Marshal(protocol.Refinement{Verdict: protocol.RefinementQuestions, TextSHA256: protocol.TextSHA256("Old", "old"),
		Title: "New title", Body: body, Blockers: []string{"#3"}, Size: "L", SameFiles: []string{"#5", "o/x#6"},
		Parts: []protocol.RefinementPart{part, second},
		Questions: []protocol.RefinementQuestion{{Question: "Which way?", Options: []string{"Left", "Right"},
			Recommendation: 2, Reason: "Shorter."}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.ValidateResult(protocol.ResultRefinement, result); err != nil {
		t.Fatal(err)
	}
	// The script writes the result file, as the harness does.
	harness := "#!/bin/sh\ncat > \"$TRACE\"\ncat > \"$PARTITION_RESULT\" <<'RESULT'\n" + string(result) + "\nRESULT\n"
	if prompt := e.scriptedBy(job, harness); prompt != s.Prompt {
		t.Errorf("the harness got %q", prompt)
	}
	e.react()
	e.noJob()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s, %q", got.Step, e.reason(ref))
	}
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"of kind refine: done", "Verdict: questions", "Text read: " + protocol.TextSHA256("Old", "old"),
		"Size: L", "Blockers: #3\n", "Open issues in the same files: #5, o/x#6", "Title: New title",
		"## Acceptance criteria\n\n1. It works.\n", "Part 2: Second half\nBlockers: part 1\n", "Question 1: Which way?",
		"   1. Left\n   2. Right (recommended)\n   reason: Shorter.\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if writes := e.writes(); len(writes) != 0 {
		t.Errorf("writes %q", writes)
	}
}
