package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const taskUsage = "partition task triage <user> <owner/repo#n>; partition task start <kind> <owner/repo> (project-review: <owner/repo>...) [--cause <text>] [--needs <tag>] [--issue <n>] [--since <commit or time>] [--allow-cost] (breakdown: --issue <n> of a Feature); partition task start onboard <owner/repo> [--allow-cost]; partition task show <owner/repo#task-n>; partition task dismiss <owner/repo#task-n> --by <user>"

// commitForm is what --since takes for a commit; no time has this form.
var commitForm = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)

// taskCommand runs partition task start: it writes the task to the database,
// and the running dispatcher goes on with it.
func taskCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+taskUsage)
		return 2
	}
	if len(args) > 0 && args[0] == "show" {
		return taskShowCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "triage" {
		return taskTriageCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "dismiss" {
		return taskDismissCommand(args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "start" {
		return usageError()
	}
	flags := flag.NewFlagSet("task start", flag.ContinueOnError)
	flags.SetOutput(stderr)
	cause := flags.String("cause", "", "what the task is for; the same cause starts one task")
	var needs []string
	flags.Func("needs", "a tag the worker must have; may be given more than once", func(tag string) error {
		if tag = strings.TrimSpace(tag); tag == "" {
			return errors.New("a tag is not empty")
		}
		if !slices.Contains(needs, tag) {
			needs = append(needs, tag)
		}
		return nil
	})
	sinceText := flags.String("since", "", "acceptance: try the items merged since this commit or time; observe, learn: the start of the period")
	issue := flags.Int("issue", 0, "refine and breakdown: the number of the issue")
	allowCost := flags.Bool("allow-cost", false, "observe, learn, project-review, breakdown and onboard: start although a cost limit was passed")
	// Flags may stand before and after the arguments.
	var names []string
	for rest := args[1:]; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		names = append(names, flags.Arg(0))
	}
	// Only a project review takes several repositories, one task for each.
	if len(names) < 2 || len(names) > 2 && names[0] != flow.KindProjectReview ||
		slices.ContainsFunc(names[1:], func(n string) bool { return !repoForm.MatchString(n) }) {
		return usageError()
	}
	kind, repos := names[0], names[1:]
	// repo is the one repository of every other kind.
	repo := repos[0]
	observe, learn := kind == flow.KindObserve, kind == flow.KindLearn
	if kind == flow.KindCandidate {
		fmt.Fprintln(stderr, "partition: a task of kind "+flow.KindCandidate+" is started by a release: partition release start")
		return 2
	}
	if kind == flow.KindReleaseCheck {
		fmt.Fprintln(stderr, "partition: a task of kind "+flow.KindReleaseCheck+" is started by a release that ends")
		return 2
	}
	if by := startedBy(kind); by != "" {
		fmt.Fprintln(stderr, "partition: a task of kind "+kind+" is started "+by)
		return 2
	}
	if *sinceText != "" && kind != flow.KindAcceptance && !observe && !learn {
		fmt.Fprintln(stderr, "partition: only a task of kind "+flow.KindAcceptance+", "+flow.KindObserve+" or "+flow.KindLearn+" takes --since")
		return 2
	}
	if *allowCost && !observe && !learn && kind != flow.KindProjectReview && kind != flow.KindBreakdown && kind != flow.KindOnboard {
		fmt.Fprintln(stderr, "partition: only a task of kind "+flow.KindObserve+", "+flow.KindLearn+", "+flow.KindProjectReview+", "+flow.KindBreakdown+" or "+flow.KindOnboard+" takes --allow-cost")
		return 2
	}
	if err := checkIssueFlag(kind, *issue); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	var since time.Time
	sinceCommit := !observe && !learn && commitForm.MatchString(*sinceText)
	if *sinceText != "" && !sinceCommit {
		var err error
		if since, err = parseTime(*sinceText); err != nil {
			if observe || learn {
				fmt.Fprintf(stderr, "partition: --since: %v\n", err)
			} else {
				fmt.Fprintf(stderr, "partition: --since: %v, or a commit of at least 7 characters\n", err)
			}
			return 2
		}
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
	request := dispatcher.TaskRequest{Kind: kind, Repo: repo, Cause: *cause, Needs: needs, AllowCost: *allowCost}
	if *issue != 0 {
		if request.Input, err = issueInput(ctx, kind, repo, *issue); err != nil {
			return fail(err)
		}
	}
	if kind == flow.KindAcceptance {
		var commit string
		switch {
		case sinceCommit:
			if commit, since, err = commitTime(ctx, repo, *sinceText); err != nil {
				return fail(fmt.Errorf("--since %s: %w", *sinceText, err))
			}
		case *sinceText == "":
			if since, err = dispatcher.AcceptanceSince(ctx, s, repo, time.Now()); err != nil {
				return fail(err)
			}
		}
		merged, err := dispatcher.MergedItems(ctx, s, repo, since, commit)
		if err != nil {
			return fail(err)
		}
		request.Input = dispatcher.AcceptanceInput(since, merged)
	}
	if kind == flow.KindOnboard {
		plan, err := onboardPlan(ctx, s, repo)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", repo, err))
		}
		if len(plan.Lines) == 0 {
			fmt.Fprintf(stdout, "%s has AGENTS.md with a gate; no task was started.\n", clean(repo))
			for _, l := range plan.Labels {
				fmt.Fprintf(stdout, "A person has to see to the labels: %s; %s.\n", clean(l.Reason), clean(l.Do))
			}
			return 0
		}
		request.Lines, request.Input = plan.Lines, plan.Input
	}
	if kind == flow.KindProjectReview {
		// A repository that is refused does not stop the others.
		code := 0
		for _, repo := range repos {
			request.Repo = repo
			if request.Input, err = knownIssues(ctx, repo); err != nil {
				code = fail(fmt.Errorf("reading the issues of %s: %w", repo, err))
			} else if err = startTask(ctx, s, request, stdout); err != nil {
				code = fail(fmt.Errorf("%s: %w", repo, err))
			}
		}
		return code
	}
	if observe {
		now := time.Now()
		if *sinceText == "" {
			rhythm, err := rhythmOf(ctx, s, repo, flow.KindObserve)
			if err != nil {
				return fail(err)
			}
			if since, err = dispatcher.ObserveSince(ctx, s, repo, rhythm, now); err != nil {
				return fail(err)
			}
		}
		if request.Input, err = dispatcher.ObserveInput(ctx, s, repo, since, now); err != nil {
			return fail(err)
		}
	}
	if learn {
		now := time.Now()
		if *sinceText == "" {
			if since, err = dispatcher.LearnSince(ctx, s, repo, now); err != nil {
				return fail(err)
			}
		}
		if request.Input, err = dispatcher.LearnInput(ctx, s, repo, since, now); err != nil {
			return fail(err)
		}
	}
	if err := startTask(ctx, s, request, stdout); err != nil {
		return fail(err)
	}
	return 0
}

// startedBy says what starts a kind of task that partition task start does not,
// empty for a kind it does.
func startedBy(kind string) string {
	switch kind {
	case flow.KindCandidate:
		return "by a release: partition release start"
	case flow.KindReleaseCheck:
		return "by a release that ends"
	case flow.KindTriage:
		return "by partition task triage <user> <owner/repo#n>"
	case flow.KindSync:
		return "by a conflict of a release pull request"
	case flow.KindRefineAnswers:
		return "by an answer in a collecting issue"
	}
	return ""
}

// rhythmOf is the rhythm of a kind in a repository of the store, zero without
// one.
func rhythmOf(ctx context.Context, s *store.Store, repo, kind string) (config.Rhythm, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return config.Rhythm{}, err
	}
	stored, err := dispatcher.DecodeRepositories(settings)
	if err != nil {
		return config.Rhythm{}, err
	}
	for _, r := range stored.Repos {
		if strings.EqualFold(r.Repo, repo) {
			return r.Rhythms[kind], nil
		}
	}
	return config.Rhythm{}, nil
}

// startTask starts one task and says which it is.
func startTask(ctx context.Context, s *store.Store, request dispatcher.TaskRequest, stdout io.Writer) error {
	ref, started, err := dispatcher.StartTask(ctx, s, flow.Builtin(), request)
	if err != nil {
		return err
	}
	if !started {
		fmt.Fprintf(stdout, "%s is that task already; nothing was started.\n", ref)
		return nil
	}
	fmt.Fprintf(stdout, "Started %s of kind %s. The running dispatcher goes on with it.\n", ref, request.Kind)
	if needs := request.Needs; len(needs) > 0 {
		found, err := s.HasWorkerWithTags(ctx, ref.Repo, needs)
		if err != nil {
			return err
		}
		if !found {
			fmt.Fprintf(stdout, "No worker for %s has the tags %s: the task waits until one does.\n", ref.Repo, strings.Join(needs, ", "))
		}
	}
	return nil
}

// taskShowCommand runs partition task show: it prints what an ended task
// reports.
func taskShowCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "partition: usage: "+taskUsage)
		return 2
	}
	ref, err := store.ParseItemRef(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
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
	if err := dispatcher.ShowTask(ctx, s, ref, stdout); err != nil {
		return fail(err)
	}
	return 0
}

// taskDismissCommand runs partition task dismiss: a failed task leaves what
// waits for a person.
func taskDismissCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+taskUsage)
		return 2
	}
	flags := flag.NewFlagSet("task dismiss", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who dismisses it (required)")
	// Flags may stand before and after the argument.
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
	if len(names) != 1 || *by == "" {
		return usageError()
	}
	ref, err := store.ParseItemRef(names[0])
	if err != nil || ref.Kind != store.KindTask {
		return usageError()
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
	changed, err := dispatcher.DismissTask(ctx, s, ref, *by)
	if err != nil {
		return fail(err)
	}
	if !changed {
		fmt.Fprintf(stdout, "Nothing changed: %s was dismissed already.\n", clean(ref.String()))
		return 0
	}
	fmt.Fprintf(stdout, "%s is dismissed.\n", clean(ref.String()))
	return 0
}

// knownIssues reads what is known of a repository with the login of the person,
// as issue ready does, and returns the input of a project review.
func knownIssues(ctx context.Context, repo string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return "", err
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return "", err
	}
	open, declined, err := client.KnownIssues(ctx, repo)
	if err != nil {
		return "", err
	}
	return dispatcher.ProjectReviewInput(open, declined), nil
}

// checkIssueFlag says why --issue does not go with a kind: refine and
// breakdown need it, no other kind takes it.
func checkIssueFlag(kind string, issue int) error {
	takes := kind == flow.KindRefine || kind == flow.KindBreakdown
	switch {
	case takes && issue <= 0:
		return errors.New("a task of kind " + kind + " needs --issue <n>, the number of an issue")
	case !takes && issue != 0:
		return errors.New("only a task of kind " + flow.KindRefine + " or " + flow.KindBreakdown + " takes --issue")
	}
	return nil
}

// issueInput is the input of a task of a kind that takes --issue.
func issueInput(ctx context.Context, kind, repo string, number int) (string, error) {
	if kind != flow.KindBreakdown {
		return "#" + strconv.Itoa(number), nil
	}
	input, err := featureInput(ctx, repo, number)
	if err != nil {
		return "", fmt.Errorf("%s#%d: %w", repo, number, err)
	}
	return input, nil
}

// featureInput reads a Feature and its sub-issues with the login of the person,
// as issue ready does, and returns the input of a breakdown.
func featureInput(ctx context.Context, repo string, number int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return "", err
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return "", err
	}
	feature, err := client.Feature(ctx, repo, number)
	if err != nil {
		return "", err
	}
	return dispatcher.BreakdownInput(feature), nil
}

// onboardPlan reads what a repository of the store lacks, with the login of
// the person, as issue ready does.
func onboardPlan(ctx context.Context, s *store.Store, repo string) (dispatcher.OnboardPlan, error) {
	var none dispatcher.OnboardPlan
	held, err := s.Settings(ctx)
	if err != nil {
		return none, err
	}
	stored, err := dispatcher.DecodeRepositories(held)
	if err != nil {
		return none, err
	}
	settings, err := (&config.File{}).WithStored(stored)
	if err != nil {
		return none, err
	}
	i := slices.IndexFunc(settings.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return none, errors.New("the store does not hold it; add it first with partition settings repo add")
	}
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return none, err
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return none, err
	}
	return dispatcher.PlanOnboard(ctx, dispatcher.RepositoryCheck{Settings: settings, Repo: settings.Repos[i], GitHub: client})
}

// commitTime reads a commit with the login of the person, as issue ready does.
func commitTime(ctx context.Context, repo, commit string) (string, time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return "", time.Time{}, err
	}
	return client.Commit(ctx, repo, commit)
}
