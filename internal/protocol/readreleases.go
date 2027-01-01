// What the state says of a release.

package protocol

import "time"

// ReadMilestone is the milestone of a release.
type ReadMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// ReadRelease is a release of the state.
type ReadRelease struct {
	// Milestone is the one that started the release; absent for a start by a
	// person. Left are its issues that are not in the candidate.
	Milestone *ReadMilestone `json:"milestone,omitempty"`
	Left      []string       `json:"left,omitempty"`
	Repo      string         `json:"repo"`
	Number    int            `json:"number"`
	User      string         `json:"user"`
	Step      string         `json:"step"`
	// Open says that the release has not ended.
	Open bool `json:"open"`
	// Commit is the one the release took, Items are the issues it holds.
	Commit string `json:"commit,omitempty"`
	Items  []int  `json:"items"`
	// Candidate is absent before there is one.
	Candidate *ReadCandidate `json:"candidate,omitempty"`
	// RunURL links the run that builds or built the candidate and, after the
	// merge, the release run once one is seen.
	RunURL string `json:"run_url,omitempty"`
	// Pull is the pull request of an open release into the default branch,
	// while there is one that is not merged.
	Pull int `json:"pull,omitempty"`
	// Waiting says what an open release waits for; NeedsPerson that only a
	// person brings it on.
	Waiting     string `json:"waiting,omitempty"`
	NeedsPerson bool   `json:"needs_person,omitempty"`
	// Reason says why an ended release ended.
	Reason string `json:"reason,omitempty"`
	// EndedAt is when an ended release ended.
	EndedAt *time.Time `json:"ended_at,omitempty"`
	// ReleasedVersion is the version the release run of a released release
	// published, where it is known; that of the candidate can be another one.
	ReleasedVersion string `json:"released_version,omitempty"`
	// Commands are the names of the commands of partition release that apply
	// to an open release now: approve, continue and stop.
	Commands []string `json:"commands,omitempty"`
	// Deployment is that of a released release a worker deploys.
	Deployment *ReadDeployment `json:"deployment,omitempty"`
}

// ReadDeployment is the deployment of a release.
type ReadDeployment struct {
	// State is waiting, running, succeeded, failed or superseded; a failed one
	// asks a person.
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
	Worker  string `json:"worker,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// ReadCandidate is what a release tries and releases.
type ReadCandidate struct {
	Commit  string `json:"commit"`
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
}
