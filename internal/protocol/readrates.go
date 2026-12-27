package protocol

// ReadReportRates are the rates of a period; a rate without data is null.
type ReadReportRates struct {
	FirstRoundReviews       int      `json:"first_round_reviews"`
	FirstRoundApprovals     int      `json:"first_round_approvals"`
	FirstRoundApprovalShare *float64 `json:"first_round_approval_share"`
	ReviewRoundsPerItem     *float64 `json:"review_rounds_per_item"`
	// NewFindings is null when no item was merged.
	NewFindings          []ReadReportKind `json:"new_findings_per_merged_item"`
	HandoverRate         *float64         `json:"handover_rate"`
	HandoverCodes        []ReadReportCode `json:"handover_codes"`
	FaultsPerMergedItem  *float64         `json:"faults_per_merged_item"`
	CostPerMergedItemUSD *float64         `json:"cost_usd_per_merged_item"`
	CostSessions         ReadCoverage     `json:"cost_per_merged_item_coverage"`
	// ConflictsPerMerged is null when no item was merged.
	ConflictsPerMerged *float64 `json:"conflicts_per_merged_item"`
}

// ReadReportKind is the new findings of one kind per merged item.
type ReadReportKind struct {
	Kind          FindingKind `json:"kind"`
	PerMergedItem float64     `json:"findings_per_merged_item"`
}

// ReadReportCode is how often handovers had a code; "unknown" is that of a
// handover from before there were codes.
type ReadReportCode struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// ReadCoverage is the number of ended sessions a cost is known for, of all of
// them.
type ReadCoverage struct {
	Known    int `json:"known_sessions"`
	Sessions int `json:"sessions"`
}
