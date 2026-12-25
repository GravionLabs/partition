package report

import (
	"cmp"
	"maps"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Rates are derived from the figures of a period. A rate that has no data is
// nil, never zero.
type Rates struct {
	// FirstRoundReviews are the ended reviews that started in the period and
	// were the first of their item to give a verdict, FirstRoundApprovals
	// those of them that approved, as in the groups by model.
	FirstRoundReviews       int      `json:"first_round_reviews"`
	FirstRoundApprovals     int      `json:"first_round_approvals"`
	FirstRoundApprovalShare *float64 `json:"first_round_approval_share"`
	// ReviewRoundsPerItem and HandoverRate are of the items in work in the
	// period, as in the groups by flow version.
	ReviewRoundsPerItem *float64 `json:"review_rounds_per_item"`
	// NewFindings are the kinds found in the period with their new findings
	// per merged item; nil when no item was merged.
	NewFindings  []KindRate `json:"new_findings_per_merged_item"`
	HandoverRate *float64   `json:"handover_rate"`
	// HandoverCodes count the handovers of the period by code, the most
	// frequent first.
	HandoverCodes       []CodeCount `json:"handover_codes"`
	FaultsPerMergedItem *float64    `json:"faults_per_merged_item"`
	// CostPerMergedItemUSD and CostSessions are those a comparison shows.
	CostPerMergedItemUSD *float64 `json:"cost_usd_per_merged_item"`
	CostSessions         Coverage `json:"cost_per_merged_item_coverage"`
}

// KindRate is the new findings of one kind per merged item.
type KindRate struct {
	Kind          protocol.FindingKind `json:"kind"`
	PerMergedItem float64              `json:"findings_per_merged_item"`
}

// CodeCount is how often handovers had a code.
type CodeCount struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// inWork says whether the item was in work in the period: every item but the
// ones merged before it.
func (i Item) inWork() bool {
	return i.inPeriod || (i.Outcome != Merged && i.Outcome != MergedByHand)
}

func rates(r Report) Rates {
	out := Rates{HandoverCodes: []CodeCount{}, FaultsPerMergedItem: r.Defects.PerMergedItem}
	for _, s := range r.grouped.sessions {
		if s.Role != flow.RoleReview || !s.firstRound {
			continue
		}
		out.FirstRoundReviews++
		if s.approved {
			out.FirstRoundApprovals++
		}
	}
	out.FirstRoundApprovalShare = share(float64(out.FirstRoundApprovals), out.FirstRoundReviews)

	items, rounds, handedOver, merged := 0, 0, 0, 0
	codes := map[string]int{}
	for _, i := range r.Items {
		for _, code := range i.codes {
			codes[code]++
		}
		if !i.inWork() {
			continue
		}
		items++
		rounds += i.ReviewRounds
		if i.handovers > 0 {
			handedOver++
		}
		if i.Outcome == Merged || i.Outcome == MergedByHand {
			merged++
		}
	}
	out.ReviewRoundsPerItem, out.HandoverRate = share(float64(rounds), items), share(float64(handedOver), items)
	if merged > 0 {
		out.NewFindings = []KindRate{}
		for _, k := range r.Findings.Kinds {
			if k.PerMergedItem != nil {
				out.NewFindings = append(out.NewFindings, KindRate{Kind: k.Kind, PerMergedItem: *k.PerMergedItem})
			}
		}
	}
	for _, code := range slices.Sorted(maps.Keys(codes)) {
		out.HandoverCodes = append(out.HandoverCodes, CodeCount{Code: code, Count: codes[code]})
	}
	slices.SortStableFunc(out.HandoverCodes, func(a, b CodeCount) int { return cmp.Compare(b.Count, a.Count) })

	compared := side(r)
	out.CostPerMergedItemUSD = compared.CostPerItemUSD
	if compared.CostPerItemSessions != nil {
		out.CostSessions = *compared.CostPerItemSessions
	}
	return out
}
