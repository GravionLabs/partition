// The release run (ADR 0008): after the merge the release follows the run of the
// release workflow for the merge commit. It ends as released when one succeeds.
// A run that fails, does not appear or does not finish asks a person, and the
// release goes on reading: partition starts and cancels nothing.

package flow

import (
	"encoding/json"
	"fmt"
	"time"
)

// AsksRun: the release run failed, never appeared or took too long.
const AsksRun = "run"

// TimerDeploy is the wait before the release run is read again.
const TimerDeploy = "deploy"

// Limits of the release run.
const (
	// ReleaseAppearTimeout is how long after the merge the run may take to
	// appear.
	ReleaseAppearTimeout = 10 * time.Minute
	// ReleaseFinishTimeout is how long it may take from its start.
	ReleaseFinishTimeout = 60 * time.Minute
)

// ReleaseRunRead is the answer to ActionReadReleaseRun.
type ReleaseRunRead struct {
	Request int64 `json:"request"`
	// Run is the run of the release workflow for the merge commit that started
	// last, nil when there is none.
	Run        *ReleaseRun `json:"run,omitempty"`
	Status     string      `json:"status,omitempty"`
	Conclusion string      `json:"conclusion,omitempty"`
	// Job is the failed job of a failed run, when there is one.
	Job *ReleaseJob `json:"job,omitempty"`
	// Version is the tag on the merge commit of a succeeded run and URL the
	// release of that tag; both may be empty.
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
}

// ReleaseJob is a job of a run.
type ReleaseJob struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// readRunLater leaves the release in a step and reads the release run again after
// a wait.
func (r Release) readRunLater(item Item, ev Event, st ReleaseState, step, reason string) Decision {
	after := ReleaseRunWait
	if step == StepAsking {
		after = ReleasePullWait
	}
	st.Next = ev.Time.Add(after).UTC()
	return r.to(item, ev, st, step, reason, Action{Kind: ActionTimer, Name: TimerDeploy, At: st.Next})
}

// follow reads the release run until it succeeds, in the step releasing and,
// after it asked a person, in asking.
func (r Release) follow(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	if policy.Release == nil || st.Merge == "" {
		return stay
	}
	workflow := policy.Release.ReleaseWorkflow
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerDeploy || !timer.At.Equal(st.Next) {
			return stay
		}
		return r.to(item, ev, st, item.Step, "", Action{Kind: ActionReadReleaseRun, Head: st.Merge})
	case EventReleaseRunAnswered:
	default:
		return stay
	}
	var read ReleaseRunRead
	if err := json.Unmarshal(ev.Payload, &read); err != nil {
		return stay
	}
	asking := item.Step == StepAsking
	ask := func(reason, what string) Decision {
		st.RunFailure = what
		st.RunEnded = read.Error == "" && read.Run != nil && read.Status == "completed"
		st.Waiting = fmt.Sprintf("a person: the run of %s for %s %s; run it again on GitHub, or end the release with partition release stop %s",
			workflow, short(st.Merge), what, item.Repo)
		return r.readRunLater(item, ev, st, StepAsking, reason)
	}
	// overdue is true when the run that was last seen, or the merge when none
	// was, is older than a run may take.
	overdue := func() bool {
		since := st.MergedAt
		if st.Deploy != nil {
			since = st.Deploy.Started
		}
		return ev.Time.Sub(since) > ReleaseFinishTimeout
	}
	switch {
	case read.Error != "":
		// A run that cannot be read must not hold the release for good.
		if !asking && overdue() {
			st.Asks, st.FailedJob = AsksRun, nil
			return ask("the release run cannot be read", fmt.Sprintf("could not be read for %d minutes: %s",
				int(ReleaseFinishTimeout/time.Minute), read.Error))
		}
		if !asking {
			st.Waiting = fmt.Sprintf("a read of the run of %s that works; the last one failed: %s", workflow, read.Error)
		}
		return r.readRunLater(item, ev, st, item.Step, "")
	case read.Run == nil:
		if !asking && st.Deploy == nil && ev.Time.Sub(st.MergedAt) >= ReleaseAppearTimeout {
			st.Asks = AsksRun
			return ask("the release run did not appear",
				fmt.Sprintf("did not appear within %d minutes of the merge", int(ReleaseAppearTimeout/time.Minute)))
		}
		if !asking && st.Deploy != nil && overdue() {
			st.Asks, st.FailedJob = AsksRun, nil
			return ask("the release run takes too long",
				fmt.Sprintf("did not finish within %d minutes and is not listed any more: %s", int(ReleaseFinishTimeout/time.Minute), st.Deploy.URL))
		}
		return r.readRunLater(item, ev, st, item.Step, "")
	}
	// The attempt that a person was asked about, while there is nothing new to
	// say: it is still not over, or its end is what was asked about. A late run
	// that ends now is asked about again.
	known := asking && st.Deploy != nil && st.Deploy.ID == read.Run.ID && st.Deploy.Attempt == read.Run.Attempt &&
		(read.Status != "completed" || st.RunEnded)
	st.Deploy = read.Run
	switch {
	case read.Status == "completed" && read.Conclusion == "success":
		st.Version, st.ReleaseURL = read.Version, read.URL
		if st.ReleaseURL == "" {
			st.ReleaseURL = read.Run.URL
		}
		st.Asks, st.Next, st.RunFailure, st.RunEnded, st.FailedJob = "", time.Time{}, "", false, nil
		why := "the release run succeeded"
		if st.Version != "" {
			why += " with " + st.Version
		}
		return r.end(item, ev, st, StepReleased, why+": "+st.ReleaseURL)
	case known:
		return r.readRunLater(item, ev, st, StepAsking, "")
	case read.Status == "completed":
		st.Asks, st.FailedJob = AsksRun, read.Job
		what := "ended with " + read.Conclusion + ": " + read.Run.URL
		if read.Job != nil {
			what = fmt.Sprintf("failed in the job %s: %s", read.Job.Name, read.Job.URL)
		}
		return ask("the release run failed", what)
	case ev.Time.Sub(read.Run.Started) > ReleaseFinishTimeout:
		st.Asks, st.FailedJob = AsksRun, nil
		return ask("the release run takes too long",
			fmt.Sprintf("did not finish within %d minutes: %s", int(ReleaseFinishTimeout/time.Minute), read.Run.URL))
	}
	st.Asks, st.FailedJob, st.RunFailure, st.RunEnded = "", nil, "", false
	st.Waiting = fmt.Sprintf("the run of %s %s", workflow, read.Run.URL)
	return r.readRunLater(item, ev, st, StepReleasing, "")
}
