// The merge trains of the read side (docs/read.md#merge-trains).

package protocol

// The states of a merge train.
const (
	TrainWaiting  = "waiting"
	TrainBuilding = "building"
	TrainTesting  = "testing"
	TrainMerging  = "merging"
)

// ReadTrain is a merge train that runs, or the pull requests of a base that
// wait for the next one.
type ReadTrain struct {
	Repo string `json:"repo"`
	Base string `json:"base"`
	// Number is that of the train that runs, absent for those that wait.
	Number int    `json:"number,omitempty"`
	State  string `json:"state"`
	Pulls  []int  `json:"pulls"`
	// CIURL is the run of CI of the train, absent before there is one.
	CIURL string `json:"ci_url,omitempty"`
}

// ReadItemTrain is where an item stands with the merge trains of its base.
type ReadItemTrain struct {
	// Base is the base of the train, absent when no train has said anything.
	Base string `json:"base,omitempty"`
	// Number is that of the train it is on or left, absent for none.
	Number int `json:"number,omitempty"`
	// State is that of the train it is on or waits for; absent when it is on
	// none.
	State string `json:"state,omitempty"`
	// Reason is why it waits, or why it is on none, as the train said it.
	Reason string `json:"reason,omitempty"`
	CIURL  string `json:"ci_url,omitempty"`
}
