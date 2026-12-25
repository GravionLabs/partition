// The release pull request and the approval (ADR 0008): the branch of a
// candidate goes into the default branch, a person approves it and the release
// merges exactly that commit.

package flow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Waits of a release pull request.
const (
	// ReleaseChecksWait is the time between two reads of a pull request whose
	// checks are not done.
	ReleaseChecksWait = time.Minute
	// ReleasePullWait is the time between two reads of one that waits for a
	// person.
	ReleasePullWait = 2 * time.Minute
)

// Why a release asks a person about its pull request, ReleaseState.Asks.
const (
	// AsksChecks: the checks failed.
	AsksChecks = "checks"
	// AsksMain: the default branch holds changes the candidate has not.
	AsksMain = "main"
	// AsksHead: the pull request has another head than the candidate.
	AsksHead = "head"
	// AsksRefused: GitHub refused the merge; the approval holds.
	AsksRefused = "refused"
	// AsksBranch: GitHub refused the branch.
	AsksBranch = "branch"
	// AsksPerson: the release changes workflow files, so a person merges it.
	AsksPerson = "person"
)

// ReleaseApproval is the payload of EventReleaseApprove.
type ReleaseApproval struct {
	User string `json:"user"`
	// Commit is that of the approved candidate.
	Commit string `json:"commit"`
}

// ReleaseOpened is the answer to ActionOpenRelease.
type ReleaseOpened struct {
	// Left are the issues of the milestone of the release that are not in the
	// candidate, as #<n> or owner/repo#<n>.
	Left    []string `json:"left,omitempty"`
	Request int64    `json:"request"`
	Branch  string   `json:"branch"`
	Pull    int      `json:"pull,omitempty"`
	URL     string   `json:"url,omitempty"`
	// Refused says why GitHub does not let partition create the branch.
	Refused string `json:"refused,omitempty"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
}

// ReleaseRead is the answer to ActionReadRelease and ActionMergeRelease.
type ReleaseRead struct {
	Request int64 `json:"request"`
	Pull    int   `json:"pull"`
	// Head is that of the pull request; Merged and Closed say what became of
	// it.
	Head   string `json:"head,omitempty"`
	Merged bool   `json:"merged,omitempty"`
	Closed bool   `json:"closed,omitempty"`
	// Checks is success or failure as for a base, empty while they are not
	// done.
	Checks string `json:"checks,omitempty"`
	// Changed says that <candidate>...<default branch> lists a file, Contained
	// that the default branch has the commit of the candidate.
	Changed   bool `json:"changed,omitempty"`
	Contained bool `json:"contained,omitempty"`
	// Workflows says that the candidate changes workflow files.
	Workflows bool `json:"workflows,omitempty"`
	// Refused says why the merge call failed.
	Refused string `json:"refused,omitempty"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
	// MergeCommit and MergedAt are those of a merged pull request.
	MergeCommit string    `json:"merge_commit,omitempty"`
	MergedAt    time.Time `json:"merged_at,omitzero"`
}

// Name is what an approval names a candidate by: its version, or without one
// its commit.
func (c Candidate) Name() string {
	if c.Version != "" {
		return c.Version
	}
	return c.Commit
}

// prepare makes the branch and the pull request of the candidate.
func (r Release) prepare(item Item, ev Event, st ReleaseState) Decision {
	st.Branch = fmt.Sprintf("partition/release-%d-%d", item.Number, st.Earlier+1)
	st.Pull, st.PullURL, st.Asks, st.Next = 0, "", "", time.Time{}
	st.Waiting = "the pull request into the default branch"
	return r.to(item, ev, st, StepPreparing, "", Action{Kind: ActionOpenRelease, Name: st.Branch, Head: st.Commit})
}

// read leaves the release in a step and reads its pull request again after a
// wait; without one it tries to open it.
func (r Release) read(item Item, ev Event, st ReleaseState, step, reason string, after time.Duration) Decision {
	st.Next = ev.Time.Add(after).UTC()
	return r.to(item, ev, st, step, reason, Action{Kind: ActionTimer, Name: TimerPull, At: st.Next})
}

// merge asks for the merge of the approved commit.
func (r Release) merge(item Item, ev Event, st ReleaseState) Decision {
	st.Asks, st.Next = "", time.Time{}
	st.Waiting = "the merge of " + st.PullURL
	return r.to(item, ev, st, StepMerging, "", Action{Kind: ActionMergeRelease, Pull: st.Pull, Head: st.Commit, Method: "merge"})
}

// closeAction closes the pull request of the branch with the reason, when it is
// open, and deletes the branch.
func closeAction(st ReleaseState, reason string) Action {
	return Action{Kind: ActionCloseRelease, Name: st.Branch, Reason: reason}
}

// approve takes the approval of a person for the candidate that waits.
func (r Release) approve(item Item, ev Event, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	var a ReleaseApproval
	if err := json.Unmarshal(ev.Payload, &a); err != nil || st.Candidate == nil || a.Commit != st.Candidate.Commit {
		return stay
	}
	switch {
	case item.Step == StepApproval:
		st.Approved, st.ApprovedBy = a.Commit, a.User
		return r.merge(item, ev, st)
	case item.Step == StepPreparing:
		// The checks run again since the person looked.
		st.Approved, st.ApprovedBy = a.Commit, a.User
		return r.to(item, ev, st, StepPreparing, "")
	case item.Step == StepAsking && st.Asks == AsksFaults:
		st.Approved, st.ApprovedBy, st.Asks = a.Commit, a.User, ""
		return r.passed(item, ev, st)
	}
	return stay
}

// pullRequest follows the branch and the pull request of a release, in the
// steps preparing, approval, merging and asking.
func (r Release) pullRequest(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		// Only the last timer counts, so one read follows another.
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerPull ||
			item.Step == StepMerging || !timer.At.Equal(st.Next) {
			return stay
		}
		if st.Pull == 0 {
			return r.to(item, ev, st, item.Step, "", Action{Kind: ActionOpenRelease, Name: st.Branch, Head: st.Commit})
		}
		return r.to(item, ev, st, item.Step, "", Action{Kind: ActionReadRelease, Pull: st.Pull, Head: st.Commit})
	case EventReleaseOpened:
		var opened ReleaseOpened
		if err := json.Unmarshal(ev.Payload, &opened); err != nil || st.Pull != 0 || opened.Branch != st.Branch {
			return stay
		}
		switch {
		case opened.Refused != "":
			st.Asks = AsksBranch
			st.Waiting = fmt.Sprintf("a person: GitHub refuses the branch %s at %s: %s; create it with "+
				"git fetch origin && git push origin %s:refs/heads/%s and partition opens the pull request, "+
				"or end the release with partition release stop %s", st.Branch, st.Commit, opened.Refused, st.Commit, st.Branch, item.Repo)
			return r.read(item, ev, st, StepAsking, "GitHub refuses the branch", ReleasePullWait)
		case opened.Error != "" || opened.Pull <= 0:
			if item.Step != StepAsking {
				st.Waiting = "a pull request into the default branch; the last try failed: " + opened.Error
			}
			return r.read(item, ev, st, item.Step, "", ReleaseChecksWait)
		}
		st.Pull, st.PullURL, st.Asks = opened.Pull, opened.URL, ""
		st.Left = opened.Left
		st.Waiting = "the checks of " + st.PullURL
		return r.to(item, ev, st, StepPreparing, "", Action{Kind: ActionReadRelease, Pull: st.Pull, Head: st.Commit})
	case EventReleaseRead, EventReleaseMergeAnswered:
		var read ReleaseRead
		if err := json.Unmarshal(ev.Payload, &read); err != nil || st.Pull == 0 || read.Pull != st.Pull ||
			(ev.Type == EventReleaseMergeAnswered) != (item.Step == StepMerging) {
			return stay
		}
		return r.observe(item, ev, policy, st, read)
	}
	return stay
}

// observe decides by what the pull request and the default branch show.
func (r Release) observe(item Item, ev Event, policy Policy, st ReleaseState, read ReleaseRead) Decision {
	stop := "end the release with partition release stop " + item.Repo
	ask := func(asks, reason, waiting string) Decision {
		st.Asks, st.Waiting = asks, "a person: "+waiting
		return r.read(item, ev, st, StepAsking, reason, ReleasePullWait)
	}
	stopped := func(why string) Decision {
		d := r.end(item, ev, st, StepStopped, why)
		d.Actions = []Action{closeAction(st, why)}
		return d
	}
	switch {
	case read.Error != "":
		step := item.Step
		if step == StepMerging {
			step = StepPreparing
		}
		if step != StepAsking {
			st.Waiting = "a read of the pull request that works; the last one failed: " + read.Error
		}
		return r.read(item, ev, st, step, "", ReleaseChecksWait)
	case read.Merged && read.Head != st.Commit:
		return stopped("a person merged the release pull request with another head than the candidate")
	case read.Merged && read.MergeCommit == "" && policy.Release != nil && policy.Release.ReleaseWorkflow != "":
		// Without its commit the run cannot be found: read again.
		return r.read(item, ev, st, StepPreparing, "", ReleaseChecksWait)
	case read.Merged:
		st.Merge, st.MergedAt = read.MergeCommit, read.MergedAt
		if st.MergedAt.IsZero() {
			st.MergedAt = ev.Time.UTC()
		}
		return r.released(item, ev, policy, st)
	case st.StopAsked && read.Refused != "":
		// A merge call that failed may have merged all the same: read again.
		return r.read(item, ev, st, StepPreparing, "", ReleaseChecksWait)
	case st.StopAsked:
		return stopped("a person stopped it")
	case read.Closed:
		return stopped("a person closed the release pull request")
	case read.Contained:
		return stopped("the commit of the candidate reached the default branch without the release pull request")
	case item.Step == StepAsking && (st.Asks == AsksMain || st.Asks == AsksHead):
		// Only release continue takes this further.
		return r.read(item, ev, st, StepAsking, "", ReleasePullWait)
	case read.Head != st.Commit:
		st.Approved, st.ApprovedBy = "", ""
		return ask(AsksHead, "the head of the pull request is not the candidate", fmt.Sprintf(
			"%s has another head than the candidate; replace it with partition release continue %s or %s", st.PullURL, item.Repo, stop))
	case read.Changed:
		st.Approved, st.ApprovedBy = "", ""
		return ask(AsksMain, "the default branch has changes of its own", fmt.Sprintf(
			"the default branch holds changes that the candidate has not; bring it into %s, then partition release continue %s "+
				"takes a newer commit, or %s", policy.Base, item.Repo, stop))
	case read.Checks == "failure":
		return ask(AsksChecks, "the checks failed", fmt.Sprintf(
			"the checks of %s failed; run them again on GitHub or %s", st.PullURL, stop))
	case read.Refused != "":
		return ask(AsksRefused, "GitHub refused the merge", fmt.Sprintf(
			"GitHub refused the merge of %s: %s; merge it on GitHub, or remove what refuses and say "+
				"partition release continue %s, or %s", st.PullURL, read.Refused, item.Repo, stop))
	case item.Step == StepAsking && st.Asks == AsksRefused:
		return r.read(item, ev, st, StepAsking, "", ReleasePullWait)
	case read.Checks != "success":
		st.Asks, st.Waiting = "", "the checks of "+st.PullURL
		return r.read(item, ev, st, StepPreparing, "", ReleaseChecksWait)
	case read.Workflows:
		return ask(AsksPerson, "the release changes workflow files", fmt.Sprintf(
			"%s changes workflow files, which partition never merges; merge it with a merge commit, or %s", st.PullURL, stop))
	case st.Approved == st.Commit:
		return r.merge(item, ev, st)
	case st.Candidate == nil:
		return Decision{Step: item.Step}
	}
	st.Asks = ""
	st.Waiting = fmt.Sprintf("a person: approve with partition release approve %s %s %s, or merge %s. Items: %s. %s",
		item.Owner, item.Repo, st.Candidate.Name(), st.PullURL, numbers(st.Items), st.Summary)
	return r.read(item, ev, st, StepApproval, "", ReleasePullWait)
}

// released follows the merge of the candidate: the branch goes, and the
// release ends unless a release workflow is to be followed.
func (r Release) released(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	st.Asks, st.Next, st.StopAsked = "", time.Time{}, false
	var d Decision
	if policy.Release != nil && policy.Release.ReleaseWorkflow != "" {
		st.Waiting = "the run of " + policy.Release.ReleaseWorkflow
		d = r.readRunLater(item, ev, st, StepReleasing, "")
	} else {
		d = r.end(item, ev, st, StepReleased, "merged into the default branch")
	}
	d.Actions = append([]Action{closeAction(st, "the release is merged")}, d.Actions...)
	payload, err := json.Marshal(ReleaseMerged{Commit: st.Commit})
	if err != nil {
		panic(err)
	}
	d.Events = append(d.Events, NewEvent{Type: EventReleaseMerged, Key: "merged", Payload: payload})
	return d
}

// goOn is what release continue does about the pull request.
func (r Release) goOn(item Item, ev Event, st ReleaseState) Decision {
	asks := st.Asks
	switch asks {
	case AsksMain, AsksHead:
		// A newer commit replaces the candidate and its pull request.
		why := "the default branch holds changes that the candidate has not"
		if asks == AsksHead {
			why = "its head is not the candidate"
		}
		closed := closeAction(st, "a newer commit of the base replaces this candidate: "+why)
		st.After, st.Branch, st.Pull, st.PullURL, st.Asks = st.Commit, "", 0, "", ""
		st.Approved, st.ApprovedBy, st.Next = "", "", time.Time{}
		st.Waiting = "the read of the base"
		return r.to(item, ev, st, StepChoosing, "", closed, Action{Kind: ActionReadBase})
	case AsksRefused:
		return r.merge(item, ev, st)
	}
	st.Next = time.Time{}
	if st.Pull == 0 {
		return r.to(item, ev, st, StepAsking, "", Action{Kind: ActionOpenRelease, Name: st.Branch, Head: st.Commit})
	}
	return r.to(item, ev, st, StepAsking, "", Action{Kind: ActionReadRelease, Pull: st.Pull, Head: st.Commit})
}

// numbers names items as "#7, #8", "none" for none.
func numbers(items []int) string {
	if len(items) == 0 {
		return "none"
	}
	names := make([]string, len(items))
	for i, n := range items {
		names[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(names, ", ")
}
