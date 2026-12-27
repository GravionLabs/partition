package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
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

const (
	settingsRepoUsage   = "partition settings repo (add|set|on|off|remove) <owner/repo> [keys] --by <user>, or show [<owner/repo>]"
	settingsLabelsUsage = "partition settings labels [--accept <label>] [--skip <a,b>] [--inherit <accept-label|skip-labels>] [--by <user>], one label at a time"
)

// labelList splits a list of a flag; empty is an empty list, not the default.
func labelList(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, ",") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var everyForm = regexp.MustCompile(`^([1-9][0-9]{0,3})([dw])$`)

// parseEvery reads the number of a rhythm with its unit.
func parseEvery(value string) (days, weeks int, err error) {
	m := everyForm.FindStringSubmatch(value)
	if m == nil {
		return 0, 0, fmt.Errorf("%q is not a number of days or weeks, such as 1d or 2w, or 0", value)
	}
	n, err := strconv.Atoi(m[1])
	if m[2] == "d" {
		return n, 0, err
	}
	return 0, n, err
}

// userFlags defines the keys of the users of a repository and returns what
// sets the given ones.
func userFlags(flags *flag.FlagSet) func(given map[string]bool, r *config.Repo) {
	user := flags.String("user", "", "the user of the repository")
	itemUser := flags.String("item-user", "", "whom an item belongs to: releaser (default), who released its issue, or repository, --user")
	return func(given map[string]bool, r *config.Repo) {
		if given["user"] {
			r.User = *user
		}
		if given["item-user"] {
			r.ItemUser = *itemUser
		}
	}
}

// inheritedKeys reads --inherit: the keys that take the value of the instance
// or the default again, none of which may be given besides.
func inheritedKeys(value string, given map[string]bool) ([]string, bool) {
	if !given["inherit"] {
		return []string{}, true
	}
	keys := labelList(value)
	for _, key := range keys {
		if !slices.Contains([]string{"accept-label", "skip-labels", "plan-label", "refine-label", "refine-limit", "refine-at", "review-proposals-limit", "open-items-limit"}, key) || given[key] {
			return nil, false
		}
	}
	return keys, true
}

// repoCommand runs partition settings repo.
func repoCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+settingsRepoUsage)
		return 2
	}
	if len(args) == 0 || !slices.Contains([]string{"add", "set", "on", "off", "remove", "show"}, args[0]) {
		return usageError()
	}
	verb := args[0]
	flags := flag.NewFlagSet("settings repo "+verb, flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required)")
	base := flags.String("base", "", "the branch the work is meant for")
	userKeys := userFlags(flags)
	accept := flags.String("accept-label", "", "the accept label")
	skip := flags.String("skip-labels", "", "the skip labels, separated by commas; empty for none")
	closeIssues := flags.Bool("close-issues", false, "close the issue after a merge")
	deleteBranches := flags.Bool("delete-branches", true, "delete the branch of a merged pull request of an item")
	flaky := flags.Bool("flaky-issues", false, "create an issue for a flaky check")
	redBase := flags.Bool("red-base-issues", false, "look into a base that turns red")
	redRepairs := flags.Bool("red-base-repairs", false, "release the repair of a red base without a person")
	dependencies := flags.Bool("dependency-issues", false, "write issues for red dependency updates and open dependency alerts")
	scanningOn := flags.Bool("code-scanning-issues", false, "write an issue for code scanning alerts that stayed open; false removes the section; needs --config to switch on")
	scanningSeverity := flags.String("code-scanning-severity", "", "the lowest severity that counts: low, medium, high (default) or critical")
	scanningDays := flags.Int("code-scanning-days", 0, "how many days an alert stays open before it counts, 1 to 365, default 7")
	scanningLabel := flags.String("code-scanning-label", "", "the label of the issue, default security")
	secretsOn := flags.Bool("secret-scanning-alerts", false, "notify new secret scanning alerts and count the open ones; needs --config to switch on")
	configPath := flags.String("config", "", "partition.yaml with the github section, to check the permission of --code-scanning-issues and --secret-scanning-alerts")
	proposals := flags.Bool("proposals", false, "write proposals as issues")
	breakdownIssues := flags.Bool("breakdown-issues", false, "write the issues of a done breakdown as proposed sub-issues")
	patterns := flags.Bool("observe-patterns", false, "a pattern of disturbances starts an observation and leads to one proposal")
	reviewLimit := flags.Int("review-proposals-limit", 0, "the most open proposals of project reviews, 1 to 50")
	openLimit := flags.Int("open-items-limit", 0, "how many items may be in work before no new one is started, 0 to 100; 0 starts none")
	refineProposals := flags.Bool("refine-proposals", false, "proposals of project reviews get the refine label and pbi")
	plan := flags.Bool("plan-issues", false, "the plan label starts a planning session")
	planLabel := flags.String("plan-label", "", "the plan label")
	refine := flags.Bool("refine-issues", false, "issues with the refine label are refined together in a run")
	refineLabel := flags.String("refine-label", "", "the refine label")
	refineLimit := flags.Int("refine-limit", 0, "the most issues of one refine run, 1 to 50")
	refineAt := flags.String("refine-at", "", `the time of day a refine run starts at, such as "07:00 Europe/Berlin"`)
	refineOnLabel := flags.Bool("refine-on-label", false, "a refine run starts 10 minutes after the last refine label was set")
	refineClears := flags.String("refine-clears", "", "labels a release of a refine run takes off, separated by commas; empty for none")
	oldEnded := flags.Bool("old-labels-ended", false, "the old label names agent:<action> no longer count")
	release := flags.Bool("release", false, "make releases; false removes the release section")
	candidate := flags.String("candidate-workflow", "", "the workflow that builds a candidate")
	releaseWorkflow := flags.String("release-workflow", "", "the workflow followed after the merge of a release")
	releaseStart := flags.String("release-start", "", "who starts a release: person, or milestone for a done milestone too, which is closed once released")
	releaseCheck := flags.String("release-check", "", "the file with the instructions of the check after a release; empty for none")
	test := flags.Bool("test", true, "a session tries the candidate")
	testNeeds := flags.String("test-needs", "", "the tags of a worker that tries a candidate, separated by commas")
	reviewEvery := flags.Int("review-every", 0, "review the project every so many weeks, 1 to 26; 0 ends the rhythm")
	reviewAt := flags.String("review-at", "", "the time of day of a review by rhythm, HH:MM")
	reviewZone := flags.String("review-time-zone", "", "the time zone of --review-at, such as Europe/Berlin")
	type logFlags struct {
		kind, name      string
		every, at, zone *string
	}
	var logRhythms []logFlags
	for _, k := range []struct{ kind, name string }{{flow.KindObserve, "observe"}, {flow.KindLearn, "learn"}} {
		logRhythms = append(logRhythms, logFlags{kind: k.kind, name: k.name,
			every: flags.String(k.name+"-every", "", k.name+" every so many days or weeks, such as 1d or 2w; 0 ends the rhythm"),
			at:    flags.String(k.name+"-at", "", "the time of day of "+k.name+" by rhythm, HH:MM"),
			zone:  flags.String(k.name+"-time-zone", "", "the time zone of --"+k.name+"-at, such as Europe/Berlin")})
	}
	var sandbox onOff
	flags.Var(&sandbox, "sandbox", "on marks the repository as a sandbox of replays, off ends it")
	inherit := flags.String("inherit", "", "keys to take from the instance or the default again: accept-label, skip-labels, plan-label, refine-label, refine-limit, refine-at, review-proposals-limit, open-items-limit")
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	keys := len(given)
	if given["by"] {
		keys--
	}
	// Elsewhere --config is a key too many, and is refused as one.
	if given["config"] && (given["code-scanning-issues"] || given["secret-scanning-alerts"]) {
		keys--
	}

	if verb == "show" {
		if len(words) > 1 || len(given) != 0 {
			return usageError()
		}
		return withStore(stderr, func(ctx context.Context, s *store.Store) error { return showRepositories(ctx, s, words, stdout) })
	}
	if len(words) != 1 || *by == "" || ((verb == "on" || verb == "off" || verb == "remove") && keys != 0) || (verb == "set" && keys == 0) {
		return usageError()
	}
	if verb == "remove" {
		return withStore(stderr, func(ctx context.Context, s *store.Store) error {
			err := dispatcher.RemoveRepository(ctx, s, words[0], *by)
			// An unknown user is ErrNotFound too.
			if errors.Is(err, store.ErrNotFound) {
				if known, knownErr := s.UserExists(ctx, *by); knownErr == nil && known {
					return fmt.Errorf("the store does not hold %s", words[0])
				}
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Removed %s. Its history stays. A running dispatcher goes by it at once.\n", words[0])
			return nil
		})
	}
	inherited, ok := inheritedKeys(*inherit, given)
	if !ok {
		return usageError()
	}

	edit := func(r *config.Repo, exists bool) error {
		switch {
		case verb == "add" && exists:
			return fmt.Errorf("the store holds %s already; change it with partition settings repo set", r.Repo)
		case verb != "add" && !exists:
			return fmt.Errorf("the store does not hold %s; add it with partition settings repo add", r.Repo)
		case verb == "on":
			r.Off = false
			return nil
		case verb == "off":
			r.Off = true
			return nil
		}
		text := func(name string, to *string, value string) {
			if given[name] {
				*to = value
			}
		}
		boolean := func(name string, to *bool, value bool) {
			if given[name] {
				*to = value
			}
		}
		text("base", &r.Base, *base)
		userKeys(given, r)
		if given["accept-label"] {
			r.AcceptLabel = accept
		}
		if given["skip-labels"] {
			r.SkipLabels = labelList(*skip)
		}
		boolean("close-issues", &r.CloseIssues, *closeIssues)
		if given["delete-branches"] {
			r.DeleteBranches = deleteBranches
		}
		boolean("flaky-issues", &r.FlakyIssues, *flaky)
		boolean("red-base-issues", &r.RedBaseIssues, *redBase)
		boolean("red-base-repairs", &r.RedBaseRepairs, *redRepairs)
		boolean("dependency-issues", &r.DependencyIssues, *dependencies)
		boolean("proposals", &r.Proposals, *proposals)
		boolean("breakdown-issues", &r.BreakdownIssues, *breakdownIssues)
		boolean("sandbox", &r.Sandbox, sandbox.on)
		boolean("observe-patterns", &r.ObservePatterns, *patterns)
		boolean("secret-scanning-alerts", &r.SecretScanning, *secretsOn)
		scanningKeys := given["code-scanning-severity"] || given["code-scanning-days"] || given["code-scanning-label"]
		switch {
		case given["code-scanning-issues"] && !*scanningOn:
			if scanningKeys {
				return errors.New("--code-scanning-issues=false removes the section; it takes no key of it")
			}
			r.CodeScanning = nil
		case given["code-scanning-issues"] || scanningKeys:
			if r.CodeScanning == nil {
				if !given["code-scanning-issues"] {
					return errors.New("set --code-scanning-issues to switch code scanning issues on")
				}
				r.CodeScanning = &config.CodeScanning{}
			}
			text("code-scanning-severity", &r.CodeScanning.Severity, *scanningSeverity)
			if given["code-scanning-days"] {
				r.CodeScanning.Days = scanningDays
			}
			if given["code-scanning-label"] {
				r.CodeScanning.Label = scanningLabel
			}
		}
		if given["review-proposals-limit"] {
			r.ReviewProposalsLimit = reviewLimit
		}
		if given["open-items-limit"] {
			r.OpenItemsLimit = openLimit
		}
		boolean("refine-proposals", &r.RefineProposals, *refineProposals)
		boolean("plan-issues", &r.PlanIssues, *plan)
		boolean("old-labels-ended", &r.OldLabelsEnded, *oldEnded)
		if given["plan-label"] {
			r.PlanLabel = planLabel
		}
		boolean("refine-issues", &r.RefineIssues, *refine)
		if given["refine-label"] {
			r.RefineLabel = refineLabel
		}
		if given["refine-limit"] {
			r.RefineLimit = refineLimit
		}
		if given["refine-at"] {
			r.RefineAt = refineAt
		}
		boolean("refine-on-label", &r.RefineOnLabel, *refineOnLabel)
		if given["refine-clears"] {
			r.RefineClears = labelList(*refineClears)
		}
		inheritKeys(r, inherited)
		// rhythm sets the rhythm of one kind: every takes the flag of its number
		// into the rhythm, and ends says that it is 0.
		rhythm := func(kind, name, what string, ends bool, at, zone string, every func(*config.Rhythm) error) error {
			if !given[name+"-every"] && !given[name+"-at"] && !given[name+"-time-zone"] {
				return nil
			}
			value, held := r.Rhythms[kind]
			if given[name+"-every"] && ends {
				if given[name+"-at"] || given[name+"-time-zone"] {
					return fmt.Errorf("--%s-every 0 ends the rhythm; it takes no other key of it", name)
				}
				delete(r.Rhythms, kind)
				return nil
			}
			if !held && !given[name+"-every"] {
				return fmt.Errorf("there is no rhythm of %s: name --%s-every", what, name)
			}
			if given[name+"-every"] {
				if err := every(&value); err != nil {
					return err
				}
			}
			text(name+"-at", &value.At, at)
			text(name+"-time-zone", &value.TimeZone, zone)
			if r.Rhythms == nil {
				r.Rhythms = map[string]config.Rhythm{}
			}
			r.Rhythms[kind] = value
			return nil
		}
		if err := rhythm(flow.KindProjectReview, "review", "reviews", *reviewEvery == 0, *reviewAt, *reviewZone,
			func(v *config.Rhythm) error { v.EveryWeeks = *reviewEvery; return nil }); err != nil {
			return err
		}
		for _, f := range logRhythms {
			if err := rhythm(f.kind, f.name, f.name, *f.every == "0", *f.at, *f.zone, func(v *config.Rhythm) error {
				days, weeks, err := parseEvery(*f.every)
				if err != nil {
					return fmt.Errorf("--%s-every: %w", f.name, err)
				}
				v.EveryDays, v.EveryWeeks = days, weeks
				return nil
			}); err != nil {
				return err
			}
		}
		if given["release-start"] && *releaseStart != config.StartPerson && *releaseStart != config.StartMilestone {
			return fmt.Errorf("--release-start is %s or %s", config.StartPerson, config.StartMilestone)
		}
		// person is the default: it alone gives no repository a release section.
		section := given["candidate-workflow"] || given["release-workflow"] || given["release-check"] || given["test"] || given["test-needs"] ||
			given["release-start"] && *releaseStart == config.StartMilestone
		if given["release"] && !*release {
			if section {
				return errors.New("--release=false removes the release section; it takes no key of it")
			}
			r.Release = nil
			return nil
		}
		if (section || given["release"]) && r.Release == nil {
			r.Release = &config.ReleaseSpec{}
		}
		if r.Release == nil {
			return nil
		}
		text("candidate-workflow", &r.Release.CandidateWorkflow, *candidate)
		text("release-workflow", &r.Release.ReleaseWorkflow, *releaseWorkflow)
		text("release-check", &r.Release.Check, *releaseCheck)
		if given["release-start"] {
			r.Release.Start = *releaseStart
		}
		if given["test"] {
			r.Release.Test = test
		}
		if given["test-needs"] {
			r.Release.TestNeeds = labelList(*testNeeds)
		}
		return nil
	}
	var refusal, secretRefusal error
	if given["code-scanning-issues"] && *scanningOn && config.ValidRepository(words[0]) {
		refusal = codeScanningRefusal(context.Background(), *configPath, words[0])
	}
	if given["secret-scanning-alerts"] && *secretsOn && config.ValidRepository(words[0]) {
		secretRefusal = secretScanningRefusal(context.Background(), *configPath, words[0])
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		changed, after, err := dispatcher.ChangeRepository(ctx, s, words[0], *by, func(r *config.Repo, exists bool) error {
			had, hadSecrets := r.CodeScanning != nil, r.SecretScanning
			if err := edit(r, exists); err != nil {
				return err
			}
			if !had && r.CodeScanning != nil {
				return refusal
			}
			if !hadSecrets && r.SecretScanning {
				return secretRefusal
			}
			return nil
		})
		if err != nil {
			return err
		}
		state := "switched on"
		if after.Off {
			state = "switched off"
		}
		if !changed {
			fmt.Fprintf(stdout, "Nothing changed: %s is that already, %s.\n", after.Repo, state)
			return nil
		}
		fmt.Fprintf(stdout, "Changed %s; it is %s. A running dispatcher goes by it at once.\n", after.Repo, state)
		return nil
	})
}

func showRepositories(ctx context.Context, s *store.Store, only []string, stdout io.Writer) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	stored, err := dispatcher.DecodeRepositories(settings)
	if err != nil {
		return err
	}
	shown := false
	for _, r := range stored.Repos {
		if len(only) == 1 && !strings.EqualFold(only[0], r.Repo) {
			continue
		}
		shown = true
		state := "on"
		if r.Off {
			state = "off"
		}
		value, err := json.Marshal(r)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s: %s %s\n", clean(r.Repo), state, clean(string(value)))
		if err := showRhythms(ctx, s, r, stdout); err != nil {
			return err
		}
	}
	switch {
	case shown:
	case len(only) == 1:
		return fmt.Errorf("the store does not hold %s", only[0])
	default:
		fmt.Fprintln(stdout, "The store holds no repository.")
	}
	return nil
}

// showRhythms says of each rhythm of r when it is due and why none starts.
func showRhythms(ctx context.Context, s *store.Store, r config.Repo, stdout io.Writer) error {
	file := &config.File{Repos: []config.Repo{r}}
	statuses, err := dispatcher.RhythmStatuses(ctx, s, file.Rhythms, time.Now())
	if err != nil {
		return err
	}
	for _, st := range statuses {
		location, err := time.LoadLocation(st.TimeZone)
		if err != nil {
			return err
		}
		number, unit := st.EveryWeeks, "week"
		if st.EveryDays > 0 {
			number, unit = st.EveryDays, "day"
		}
		every := fmt.Sprintf("%d %s", number, unit)
		if number != 1 {
			every += "s"
		}
		fmt.Fprintf(stdout, "  %s every %s: next due %s", st.Kind, every, st.NextDue.In(location).Format("2006-01-02 15:04 MST"))
		if st.Reason != "" {
			fmt.Fprintf(stdout, "; none starts: %s", clean(st.Reason))
		}
		if st.Skipped != "" {
			fmt.Fprintf(stdout, "; the last one was skipped: %s", clean(st.Skipped))
		}
		fmt.Fprintln(stdout)
	}
	return nil
}

// labelsCommand runs partition settings labels, the labels of the instance.
func labelsCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+settingsLabelsUsage)
		return 2
	}
	flags := flag.NewFlagSet("settings labels", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change")
	accept := flags.String("accept", "", "the accept label")
	skip := flags.String("skip", "", "the skip labels, separated by commas; empty for none")
	inherit := flags.String("inherit", "", "labels to take from the default again: accept-label, skip-labels")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	changes := map[string]any{}
	if given["accept"] {
		changes[dispatcher.SettingAcceptLabel] = *accept
	}
	if given["skip"] {
		changes[dispatcher.SettingSkipLabels] = labelList(*skip)
	}
	if given["inherit"] {
		for _, key := range labelList(*inherit) {
			name := strings.ReplaceAll(key, "-", "_")
			if _, twice := changes[name]; twice || (name != dispatcher.SettingAcceptLabel && name != dispatcher.SettingSkipLabels) {
				return usageError()
			}
			changes[name] = nil
		}
	}
	// One label at a time: a command that is refused writes nothing.
	if len(words) != 0 || len(changes) > 1 || (len(changes) == 0) != (*by == "") {
		return usageError()
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if len(changes) == 0 {
			file, err := storedFile()
			if err != nil {
				return err
			}
			l := file.Labels("")
			fmt.Fprintf(stdout, "accept label: %s\nskip labels: %s\n", clean(l.Accept), clean(strings.Join(l.Skip, ", ")))
			return nil
		}
		for name, v := range changes {
			value, err := json.Marshal(v)
			if err != nil {
				return err
			}
			changed, err := dispatcher.ChangeLabel(ctx, s, name, value, *by)
			if err != nil {
				return err
			}
			if !changed {
				fmt.Fprintln(stdout, "Nothing changed: the label is that already.")
				continue
			}
			fmt.Fprintf(stdout, "Set %s. A running dispatcher goes by it at once.\n", name)
		}
		return nil
	})
}

// permissionCheck is CodeScanningRefusal or SecretScanningRefusal.
type permissionCheck func(context.Context, string, func(context.Context, string) (github.Installation, error)) error

// codeScanningRefusal asks GitHub with the app of the partition.yaml at path
// whether code scanning issues can be switched on for repo.
func codeScanningRefusal(ctx context.Context, path, repo string) error {
	if path == "" {
		return errors.New("switching code scanning issues on needs --config <partition.yaml>, to check the permission Code scanning alerts: read of the GitHub App")
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		return err
	}
	return scanningRefusalOf(ctx, file, repo, dispatcher.CodeScanningRefusal)
}

// secretScanningRefusal is codeScanningRefusal for secret scanning alerts.
func secretScanningRefusal(ctx context.Context, path, repo string) error {
	if path == "" {
		return errors.New("switching secret scanning alerts on needs --config <partition.yaml>, to check the permission Secret scanning alerts: read of the GitHub App")
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		return err
	}
	return scanningRefusalOf(ctx, file, repo, dispatcher.SecretScanningRefusal)
}

// scanningRefusalOf asks check with the app of a file that is read.
func scanningRefusalOf(ctx context.Context, file *config.File, repo string, check permissionCheck) error {
	if file.GitHub == nil {
		return check(ctx, repo, nil)
	}
	gh, err := loadGitHub(*file.GitHub, slog.New(slog.DiscardHandler))
	if err != nil {
		// The error can name the path of the key file, which is not printed.
		return errors.New("the GitHub App cannot be loaded; partition config check says why")
	}
	return check(ctx, repo, installations(gh))
}
