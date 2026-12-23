// Tasks (ADR 0006): sessions that deliver no issue. The reaction loop runs
// them like items; here they are started and taken back.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// TaskRequest is what starts a task.
type TaskRequest struct {
	// Kind is the name of a task flow.
	Kind string
	// Repo is owner/name.
	Repo string
	// Cause names the change the task is for; the same cause starts one task.
	// Empty means the task of the kind and repository that has not ended.
	Cause string
	// Input is what the prompt says, Needs the tags the worker must have.
	Input string
	Needs []string
}

// StartTask starts a task of a kind on the latest version of its flow. It
// returns the task and whether it was started now.
func StartTask(ctx context.Context, s *store.Store, flows *flow.Registry, request TaskRequest) (store.ItemRef, bool, error) {
	f, ok := flows.Latest(request.Kind)
	if !ok || !flow.IsTask(f) {
		var kinds []string
		for _, f := range flows.All() {
			if flow.IsTask(f) && !slices.Contains(kinds, f.Name()) {
				kinds = append(kinds, f.Name())
			}
		}
		return store.ItemRef{}, false, fmt.Errorf("there is no kind of task %q; the kinds are %v", request.Kind, kinds)
	}
	return s.StartTask(ctx, store.NewTask{
		Repo: request.Repo, Flow: f.Name(), Version: f.Version(), Cause: request.Cause, Input: request.Input,
		Needs: request.Needs, Requested: flow.EventTaskRequested, StepNew: flow.StepNew, Ended: flow.TaskSteps(),
	})
}

// DropTask takes a task back: its flow drops the session no worker has taken
// yet and ends the task as dropped. A session that runs finishes.
func DropTask(ctx context.Context, s *store.Store, ref store.ItemRef) error {
	if ref.Kind != store.KindTask {
		return fmt.Errorf("%s is not a task", ref)
	}
	if _, err := s.GetItem(ctx, ref); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("there is no task %s", ref)
		}
		return err
	}
	_, _, err := s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "task-drop/" + ref.String(), Type: flow.EventTaskDropped, Item: &ref,
	})
	return err
}
