package main

import (
	"bufio"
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
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const issueUsage = "partition issue ready [--check | --yes] [--config <file>] <owner/repo#n>"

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
	configFile := flags.String("config", "", "the partition.yaml that names the labels of the repository (default: the default labels)")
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
	labels, source, err := labelsOf(*configFile, item.Repo)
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

	if *check {
		reasons, err := client.Readiness(ctx, item, labels)
		if err != nil {
			return fail(err)
		}
		if len(reasons) == 0 {
			fmt.Fprintf(stdout, "%s would be accepted (accept label %q, %s).\n", item, labels.Accept, source)
			return 0
		}
		fmt.Fprintf(stdout, "%s would not be accepted (accept label %q, %s):\n", item, labels.Accept, source)
		for _, r := range reasons {
			fmt.Fprintf(stdout, "  %s\n", r)
		}
		return 1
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
		return fail(fmt.Errorf("the login %s has no write access to %s; a ready mark needs it, nothing was written", login, item.Repo))
	}
	shown, err := client.Show(ctx, item)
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
	done, err := client.SetReady(ctx, item, shown, labels.Accept, login, time.Now())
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

// labelsOf returns the labels of the repository and where they come from.
func labelsOf(path, repo string) (config.Labels, string, error) {
	if path == "" {
		return config.DefaultLabels(), "the default", nil
	}
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		return config.Labels{}, "", err
	}
	if settings.Base(repo) == "" {
		return config.Labels{}, "", fmt.Errorf("config %s: repository %s is not listed in repos", path, repo)
	}
	return settings.Labels(repo), "from " + path, nil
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
