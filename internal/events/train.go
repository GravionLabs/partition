package events

// Types of the events of a merge train (docs/flow.md#merge-train). They are of
// no item; the outcomes of the items stay those of a merge.
const (
	// TrainCreated records a build of a train.
	TrainCreated = "train.created"
	// TrainPassed records that the checks of a build passed.
	TrainPassed = "train.passed"
	// TrainFailed records that the checks of a build failed twice, or that the
	// base does not have the tree that was tested.
	TrainFailed = "train.failed"
	// TrainMerged records that all pull requests of a build are merged.
	TrainMerged = "train.merged"
)

// Train is the payload of the events of a merge train.
type Train struct {
	Repo   string   `json:"repo"`
	Base   string   `json:"base"`
	Train  int      `json:"train"`
	Pulls  []int    `json:"pulls,omitempty"`
	Commit string   `json:"commit,omitempty"`
	Checks []string `json:"checks,omitempty"`
	// Flaky says that the checks passed only when they were repeated.
	Flaky bool `json:"flaky,omitempty"`
	// Mismatch says that the tree of the base is not the tree that was tested.
	Mismatch bool `json:"mismatch,omitempty"`
	// Waited is, of a train.created that starts a departure, how many seconds
	// each pull request in Pulls waited for it, in their order.
	Waited []int64 `json:"waited,omitempty"`
}

// TrainChecks is how the checks of a build of a train stand.
type TrainChecks struct {
	// Done says that every run has ended.
	Done  bool
	Green bool
	// Failed names the runs that failed.
	Failed []string
	// URL is that of the run of CI, of a failed one if there is one; empty
	// before a run is there.
	URL string
}
