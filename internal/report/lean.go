package report

import (
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

// LeanFigures compare the sessions started with the setting lean_sessions with
// those started without it. They are of the ended sessions of issues that
// started in the period. A figure that is not known is nil, never zero.
type LeanFigures struct {
	// Roles are the sessions by role, since the cost differs by role.
	Roles []LeanRole `json:"roles"`
	// With and Without are the items whose sessions all ran with the setting,
	// or all without it; MixedItems those with sessions of both.
	With       LeanItems `json:"items_with"`
	Without    LeanItems `json:"items_without"`
	MixedItems int       `json:"mixed_items"`
	// UnknownSessions reported no usage, so it is not known how they were
	// started; no other figure counts them.
	UnknownSessions int `json:"unknown_sessions"`
}

// LeanRole are the sessions of one role, with and without the setting.
type LeanRole struct {
	Role    string       `json:"role"`
	With    LeanSessions `json:"with"`
	Without LeanSessions `json:"without"`
}

// LeanSessions are sessions and their mean cost, of those whose cost is known.
type LeanSessions struct {
	Sessions    int      `json:"sessions"`
	WithoutCost int      `json:"sessions_without_cost"`
	MeanCostUSD *float64 `json:"mean_cost_usd"`

	cost Cost
}

// LeanItems are items and how many of them were handed over in the period.
type LeanItems struct {
	Items        int      `json:"items"`
	HandedOver   int      `json:"handed_over"`
	HandoverRate *float64 `json:"handover_rate"`
}

// leanFigures is nil when no session ran with the setting.
func leanFigures(sessions []itemSession, items []Item) *LeanFigures {
	var out LeanFigures
	roles := map[string]*LeanRole{}
	seen := map[string]bool{}
	// with and without say which kinds of session an item had.
	with, without := map[store.ItemRef]bool{}, map[store.ItemRef]bool{}
	for _, s := range sessions {
		if s.Usage == nil {
			out.UnknownSessions++
			continue
		}
		r := roles[s.Role]
		if r == nil {
			r = &LeanRole{Role: s.Role}
			roles[s.Role], seen[s.Role] = r, true
		}
		side, had := &r.Without, without
		if s.Usage.LeanSessions {
			side, had = &r.With, with
		}
		side.Sessions++
		side.cost.add(s.SessionRecord)
		had[s.Item] = true
	}
	if len(with) == 0 {
		return nil
	}
	mean := func(s *LeanSessions) {
		s.WithoutCost = s.cost.Unknown
		if s.cost.USD != nil {
			s.MeanCostUSD = share(*s.cost.USD, s.cost.known)
		}
	}
	for _, role := range rolesOf(seen) {
		r := roles[role]
		mean(&r.With)
		mean(&r.Without)
		out.Roles = append(out.Roles, *r)
	}
	for _, i := range items {
		ref := store.ItemRef{Repo: i.Repo, Number: i.Number, Kind: store.KindIssue}
		side := &out.With
		switch {
		case !i.inWork():
			continue
		case with[ref] && without[ref]:
			out.MixedItems++
			continue
		case without[ref]:
			side = &out.Without
		case !with[ref]:
			continue
		}
		side.Items++
		if i.handovers > 0 {
			side.HandedOver++
		}
	}
	for _, side := range []*LeanItems{&out.With, &out.Without} {
		side.HandoverRate = share(float64(side.HandedOver), side.Items)
	}
	return &out
}

// sessionMarkdown writes the tables of the sessions.
func (r Report) sessionMarkdown(b *strings.Builder) {
	r.commandMarkdown(b)
	r.Lean.markdown(b)
}

// markdown writes the two tables of the comparison; nothing for nil.
func (l *LeanFigures) markdown(b *strings.Builder) {
	if l == nil {
		return
	}
	money := func(f *float64) string { return fmt.Sprintf("$%.2f", *f) }
	b.WriteString("\n| Lean sessions, per role | Sessions with | Mean cost with | Sessions without | Mean cost without |\n" +
		"| :-- | --: | --: | --: | --: |\n")
	for _, r := range l.Roles {
		fmt.Fprintf(b, "| %s | %d | %s | %d | %s |\n", cell(r.Role),
			r.With.Sessions, covered(known(r.With.MeanCostUSD, money), r.With.WithoutCost),
			r.Without.Sessions, covered(known(r.Without.MeanCostUSD, money), r.Without.WithoutCost))
	}
	b.WriteString("\n| Lean sessions, per item | Items | Handed over | Handover rate |\n| :-- | --: | --: | --: |\n")
	rate := func(f *float64) string { return percent(f) }
	for _, side := range []struct {
		name string
		LeanItems
	}{{"All sessions with", l.With}, {"All sessions without", l.Without}} {
		fmt.Fprintf(b, "| %s | %d | %d | %s |\n", side.name, side.Items, side.HandedOver, known(side.HandoverRate, rate))
	}
	fmt.Fprintf(b, "\nItems with sessions of both: %d. Sessions of which it is not known: %d.\n", l.MixedItems, l.UnknownSessions)
}
