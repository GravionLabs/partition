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

const releaseUsage = "partition release start|status|continue|stop <owner/repo> | approve <user> <owner/repo> <candidate>"

// releaseCommand runs partition release: start, approve, continue and stop write
// to the database, and the running dispatcher goes on with it; status reads it.
func releaseCommand(args []string, stdout, stderr io.Writer) int {
	var user, candidate string
	if len(args) == 4 && args[0] == "approve" {
		user, candidate, args = args[1], args[3], []string{args[0], args[2]}
	}
	known := []string{"start", "status", "continue", "stop"}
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
	case "status":
		item, err := s.LatestRelease(ctx, repo)
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintf(stdout, "%s has no release.\n", repo)
			return 0
		}
		if err != nil {
			return fail(err)
		}
		if err := printRelease(stdout, item); err != nil {
			return fail(err)
		}
	}
	return 0
}

// printRelease prints the step, commit, items, candidate and link of a release
// and what it waits for, or why it ended.
func printRelease(w io.Writer, item store.Item) error {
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
	default:
		fmt.Fprintf(w, "  waits for: %s\n", clean(st.Waiting))
	}
	return nil
}
