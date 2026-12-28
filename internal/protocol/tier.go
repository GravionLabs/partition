package protocol

// The tiers a line Tier: of an issue may name. A worker maps a tier to a model
// and an effort; a policy may name others.
const (
	TierFast     = "fast"
	TierStandard = "standard"
	TierStrong   = "strong"
)
