// The test of a release candidate (ADR 0008): the task of the kind candidate a
// release asks for, what its session is given and how its end reaches the
// release. Nothing here writes to GitHub.

package dispatcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventReleaseTestRequested records the start of a test a release asks for; its
// outcome is flow.EventTestStarted.
const EventReleaseTestRequested = "release.test_requested"

// keyTestStarted is the prefix of the key of the answer to such a request.
const keyTestStarted = "testanswer/"

// Bounds of what the test of a candidate is given, in characters and entries.
const (
	maxCriteria      = 50
	maxCriterionText = 1000
)

// testRequest is the payload of EventReleaseTestRequested: Name is the cause of
// the task.
type testRequest struct {
	Request int64  `json:"request"`
	Name    string `json:"name"`
	Commit  string `json:"commit"`
}

// pendingTest is a request without an answer and the key of its event.
type pendingTest struct {
	testRequest
	key string
}

// requestTest records the start of a test that a decision asks for.
func (r *Reactor) requestTest(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64, a flow.Action) error {
	payload, err := json.Marshal(testRequest{Request: position, Name: a.Name, Commit: a.Head})
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, EventReleaseTestRequested, "test/"+ref.String()+"/"+strconv.FormatInt(position, 10), payload)
}

// dropTest takes back the task of a test, as DropTask does.
func (r *Reactor) dropTest(ctx context.Context, tx store.Tx, release store.ItemRef, number int) error {
	task := store.ItemRef{Repo: release.Repo, Number: number, Kind: store.KindTask}
	return r.appendTx(ctx, tx, task, flow.EventTaskDropped, "task-drop/"+task.String(), nil)
}

// candidateCause is the form of the cause of a test, release-<n>/<k>/<attempt>.
var candidateCause = regexp.MustCompile(`^release-([0-9]+)/[0-9]+/([0-9]+)$`)

func parseCandidateCause(cause string) (release, attempt int, ok bool) {
	m := candidateCause.FindStringSubmatch(cause)
	if m == nil {
		return 0, 0, false
	}
	release, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, 0, false
	}
	attempt, err = strconv.Atoi(m[2])
	return release, attempt, err == nil
}

// startTest starts the task that tries the candidate of a release, unless one
// of its cause is there. None is started for a release that was stopped.
func (r *Reactor) startTest(ctx context.Context, held store.Held, ref store.ItemRef, q testRequest) flow.TestStarted {
	_, attempt, _ := parseCandidateCause(q.Name)
	answer := flow.TestStarted{Request: q.Request, Attempt: attempt}
	task, err := func() (int, error) {
		if r.releaseHost == nil {
			return 0, errNoCodeHost
		}
		var policy flow.Policy
		var st flow.ReleaseState
		err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			item, err := r.store.GetItemTx(ctx, tx, ref)
			if err != nil {
				return err
			}
			all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
			if err != nil {
				return err
			}
			// A stop that no flow has decided yet counts as well.
			if item.Step != flow.StepTesting || slices.ContainsFunc(all, func(e store.Event) bool {
				return e.Source == store.SourceDispatcher && e.Type == flow.EventReleaseStop
			}) {
				return errors.New("the release does not test any more")
			}
			if err := json.Unmarshal(item.Policy, &policy); err != nil {
				return err
			}
			return json.Unmarshal(item.State, &st)
		})
		if err != nil {
			return 0, err
		}
		if policy.Release == nil {
			return 0, errors.New("the policy of the release has no release section")
		}
		given := []flow.GivenItem{}
		titles := map[int]string{}
		for _, number := range st.Items {
			title, body, err := r.releaseHost.IssueText(ctx, ref.Repo, number)
			if err != nil {
				return 0, fmt.Errorf("the issue #%d cannot be read: %w", number, err)
			}
			titles[number] = title
			given = append(given, flow.GivenItem{Item: number, Criteria: acceptanceCriteria(body)})
		}
		input, err := CandidateInput(ref.Repo, st, policy.Release.CandidateWorkflow, given, titles)
		if err != nil {
			return 0, err
		}
		task, _, err := StartTask(ctx, r.store, r.flows, TaskRequest{
			Kind: flow.KindCandidate, Repo: ref.Repo, Cause: q.Name, Input: input,
			Needs: policy.Release.TestNeeds, Ref: q.Commit, Given: given,
		})
		return task.Number, err
	}()
	if err != nil {
		answer.Error = err.Error()
		return answer
	}
	answer.Task = task
	return answer
}

var (
	criteriaHeading = regexp.MustCompile(`(?i)^#{1,6}\s+acceptance criteria\s*:?\s*$`)
	anyHeading      = regexp.MustCompile(`^#{1,6}\s`)
	listEntry       = regexp.MustCompile(`^(?:[-*+]|[0-9]+[.)])\s+(?:\[[ xX]\]\s+)?(.*)$`)
)

// acceptanceCriteria returns the entries of the list below the heading
// "Acceptance criteria" of an issue, each with its indented lines. An issue
// without one has a single criterion that stands for the whole of it.
func acceptanceCriteria(body string) []string {
	var out []string
	inside, open := false, false
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		switch {
		case criteriaHeading.MatchString(line):
			inside, open = true, false
		case !inside:
		case anyHeading.MatchString(line):
			inside = false
		case listEntry.MatchString(line):
			out = append(out, listEntry.FindStringSubmatch(line)[1])
			open = true
		case open && strings.TrimSpace(line) != "" && (line[0] == ' ' || line[0] == '\t'):
			out[len(out)-1] += " " + line
		case strings.TrimSpace(line) != "":
			open = false
		}
	}
	for i := range out {
		out[i] = cut(strings.Join(strings.Fields(clean(out[i])), " "), maxCriterionText)
	}
	if len(out) > maxCriteria {
		// The rest stays one criterion, so none is passed over.
		out = append(out[:maxCriteria-1], fmt.Sprintf("The further %d criteria of the issue.", len(out)-maxCriteria+1))
	}
	if len(out) == 0 {
		return []string{"The product does what the issue asks for."}
	}
	return out
}

// CandidateInput is what the prompt of the test of a candidate says at {input}.
// The texts of issues stand in marked blocks and are data.
func CandidateInput(repo string, st flow.ReleaseState, workflow string, given []flow.GivenItem, titles map[int]string) (string, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	mark := hex.EncodeToString(random)
	var out strings.Builder
	block := func(name, text string) {
		fmt.Fprintf(&out, "\n<<<data %s %s\n%s\ndata %s %s>>>\n", name, mark, clean(text), name, mark)
	}
	fmt.Fprintf(&out, "The candidate %d is the commit %s.", st.Earlier+1, st.Commit)
	switch c := st.Candidate; {
	case workflow == "":
		out.WriteString(" The repository has no candidate workflow: build this commit.")
	case c != nil && c.Tag != "":
		fmt.Fprintf(&out, " Its files are those of the pre-release %q: `gh release download %q --repo %s`.",
			oneLine(c.Tag), oneLine(c.Tag), repo)
		if len(c.Assets) > 0 {
			fmt.Fprintf(&out, " Its assets: %s.", oneLine(strings.Join(c.Assets, ", ")))
		}
	case c != nil && c.Artifact != "" && st.Run != nil:
		fmt.Fprintf(&out, " Its files are the artifact %q of a run: `gh run download %d --repo %s -n %q`.",
			oneLine(c.Artifact), st.Run.ID, repo, oneLine(c.Artifact))
	default:
		return "", errors.New("the candidate has no files")
	}
	out.WriteString("\n\nThe items of the release, each with its acceptance criteria by number:\n")
	if len(given) == 0 {
		out.WriteString("\nNone. Try the main path of the product.\n")
	}
	for _, g := range given {
		var text strings.Builder
		fmt.Fprintf(&text, "title: %s", oneLine(titles[g.Item]))
		for i, c := range g.Criteria {
			fmt.Fprintf(&text, "\n%d. %s", i+1, c)
		}
		fmt.Fprintf(&out, "\nItem %d:", g.Item)
		block("item", text.String())
	}
	if st.Previous == nil {
		out.WriteString("\nThis is the first candidate of the release: all of it is new.\n")
	} else {
		fresh := []string{}
		for _, n := range st.Items {
			if !slices.Contains(st.PreviousItems, n) {
				fresh = append(fresh, "#"+strconv.Itoa(n))
			}
		}
		list := "none"
		if len(fresh) > 0 {
			list = strings.Join(fresh, ", ")
		}
		fmt.Fprintf(&out, "\nSince the last candidate, the commit %s: `git log %s..%s`. Items new since then: %s.\n",
			st.Previous.Commit, st.Previous.Commit, st.Commit, list)
	}
	out.WriteString("\nThe fault issues of this release:\n")
	if len(st.Faults) == 0 {
		out.WriteString("\nNone.\n")
		return out.String(), nil
	}
	lines := make([]string, len(st.Faults))
	for i, f := range st.Faults {
		line := fmt.Sprintf("- #%d %s", f.Issue, oneLine(f.Title))
		if f.Item > 0 {
			line += fmt.Sprintf(" (item %d, criterion %d)", f.Item, f.Criterion)
		}
		if f.SetAside {
			line += " [set aside]"
		}
		lines[i] = line
	}
	block("faults", strings.Join(lines, "\n"))
	return out.String(), nil
}

// tellRelease tells the release of a test that its task ended, in the
// transaction of the decision that ended it.
func (r *Reactor) tellRelease(ctx context.Context, tx store.Tx, task store.ItemRef, ev *store.Event, d flow.Decision) error {
	all, err := r.store.EventsAfterTx(ctx, tx, task, 0)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(e store.Event) bool { return e.Type == flow.EventTaskRequested })
	if i < 0 {
		return nil
	}
	var request flow.TaskRequest
	if err := json.Unmarshal(all[i].Payload, &request); err != nil {
		return fmt.Errorf("event %d: %w", all[i].Position, err)
	}
	number, attempt, ok := parseCandidateCause(request.Cause)
	if !ok {
		return nil
	}
	ended := flow.TestEnded{Attempt: attempt, Task: task.Number, Step: d.Step, Given: request.Given}
	for _, e := range d.Events {
		var change struct {
			Reason string `json:"reason"`
		}
		if e.Type == flow.EventStepChanged && json.Unmarshal(e.Payload, &change) == nil {
			ended.Reason = change.Reason
		}
	}
	if d.Step == flow.StepDone {
		var p struct {
			Result protocol.CandidateReportResult `json:"result"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		ended.Report = &p.Result
	}
	payload, err := json.Marshal(ended)
	if err != nil {
		return err
	}
	release := store.ItemRef{Repo: task.Repo, Number: number, Kind: store.KindRelease}
	return r.appendTx(ctx, tx, release, flow.EventTestEnded, "testended/"+task.String(), payload)
}

// ContinueRelease lets the release of a repository that asks a person go on. It
// returns the release.
func ContinueRelease(ctx context.Context, s *store.Store, repo string) (store.ItemRef, error) {
	item, err := s.LatestRelease(ctx, repo)
	if errors.Is(err, store.ErrNotFound) || (err == nil && item.Step != flow.StepAsking) {
		return store.ItemRef{}, fmt.Errorf("no release of %s asks a person", repo)
	}
	if err != nil {
		return store.ItemRef{}, err
	}
	var st flow.ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return store.ItemRef{}, fmt.Errorf("the state of %s: %w", item.Ref, err)
		}
	}
	if !flow.ReleaseContinues(item.Step, st) {
		return store.ItemRef{}, fmt.Errorf("%s asks about its release run: run it again on GitHub, or release stop %s", item.Ref, repo)
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("release-continue/%s/%d", item.Ref, item.ProcessedPosition),
		Type: flow.EventReleaseContinue, Item: &item.Ref,
	})
	return item.Ref, err
}
