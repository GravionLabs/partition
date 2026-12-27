package protocol

// The settings of a worker that the store holds (ADR 0010) and what the worker
// says about them.

// Share is how many slots are kept for one repository.
type Share struct {
	// Repo is owner/repo, compared without case.
	Repo  string `yaml:"repo" json:"repo"`
	Slots int    `yaml:"slots" json:"slots"`
}

// WorkerValues are the keys of worker.yaml that may be in the store. A nil
// value is not set.
type WorkerValues struct {
	Slots *int `yaml:"slots,omitempty" json:"slots,omitempty"`
	// Shares that are set and empty divide nothing.
	Shares *[]Share `yaml:"shares,omitempty" json:"shares,omitempty"`
	Lend   *bool    `yaml:"lend,omitempty" json:"lend,omitempty"`
	// TimeLimit and Grace are Go durations, "30m".
	TimeLimit *string `yaml:"time_limit,omitempty" json:"time_limit,omitempty"`
	Grace     *string `yaml:"grace,omitempty" json:"grace,omitempty"`
	// Repositories and WorktreeDir are relative: the first to the root of the
	// worker, the second to a clone.
	Repositories *string `yaml:"repositories,omitempty" json:"repositories,omitempty"`
	WorktreeDir  *string `yaml:"worktree_dir,omitempty" json:"worktree_dir,omitempty"`
	// Tiers is the model and effort of a tier, by harness and tier.
	Tiers map[string]map[string]TierValues `yaml:"tiers,omitempty" json:"tiers,omitempty"`
}

// TierValues are what the store may say about one tier of a harness. An empty
// value is not set. The arguments and the command of a harness are not among
// them.
type TierValues struct {
	Model  string `yaml:"model,omitempty" json:"model,omitempty"`
	Effort string `yaml:"effort,omitempty" json:"effort,omitempty"`
}

// SentSettings are the values that hold for a worker, as the answers of
// register, pull and heartbeat carry them.
type SentSettings struct {
	// Revision changes with the values; 0 is that of a worker whose settings
	// were never changed.
	Revision int64 `json:"revision"`
	WorkerValues
}

// MaxReasonLength bounds the reason of a refused setting, in characters.
const MaxReasonLength = 200

// RefusedSetting is a key a worker did not apply, and why.
type RefusedSetting struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}
