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
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// redBaseRoutine follows the red bases and then their repairs, which build on the
// tasks of the red bases.
func (r *Reactor) redBaseRoutine() routine {
	return routine{name: "red-base", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		ctx, _ = r.pin(ctx)
		return errors.Join(r.redBases(ctx), r.redRepairsDue(ctx))
	}}
}

// redBases starts the task of each base that is red and has none for this red
// phase, and drops the tasks of phases that are over.
func (r *Reactor) redBases(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	var failed error
	for _, repo := range set.RedBaseRepositories() {
		if err := r.redBase(ctx, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the red base of %s: %w", repo, err))
		}
	}
	return failed
}

func (r *Reactor) redBase(ctx context.Context, repo string) error {
	latest, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	var current store.ItemRef
	_, set := r.pin(ctx)
	// A repository that accepts nothing starts no task; one of a phase that is
	// over is still dropped.
	if last := latest[0]; last.Type == events.BaseRed && set.Accepting(repo) {
		var red events.RedBase
		if err := json.Unmarshal(last.Payload, &red); err != nil {
			return fmt.Errorf("event %d: %w", last.Position, err)
		}
		// The key of the event names one red phase: only a change of the
		// state of a base is written.
		ref, started, err := StartTask(ctx, r.store, r.flows, TaskRequest{
			Kind: flow.KindRedBase, Repo: repo, Cause: last.Key, Input: r.redBaseTaskInput(set, repo, red),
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
	for _, t := range open {
		// A task a person started is for no red phase and stays.
		if !set.Accepting(repo) && latest[0].Type == events.BaseRed {
			break
		}
		if t.Ref == current || !strings.Contains(t.Cause, "#0/"+events.BaseRed+"/") {
			continue
		}
		if err := DropTask(ctx, r.store, t.Ref); err != nil {
			return err
		}
	}
	return nil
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
