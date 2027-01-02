// A red base (ADR 0006): a base that turns red starts one task, whose session
// looks for the cause and writes a bug issue. The log says whether a base is
// red, so this is done from its last base event: a restart loses nothing, and
// a red phase that is over starts nothing.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// redBaseStore is what the red bases and their repairs need of the store.
type redBaseStore interface {
	repoEventStore
	appendStore
	eventByKeyStore
	// LatestPerSubject returns the last event of the types by the number in its
	// key.
	LatestPerSubject(ctx context.Context, source, repo string, types ...string) (map[int]store.Event, error)
	// OpenTasks returns the tasks of a flow that are in none of the ended steps.
	OpenTasks(ctx context.Context, repo, flowName, requested string, ended []string) ([]store.OpenTask, error)
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
	// ItemStarted says whether work on the item began.
	ItemStarted(ctx context.Context, item store.ItemRef) (bool, error)
}

// redBaseSettings are those of the repositories that the red bases follow.
type redBaseSettings interface {
	RedBaseRepositories() []string
	RedBaseRepairs(repo string) bool
	Accepting(repo string) bool
}

// redBases follows the red bases and then their repairs, which build on the
// tasks of the red bases.
type redBases struct {
	store redBaseStore
	// settings returns those of a run with its context, by which a release in
	// the run sees the same ones.
	settings  func(ctx context.Context) (context.Context, redBaseSettings)
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	dropTask  func(ctx context.Context, ref store.ItemRef) error
	// tracker writes the issues of the repairs; nil writes none.
	tracker  RedRepairTracker
	releases *IssueReleases
	// nameRepair records the issue that repairs a red phase.
	nameRepair func(ctx context.Context, spec store.BaseRepairSpec) error
	// repairsOff switches the setting red_base_repairs of the repository off.
	repairsOff func(ctx context.Context, repo string) error
	now        func() time.Time
	log        *slog.Logger
}

func (r redBases) routine(every time.Duration) routine {
	return routine{name: "red-base", every: every, onEvent: true, run: func(ctx context.Context) error {
		ctx, set := r.settings(ctx)
		return errors.Join(r.tasksDue(ctx, set), r.repairsDue(ctx, set))
	}}
}

// tasksDue starts the task of each base that is red and has none for this red
// phase, and drops the tasks of phases that are over.
func (r redBases) tasksDue(ctx context.Context, set redBaseSettings) error {
	var failed error
	for _, repo := range set.RedBaseRepositories() {
		if err := r.tasksOf(ctx, set, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the red base of %s: %w", repo, err))
		}
	}
	return failed
}

func (r redBases) tasksOf(ctx context.Context, set redBaseSettings, repo string) error {
	latest, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	last, accepting := latest[0], set.Accepting(repo)
	var current store.ItemRef
	if startsRedTask(last, accepting) {
		var red events.RedBase
		if err := json.Unmarshal(last.Payload, &red); err != nil {
			return fmt.Errorf("event %d: %w", last.Position, err)
		}
		// The key of the event names one red phase: only a change of the
		// state of a base is written.
		ref, started, err := r.startTask(ctx, TaskRequest{
			Kind: flow.KindRedBase, Repo: repo, Cause: last.Key, Input: redBaseTaskInput(set.RedBaseRepairs(repo), red),
		})
		if err != nil {
			return err
		}
		if started {
			r.log.Info("task of a red base started", "item", ref.String(), "commit", red.Commit)
		}
		current = ref
	}
	open, err := r.store.OpenTasks(ctx, repo, flow.KindRedBase, flow.EventTaskRequested, flow.TaskSteps())
	if err != nil {
		return err
	}
	for _, ref := range redTasksOver(open, last, accepting, current) {
		if err := r.dropTask(ctx, ref); err != nil {
			return err
		}
	}
	return nil
}

// startsRedTask says whether the last event of a base asks for a task: it is red
// and its repository accepts new work.
func startsRedTask(last store.Event, accepting bool) bool {
	return last.Type == events.BaseRed && accepting
}

// redTasksOver are the open tasks whose red phase is over. current is the task
// of the current one. In a repository that accepts nothing the tasks of a base
// that is red stay, as none was started or found for it.
func redTasksOver(open []store.OpenTask, last store.Event, accepting bool, current store.ItemRef) []store.ItemRef {
	if last.Type == events.BaseRed && !accepting {
		return nil
	}
	var over []store.ItemRef
	for _, t := range open {
		// A task a person started is for no red phase and stays.
		if t.Ref != current && strings.Contains(t.Cause, "#0/"+events.BaseRed+"/") {
			over = append(over, t.Ref)
		}
	}
	return over
}

// redBaseInput is what the prompt says about a red base. Names of checks are
// written as code, so that they mention nobody and link nothing.
func redBaseInput(red events.RedBase) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The base %s was seen red at %s.\n\nFailed checks:\n", events.Code(red.Branch), red.Commit)
	for _, c := range red.Failed {
		fmt.Fprintf(&b, "- %s", events.Code(c.Name))
		if c.URL != "" {
			fmt.Fprintf(&b, ": %s", c.URL)
		}
		b.WriteString("\n")
	}
	if red.GreenUnknown {
		b.WriteString("\nNo commit is known to be green. The merges of the last 24 hours, at most 20, the oldest first:\n")
	} else {
		fmt.Fprintf(&b, "\nThe last commit known to be green is %s. The commits of the base after it, the oldest first:\n", red.LastGreen)
	}
	for _, m := range red.Merges {
		fmt.Fprintf(&b, "- %s", m.Commit)
		switch {
		case m.Pull == 0:
			b.WriteString(", pushed without a pull request")
		case m.Item == 0:
			fmt.Fprintf(&b, ", pull request #%d, of no item", m.Pull)
		default:
			fmt.Fprintf(&b, ", pull request #%d, item #%d", m.Pull, m.Item)
		}
		b.WriteString("\n")
	}
	return b.String()
}
