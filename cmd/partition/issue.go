package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const issueUsage = "partition issue ready [--check | --yes] [--label <label>] <owner/repo#n>"

const issueTimeout = 2 * time.Minute

// githubAPIURL replaces https://api.github.com in tests.
var githubAPIURL = ""

// issueCommand runs partition issue ready. It reads and writes with the login of
// the person, never with the GitHub App: the mark is the decision of a person.
func issueCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+issueUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "ready" {
		return usageError()
	}
	flags := flag.NewFlagSet("issue ready", flag.ContinueOnError)
	flags.SetOutput(stderr)
	check := flags.Bool("check", false, "say whether the issue would be accepted and write nothing")
	yes := flags.Bool("yes", false, "do not ask")
	label := flags.String("label", "", "the accept label, needed without PARTITION_DATABASE_URL (default: that of the store)")
	// Flags may stand before and after the issue.
	var refs []string
	for rest := args[1:]; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		refs = append(refs, flags.Arg(0))
	}
	if len(refs) != 1 || (*check && *yes) {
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
		return fail(fmt.Errorf("%s is a %s, not an issue", item, item.Kind))
	}
	labels, source, err := labelsOf(*label, item.Repo)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return fail(err)
	}
	issues, err := personIssues(token)
	if err != nil {
		return fail(err)
	}

	if *check {
		reasons, missing, uncovered, err := issues.Readiness(ctx, item, labels)
		if err != nil {
			return fail(err)
		}
		if len(reasons) == 0 {
			fmt.Fprintf(stdout, "%s would be accepted (accept label %q, %s).\n", item, labels.Accept, source)
			printMissing(stdout, missing)
			printUncovered(stdout, uncovered)
			return 0
		}
		verdict := "would not be accepted"
		if len(reasons) == 1 && reasons[0] == github.ReasonAppMark {
			verdict = "may be accepted"
		}
		fmt.Fprintf(stdout, "%s %s (accept label %q, %s):\n", item, verdict, labels.Accept, source)
		for _, r := range reasons {
			fmt.Fprintf(stdout, "  %s\n", r)
		}
		printMissing(stdout, missing)
		printUncovered(stdout, uncovered)
		return 1
	}

	login, err := issues.Login(ctx)
	if err != nil {
		return fail(err)
	}
	may, err := issues.CanWrite(ctx, item.Repo)
	if err != nil {
		return fail(err)
	}
	if !may {
		return fail(fmt.Errorf("the login %s has no write access to %s; a ready mark needs it, nothing was written", login, item.Repo))
	}
	shown, err := issues.Show(ctx, item)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "%s (%s)\nTitle: %s\n\n%s\n\n", item, shown.State, visible(shown.Title), visible(shown.Body))
	fmt.Fprintf(stdout, "Accept label: %q (%s). Login: %s.\n", labels.Accept, source, login)
	if shown.State != "open" {
		fmt.Fprintln(stdout, "Note: the issue is not open, so it is not accepted now.")
	}
	for _, l := range shown.SkipLabels(labels) {
		fmt.Fprintf(stdout, "Note: the skip label %q keeps it from being accepted.\n", l)
	}
	printBeforeMark(stdout, item.Repo, shown)
	if !*yes {
		fmt.Fprint(stdout, "Mark this title and text as ready for an agent? [y/N] ")
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fail(err)
		}
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing was written.")
			return 1
		}
	}
	done, err := issues.SetReady(ctx, item, shown, labels.Accepts(), login, time.Now())
	if err != nil {
		return fail(err)
	}
	if done.Comment != "" {
		fmt.Fprintf(stdout, "The marker comment was %s.\n", done.Comment)
	}
	if done.Label {
		fmt.Fprintf(stdout, "Added the label %q.\n", labels.Accept)
	}
	if done == (github.Marked{}) {
		fmt.Fprintln(stdout, "The mark and the label were there already; nothing was changed.")
	}
	fmt.Fprintf(stdout, "%s is marked as ready.\n", item)
	return 0
}

// printBeforeMark says what a person should know of the text before they mark
// it: what it lacks, and the workflow files the mark releases.
func printBeforeMark(stdout io.Writer, repo string, shown github.Shown) {
	printMissing(stdout, github.MissingParts(shown.Body))
	printUncovered(stdout, github.UncoveredTests(shown.Body))
	printWorkflows(stdout, dispatcher.ReleasedWorkflows(repo, shown.Touches()))
}

// printMissing warns of the parts the text of an issue lacks. An issue for a
// report or a plan needs none of them, and the command does not know the
// routes, so it says what such a session will miss and not that it is wrong.
func printMissing(stdout io.Writer, missing []string) {
	if len(missing) == 0 {
		return
	}
	_, _ = fmt.Fprintln(stdout, "A session that delivers code will miss:")
	for _, m := range missing {
		_, _ = fmt.Fprintf(stdout, "  %s\n", m)
	}
}

// printUncovered hints at the paths of the Tests: line that Touches: does not
// cover. The paths are text of the issue, so they are made safe to print.
func printUncovered(stdout io.Writer, uncovered []string) {
	if len(uncovered) == 0 {
		return
	}
	fmt.Fprintln(stdout, "`Touches:` does not cover these paths of the `Tests:` line:")
	for _, p := range uncovered {
		fmt.Fprintf(stdout, "  %s\n", visible(p))
	}
}

// printWorkflows names the workflow files the mark releases. The paths are text
// of the issue, so they are made safe to print.
func printWorkflows(stdout io.Writer, released []string) {
	if len(released) == 0 {
		return
	}
	fmt.Fprintln(stdout, "The mark releases these workflow files: partition merges a change of them without a person, after the review and the checks. They run with the secrets of the repository.")
	for _, p := range released {
		if strings.HasSuffix(p, "/") {
			p += " (every file in it)"
		}
		fmt.Fprintf(stdout, "  %s\n", visible(p))
	}
}

// labelsOf returns the labels of the repository and where they come from: the
// store with PARTITION_DATABASE_URL, else the flag. A label that is given wins.
func labelsOf(label, repo string) (config.Labels, string, error) {
	labels, source, ended := config.DefaultLabels(), "from --label", false
	if os.Getenv(envDatabaseURL) == "" {
		if label == "" {
			return config.Labels{}, "", fmt.Errorf("%s is not set: name the accept label of %s with --label", envDatabaseURL, repo)
		}
	} else {
		file, err := storedFile()
		if err != nil {
			return config.Labels{}, "", err
		}
		if _, ok := file.Name(repo); !ok && label == "" {
			return config.Labels{}, "", fmt.Errorf("repository %s is not in the store; add it with partition settings repo add, or name the label with --label", repo)
		}
		labels, source, ended = file.Labels(repo), "from the store", file.OldLabelsEnded(repo)
	}
	if label != "" {
		labels, source = labels.WithAccept(label, ended), "from --label"
	}
	return labels, source, nil
}

// storedFile is a configuration that holds only what the store does.
func storedFile() (*config.File, error) {
	var file *config.File
	var out bytes.Buffer
	code := withStore(&out, func(ctx context.Context, s *store.Store) error {
		settings, err := s.Settings(ctx)
		if err != nil {
			return err
		}
		stored, err := dispatcher.DecodeRepositories(settings)
		if err != nil {
			return err
		}
		file, err = new(config.File).WithStored(stored)
		return err
	})
	if code != 0 {
		return nil, errors.New(strings.TrimPrefix(strings.TrimSpace(out.String()), "partition: "))
	}
	return file, nil
}

// personToken is GH_TOKEN, else the login of gh. No error repeats it.
func personToken(ctx context.Context) (string, error) {
	if token := strings.TrimSpace(os.Getenv("GH_TOKEN")); token != "" {
		return token, nil
	}
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com").Output()
	token := strings.TrimSpace(string(out))
	if err != nil || token == "" {
		return "", errors.New("no login: set GH_TOKEN or run gh auth login")
	}
	return token, nil
}

// personIssues returns the issues, read and written with the token of a person.
func personIssues(token string) (*github.Issues, error) {
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return nil, err
	}
	return github.NewIssues(github.NewRequirements(client)), nil
}

// writingLogin returns the login of the person of the client, and an error when
// it has no write access to the repository.
func writingLogin(ctx context.Context, client *github.Client, repo string) (string, error) {
	issues := github.NewIssues(github.NewRequirements(client))
	login, err := issues.Login(ctx)
	if err != nil {
		return "", err
	}
	may, err := issues.CanWrite(ctx, repo)
	if err != nil {
		return "", err
	}
	if !may {
		return "", fmt.Errorf("the login %s has no write access to %s; nothing was written", login, repo)
	}
	return login, nil
}

// visible makes the text of an issue safe to print and hides nothing of it:
// control characters and invisible format characters, such as those that turn
// the direction of the text, are written as \u{...}.
func visible(text string) string {
	var out strings.Builder
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			out.WriteRune(r)
		} else {
			fmt.Fprintf(&out, `\u{%04X}`, r)
		}
	}
	return out.String()
}
