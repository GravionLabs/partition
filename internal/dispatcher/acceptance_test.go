package dispatcher

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// logged appends an event of an issue of repo.
func (e *reactEnv) logged(number int, source, typ, key string, payload any) {
	e.t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	ref := store.ItemRef{Repo: repo, Number: number}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: source, Key: key, Type: typ, Item: &ref, Payload: data}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) accepted(number int, title string) {
	e.logged(number, events.SourceGitHub, events.ItemAccepted, "a/"+strconv.Itoa(number), events.Item{Number: number, Title: title})
}

func (e *reactEnv) mergedBy(number, pull int, commit string) {
	e.logged(number, store.SourceDispatcher, flow.EventMergeDone, "merged/"+strconv.Itoa(pull), map[string]any{"pull": pull, "commit": commit})
}

func TestMergedItemsAreThoseMergedSinceAndNotTakenBack(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.accepted(1, "old")
	e.mergedBy(1, 11, strings.Repeat("1", 40))
	e.clock.Advance(time.Hour)
	since := e.clock.Now()
	e.accepted(2, "by partition\nsecond line")
	e.mergedBy(2, 12, strings.Repeat("2", 40))
	// The merge of a person, and the same merge seen again by the reader.
	e.accepted(3, "by hand")
	e.logged(3, events.SourceGitHub, events.PullMerged, "m/13", events.Pull{Pull: 13, Head: headA})
	e.logged(1, events.SourceGitHub, events.PullMerged, "m/11", events.Pull{Pull: 11, Head: headA})
	e.accepted(4, "taken back")
	e.mergedBy(4, 14, strings.Repeat("4", 40))
	e.logged(4, store.SourceDispatcher, events.ItemReverted, "r/4", events.Reverted{Pull: 14, Revert: 15})
	e.accepted(5, "not merged")

	got, err := MergedItems(e.ctx, e.store, strings.ToLower(repo), since, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []MergedItem{{Number: 2, Title: "by partition\nsecond line", Pull: 12}, {Number: 3, Title: "by hand", Pull: 13}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merged %+v, want %+v", got, want)
	}
	input := AcceptanceInput(since, got)
	if !strings.Contains(input, `#2 "by partition second line" (pull request #12)`) || !strings.Contains(input, `#3 "by hand"`) ||
		!strings.Contains(input, since.UTC().Format(time.RFC3339)) {
		t.Errorf("input %q", input)
	}
	if got, err = MergedItems(e.ctx, e.store, repo, since, strings.Repeat("2", 40)); err != nil || len(got) != 1 || got[0].Number != 3 {
		t.Errorf("since the commit of #2: %+v, %v", got, err)
	}
	if input := AcceptanceInput(since, nil); !strings.Contains(input, "No item was merged since") {
		t.Errorf("input %q", input)
	}
}

// A script stands for the harness: it gets the prompt and writes the result
// file, as claude does.
const acceptanceHarness = `#!/bin/sh
cat > "$TRACE"
echo '{"verdict":"changes","commit":"` + headA + `","findings":[{"text":"the button does nothing, see #31"}],"items":[{"item":2,"criteria":[{"criterion":1,"result":"fails","done":"Pressed the button, see #31."}]}],"main_path":{"result":"untried","done":"No browser."}}' > "$PARTITION_RESULT"
`

func (e *reactEnv) scripted(job *store.ClaimedJob) (prompt string) {
	e.t.Helper()
	return e.scriptedBy(job, acceptanceHarness)
}

// scriptedBy finishes a job with what the script writes and returns what it got.
func (e *reactEnv) scriptedBy(job *store.ClaimedJob, harness string) (prompt string) {
	e.t.Helper()
	dir := e.t.TempDir()
	script, trace, result := filepath.Join(dir, "claude"), filepath.Join(dir, "prompt"), filepath.Join(dir, "result.json")
	if err := os.WriteFile(script, []byte(harness), 0o755); err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.CommandContext(e.ctx, script)
	cmd.Stdin = strings.NewReader(job.Session.Prompt)
	cmd.Env = append(os.Environ(), "TRACE="+trace, "PARTITION_RESULT="+result)
	if out, err := cmd.CombinedOutput(); err != nil {
		e.t.Fatalf("harness: %v: %s", err, out)
	}
	read := func(path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			e.t.Fatal(err)
		}
		return data
	}
	e.finish(job, string(read(result)))
	return string(read(trace))
}

func TestAnAcceptanceTriesWhatWasMergedAndTheNextStartsThere(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured}, "browser")
	now := e.clock.Now()
	if since, err := AcceptanceSince(e.ctx, e.store, repo, now); err != nil || !since.Equal(now.Add(-AcceptanceSpan)) {
		t.Errorf("without an acceptance: %s, %v", since, err)
	}
	e.accepted(2, "a button")
	e.mergedBy(2, 12, strings.Repeat("2", 40))
	merged, err := MergedItems(e.ctx, e.store, repo, now.Add(-AcceptanceSpan), "")
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindAcceptance, Repo: repo, Input: AcceptanceInput(now.Add(-AcceptanceSpan), merged), Needs: []string{"browser"},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	// The log has an accepted issue, so its session comes first.
	job := e.take()
	for job.Item.Kind != store.KindTask {
		e.fail(job, "not this one")
		job = e.take()
	}
	if job.Session.Role != flow.KindAcceptance || job.Session.ResultSchema != protocol.ResultVerdict || job.Item != ref {
		t.Errorf("claimed %+v", job)
	}
	prompt := e.scripted(job)
	for _, part := range []string{`#2 "a button"`, "AGENTS.md", "Caused by: #", "could not be tried", "`bug`"} {
		if !strings.Contains(prompt, part) {
			t.Errorf("the prompt lacks %q:\n%s", part, prompt)
		}
	}
	if regexp.MustCompile(`\{[a-z]+\}`).MatchString(prompt) {
		t.Errorf("a placeholder is left:\n%s", prompt)
	}
	e.react()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Errorf("step %s, %q", got.Step, e.reason(ref))
	}
	var shown bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &shown); err != nil ||
		!strings.Contains(shown.String(), "#2, criterion 1: fails: Pressed the button, see #31.\nMain path: untried: No browser.\n") {
		t.Errorf("%v: %s", err, shown.String())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'tracker.write' AND item_kind = 'task'`); n != 0 {
		t.Errorf("%d writes by the dispatcher", n)
	}
	requested := e.taskEvents(ref)[0].Time
	since, err := AcceptanceSince(e.ctx, e.store, strings.ToUpper(repo), requested.Add(time.Hour))
	if err != nil || !since.Equal(requested) {
		t.Errorf("after an acceptance: %s, %v; want %s", since, err, requested)
	}
}

func TestAnAcceptanceThatFailedDoesNotMoveThePoint(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindAcceptance, Repo: repo}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	now := e.clock.Now()
	if since, err := AcceptanceSince(e.ctx, e.store, repo, now); err != nil || !since.Equal(now.Add(-AcceptanceSpan)) {
		t.Errorf("%s, %v", since, err)
	}
}
