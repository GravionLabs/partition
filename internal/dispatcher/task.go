// Tasks (ADR 0006): sessions that deliver no issue. The reaction loop runs
// them like items; here they are started and taken back.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// TaskRequest is what starts a task.
type TaskRequest struct {
	// Kind is the name of a task flow.
	Kind string
	// Repo is owner/name.
	Repo string
	// Cause names the change the task is for; the same cause starts one task.
	// Empty means the task of the kind and repository that has not ended, of
	// flow.KindRefine the one with the same input.
	Cause string
	// Input is what the prompt says, Needs the tags the worker must have.
	Input string
	Needs []string
	// Ref is the commit the session starts at; empty is the head of the base.
	// Given is what the test of a candidate is given; only that kind has it.
	Ref   string
	Given []flow.GivenItem
	// Answers is flow.TaskRequest.Answers; only flow.KindRefineAnswers has it.
	Answers *protocol.AnswerScope
	// Base and Limit are those of flow.TaskRequest; only flow.KindSync has
	// them, and there Ref is the branch of the session.
	Base  string
	Limit int
	// Lines is flow.TaskRequest.Lines; only flow.KindOnboard has it.
	Lines []string
	// User is who asks, whose workers take the session, Issue the number of
	// the issue and Offered flow.TaskRequest.Offered; only flow.KindTriage has
	// them.
	User    string
	Issue   int
	Offered []int
	// AllowCost starts a task past its cost limits, and Now is the clock of
	// those limits and, of flow.KindObserve, of the day; nil is time.Now. Only
	// the kinds flow.KindObserve, flow.KindLearn, flow.KindProjectReview,
	// flow.KindBreakdown and flow.KindOnboard have them.
	AllowCost bool
	Now       func() time.Time
	// byRhythm says that a rhythm starts the task: its time, and not the 24
	// hours since the last observation, says when the next one is.
	byRhythm bool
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
	task := store.NewTask{
		Repo: request.Repo, Flow: f.Name(), Version: f.Version(), Cause: request.Cause, Input: request.Input,
		Needs: request.Needs, PerInput: request.Kind == flow.KindRefine, Ref: request.Ref, Base: request.Base, Limit: request.Limit, Lines: request.Lines, Requested: flow.EventTaskRequested, StepNew: flow.StepNew, Ended: flow.TaskSteps(), AllowCost: request.AllowCost,
	}
	if request.Given != nil {
		given, err := json.Marshal(request.Given)
		if err != nil {
			return store.ItemRef{}, false, err
		}
		task.Given = given
	}
	if request.Answers != nil {
		answers, err := json.Marshal(request.Answers)
		if err != nil {
			return store.ItemRef{}, false, err
		}
		task.Answers = answers
	}
	now := time.Now
	if request.Now != nil {
		now = request.Now
	}
	switch request.Kind {
	case flow.KindTriage:
		if request.User == "" || request.Issue <= 0 {
			return store.ItemRef{}, false, errors.New("a triage needs the user who asks and the number of an issue")
		}
		task.Cause, task.Owner, task.Offered = TriageCause(request.Issue), request.User, request.Offered
		task.Check = triageStart(s, request.User, request.Issue)
	case flow.KindObserve:
		task.Check = observeLimits(s, request.AllowCost, request.byRhythm, now())
	case flow.KindLearn:
		task.Check = learnLimits(s, request.AllowCost, request.byRhythm, now())
	case flow.KindOnboard:
		task.Check = onboardLimits(s, request.AllowCost, now())
	case flow.KindProjectReview:
		task.Check = projectReviewLimits(s, request.AllowCost, now())
	case flow.KindBreakdown:
		task.Check = breakdownLimits(s, request.AllowCost, now())
	}
	return s.StartTask(ctx, task)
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
