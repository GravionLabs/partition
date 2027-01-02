package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/update"
)

const withdrawUsage = "partition release withdraw --reason <text> [--issue <n>] [--yes] <owner/repo> <version>"

// withdrawCommand runs partition release withdraw. It needs no database, so it
// works for a release made by hand and on every machine, and it writes to
// GitHub with the login of the person, never with the GitHub App.
func withdrawCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+withdrawUsage)
		return 2
	}
	flags := flag.NewFlagSet("release withdraw", flag.ContinueOnError)
	flags.SetOutput(stderr)
	reason := flags.String("reason", "", "what is wrong with the release (required)")
	issue := flags.Int("issue", 0, "the open issue that has the fault already")
	yes := flags.Bool("yes", false, "do not ask")
	// Flags may stand before and after the repository and the version.
	var names []string
	for rest := args; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		names = append(names, flags.Arg(0))
	}
	if len(names) != 2 || !repoForm.MatchString(names[0]) || strings.TrimSpace(*reason) == "" || *issue < 0 {
		return usageError()
	}
	repo := names[0]
	fail := func(err error) int {
		// An error may carry text of GitHub.
		fmt.Fprintf(stderr, "partition: %s\n", visible(err.Error()))
		return 1
	}
	wanted, err := update.ParseVersion(names[1])
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueTimeout)
	defer cancel()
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
	may, err := client.CanWrite(ctx, repo)
	if err != nil {
		return fail(err)
	}
	if !may {
		return fail(fmt.Errorf("the login %s has no write access to %s; nothing was written", login, repo))
	}
	releases := github.NewReleases(github.NewChecks(client, nil))
	plan, err := releases.PlanWithdrawal(ctx, repo, wanted, *reason, *issue, login)
	if err != nil {
		return fail(err)
	}
	if plan.Done() {
		fmt.Fprintf(stdout, "v%s is withdrawn already: %s\nNothing was written.\n%s\n", wanted, visible(plan.Release.URL), github.NotWithdrawn)
		return 0
	}
	printWithdrawal(stdout, plan)
	if !*yes {
		fmt.Fprintf(stdout, "Withdraw v%s of %s? [y/N] ", wanted, repo)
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
	if err := releases.Withdraw(ctx, plan); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "v%s of %s is withdrawn.\n", wanted, repo)
	if plan.Issue != 0 && plan.Note {
		fmt.Fprintf(stdout, "The fault is https://github.com/%s/issues/%d. It has no ready mark: read it, then release it.\n", repo, plan.Issue)
	}
	latest, err := releases.LatestRelease(ctx, repo)
	switch {
	case err != nil:
		return fail(fmt.Errorf("the release is withdrawn, but the latest release cannot be read: %w", err))
	case latest == "":
		fmt.Fprintln(stdout, "No release is the latest one now.")
	default:
		fmt.Fprintf(stdout, "The latest release is %s.\n", visible(latest))
	}
	return 0
}

// printWithdrawal shows the release, the latest one afterwards and every write.
func printWithdrawal(stdout io.Writer, plan *github.Withdrawal) {
	release := plan.Release
	fmt.Fprintf(stdout, "Release %s: %s\n%s\n", visible(release.Tag), visible(release.Name), visible(release.URL))
	switch {
	case plan.MakeLatest:
		fmt.Fprintf(stdout, "Latest release afterwards: %s\n", visible(plan.Before.Tag))
	case plan.MakePrerelease:
		fmt.Fprintf(stdout, "Latest release afterwards: none, as there is no release before %s\n", visible(release.Tag))
	case plan.Latest == "":
		fmt.Fprintln(stdout, "There is no latest release, and this changes none.")
	default:
		fmt.Fprintf(stdout, "Latest release afterwards: %s, as now\n", visible(plan.Latest))
	}
	fmt.Fprintln(stdout, "It will write:")
	if plan.MakeLatest {
		fmt.Fprintf(stdout, "  %s becomes the latest release\n", visible(plan.Before.Tag))
	}
	switch {
	case !plan.Note:
	case plan.Issue == 0:
		fmt.Fprintln(stdout, "  a new issue with the label bug, with the version, the link and the reason")
	case plan.Comment:
		fmt.Fprintf(stdout, "  a comment on the issue #%d\n", plan.Issue)
	default:
		fmt.Fprintf(stdout, "  no issue: #%d has it already\n", plan.Issue)
	}
	if plan.Note {
		fmt.Fprintf(stdout, "  %s gets the mark of a withdrawn release and a note above its text; files, tag and the rest of the text stay\n", visible(release.Tag))
	}
	if plan.MakePrerelease {
		fmt.Fprintf(stdout, "  %s becomes a pre-release\n", visible(release.Tag))
	}
	fmt.Fprintf(stdout, "Reason: %s\n%s\n", visible(plan.Reason), github.NotWithdrawn)
}
