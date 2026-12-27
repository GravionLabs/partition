package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// NewTask is a task to start (ADR 0006).
type NewTask struct {
	Repo string
	// Flow is the name of the task flow, which is the kind of the task, and
	// Version the one it runs on.
	Flow    string
	Version int
	// Cause names what the task is started for; the same cause starts one task.
	// Without one the task of the kind and repository that has not ended is
	// meant, else a new one with its number as the cause.
	Cause string
	// PerInput says that without a cause only a task with the same input is
	// that task: the input names what the task is about.
	PerInput bool
	// Input is what the prompt of the task says, Needs the tags its worker
	// must have.
	Input string
	Needs []string
	// Ref is the commit the session starts at, Given what it is given beside
	// its input; both may be empty.
	Ref   string
	Given json.RawMessage
	// Answers is what the request of a task that works in answers is held to.
	Answers json.RawMessage
	// Base and Limit are those of the request of a sync task.
	Base  string
	Limit int
	// Requested is the type of the event that starts it, StepNew the step it
	// starts in and Ended the steps of a task that is over.
	Requested string
	StepNew   string
	Ended     []string
	// AllowCost records that a person allowed the start past a cost limit.
	AllowCost bool
	// Check, when set, runs in the transaction of the start before anything is
	// looked up, one start of the kind and repository at a time; an error
	// refuses the start.
	Check func(ctx context.Context, tx Tx, repo string) error
	// Lines is the lines of the request, nil for none.
	Lines []string
	// Owner is the user the task belongs to, whose workers take its sessions;
	// empty leaves it to the policy.
	Owner string
	// Offered is that of the request of a triage.
	Offered []int
}

// errCauseTaken says that the number of a new task is the cause of another one.
var errCauseTaken = errors.New("store: the cause is taken")

// StartTask starts a task in one transaction: it takes a number, appends the
// event that requests it and writes its row. It returns the task and whether
// it was started now; else it is the one the cause had already. The repository
// is written as a user was granted it, if one was.
func (s *Store) StartTask(ctx context.Context, task NewTask) (ItemRef, bool, error) {
	if !repoPattern.MatchString(task.Repo) {
		return ItemRef{}, false, fmt.Errorf("store: %q is not a repository (owner/name)", task.Repo)
	}
	if task.Flow == "" || task.Version < 1 || task.Requested == "" || task.StepNew == "" {
		return ItemRef{}, false, errors.New("store: a task needs a flow, its version, an event and a first step")
	}
	for {
		ref, started, err := s.startTask(ctx, task)
		// Someone gave the number as a cause: the next one.
		if errors.Is(err, errCauseTaken) {
			continue
		}
		return ref, started, err
	}
}

func (s *Store) startTask(ctx context.Context, task NewTask) (ref ItemRef, started bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		ref, started = ItemRef{Kind: KindTask}, false
		err := tx.QueryRow(ctx, `SELECT repo FROM user_repos WHERE lower(repo) = lower($1) ORDER BY repo = $1 DESC, repo LIMIT 1`,
			task.Repo).Scan(&ref.Repo)
		if errors.Is(err, pgx.ErrNoRows) {
			ref.Repo = task.Repo
		} else if err != nil {
			return err
		}
		// One start of a kind and repository at a time, so the check below holds.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
			"task:"+ref.Repo+"/"+task.Flow); err != nil {
			return err
		}
		if err := s.refuseRemoved(ctx, tx, ref.Repo); err != nil {
			return err
		}
		if task.Check != nil {
			if err := task.Check(ctx, tx, ref.Repo); err != nil {
				return err
			}
		}
		key := func(cause string) string { return "task/" + ref.Repo + "/" + task.Flow + "/" + cause }
		if task.Cause != "" {
			err = tx.QueryRow(ctx, `SELECT item_number FROM events WHERE source = $1 AND key = $2`,
				SourceDispatcher, key(task.Cause)).Scan(&ref.Number)
		} else {
			ended := task.Ended
			if ended == nil {
				ended = []string{}
			}
			err = tx.QueryRow(ctx, `
				SELECT i.number FROM items i WHERE i.repo = $1 AND i.kind = $2 AND i.flow_name = $3 AND i.step <> ALL($4)
					AND (NOT $5 OR EXISTS (SELECT 1 FROM events e WHERE e.item_repo = i.repo AND e.item_kind = i.kind
						AND e.item_number = i.number AND e.type = $6 AND e.payload->>'input' = $7))
				ORDER BY i.number LIMIT 1`, ref.Repo, KindTask, task.Flow, ended, task.PerInput, task.Requested, task.Input).Scan(&ref.Number)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nextval('task_numbers')`).Scan(&ref.Number); err != nil {
			return err
		}
		cause := task.Cause
		if cause == "" {
			cause = strconv.Itoa(ref.Number)
		}
		payload, err := json.Marshal(struct {
			Kind      string          `json:"kind"`
			Cause     string          `json:"cause"`
			Input     string          `json:"input,omitempty"`
			Needs     []string        `json:"needs,omitempty"`
			Ref       string          `json:"ref,omitempty"`
			Given     json.RawMessage `json:"given,omitempty"`
			Base      string          `json:"base,omitempty"`
			Limit     int             `json:"limit,omitempty"`
			AllowCost bool            `json:"allow_cost,omitempty"`
			Answers   json.RawMessage `json:"answers,omitempty"`
			Lines     []string        `json:"lines,omitempty"`
			Offered   []int           `json:"offered,omitempty"`
		}{task.Flow, cause, task.Input, task.Needs, task.Ref, task.Given, task.Base, task.Limit, task.AllowCost, task.Answers, task.Lines, task.Offered})
		if err != nil {
			return err
		}
		_, duplicate, err := s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: key(cause), Type: task.Requested, Item: &ref, Payload: payload,
		})
		if err != nil {
			return err
		}
		if duplicate {
			return errCauseTaken
		}
		started = true
		return s.PutItem(ctx, tx, Item{Ref: ref, FlowName: task.Flow, FlowVersion: task.Version, Step: task.StepNew, Owner: task.Owner})
	})
	if err != nil {
		return ItemRef{}, false, err
	}
	return ref, started, nil
}

// OpenTask is a task that has not ended.
type OpenTask struct {
	Ref ItemRef
	// Cause is that of its request.
	Cause string
}

// OpenTasks returns the tasks of a flow in a repository that are in none of
// the ended steps, the oldest first. requested is the type of the event that
// started them.
func (s *Store) OpenTasks(ctx context.Context, repo, flowName, requested string, ended []string) ([]OpenTask, error) {
	var tasks []OpenTask
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT i.repo, i.number, coalesce(e.payload->>'cause', '') FROM items i
			JOIN events e ON e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number AND e.type = $4
			WHERE lower(i.repo) = lower($1) AND i.kind = $2 AND i.flow_name = $3 AND i.step <> ALL($5)
			ORDER BY i.number`, repo, KindTask, flowName, requested, ended)
		if err != nil {
			return err
		}
		tasks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (OpenTask, error) {
			t := OpenTask{Ref: ItemRef{Kind: KindTask}}
			err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Cause)
			return t, err
		})
		return err
	})
	return tasks, err
}

// CauseTask is a task with its cause and what it used.
type CauseTask struct {
	Ref   ItemRef
	Cause string
	Step  string
	// Sessions is the number of sessions that count, Requested the position of
	// the event that started it.
	Sessions  int
	Requested int64
}

// CauseTasks returns every task of a flow in a repository whose cause starts
// with prefix, the oldest first. requested is the type of the event that
// started them.
func (s *Store) CauseTasks(ctx context.Context, repo, flowName, requested, prefix string) ([]CauseTask, error) {
	var tasks []CauseTask
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT i.repo, i.number, coalesce(e.payload->>'cause', ''), i.step, i.sessions_used, e.position FROM items i
			JOIN events e ON e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number AND e.type = $4
			WHERE lower(i.repo) = lower($1) AND i.kind = $2 AND i.flow_name = $3
				AND starts_with(coalesce(e.payload->>'cause', ''), $5::text)
			ORDER BY i.number`, repo, KindTask, flowName, requested, prefix)
		if err != nil {
			return err
		}
		tasks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CauseTask, error) {
			t := CauseTask{Ref: ItemRef{Kind: KindTask}}
			err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Cause, &t.Step, &t.Sessions, &t.Requested)
			return t, err
		})
		return err
	})
	return tasks, err
}

// UncheckedTask is a task that ended and whose check is not in the log, with
// the payload of its request.
type UncheckedTask struct {
	Ref     ItemRef
	Request json.RawMessage
}

// UncheckedTasks returns the tasks of a flow that are in the step and have no
// event of the dispatcher whose key is keyPrefix and the task, the oldest
// first. requested is the type of the event that started them.
func (s *Store) UncheckedTasks(ctx context.Context, flowName, requested, step, keyPrefix string) ([]UncheckedTask, error) {
	var tasks []UncheckedTask
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT i.repo, i.number, e.payload FROM items i
			JOIN events e ON e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number AND e.type = $3
			WHERE i.kind = $1 AND i.flow_name = $2 AND i.step = $4 AND NOT EXISTS (
				SELECT 1 FROM events f WHERE f.source = $5 AND f.key = $6::text || i.repo || '#task-' || i.number::text)
			ORDER BY i.number`, KindTask, flowName, requested, step, SourceDispatcher, keyPrefix)
		if err != nil {
			return err
		}
		tasks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (UncheckedTask, error) {
			t := UncheckedTask{Ref: ItemRef{Kind: KindTask}}
			err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Request)
			return t, err
		})
		return err
	})
	return tasks, err
}
