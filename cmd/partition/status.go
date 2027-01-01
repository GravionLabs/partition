package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/pinned"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/worker"
)

const statusUsage = "partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...> [--repo <owner/repo>] [--json | --kept]"

const (
	statusTimeout = 20 * time.Second
	maxStateBytes = 64 << 20
)

var (
	fingerprintForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	repoForm        = regexp.MustCompile(`^[^/\s#]+/[^/\s#]+$`)
)

// statusCommand prints the state of the dispatcher, read from the read side.
func statusCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dispatcher := flags.String("dispatcher", "", "the https URL of the dispatcher (required)")
	tokenFile := flags.String("token-file", "", "the file with the read token, mode 0600 (required)")
	fingerprint := flags.String("fingerprint", "", "the pinned certificate, sha256:<64 hex> (required)")
	repo := flags.String("repo", "", "only the items of this owner/repo")
	asJSON := flags.Bool("json", false, "print the state as the read side answers it")
	kept := flags.Bool("kept", false, "print the kept worktrees of the workers and which are safe to remove")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	// No message repeats an argument: a token may have been typed in its place.
	switch {
	case flags.NArg() != 0 || *dispatcher == "" || *tokenFile == "" || *fingerprint == "" || *kept && *asJSON:
		fmt.Fprintln(stderr, "partition: usage: "+statusUsage)
		return 2
	case !fingerprintForm.MatchString(*fingerprint):
		fmt.Fprintln(stderr, "partition: --fingerprint must be sha256: and 64 lowercase hex digits")
		return 2
	case *repo != "" && !repoForm.MatchString(*repo):
		fmt.Fprintln(stderr, "partition: --repo must be <owner>/<repo>")
		return 2
	}
	token, err := worker.ReadToken(*tokenFile)
	if err != nil {
		// The path of a file error is the value of --token-file.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = fmt.Errorf("token file: %s: %w", pathErr.Op, pathErr.Err)
		}
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %s\n", strings.ReplaceAll(err.Error(), token, "[token]"))
		return 1
	}
	body, state, err := readStateOf(context.Background(), *dispatcher, token, *fingerprint)
	if err != nil {
		return fail(err)
	}
	if *repo != "" && !*kept {
		state = onlyRepo(state, *repo)
	}
	switch {
	case *kept:
		err = printKeptWorktrees(stdout, state, *repo)
	case *asJSON && *repo == "":
		_, err = fmt.Fprintf(stdout, "%s\n", bytes.TrimSuffix(body, []byte("\n")))
	case *asJSON:
		err = json.NewEncoder(stdout).Encode(state)
	default:
		err = printStatus(stdout, state)
	}
	if err != nil {
		return fail(err)
	}
	return 0
}

// readStateOf asks the dispatcher for its state and returns it as sent and as
// read. Each error names its cause.
func readStateOf(ctx context.Context, dispatcher, token, fingerprint string) ([]byte, protocol.ReadState, error) {
	var state protocol.ReadState
	base, client, err := pinned.Client(dispatcher, fingerprint, statusTimeout)
	if err != nil {
		return nil, state, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+protocol.PathState, nil)
	if err != nil {
		return nil, state, errors.New("the dispatcher URL is not valid")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	var mismatch *pinned.MismatchError
	switch {
	case errors.As(err, &mismatch):
		return nil, state, fmt.Errorf("wrong fingerprint: the dispatcher has the certificate %s, not the one of --fingerprint", mismatch.Got)
	case err != nil:
		return nil, state, fmt.Errorf("cannot reach the dispatcher: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxStateBytes+1))
	if err != nil {
		return nil, state, fmt.Errorf("the answer of the dispatcher broke off: %w", err)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, state, fmt.Errorf("the dispatcher refused the token (401: %s); it takes a read token, see partition token create-read", clean(string(body)))
	case res.StatusCode != http.StatusOK:
		return nil, state, fmt.Errorf("the dispatcher answered %d: %s", res.StatusCode, clean(string(body)))
	case len(body) > maxStateBytes:
		return nil, state, errors.New("the state of the dispatcher is too large")
	}
	if err := json.Unmarshal(body, &state); err != nil {
		return nil, state, fmt.Errorf("the answer of the dispatcher is no state: %w", err)
	}
	if state.Version != protocol.ReadVersion {
		return nil, state, fmt.Errorf("the dispatcher answers version %d of the read side, this partition reads %d; update it", state.Version, protocol.ReadVersion)
	}
	return body, state, nil
}

// onlyRepo keeps the items, jobs and leases of one repository. Workers belong
// to no repository and stay; of their kept worktrees those of it do.
func onlyRepo(state protocol.ReadState, repo string) protocol.ReadState {
	other := func(name string) bool { return !strings.EqualFold(name, repo) }
	for i := range state.Workers {
		state.Workers[i].Kept = slices.DeleteFunc(state.Workers[i].Kept, func(k protocol.ReadKept) bool { return other(k.Repo) })
	}
	state.Items = slices.DeleteFunc(state.Items, func(i protocol.ReadItem) bool { return other(i.Repo) })
	state.WaitingJobs = slices.DeleteFunc(state.WaitingJobs, func(j protocol.ReadWaitingJob) bool { return other(j.Repo) })
	state.Leases = slices.DeleteFunc(state.Leases, func(l protocol.ReadLease) bool { return other(l.Repo) })
	state.BlockedIssues = slices.DeleteFunc(state.BlockedIssues, func(i protocol.ReadBlockedIssue) bool { return other(i.Repo) })
	state.UnreadRepos = slices.DeleteFunc(state.UnreadRepos, other)
	state.UnreadableRepos = slices.DeleteFunc(state.UnreadableRepos, func(r protocol.ReadUnreadableRepo) bool { return other(r.Repo) })
	state.UntoldReleases = slices.DeleteFunc(state.UntoldReleases, func(r protocol.ReadUntoldRelease) bool { return other(r.Repo) })
	state.Pauses = slices.DeleteFunc(state.Pauses, func(p protocol.ReadPause) bool { return p.Repo != "" && other(p.Repo) })
	state.Tasks = slices.DeleteFunc(state.Tasks, func(t protocol.ReadTask) bool { return other(t.Repo) })
	state.Releases = slices.DeleteFunc(state.Releases, func(r protocol.ReadRelease) bool { return other(r.Repo) })
	state.RefusedBreakdowns = slices.DeleteFunc(state.RefusedBreakdowns, func(b protocol.ReadRefusedBreakdown) bool { return other(b.Repo) })
	state.Trains = slices.DeleteFunc(state.Trains, func(t protocol.ReadTrain) bool { return other(t.Repo) })
	if state.Idle != nil {
		// The idle time is that of the instance.
		idle := *state.Idle
		idle.Holders = slices.DeleteFunc(slices.Clone(idle.Holders), func(h protocol.ReadIdleHolder) bool { return other(h.Repo) })
		state.Idle = &idle
	}
	return state
}

// printKeptWorktrees writes the kept worktrees the workers named, and which
// of them belong to a merged or closed item. With repo, only those of its
// items.
func printKeptWorktrees(w io.Writer, state protocol.ReadState, repo string) error {
	var rows, unnamed []string
	for _, worker := range state.Workers {
		name := clean(worker.User) + "/" + clean(worker.Name)
		for _, k := range worker.Kept {
			if repo != "" && !strings.EqualFold(k.Repo, repo) {
				continue
			}
			item, safe := "item unknown", ""
			if k.Repo != "" {
				prefix := ""
				if k.Kind != "" {
					prefix = k.Kind + "-"
				}
				item = clean(fmt.Sprintf("%s#%s%d", k.Repo, prefix, k.Number))
			}
			switch k.Ended {
			case protocol.EndedMerged:
				safe = "safe to remove: merged"
			case protocol.EndedClosed:
				safe = "safe to remove: issue closed"
			}
			rows = append(rows, fmt.Sprintf("%s\t%s-%s\t%s\t%s\t%s", name, clean(k.Job), clean(k.Lease), item, safe, clean(k.Title)))
		}
		// An older worker names none, and a registration names only so many.
		if n := worker.KeptWorktrees; repo == "" && n != nil && *n > len(worker.Kept) {
			unnamed = append(unnamed, fmt.Sprintf("%s: %d more, not named; partition worker kept list on its machine lists them",
				name, *n-len(worker.Kept)))
		}
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "Kept worktrees (%d)\n", len(rows))
	table := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	for _, row := range rows {
		fmt.Fprintf(table, "  %s\n", row)
	}
	_ = table.Flush() // a buffer takes every write
	for _, line := range unnamed {
		fmt.Fprintf(&out, "%s\n", line)
	}
	_, err := w.Write(out.Bytes())
	return err
}

// clean makes a text of the dispatcher one line without control characters,
// so it cannot steer the terminal.
func clean(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text)
}

// holderText says why an item holds up released issues.
func holderText(reason string) string {
	switch reason {
	case protocol.HolderHandedOver:
		return "handed over"
	case protocol.HolderNotReleased:
		return "not released"
	case protocol.HolderMergedOpen:
		return "merged but still open"
	}
	return reason
}

// versionText names a version for a person.
func versionText(version string) string {
	if version = clean(version); version == "" {
		version = "unknown"
	}
	return "version " + version
}

// printStatus writes the state for a person: the repositories that cannot be
// read, the items handed over, the running
// sessions, the waiting items, the blocked issues and the workers. Ages are those at the time the
// dispatcher read the state, so the clock of this machine does not count.
func printStatus(w io.Writer, state protocol.ReadState) error {
	since := func(t time.Time) string {
		age := max(state.ReadAt.Sub(t), 0).Truncate(time.Second)
		return fmt.Sprintf("%s (%s ago)", t.UTC().Format("2006-01-02 15:04Z"), age)
	}
	item := func(repo string, number int) string { return clean(fmt.Sprintf("%s#%d", repo, number)) }

	var handedOver, running, waiting, workers []string
	merged, inactive, replayed := 0, 0, 0
	// busy are the items that run or are listed as waiting.
	busy := map[string]bool{}
	titles := map[string]string{}
	for _, i := range state.Items {
		titles[item(i.Repo, i.Number)] = clean(i.Title)
	}
	for _, l := range state.Leases {
		busy[item(l.Repo, l.Number)] = true
		name := item(l.Repo, l.Number)
		running = append(running, fmt.Sprintf("%s\t%s\t%s/%s\tsince %s\t%s",
			name, clean(l.Role), clean(l.User), clean(l.Worker), since(l.Since), titles[name]))
	}
	jobs := map[string][]protocol.ReadWaitingJob{}
	for _, j := range state.WaitingJobs {
		name := item(j.Repo, j.Number)
		jobs[name] = append(jobs[name], j)
	}
	queued := func(j protocol.ReadWaitingJob) string {
		text := fmt.Sprintf("%s session waits for a worker since %s", clean(j.Role), since(j.Since))
		if j.Reason != "" {
			text += ": " + waitText(clean(j.Reason), j.OpenItemsBound)
		}
		if j.RepairsRedBase {
			text += ", ahead: it repairs a red base"
		}
		return text
	}
	for _, i := range state.Items {
		name := item(i.Repo, i.Number)
		switch {
		case i.Inactive == protocol.InactiveReplay && !busy[name] && len(jobs[name]) == 0:
			replayed++
		case i.Step == flow.StepClosed || i.Step == flow.StepDone || (i.Inactive != "" && !busy[name] && len(jobs[name]) == 0):
			inactive++
		case len(i.WaitsForBlockers) > 0:
			// Listed with the issues that wait for a blocker, and a session
			// that still runs under Running.
		case i.Step == flow.StepHandover && i.Inactive == "":
			reason := clean(i.HandoverReason)
			if reason == "" {
				reason = "no reason recorded"
			}
			handedOver = append(handedOver, name+"\t"+reason+"\t"+titles[name])
		case i.Step == flow.StepMerged:
			merged++
		case !busy[name]:
			why := waitFor(i.Wait)
			if len(jobs[name]) > 0 {
				why = queued(jobs[name][0])
			}
			waiting = append(waiting, fmt.Sprintf("%s\t%s\t%s\t%s", name, clean(i.Step), why, titles[name]))
		}
		busy[name] = true
	}
	// A job of an item the state does not list waits too.
	for _, j := range state.WaitingJobs {
		if name := item(j.Repo, j.Number); !busy[name] {
			busy[name] = true
			waiting = append(waiting, fmt.Sprintf("%s\t-\t%s", name, queued(j)))
		}
	}
	var blocked, unread []string
	for _, i := range state.BlockedIssues {
		blocked = append(blocked, fmt.Sprintf("%s\twaits for %s\tread %s\t%s",
			item(i.Repo, i.Number), clean(blockerNames(i.Repo, i.Blockers)), since(i.ReadAt), clean(i.Title)))
	}
	for _, repo := range state.UnreadRepos {
		unread = append(unread, clean(repo))
	}
	for _, worker := range state.Workers {
		tags := clean(strings.Join(worker.Tags, ","))
		if tags == "" {
			tags = "-"
		}
		seen, silent := "never seen", true
		if worker.LastSeen != nil {
			seen = "last heartbeat " + since(*worker.LastSeen)
			silent = state.ReadAt.Sub(*worker.LastSeen) > protocol.WorkerSilentAfter
		}
		if silent {
			seen += "  SILENT"
		}
		for _, a := range worker.AccountsAtLimit {
			seen += fmt.Sprintf("  at limit: %s/%s", clean(a.Harness), clean(a.Account))
			if a.ResetsAt != nil {
				seen += " until " + a.ResetsAt.UTC().Format("2006-01-02 15:04Z")
			}
		}
		version := versionText(worker.Version)
		if worker.VersionDiffers {
			version += "  DIFFERS"
		}
		slots := slotsText(worker)
		if n := worker.KeptWorktrees; n != nil && *n > 0 && worker.KeptBytes != nil {
			seen += fmt.Sprintf("  kept worktrees: %d, %s", *n, bytesText(*worker.KeptBytes))
		}
		workers = append(workers, fmt.Sprintf("%s/%s\t%s\ttags %s\t%s\t%s",
			clean(worker.User), clean(worker.Name), version, tags, slots, seen))
	}

	// A task is apart from the items; a done or dropped one is only counted.
	var tasks []string
	done, dropped := 0, 0
	for _, t := range state.Tasks {
		switch t.Step {
		case flow.StepDone:
			done++
			continue
		case flow.StepDropped:
			dropped++
			continue
		}
		what := clean(t.Reason)
		if l := t.Lease; l != nil {
			what = fmt.Sprintf("runs on %s/%s since %s", clean(l.User), clean(l.Worker), since(l.Since))
		} else if t.Waiting != nil {
			what = queued(*t.Waiting)
		}
		tasks = append(tasks, fmt.Sprintf("%s\t%s\t%s\t%s",
			clean(fmt.Sprintf("%s#task-%d", t.Repo, t.Number)), clean(t.Kind), clean(t.Step), what))
	}

	// Only open releases; partition release status shows an ended one.
	var releases []string
	for _, r := range state.Releases {
		if !r.Open {
			continue
		}
		waits := "waits for " + clean(r.Waiting)
		if r.NeedsPerson {
			waits = "WAITS FOR A PERSON: " + clean(r.Waiting)
		}
		releases = append(releases, fmt.Sprintf("%s\t%s\t%s",
			clean(fmt.Sprintf("%s#release-%d", r.Repo, r.Number)), clean(r.Step), waits))
	}

	var out bytes.Buffer
	section := func(title string, rows []string) {
		fmt.Fprintf(&out, "%s (%d)\n", title, len(rows))
		table := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
		for _, row := range rows {
			fmt.Fprintf(table, "  %s\n", row)
		}
		_ = table.Flush() // a buffer takes every write
		out.WriteByte('\n')
	}
	fmt.Fprintf(&out, "Dispatcher: %s\n", versionText(state.DispatcherVersion))
	printBackup(&out, state.Backup, since)
	printUpdate(&out, state.Update, since)
	out.WriteByte('\n')
	paused := pausedRows(state.Pauses, since)
	if len(paused) > 0 {
		section("Paused", paused)
	}
	if i := state.Idle; i != nil {
		var holders []string
		for _, h := range i.Holders {
			holders = append(holders, fmt.Sprintf("%s\t%s\tholds up %d\t%s",
				item(h.Repo, h.Number), holderText(clean(h.Reason)), h.Holds, clean(h.Title)))
		}
		fmt.Fprintf(&out, "Idle since %s: released issues wait for a person or a blocker\n\n", since(i.Since))
		section("Holding up", holders)
	}
	if unreadable := unreadableRows(state.UnreadableRepos, since); len(unreadable) > 0 {
		section("Repositories that cannot be read", unreadable)
	}
	if untold := untoldRows(state.UntoldReleases, since); len(untold) > 0 {
		section("Release pull requests that need a person, without a comment", untold)
	}
	printCostLimit(&out, state.CostLimit)
	if len(releases) > 0 {
		section("Releases", releases)
	}
	// Only a repository with a merge train has one.
	if trains := trainRows(state.Trains); len(trains) > 0 {
		section("Trains", trains)
	}
	refused := refusedRows(state.RefusedBreakdowns)
	if len(refused) > 0 {
		section("Breakdown label starts nothing", refused)
	}
	section("Handed over", handedOver)
	section("Running", running)
	section("Waiting", waiting)
	// A dispatcher of an older release says nothing about blockers.
	if state.BlockedIssues != nil {
		section("Waiting for a blocker", blocked)
	}
	if len(unread) > 0 {
		section("Blockers unknown, repository not read yet", unread)
	}
	// A dispatcher of an older release says nothing about tasks.
	if len(state.Tasks) > 0 {
		section("Tasks", tasks)
		fmt.Fprintf(&out, "Done tasks: %d, dropped: %d\n\n", done, dropped)
	}
	section("Workers", workers)
	printEnded(&out, merged, inactive, replayed)
	_, err := w.Write(out.Bytes())
	return err
}

// printBackup writes how old the last good backup is. A dispatcher of an older
// release says nothing about backups.
func printBackup(out *bytes.Buffer, b *protocol.ReadBackup, since func(time.Time) string) {
	switch {
	case b == nil:
	case b.At == nil:
		out.WriteString("Last backup: none recorded\n")
	case b.TooOld:
		fmt.Fprintf(out, "Last backup: %s  WARNING: older than warn_after of settings backup\n", since(*b.At))
	default:
		fmt.Fprintf(out, "Last backup: %s\n", since(*b.At))
	}
}

// pausedRows are a row for each pause.
func pausedRows(pauses []protocol.ReadPause, since func(time.Time) string) []string {
	var rows []string
	for _, p := range pauses {
		scope := clean(p.Repo)
		if scope == "" {
			scope = "the instance"
		}
		reason := clean(p.Reason)
		if reason == "" {
			reason = "no reason given"
		}
		if p.Kind == protocol.PauseNewItems {
			reason += " (new items only)"
		} else {
			reason += " (everything)"
		}
		rows = append(rows, fmt.Sprintf("%s\tsince %s\tby %s\t%s", scope, since(p.Since), clean(p.By), reason))
	}
	return rows
}

// unreadableRows are a row for each repository that cannot be read.
func unreadableRows(repos []protocol.ReadUnreadableRepo, since func(time.Time) string) []string {
	var rows []string
	for _, r := range repos {
		reason := clean(r.Reason)
		if r.Branch != "" {
			reason += ": " + clean(r.Branch)
		}
		rows = append(rows, fmt.Sprintf("%s\t%s\tsince %s\t%s", clean(r.Repo), clean(r.Code), since(r.Since), reason))
	}
	return rows
}

// untoldRows are a row for each release pull request whose comment for a person
// cannot be written, with what it would have said.
func untoldRows(releases []protocol.ReadUntoldRelease, since func(time.Time) string) []string {
	var rows []string
	for _, r := range releases {
		rows = append(rows, fmt.Sprintf("%s\t%s\tsince %s\t%s (%s)", clean(fmt.Sprintf("%s#%d", r.Repo, r.Pull)),
			clean(r.Code), since(r.Since), clean(r.Text), clean(r.Reason)))
	}
	return rows
}

// refusedRows are a row for each issue whose breakdown label starts nothing.
func refusedRows(refused []protocol.ReadRefusedBreakdown) []string {
	var rows []string
	for _, b := range refused {
		rows = append(rows, fmt.Sprintf("%s\t%s", clean(fmt.Sprintf("%s#%d", b.Repo, b.Number)), clean(b.Reason)))
	}
	return rows
}

// printEnded writes the counts of the items that are not listed; the last two
// only when there is one.
func printEnded(out *bytes.Buffer, merged, inactive, replayed int) {
	fmt.Fprintf(out, "Merged items: %d\n", merged)
	if inactive > 0 {
		fmt.Fprintf(out, "Closed or taken back: %d\n", inactive)
	}
	if replayed > 0 {
		fmt.Fprintf(out, "Handed over in replay runs: %d\n", replayed)
	}
}

// printCostLimit writes the cost of the day against its limit. Only a
// dispatcher with such a limit sends it.
func printCostLimit(out *bytes.Buffer, c *protocol.ReadCostLimit) {
	if c == nil {
		return
	}
	fmt.Fprintf(out, "Cost of %s (%s): $%.2f of $%.2f, ", clean(c.Day), clean(c.TimeZone), c.SpentUSD, c.LimitUSD)
	switch c.State {
	case protocol.CostReached:
		out.WriteString("limit reached: no new job is given out")
	case protocol.CostNear:
		out.WriteString("80 % of the limit or more")
	default:
		out.WriteString("below the limit")
	}
	out.WriteByte('\n')
	if c.SessionsWithoutCost > 0 {
		fmt.Fprintf(out, "Sessions without known cost, not counted: %d", c.SessionsWithoutCost)
		if len(c.WithoutCost) > 0 {
			fmt.Fprintf(out, " (%s)", clean(strings.Join(c.WithoutCost, ", ")))
		}
		out.WriteByte('\n')
	}
	out.WriteByte('\n')
}

// trainRows are a row for each merge train that runs or waits.
func trainRows(trains []protocol.ReadTrain) []string {
	var rows []string
	for _, t := range trains {
		pulls := make([]string, len(t.Pulls))
		for i, p := range t.Pulls {
			pulls[i] = fmt.Sprintf("#%d", p)
		}
		name := "next train"
		if t.Number > 0 {
			name = fmt.Sprintf("train %d", t.Number)
		}
		rows = append(rows, fmt.Sprintf("%s\t%s\t%s\t%s\t%s",
			clean(t.Repo), clean(t.Base), name, clean(t.State), strings.Join(pulls, ", ")))
	}
	return rows
}

// blockerNames names the blockers of an issue of the repository: #n for one of
// it, owner/repo#n for one of another.
func blockerNames(repo string, blockers []string) string {
	names := make([]string, len(blockers))
	for n, b := range blockers {
		names[n] = b
		if of, number, found := strings.Cut(b, "#"); found && strings.EqualFold(of, repo) {
			names[n] = "#" + number
		}
	}
	return strings.Join(names, ", ")
}

// waitText words the reasons of a waiting job that a code alone does not say;
// another one is shown as it is. bound is the protocol.OpenItems code of the
// job, if any.
func waitText(reason, bound string) string {
	switch reason {
	case protocol.WaitUserDisabled:
		return "its user is switched off (" + reason + ")"
	case protocol.WaitNotGranted:
		return "the repository is not granted to its user (" + reason + ")"
	case protocol.WaitOpenItemsLimit:
		if bound == protocol.OpenItemsAll {
			return "its repository has twice as many items in work as its limit, with those that wait for their merge (" + reason + ")"
		}
		return "its repository has as many items in work as its limit (" + reason + ")"
	}
	return reason
}

// slotsText is the slots of a worker: what holds now, why and until when.
func slotsText(worker protocol.ReadWorker) string {
	text := fmt.Sprintf("slots %d used, %d free, ", worker.Used, worker.Free)
	until := ""
	if worker.SlotsUntil != nil {
		until = " until " + worker.SlotsUntil.UTC().Format("2006-01-02 15:04Z")
	}
	if worker.Limit == nil {
		text += fmt.Sprintf("maximum %d", worker.Slots)
		if until != "" {
			text += " holds" + until
		}
		return text
	}
	text += fmt.Sprintf("limit %d", *worker.Limit)
	switch worker.SlotsBy {
	case protocol.SlotsBySchedule:
		text += " by schedule" + until
	case protocol.SlotsByHand:
		text += " by hand" + until
	default:
		// A dispatcher of an older release says only when a limit ends.
		if worker.LimitUntil != nil {
			text += " until " + worker.LimitUntil.UTC().Format("2006-01-02 15:04Z")
		}
	}
	return text + fmt.Sprintf(", maximum %d", worker.Slots)
}
