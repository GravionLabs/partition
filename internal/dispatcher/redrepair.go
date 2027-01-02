// The repair of a red base (docs/queue.md#the-repair-of-a-red-base): the answer
// of the task of a red base and of a repair session for it may name the issue,
// which is recorded for the red phase in the transaction of its decision.

package dispatcher

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// repairNames records which issue repairs a red base, for the loop: each name is
// in the transaction of the decision or the write that it comes from.
type repairNames struct {
	store repairNameStore
	log   *slog.Logger
}

// repairNameStore is what the names of repairs need of the store.
type repairNameStore interface {
	// RedPhaseTx returns the current red phase of the repository, empty
	// without one.
	RedPhaseTx(ctx context.Context, tx store.Tx, repo string) (string, error)
	TaskCauseTx(ctx context.Context, tx store.Tx, task store.ItemRef) (string, error)
	BaseGreenSinceRepairTx(ctx context.Context, tx store.Tx, item store.ItemRef) (bool, error)
	NameRepairTx(ctx context.Context, tx store.Tx, spec store.BaseRepairSpec) error
}

// ofResult records the issue that the result of a session names as the repair
// of the red base of its repository. item still has the state before the
// decision. An issue of another repository is refused, and nothing is recorded
// for a base that is not red or a task or repair session of a red phase that is
// over.
func (r repairNames) ofResult(ctx context.Context, tx store.Tx, f flow.Flow, item *store.Item, ev *store.Event) error {
	task := f.Name() == flow.KindRedBase
	if !task && !flow.RepairsBase(item.State) {
		return nil
	}
	var p struct {
		Outcome string `json:"outcome"`
		Result  struct {
			Issue any `json:"repair_issue"`
		} `json:"result"`
	}
	if json.Unmarshal(ev.Payload, &p) != nil || p.Outcome != "succeeded" || p.Result.Issue == nil {
		return nil
	}
	number, ok := flow.NamedIssue(p.Result.Issue, item.Ref.Repo)
	if !ok {
		r.log.Warn("the named repair of a red base is refused: not an issue of the repository", "item", item.Ref.String())
		return nil
	}
	if !task {
		return r.ofSession(ctx, tx, item.Ref, number, ev.Position)
	}
	phase, err := r.store.RedPhaseTx(ctx, tx, item.Ref.Repo)
	if err != nil || phase == "" {
		return err
	}
	cause, err := r.store.TaskCauseTx(ctx, tx, item.Ref)
	if err != nil {
		return err
	}
	// A task a person started is for no red phase and so for this one.
	if strings.Contains(cause, "#0/"+events.BaseRed+"/") && cause != phase {
		return nil
	}
	return r.store.NameRepairTx(ctx, tx, store.BaseRepairSpec{
		Repo: item.Ref.Repo, Number: number, Phase: phase, Via: flow.KindRedBase, By: item.Ref.String(),
		Key: strconv.FormatInt(ev.Position, 10),
	})
}

// ofSession records the issue as the repair of the red base that the last
// repair session of the item looked at, unless that red phase is over. position
// is that of the event that names it.
func (r repairNames) ofSession(ctx context.Context, tx store.Tx, item store.ItemRef, number int, position int64) error {
	phase, err := r.store.RedPhaseTx(ctx, tx, item.Repo)
	if err != nil || phase == "" {
		return err
	}
	over, err := r.store.BaseGreenSinceRepairTx(ctx, tx, item)
	if err != nil || over {
		return err
	}
	return r.store.NameRepairTx(ctx, tx, store.BaseRepairSpec{
		Repo: item.Repo, Number: number, Phase: phase, Via: flow.RoleRepair, By: item.String(),
		Key: strconv.FormatInt(position, 10),
	})
}
