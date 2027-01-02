// Refine runs (#509): the issues a person asked to have refined together. A
// run, what became of each of its issues and its end are events of no item. The
// command records the run; the routine refine starts one task of the kind refine
// per issue, whose cause names the run and the issue, so that a stop between a
// start and anything else starts no task twice.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of no item of a refine run, all written by the dispatcher or by the
// command of a person.
const (
	// EventRefineRequested records a run and the issues it took.
	EventRefineRequested = "refine.requested"
	// EventRefineEnded records that the task of one issue has ended.
	EventRefineEnded = "refine.ended"
	// EventRefineReady records that all tasks have ended and at least one gave
	// a result: the run is ready to be shown. It stays open.
	EventRefineReady = "refine.ready"
	// EventRefineDiscarded records that a person discarded a run.
	EventRefineDiscarded = "refine.discarded"
	// EventRefineClosed records that nothing more follows from a run: no task
	// gave a result, or it was discarded and its tasks are over.
	EventRefineClosed = "refine.closed"
	// EventRefineSkipped records that a run that was due by itself does not
	// start: one by time waits for its next day, one by label took no issue.
	EventRefineSkipped = "refine.skipped"
)

// Outcomes of EventRefineClosed.
const (
	refineNothingLeft = "nothing_left"
	refineDropped     = "discarded"
)

// refineRecord is the payload of the events of a run; each type sets what it
// says.
type refineRecord struct {
	Repo string `json:"repo"`
	Run  int    `json:"run"`
	// Issues are those of EventRefineRequested.
	Issues []RefineTaken `json:"issues,omitempty"`
	// Issue to Verdict are those of EventRefineEnded.
	Issue   int    `json:"issue,omitempty"`
	Task    string `json:"task,omitempty"`
	Step    string `json:"step,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	// Outcome and Reasons are those of EventRefineClosed; Reasons says for
	// each issue of a run without a result why its task gave none.
	Outcome string         `json:"outcome,omitempty"`
	Reasons map[int]string `json:"reasons,omitempty"`
	// By is what started a run that no person did, or what was skipped:
	// refineByTime or refineByMark. Day is that of one by time, in the zone
	// of refine_at; Through the time of the last label a skip by label covers.
	// Reason says why it was skipped.
	By      string     `json:"by,omitempty"`
	Day     string     `json:"day,omitempty"`
	Through *time.Time `json:"through,omitempty"`
	// Named says that a run took named issues only.
	Named bool `json:"named,omitempty"`
}

// refined says that the task of an issue gave a refinement of it: a run shows
// and releases nothing of an issue its task found closed.
func (r refineRecord) refined() bool {
	return r.Step == flow.StepDone && r.Verdict != protocol.RefinementClosed
}

// RefineTaken is an issue a run took, with the hash of its title and text then.
type RefineTaken struct {
	Number     int    `json:"number"`
	TextSHA256 string `json:"text_sha256"`
}

// RefineLeftOut is an issue a run did not take.
type RefineLeftOut struct {
	Number int
	Reason string
}

type refineRun struct {
	repo                     string
	number                   int
	issues                   []RefineTaken
	ended                    map[int]refineRecord
	ready, discarded, closed bool
	outcome                  string
}

// open says that no other run of the repository may start.
func (r refineRun) open() bool { return !r.discarded && !r.closed }

func (r refineRun) name() string { return "run " + strconv.Itoa(r.number) + " of " + r.repo }

// cause is that of the task of an issue of the run.
func (r refineRun) cause(issue int) string {
	return "run-" + strconv.Itoa(r.number) + "/issue-" + strconv.Itoa(issue)
}

func (r refineRun) key(prefix string) string {
	return prefix + "/" + r.repo + "/" + strconv.Itoa(r.number)
}

// refineRunStore is what the state of a refine run is read from; *store.Store is
// one.
type refineRunStore interface {
	repoEventStore
	// RefineRunEvents returns the events of a run of the types, in order.
	RefineRunEvents(ctx context.Context, source, repo string, run int, types ...string) ([]store.Event, error)
	// CauseTasks returns the tasks of a flow whose cause starts with the prefix.
	CauseTasks(ctx context.Context, repo, flowName, requested, prefix string) ([]store.CauseTask, error)
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
}

// refineRuns returns every run of the log, the oldest first.
func refineRuns(ctx context.Context, s repoEventStore) ([]*refineRun, error) {
	var runs []*refineRun
	byName := map[string]*refineRun{}
	for _, typ := range []string{EventRefineRequested, EventRefineEnded, EventRefineReady, EventRefineDiscarded, EventRefineClosed} {
		all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, ev := range all {
			var p refineRecord
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			name := refineRun{repo: p.Repo, number: p.Run}.name()
			run := byName[name]
			if typ == EventRefineRequested {
				run = &refineRun{repo: p.Repo, number: p.Run, issues: p.Issues, ended: map[int]refineRecord{}}
				byName[name], runs = run, append(runs, run)
				continue
			}
			if run == nil {
				// The run was recorded after its type was read.
				continue
			}
			switch typ {
			case EventRefineEnded:
				run.ended[p.Issue] = p
			case EventRefineReady:
				run.ready = true
			case EventRefineDiscarded:
				run.discarded = true
			case EventRefineClosed:
				run.closed, run.outcome = true, p.Outcome
			}
		}
		if len(runs) == 0 {
			break
		}
	}
	return runs, nil
}

// openRefineRun returns the open run of a repository, nil without one.
func openRefineRun(ctx context.Context, s repoEventStore, repo string) (*refineRun, []*refineRun, error) {
	all, err := refineRuns(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	var of []*refineRun
	for _, run := range all {
		if !strings.EqualFold(run.repo, repo) {
			continue
		}
		of = append(of, run)
	}
	i := slices.IndexFunc(of, func(r *refineRun) bool { return r.open() })
	if i < 0 {
		return nil, of, nil
	}
	return of[i], of, nil
}

func appendRefine(ctx context.Context, s appendStore, typ, key string, payload refineRecord) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}

// lockRefine makes the starts and discards of a repository happen one at a
// time, until tx ends.
func lockRefine(ctx context.Context, tx store.Tx, repo string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "refine:"+strings.ToLower(repo))
	return err
}

// RefineSource reads the issues of a run.
type RefineSource interface {
	LabeledIssues(ctx context.Context, repo, label string) ([]github.RefineIssue, error)
	RefineIssue(ctx context.Context, repo string, number int) (github.RefineIssue, error)
}

// ErrRefineOpen refuses a second run of a repository.
var ErrRefineOpen = errors.New("a refine run is still open")

type refineOpenError struct{ run *refineRun }

func (e refineOpenError) Error() string {
	return fmt.Sprintf("the refine %s is still open; see partition refine show %s, or end it with partition refine discard %s",
		e.run.name(), e.run.repo, e.run.repo)
}

func (e refineOpenError) Is(target error) bool { return target == ErrRefineOpen }

func errRefineOpen(r *refineRun) error { return refineOpenError{r} }

// refineSettings are the settings a run is started by; *config.File is one.
type refineSettings interface {
	Name(repo string) (string, bool)
	Refinement(repo string) (config.Refinement, bool)
	Labels(repo string) config.Labels
}

// StartedRefine is what StartRefine did; Run is zero when nothing was taken and
// no run recorded.
type StartedRefine struct {
	Repo    string
	Run     int
	Taken   []int
	LeftOut []RefineLeftOut
}

// StartRefine records a refine run of a repository with the named issues, or
// without them with the open issues that have the refine label, up to the limit.
// file holds the settings. The running dispatcher starts the tasks.
func StartRefine(ctx context.Context, s *store.Store, source RefineSource, file *config.File, repo string, named []int) (StartedRefine, error) {
	return startRefine(ctx, s, source, file, repo, named, refineRecord{})
}

// startRefine is StartRefine; why is what the record of the run says about its
// start.
func startRefine(ctx context.Context, s *store.Store, source RefineSource, file refineSettings, repo string, named []int,
	why refineRecord) (StartedRefine, error) {
	name, ok := file.Name(repo)
	if !ok {
		return StartedRefine{}, fmt.Errorf("repository %s is not in the store; add it with partition settings repo add", repo)
	}
	settings, ok := file.Refinement(name)
	if !ok {
		return StartedRefine{}, fmt.Errorf("%s does not refine issues or is switched off; see partition settings repo set %s --refine-issues",
			name, name)
	}
	done := StartedRefine{Repo: name}
	if open, _, err := openRefineRun(ctx, s, name); err != nil {
		return done, err
	} else if open != nil {
		return done, errRefineOpen(open)
	}
	leave := func(number int, reason string) {
		done.LeftOut = append(done.LeftOut, RefineLeftOut{Number: number, Reason: reason})
	}
	var issues []github.RefineIssue
	if len(named) == 0 {
		var err error
		if issues, err = source.LabeledIssues(ctx, name, settings.Label); err != nil {
			return done, err
		}
	} else {
		numbers := slices.Clone(named)
		slices.Sort(numbers)
		// The number of an issue says how old it is.
		for _, n := range slices.Compact(numbers) {
			i, err := source.RefineIssue(ctx, name, n)
			if errors.Is(err, github.ErrNotFound) {
				leave(n, "there is no such issue")
				continue
			}
			if err != nil {
				return done, err
			}
			issues = append(issues, i)
		}
	}
	refined, err := s.RefinedTexts(ctx, name, flow.KindRefine, flow.EventTaskRequested, flow.StepDone, protocol.RefinementClosed)
	if err != nil {
		return done, err
	}
	accepts := file.Labels(name).Accepts()
	var taken []RefineTaken
	for _, i := range issues {
		has := func(label string) bool {
			return slices.ContainsFunc(i.Labels, func(l string) bool { return strings.EqualFold(l, label) })
		}
		hash := protocol.TextSHA256(i.Title, i.Body)
		var reason string
		switch {
		case has(config.RefinementLabel):
			reason = "it is the collecting issue of a refine run"
		case i.Pull:
			reason = "it is a pull request"
		case i.State != "open":
			reason = "it is closed"
		case !has("pbi") && !has("bug"):
			reason = "it has neither the label pbi nor bug"
		case slices.ContainsFunc(accepts, has):
			reason = "it is accepted"
		}
		if reason == "" {
			item, err := s.GetItem(ctx, store.ItemRef{Repo: name, Number: i.Number})
			switch {
			case errors.Is(err, store.ErrNotFound):
			case err != nil:
				return done, err
			case !slices.Contains(openSteps()[store.KindIssue], item.Step):
				reason = "it is in work"
			}
		}
		switch {
		case reason != "":
		case len(named) == 0 && refined["#"+strconv.Itoa(i.Number)] == hash:
			reason = "its text is that of its last refinement"
		case len(taken) >= settings.Limit:
			reason = fmt.Sprintf("the run takes at most %d issues", settings.Limit)
		}
		if reason != "" {
			leave(i.Number, reason)
			continue
		}
		taken = append(taken, RefineTaken{Number: i.Number, TextSHA256: hash})
	}
	if len(taken) == 0 {
		return done, nil
	}
	err = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := lockRefine(ctx, tx, name); err != nil {
			return err
		}
		// Another start may have come first.
		open, before, err := openRefineRun(ctx, s, name)
		if err != nil {
			return err
		}
		if open != nil {
			return errRefineOpen(open)
		}
		run := refineRun{repo: name, number: len(before) + 1}
		data, err := json.Marshal(refineRecord{Repo: name, Run: run.number, Issues: taken, By: why.By, Day: why.Day, Named: len(named) > 0})
		if err != nil {
			return err
		}
		done.Run = run.number
		_, _, err = s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: run.key("refine-requested"), Type: EventRefineRequested, Payload: data,
		})
		return err
	})
	if err != nil {
		done.Run = 0
		return done, err
	}
	for _, t := range taken {
		done.Taken = append(done.Taken, t.Number)
	}
	return done, nil
}

// DiscardRefine discards the open run of a repository and returns its name. The
// dispatcher takes back the tasks no worker has taken yet. The label stays.
func DiscardRefine(ctx context.Context, s *store.Store, repo string) (string, error) {
	var name string
	err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := lockRefine(ctx, tx, repo); err != nil {
			return err
		}
		run, _, err := openRefineRun(ctx, s, repo)
		if err != nil {
			return err
		}
		if run == nil {
			return fmt.Errorf("no refine run of %s is open", repo)
		}
		name = run.name()
		data, err := json.Marshal(refineRecord{Repo: run.repo, Run: run.number})
		if err != nil {
			return err
		}
		_, _, err = s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: run.key("refine-discarded"), Type: EventRefineDiscarded, Payload: data,
		})
		return err
	})
	return name, err
}

// refineTasks returns the tasks of the issues of a run by their cause.
func refineTasks(ctx context.Context, s refineRunStore, run *refineRun) (map[string]store.CauseTask, error) {
	all, err := s.CauseTasks(ctx, run.repo, flow.KindRefine, flow.EventTaskRequested, "run-"+strconv.Itoa(run.number)+"/")
	if err != nil {
		return nil, err
	}
	tasks := map[string]store.CauseTask{}
	for _, t := range all {
		tasks[t.Cause] = t
	}
	return tasks, nil
}

// refineLogStore is what the routine of the refine runs reads the log of a run
// from; *store.Store is one.
type refineLogStore interface {
	refineRunStore
	eventByKeyStore
}

// refineStore is what the refine runs need of the store.
type refineStore interface {
	refineLogStore
	refineScheduleStore
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
}

// refineRunSettings are those of the repositories that the refine runs follow.
type refineRunSettings interface {
	scheduleSettings
	Repositories() []string
	AcceptedLabel(repo string) string
	RefineLabels(repo string) (string, []string)
	RefineWrites(repo string) (write, split bool)
}

// refiner is the routine of the refine runs.
type refiner struct {
	store refineStore
	// pin gives the settings that the work of ctx sees, the same for all of it,
	// also for the releases.
	pin func(ctx context.Context) (context.Context, refineRunSettings)
	// startRun is startRefine for the issues with the label; nil starts no run by
	// itself.
	startRun  func(ctx context.Context, set refineSettings, repo string, why refineRecord) (StartedRefine, error)
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	dropTask  func(ctx context.Context, task store.ItemRef) error
	// tracker is nil while the dispatcher does not write to GitHub.
	tracker  RefinementTracker
	releases *IssueReleases
	// reads is shared with the routine accept.
	reads *refineReads
	now   func() time.Time
	log   *slog.Logger

	// texts writes the versions into the issues, labels knows the accepted label.
	texts  refineTexts
	labels refineLabels

	// starts holds the wait of each repository whose run could not be started,
	// retries that of each step of a run that failed on GitHub, by the name of the
	// step and the run.
	starts, retries map[string]retry
	// idle holds, for each run, the numbers of its answers and of their tasks when
	// there was nothing to do with them, and the same for its direct writes.
	idle map[string]string
}

// newRefiner gives the routine of the refine runs, with what it is given in r,
// its store, what it starts there, its parts and its own state. source is nil
// when no run starts by itself, worksLabel says that the routine accept can work
// the accepted label.
func newRefiner(s *store.Store, flows *flow.Registry, source RefineSource, worksLabel bool, r refiner) *refiner {
	r.store = s
	r.startTask = func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error) {
		return StartTask(ctx, s, flows, request)
	}
	r.dropTask = func(ctx context.Context, task store.ItemRef) error { return DropTask(ctx, s, task) }
	if source != nil {
		r.startRun = func(ctx context.Context, set refineSettings, repo string, why refineRecord) (StartedRefine, error) {
			return startRefine(ctx, s, source, set, repo, nil, why)
		}
	}
	r.texts = refineTexts{store: s, tracker: r.tracker, log: r.log}
	r.labels = refineLabels{store: s, pin: r.pin, releases: r.releases, works: worksLabel}
	r.starts, r.retries, r.idle = map[string]retry{}, map[string]retry{}, map[string]string{}
	return &r
}

// routine takes the refine runs further: the runs that are due, their tasks, the
// answers, the direct writes, the releases and last the collecting issues, which
// show what the steps before did.
func (r *refiner) routine(every time.Duration) routine {
	return routine{name: "refine", every: every, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.scheduleRefines(ctx), r.advanceRefines(ctx), r.advanceAnswers(ctx),
			r.writeRefines(ctx), r.releaseRefines(ctx), r.showRefines(ctx))
	}}
}

// scheduleRefines starts the refine runs that are due.
func (r *refiner) scheduleRefines(ctx context.Context) error {
	if r.startRun == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	return refineSchedule{store: r.store, start: r.startRun, now: r.now, log: r.log, retries: r.starts}.
		run(ctx, set, set.Repositories())
}

// advanceRefines starts the tasks of the runs, records those that have ended
// and then that a run is ready or over.
func (r *refiner) advanceRefines(ctx context.Context) error {
	runs, err := refineRuns(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		// A discarded run that was ready has no task left.
		if run.closed || run.ready {
			continue
		}
		if err := r.advanceRefine(ctx, run); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the refine %s: %w", run.name(), err))
		}
	}
	return failed
}

func (r *refiner) advanceRefine(ctx context.Context, run *refineRun) error {
	ctx, set := r.pin(ctx)
	tasks, err := refineTasks(ctx, r.store, run)
	if err != nil {
		return err
	}
	running := false
	for _, issue := range run.issues {
		var task *store.CauseTask
		if found, ok := tasks[run.cause(issue.Number)]; ok {
			task = &found
		}
		switch run.taskStep(issue.Number, task, set.Accepting(run.repo)) {
		case refineTaskStart:
			ref, _, err := r.startTask(ctx, TaskRequest{
				Kind: flow.KindRefine, Repo: run.repo, Cause: run.cause(issue.Number), Input: "#" + strconv.Itoa(issue.Number),
			})
			if err != nil {
				return err
			}
			r.log.Info("refinement started", "item", store.ItemRef{Repo: run.repo, Number: issue.Number}.String(), "task", ref.String())
		case refineTaskRuns:
			running = true
		case refineTaskDrop:
			running = true
			if err := r.dropTask(ctx, task.Ref); err != nil {
				return err
			}
		case refineTaskEnd:
			reason, verdict, err := refineEnd(ctx, r.store, task.Ref)
			if err != nil {
				return err
			}
			record := run.taskEnd(issue.Number, *task, reason, verdict)
			if err := appendRefine(ctx, r.store, EventRefineEnded,
				run.key("refine-ended")+"/"+strconv.Itoa(issue.Number), record); err != nil {
				return err
			}
			run.ended[issue.Number] = record
		case refineTaskOver, refineTaskHeld:
		}
	}
	typ, record := run.afterTasks(running)
	if typ == "" {
		return nil
	}
	return appendRefine(ctx, r.store, typ, run.key(strings.ReplaceAll(typ, ".", "-")), record)
}

// refineEnd reads why a task ended and the verdict of its result.
func refineEnd(ctx context.Context, s refineLogStore, ref store.ItemRef) (reason, verdict string, err error) {
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return "", "", err
	}
	for _, ev := range all {
		var p struct {
			Reason string `json:"reason"`
			Result struct {
				Verdict string `json:"verdict"`
			} `json:"result"`
		}
		if ev.Source != store.SourceDispatcher || (ev.Type != flow.EventStepChanged && ev.Type != store.EventJobResult) {
			continue
		}
		// A result that is not a refinement has no verdict.
		if err := json.Unmarshal(ev.Payload, &p); err != nil && ev.Type == flow.EventStepChanged {
			return "", "", fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if ev.Type == flow.EventStepChanged {
			reason = p.Reason
		} else {
			verdict = p.Result.Verdict
		}
	}
	return reason, verdict, nil
}

// ShowRefine writes the open run of a repository with the state of each issue,
// and when the next run starts by itself or why none does; without an open run
// also the last one. file holds the settings, now is the time it is.
func ShowRefine(ctx context.Context, s *store.Store, file *config.File, repo string, now time.Time, w io.Writer) error {
	run, runs, err := openRefineRun(ctx, s, repo)
	if err != nil {
		return err
	}
	next, err := describeNextRefine(ctx, s, file, repo, now)
	if err != nil {
		return err
	}
	var b strings.Builder
	switch {
	case run != nil:
		if err := describeRefine(ctx, s, run, &b); err != nil {
			return err
		}
		b.WriteString(next)
	default:
		fmt.Fprintf(&b, "No refine run of %s is open.\n%s", repo, next)
		if len(runs) > 0 {
			b.WriteString("\nThe last run:\n")
			if err := describeRefine(ctx, s, runs[len(runs)-1], &b); err != nil {
				return err
			}
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// describeRefine writes a run with the state of each issue.
func describeRefine(ctx context.Context, s *store.Store, run *refineRun, b *strings.Builder) error {
	tasks, err := refineTasks(ctx, s, run)
	if err != nil {
		return err
	}
	log, err := readRefineShown(ctx, s, run.repo, run.number)
	if err != nil {
		return err
	}
	state := "running"
	switch {
	case run.closed:
		state = "ended: " + run.outcome
	case run.discarded:
		state = "discarded"
	case run.ready:
		state = "ready to be shown"
		if log.last != nil {
			state = "shown in #" + strconv.Itoa(log.last.Collecting)
		}
	}
	fmt.Fprintf(b, "Refine %s: %s\n", run.name(), state)
	for _, issue := range run.issues {
		fmt.Fprintf(b, "#%d  ", issue.Number)
		task, started := tasks[run.cause(issue.Number)]
		end, ended := run.ended[issue.Number]
		released := ""
		if log.released[issue.Number] {
			released = ", released"
		}
		switch {
		case ended && end.Step == flow.StepDone:
			fmt.Fprintf(b, "done: %s (%s)%s%s\n", oneLine(end.Verdict), end.Task, log.writing[issue.Number].describe(), released)
		case ended && end.Reason == "":
			fmt.Fprintf(b, "%s (%s)\n", end.Step, end.Task)
		case ended:
			fmt.Fprintf(b, "%s: %s (%s)\n", end.Step, oneLine(end.Reason), end.Task)
		case !started:
			b.WriteString("not started\n")
		default:
			fmt.Fprintf(b, "%s (%s)\n", task.Step, task.Ref)
		}
	}
	return nil
}
