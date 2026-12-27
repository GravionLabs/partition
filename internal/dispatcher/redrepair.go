// The repair of a red base (docs/queue.md#the-repair-of-a-red-base): the answer
// of the task of a red base and of a repair session for it may name the issue,
// which is recorded for the red phase in the transaction of its decision.

package dispatcher

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// nameRepair records the issue that the result of a session names as the repair
// of the red base of its repository. item still has the state before the
// decision. An issue of another repository is refused, and nothing is recorded
// for a base that is not red or a task or repair session of a red phase that is
// over.
func (r *Reactor) nameRepair(ctx context.Context, tx store.Tx, f flow.Flow, item *store.Item, ev *store.Event) error {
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
	number, ok := repairIssue(p.Result.Issue, item.Ref.Repo)
	if !ok {
		r.log.Warn("the named repair of a red base is refused: not an issue of the repository", "item", item.Ref.String())
		return nil
	}
	phase, err := r.store.RedPhaseTx(ctx, tx, item.Ref.Repo)
	if err != nil || phase == "" {
		return err
	}
	via := flow.RoleRepair
	if task {
		via = flow.KindRedBase
		cause, err := r.store.TaskCauseTx(ctx, tx, item.Ref)
		if err != nil {
			return err
		}
		// A task a person started is for no red phase and so for this one.
		if strings.Contains(cause, "#0/"+events.BaseRed+"/") && cause != phase {
			return nil
		}
	} else {
		over, err := r.store.BaseGreenSinceRepairTx(ctx, tx, item.Ref)
		if err != nil || over {
			return err
		}
	}
	return r.store.NameRepairTx(ctx, tx, store.BaseRepairSpec{
		Repo: item.Ref.Repo, Number: number, Phase: phase, Via: via, By: item.Ref.String(),
		Key: strconv.FormatInt(ev.Position, 10),
	})
}

// repairIssue reads "#12", "owner/repo#12" or 12 as an issue of repo.
func repairIssue(value any, repo string) (int, bool) {
	var number int
	switch v := value.(type) {
	case float64:
		if v != float64(int32(v)) {
			return 0, false
		}
		number = int(v)
	case string:
		of, digits, found := strings.Cut(strings.TrimSpace(v), "#")
		if !found {
			of, digits = "", of
		}
		if of != "" && !strings.EqualFold(of, repo) {
			return 0, false
		}
		n, err := strconv.ParseInt(digits, 10, 32)
		if err != nil {
			return 0, false
		}
		number = int(n)
	}
	return number, number > 0
}
