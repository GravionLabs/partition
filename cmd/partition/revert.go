package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const revertUsage = "partition item revert --reason <text> [--yes] [--config <file>] <owner/repo#n>"

// readyLabel is removed besides the accept label: it is the default one and
// the one a person knows the issue by.
const readyLabel = "ready"

// revertCommand runs partition item revert. It finds the merge in the event
// log and writes to GitHub with the login of the person, never with the GitHub
// App: a person takes a merge back, and a person merges the revert.
func revertCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+revertUsage)
		return 2
	}
	flags := flag.NewFlagSet("item revert", flag.ContinueOnError)
	flags.SetOutput(stderr)
	reason := flags.String("reason", "", "why the merge is taken back (required)")
	yes := flags.Bool("yes", false, "do not ask")
	configFile := flags.String("config", "", "the partition.yaml that names the labels of the repository (default: the default labels)")
	// Flags may stand before and after the item.
	var refs []string
	for rest := args; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		refs = append(refs, flags.Arg(0))
	}
	if len(refs) != 1 || strings.TrimSpace(*reason) == "" {
		return usageError()
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	item, err := store.ParseItemRef(refs[0])
	if err != nil {
		return fail(err)
	}
	if item.Kind != store.KindIssue {
		return fail(fmt.Errorf("%s is a %s; only the merge of an issue is taken back", item, item.Kind))
	}
	labels, _, err := labelsOf(*configFile, item.Repo)
	if err != nil {
		return fail(err)
	}
	database := os.Getenv(envDatabaseURL)
	if database == "" {
		return fail(fmt.Errorf("%s is not set", envDatabaseURL))
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueTimeout)
	defer cancel()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	merged, err := dispatcher.LastMerge(ctx, s, item)
	if err != nil {
		return fail(err)
	}
	if merged.Pull == 0 && merged.Reverted == nil {
		return fail(fmt.Errorf("the event log has no merged pull request of %s", item))
	}
	token, err := personToken(ctx)
	if err != nil {
		return fail(err)
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return fail(err)
	}
	login, err := client.Login(ctx)
	if err != nil {
		return fail(err)
	}
	may, err := client.CanWrite(ctx, item.Repo)
	if err != nil {
		return fail(err)
	}
	if !may {
		return fail(fmt.Errorf("the login %s has no write access to %s; nothing was written", login, item.Repo))
	}

	pull := merged.Pull
	if done := merged.Reverted; done != nil && pull == 0 {
		revert, err := client.PullOf(ctx, item.Repo, done.Revert)
		if err != nil {
			return fail(err)
		}
		switch revert.State {
		case github.RevertOpen:
			fmt.Fprintf(stdout, "The pull request that takes back #%d is open already: %s\nNothing was written.\n", done.Pull, revert.URL)
			return 0
		case github.RevertMerged:
			fmt.Fprintf(stdout, "The merge of #%d is taken back already: %s\nNothing was written.\n", done.Pull, revert.URL)
			return 0
		}
		// Closed without a merge: the same merge can be taken back again.
		pull = done.Pull
	}

	if err := dispatcher.CanRevert(ctx, s, item); err != nil {
		return fail(err)
	}
	original, err := client.MergedPull(ctx, item.Repo, pull)
	if err != nil {
		return fail(err)
	}
	if !original.Merged {
		return fail(fmt.Errorf("pull request #%d of %s is not merged", pull, item))
	}
	existing, err := client.RevertOf(ctx, original)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Pull request #%d: %s\nMerge commit: %s, merged %s into %s.\n",
		pull, visible(original.Title), original.Commit, original.MergedAt.UTC().Format(time.RFC3339), visible(original.Base))
	since, err := dispatcher.MergedSince(ctx, s, item, merged)
	if err != nil {
		return fail(err)
	}
	if len(since) > 0 {
		fmt.Fprintln(stdout, "Merged since and naming the same files:")
		for _, m := range since {
			fmt.Fprintf(stdout, "  %s (#%d): %s\n", m.Item, m.Pull, visible(strings.Join(m.Paths, ", ")))
		}
	}
	if existing != nil {
		fmt.Fprintf(stdout, "The pull request of the revert is there: %s\n", existing.URL)
	}
	if !*yes {
		fmt.Fprintf(stdout, "Take this merge back and put %s back to you? [y/N] ", item)
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fail(err)
		}
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing was written.")
			return 1
		}
		// The time to answer does not count.
		ctx, cancel = context.WithTimeout(context.Background(), issueTimeout)
		defer cancel()
	}

	revert := existing
	if revert == nil {
		opened, err := client.Revert(ctx, original, item, *reason)
		var conflict *github.ConflictError
		if errors.As(err, &conflict) {
			fmt.Fprintf(stdout, "#%d cannot be reverted: these files changed on %s since its merge:\n", pull, visible(original.Base))
			for _, f := range conflict.Files {
				fmt.Fprintf(stdout, "  %s\n", visible(f))
			}
			fmt.Fprintln(stdout, "Nothing was written.")
		}
		if err != nil {
			return fail(err)
		}
		revert = &opened
		fmt.Fprintf(stdout, "Opened %s\n", revert.URL)
	}
	// From here a second call finds the pull request and finishes.
	if err := dispatcher.DropClose(ctx, s, item); err != nil {
		return fail(err)
	}
	remove := []string{labels.Accept}
	if !slices.ContainsFunc(remove, func(l string) bool { return strings.EqualFold(l, readyLabel) }) {
		remove = append(remove, readyLabel)
	}
	if err := client.PutBack(ctx, item, remove, *revert, *reason); err != nil {
		return fail(err)
	}
	if err := dispatcher.RecordRevert(ctx, s, item, events.Reverted{
		Pull: pull, Commit: original.Commit, Revert: revert.Number, Reason: *reason, By: login,
	}); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "%s is open again, without the labels %s. Merge the pull request of the revert, then look at the text before you release it.\n",
		item, strings.Join(remove, ", "))
	return 0
}
