package report

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheLeanFiguresTellSessionsAndItemsApart(t *testing.T) {
	session := func(item int, lean bool, cost float64) itemSession {
		usage := &protocol.Usage{LeanSessions: lean}
		if cost >= 0 {
			usage.CostUSD = &cost
		}
		return itemSession{SessionRecord: store.SessionRecord{
			Item: store.ItemRef{Repo: repo, Number: item, Kind: store.KindIssue}, Role: flow.RoleImplement, Usage: usage,
		}}
	}
	unknown := session(1, false, 1)
	unknown.Usage = nil
	sessions := []itemSession{
		session(1, true, 1), session(1, true, -1), unknown,
		session(2, false, 4), session(3, true, 2), session(3, false, 2),
	}
	items := []Item{
		{Repo: repo, Number: 1, Outcome: HandedOver, handovers: 1},
		{Repo: repo, Number: 2, Outcome: Open},
		{Repo: repo, Number: 3, Outcome: Open, handovers: 1},
	}

	got := leanFigures(sessions, items)
	want := `{"roles":[{"role":"implement",` +
		`"with":{"sessions":3,"sessions_without_cost":1,"mean_cost_usd":1.5},` +
		`"without":{"sessions":2,"sessions_without_cost":0,"mean_cost_usd":3}}],` +
		`"items_with":{"items":1,"handed_over":1,"handover_rate":1},` +
		`"items_without":{"items":1,"handed_over":0,"handover_rate":0},` +
		`"mixed_items":1,"unknown_sessions":1}`
	if s := encoded(t, got); s != want {
		t.Errorf("figures: %s", s)
	}
	var b strings.Builder
	got.markdown(&b)
	if !strings.Contains(b.String(), "| implement | 3 | $1.50 (1 unknown) | 2 | $3.00 |") {
		t.Errorf("report:\n%s", b.String())
	}
}

func TestAPeriodWithoutALeanSessionHasNoLeanFigures(t *testing.T) {
	sessions := []itemSession{{SessionRecord: store.SessionRecord{Usage: &protocol.Usage{}}}}
	if got := leanFigures(sessions, nil); got != nil {
		t.Errorf("%+v", got)
	}
}
