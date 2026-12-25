package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const labelsRenameUsage = "partition labels rename [--back | --end [--force]] [--yes] <owner/repo> --by <user>"

// A changeover writes once per issue where both names exist.
const labelsTimeout = 15 * time.Minute

// renameLabelsCommand runs partition labels rename. It writes to GitHub with the
// login of the person and to the store of PARTITION_DATABASE_URL.
func renameLabelsCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+labelsRenameUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "rename" {
		return usageError()
	}
	flags := flag.NewFlagSet("labels rename", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required)")
	yes := flags.Bool("yes", false, "do not ask")
	back := flags.Bool("back", false, "go back to the old names while the changeover has not ended")
	end := flags.Bool("end", false, "end the changeover: only the new names count")
	force := flags.Bool("force", false, "with --end, end it although open issues have an old label")
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	if len(words) != 1 || *by == "" || (*back && *end) || (*force && !*end) {
		return usageError()
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		ctx, cancel := context.WithTimeout(ctx, labelsTimeout)
		defer cancel()
		// Before the first write to GitHub: the settings would refuse later.
		if known, err := s.UserExists(ctx, *by); err != nil {
			return err
		} else if !known {
			return fmt.Errorf("there is no user %q", *by)
		}
		state, err := dispatcher.ReadChangeover(ctx, s, words[0], *back)
		if err != nil {
			return err
		}
		if *end && state.Ended {
			fmt.Fprintf(stdout, "Nothing changed: the changeover of %s has ended already.\n", state.Repo)
			return nil
		}
		token, err := personToken(ctx)
		if err != nil {
			return err
		}
		client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
		if err != nil {
			return err
		}
		c := changeover{s: s, client: client, state: state, by: *by, yes: *yes, stdin: stdin, stdout: stdout}
		if *end {
			return c.end(ctx, *force)
		}
		return c.rename(ctx, *back)
	})
}

// changeover is one run of partition labels rename.
type changeover struct {
	s      *store.Store
	client *github.Client
	state  dispatcher.Changeover
	by     string
	yes    bool
	stdin  io.Reader
	stdout io.Writer
}

var errNothingWritten = errors.New("nothing was written")

// confirm asks before the first write, unless --yes was given.
func (c changeover) confirm(ctx context.Context) error {
	may, err := c.client.CanWrite(ctx, c.state.Repo)
	if err != nil {
		return err
	}
	if !may {
		return fmt.Errorf("your login has no write access to %s; nothing was written", c.state.Repo)
	}
	if c.yes {
		return nil
	}
	fmt.Fprint(c.stdout, "Do this? [y/N] ")
	answer, err := bufio.NewReader(c.stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errNothingWritten
	}
	return nil
}

func (c changeover) rename(ctx context.Context, back bool) error {
	repo := c.state.Repo
	steps, err := c.client.LabelSteps(ctx, repo, back)
	if err != nil {
		return err
	}
	settings := c.state.AcceptLabel != "" || c.state.PlanLabel != ""
	if c.state.Ended {
		// Old names count no more: to rename them would accept their issues,
		// and to go back would withdraw those with the new ones. A missing
		// label and a setting with an old name change neither.
		writes := false
		for _, step := range steps {
			writes = writes || step.Kind != github.StepCreate
		}
		if back || writes {
			return fmt.Errorf("%w for %s; nothing was written. partition settings repo set %s --old-labels-ended=false lets the old names count again",
				dispatcher.ErrChangeoverEnded, repo, repo)
		}
	}
	if len(steps) == 0 && !settings {
		fmt.Fprintf(c.stdout, "Nothing to change in %s.\n", repo)
		return nil
	}
	fmt.Fprintf(c.stdout, "In %s this will:\n", repo)
	for _, step := range steps {
		fmt.Fprintf(c.stdout, "  %s\n", step)
	}
	if c.state.AcceptLabel != "" {
		fmt.Fprintf(c.stdout, "  set accept_label of the repository to %s\n", c.state.AcceptLabel)
	}
	if c.state.PlanLabel != "" {
		fmt.Fprintf(c.stdout, "  set plan_label of the repository to %s\n", c.state.PlanLabel)
	}
	if err := c.confirm(ctx); err != nil {
		return err
	}
	for _, step := range steps {
		wrote, err := c.client.DoLabelStep(ctx, repo, step)
		if err != nil {
			return fmt.Errorf("%s: %w; run the command again to finish", step, err)
		}
		if wrote {
			fmt.Fprintf(c.stdout, "Done: %s.\n", step)
		} else {
			fmt.Fprintf(c.stdout, "Left as it is, the issue changed: %s.\n", step)
		}
	}
	if settings {
		changed, err := dispatcher.SetChangeoverLabels(ctx, c.s, repo, c.by, back)
		if err != nil {
			return fmt.Errorf("the settings of %s: %w; run the command again to finish", repo, err)
		}
		if changed {
			fmt.Fprintln(c.stdout, "Done: the settings of the repository.")
		}
	}
	return nil
}

func (c changeover) end(ctx context.Context, force bool) error {
	repo := c.state.Repo
	old, err := c.client.OldLabeledIssues(ctx, repo)
	if err != nil {
		return err
	}
	if len(old) > 0 {
		fmt.Fprintf(c.stdout, "Open issues of %s with an old label:\n", repo)
		for _, i := range old {
			note := "has the new one too"
			if i.Without {
				note = "lacks the new one, which alone counts after the end"
			}
			fmt.Fprintf(c.stdout, "  #%d %s (%s)\n", i.Issue, i.Label, note)
		}
		if !force {
			return fmt.Errorf("the changeover of %s goes on, nothing was written: run partition labels rename %s, take the old labels off these issues, or end it with --force", repo, repo)
		}
	}
	fmt.Fprintf(c.stdout, "This will end the changeover of %s: the old names of the labels no longer count.\n", repo)
	if err := c.confirm(ctx); err != nil {
		return err
	}
	if _, err := dispatcher.EndChangeover(ctx, c.s, repo, c.by); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "The changeover of %s has ended. A running dispatcher goes by it at once.\n", repo)
	return nil
}
