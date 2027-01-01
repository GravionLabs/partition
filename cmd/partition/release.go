package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const releaseUsage = "partition release start|status|continue|stop|redeploy <owner/repo> | approve <user> <owner/repo> <candidate>"

// releaseCommand runs partition release: start, approve, continue, stop and
// redeploy write to the database, and the running dispatcher goes on with it; status reads it.
func releaseCommand(args []string, stdout, stderr io.Writer) int {
	var user, candidate string
	if len(args) == 4 && args[0] == "approve" {
		user, candidate, args = args[1], args[3], []string{args[0], args[2]}
	}
	known := []string{"start", "status", "continue", "stop", "redeploy"}
	if user != "" {
		known = []string{"approve"}
	}
	if len(args) != 2 || !slices.Contains(known, args[0]) || !repoForm.MatchString(args[1]) {
		fmt.Fprintln(stderr, "partition: usage: "+releaseUsage)
		return 2
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	repo := args[1]
	switch args[0] {
	case "start":
		ref, started, err := dispatcher.StartRelease(ctx, s, flow.Builtin(), repo)
		if err != nil {
			return fail(err)
		}
		if !started {
			fmt.Fprintf(stdout, "%s runs already; nothing was started.\n", ref)
			return 0
		}
		fmt.Fprintf(stdout, "Started %s. The running dispatcher goes on with it.\n", ref)
	case "approve":
		ref, err := dispatcher.ApproveRelease(ctx, s, user, repo, candidate)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Approved %s of %s. The running dispatcher goes on with it.\n", clean(candidate), ref)
	case "continue":
		ref, err := dispatcher.ContinueRelease(ctx, s, repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Asked %s to go on. The running dispatcher goes on with it.\n", ref)
	case "stop":
		ref, err := dispatcher.StopRelease(ctx, s, repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Asked to stop %s. The running dispatcher goes on with it.\n", ref)
	case "redeploy":
		d, err := s.RetryDeployment(ctx, repo)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "The deployment of %s of %s waits again. A worker that deploys %s takes it.\n", clean(d.Version), d.Repo, d.Repo)
	case "status":
		item, err := s.LatestRelease(ctx, repo)
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintf(stdout, "%s has no release.\n", repo)
		} else if err != nil {
			return fail(err)
		} else {
			waiting, err := waitingTest(ctx, s, item)
			if err != nil {
				return fail(err)
			}
			if err := printRelease(stdout, item, waiting); err != nil {
				return fail(err)
			}
		}
		if err := printDeployment(ctx, stdout, s, repo); err != nil {
			return fail(err)
		}
		if err := printMilestones(ctx, stdout, s, repo); err != nil {
			return fail(err)
		}
	}
	return 0
}

// waitingTest returns the session that tries the candidate of a release in
// testing as long as no worker has taken it, else nil.
func waitingTest(ctx context.Context, s *store.Store, item store.Item) (*store.WaitingJob, error) {
	var st flow.ReleaseState
	// printRelease reports a state that cannot be read.
	if item.Step != flow.StepTesting || json.Unmarshal(item.State, &st) != nil || st.Task == 0 {
		return nil, nil
	}
	state, err := s.ReadState(ctx, store.Reader{All: true}, nil, store.InWork{})
	if err != nil {
		return nil, err
	}
	for _, t := range state.Tasks {
		if t.Ref.Number == st.Task && strings.EqualFold(t.Ref.Repo, item.Ref.Repo) {
			return t.Waiting, nil
		}
	}
	return nil, nil
}

// printRelease prints the step, commit, items, candidate and link of a release
// and what it waits for, or why it ended. test is what waitingTest returns.
func printRelease(w io.Writer, item store.Item, test *store.WaitingJob) error {
	var st flow.ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return fmt.Errorf("the state of %s: %w", item.Ref, err)
		}
	}
	commit, items := "none yet", "none"
	if st.Commit != "" {
		commit = st.Commit
	}
	if len(st.Items) > 0 {
		names := make([]string, len(st.Items))
		for i, n := range st.Items {
			names[i] = "#" + strconv.Itoa(n)
		}
		items = strings.Join(names, ", ")
	}
	fmt.Fprintf(w, "%s\n  step:   %s\n  commit: %s\n  items:  %s\n", item.Ref, item.Step, commit, items)
	if m := st.Milestone; m != nil {
		fmt.Fprintf(w, "  cause:  milestone %s (#%d)\n", clean(m.Title), m.Number)
		if len(st.Left) > 0 {
			fmt.Fprintf(w, "  not in the candidate: %s\n", clean(strings.Join(st.Left, ", ")))
		}
	}
	candidate, link := "none yet", ""
	if st.Run != nil {
		link = st.Run.URL
	}
	if c := st.Candidate; c != nil {
		candidate = c.Commit
		if c.Version != "" {
			candidate = "version " + c.Version
		}
		if c.URL != "" {
			link = c.URL
		}
	}
	fmt.Fprintf(w, "  candidate: %s\n", clean(candidate))
	if link != "" {
		fmt.Fprintf(w, "  link:   %s\n", clean(link))
	}
	if st.PullURL != "" {
		fmt.Fprintf(w, "  pull request: %s\n", clean(st.PullURL))
	}
	if st.ApprovedBy != "" {
		fmt.Fprintf(w, "  approved by: %s\n", clean(st.ApprovedBy))
	}
	if st.Deploy != nil {
		fmt.Fprintf(w, "  release run: %s\n", clean(st.Deploy.URL))
	}
	if st.FailedJob != nil {
		fmt.Fprintf(w, "  failed job: %s %s\n", clean(st.FailedJob.Name), clean(st.FailedJob.URL))
	}
	if st.Version != "" {
		fmt.Fprintf(w, "  released version: %s\n", clean(st.Version))
	}
	if st.ReleaseURL != "" {
		fmt.Fprintf(w, "  released: %s\n", clean(st.ReleaseURL))
	}
	if st.Summary != "" {
		fmt.Fprintf(w, "  summary: %s\n", clean(st.Summary))
	}
	switch {
	case slices.Contains(flow.ReleaseEndSteps(), item.Step):
		fmt.Fprintf(w, "  ended:  %s\n", clean(st.Reason))
	case item.Step == flow.StepNew:
		fmt.Fprintln(w, "  waits for: the dispatcher")
	case test != nil:
		fmt.Fprintf(w, "  waits for: a worker for %s: %s\n", clean(st.Waiting), clean(waitText(test.Reason, "")))
	default:
		fmt.Fprintf(w, "  waits for: %s\n", clean(st.Waiting))
	}
	return nil
}

// printDeployment prints the newest deployment of the repository.
func printDeployment(ctx context.Context, w io.Writer, s *store.Store, repo string) error {
	d, err := s.LatestDeployment(ctx, repo)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "  deployment: release %d %s: %s", d.Release, clean(d.Version), d.State)
	if d.Worker != "" {
		fmt.Fprintf(w, " on %s", clean(d.Worker))
	}
	fmt.Fprintln(w)
	if d.State == store.DeploymentFailed {
		fmt.Fprintf(w, "  waits for: a person: %s; run it again with partition release redeploy %s\n", clean(d.Reason), d.Repo)
	}
	return nil
}

// printMilestones prints the open milestones that hold a Feature, as the
// dispatcher judged them last, the issues that hold each, and why a done one is
// still open after a release.
func printMilestones(ctx context.Context, w io.Writer, s *store.Store, repo string) error {
	_, payload, err := s.LastRepoNote(ctx, dispatcher.EventMilestonesJudged, repo)
	if err != nil || payload == nil {
		return err
	}
	var judged dispatcher.MilestonesJudged
	if err := json.Unmarshal(payload, &judged); err != nil {
		return fmt.Errorf("the milestones of %s: %w", repo, err)
	}
	for _, m := range judged.Milestones {
		switch {
		case m.Error != "":
			fmt.Fprintf(w, "milestone %s (#%d): not done, it cannot be read: %s\n", clean(m.Title), m.Number, clean(m.Error))
		case len(m.Holding) == 0 && m.Unclosed != "":
			fmt.Fprintf(w, "milestone %s (#%d): done, still open: %s\n", clean(m.Title), m.Number, clean(m.Unclosed))
		case len(m.Holding) == 0:
			fmt.Fprintf(w, "milestone %s (#%d): done\n", clean(m.Title), m.Number)
		default:
			fmt.Fprintf(w, "milestone %s (#%d): held by\n", clean(m.Title), m.Number)
		}
		for _, h := range m.Holding {
			name := "#" + strconv.Itoa(h.Number)
			if !strings.EqualFold(h.Repo, repo) {
				name = h.Repo + name
			}
			why := h.Why
			if h.Pull > 0 {
				why += " #" + strconv.Itoa(h.Pull)
			}
			fmt.Fprintf(w, "  %s: %s\n", clean(name), why)
		}
	}
	return nil
}
