// Releases (ADR 0008). The reaction loop runs them like items; here they are
// started and stopped, the base is read for them and the run that builds their
// candidate is started and read. The writes of a release to GitHub are the
// start of that run, the issues and comments of faults (releasefaults.go) and
// the branch, pull request and merge of a candidate (releasemerge.go).

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventReleaseReadRequested records a read of the base a release asks for; its
// outcome is flow.EventBaseRead.
const EventReleaseReadRequested = "release.read_requested"

// EventReleaseStartRequested and EventReleaseRunRequested record the start and
// a read of the run of a candidate; their outcomes are flow.EventRunStarted and
// flow.EventRunRead.
const (
	EventReleaseStartRequested = "release.start_requested"
	EventReleaseRunRequested   = "release.run_requested"
)

// EventReleaseFollowRequested records a read of the release run; its outcome is
// flow.EventReleaseRunAnswered.
const EventReleaseFollowRequested = "release.release_run_requested"

// EventReleaseFaultsWriteRequested and EventReleaseFaultsReadRequested record
// the writing and a read of the fault issues; their outcomes are
// flow.EventFaultsWritten and flow.EventFaultsRead.
const (
	EventReleaseFaultsWriteRequested = "release.faults_write_requested"
	EventReleaseFaultsReadRequested  = "release.faults_read_requested"
)

// Prefixes of the keys of the answers to such requests.
const (
	keyFaultsWritten = "faultswriteanswer/"
	keyFaultsRead    = "faultsreadanswer/"

	keyBaseRead   = "baseanswer/"
	keyRunStarted = "startanswer/"
	keyRunRead    = "runanswer/"
	keyFollowRead = "releaserunanswer/"
)

// runSearchMargin is how far before the start of a release its runs are looked
// for, for a clock of GitHub that differs from that of the database.
const runSearchMargin = 10 * time.Minute

// ReleaseHost is what a release reads of the code host.
type ReleaseHost interface {
	// ReleaseCommits returns the commits of the base that are not in the
	// default branch, along the first parents from the head, the newest first.
	// It stops before since, a commit; empty names none.
	ReleaseCommits(ctx context.Context, repo, base, since string) ([]flow.ReleaseCommit, error)
	// FindRun returns the run of the workflow, not before since, whose name
	// holds request; nil when there is none.
	FindRun(ctx context.Context, repo, workflow, request string, since time.Time) (*flow.ReleaseRun, error)
	// StartRun starts the workflow on the branch ref with the inputs; nil
	// without an error when the started run is not named.
	StartRun(ctx context.Context, repo, workflow, ref string, inputs map[string]string) (*flow.ReleaseRun, error)
	// ReadRun returns how far a run is.
	ReadRun(ctx context.Context, repo string, id int64) (flow.RunRead, error)
	// ReadReleaseRun returns the run of the workflow for the commit that
	// started last, with its failed job or the version it made; no run without
	// one.
	ReadReleaseRun(ctx context.Context, repo, workflow, commit string) (flow.ReleaseRunRead, error)
	// FindCandidate returns what a succeeded run built from the commit, nil
	// for nothing.
	FindCandidate(ctx context.Context, repo, commit string, run int64) (*flow.Candidate, error)
	// Milestones returns the open milestones with their issues and those below
	// them; one that could not be read in full carries its error.
	Milestones(ctx context.Context, repo, base string) ([]flow.Milestone, error)
	// Milestone returns one milestone, open or closed.
	Milestone(ctx context.Context, repo, base string, number int) (flow.Milestone, error)
	// Lacking returns those of the commits that ref does not hold; an empty ref
	// is the default branch.
	Lacking(ctx context.Context, repo, ref string, commits []string) ([]string, error)
	// CloseMilestone closes a milestone; one that is closed stays closed.
	CloseMilestone(ctx context.Context, repo string, number int) error
	// IssueText returns the title and body of an issue.
	IssueText(ctx context.Context, repo string, number int) (title, body string, err error)
	// FaultIssues returns the issues with the mark of a fault of the release or
	// item of that were updated since, and those of known that still exist.
	FaultIssues(ctx context.Context, repo string, of events.FaultMark, since time.Time, known []int) ([]events.FaultIssue, error)
	// CreateFault creates the issue of a fault and returns its number.
	CreateFault(ctx context.Context, repo string, issue events.NewProposal) (int, error)
	// CommentFault comments on an issue, once per mark.
	CommentFault(ctx context.Context, repo string, number int, mark events.FaultMark, body string) error
	// OpenRelease creates the branch at the commit, unless it is there, and
	// the pull request from it into the default branch, unless it is there.
	OpenRelease(ctx context.Context, repo, branch, commit, title, body string) (flow.ReleaseOpened, error)
	// ReadRelease reads the pull request of a candidate and how the default
	// branch differs from its commit.
	ReadRelease(ctx context.Context, repo string, pull int, commit string) (flow.ReleaseRead, error)
	// CloseRelease closes the open pull request of the branch with a comment
	// of the reason and deletes the branch; what is gone already is no error.
	CloseRelease(ctx context.Context, repo, branch, reason string) error
}

// ErrNoReleaseSection says that a repository has no release section.
var ErrNoReleaseSection = errors.New("has no release section in the settings of the store")

// StartRelease starts a release of a repository on the latest version of the
// flow. It returns the release and whether it was started now; else one of the
// repository is running. A repository without a release section, as the
// dispatcher recorded it last, is refused; a running dispatcher records a change
// of the store within DefaultExpireEvery.
func StartRelease(ctx context.Context, s *store.Store, flows *flow.Registry, repo string) (store.ItemRef, bool, error) {
	release, err := newRelease(flows, repo)
	if err != nil {
		return store.ItemRef{}, false, err
	}
	configured, err := s.HasReleaseSection(ctx, repo)
	if err != nil {
		return store.ItemRef{}, false, err
	}
	if !configured {
		return store.ItemRef{}, false, fmt.Errorf("%s %w; add one with `partition settings repo set %s --release --by <user>`, "+
			"which a running dispatcher takes within seconds",
			repo, ErrNoReleaseSection, repo)
	}
	return s.StartRelease(ctx, release)
}

// newRelease is a release of a repository on the latest version of the flow.
func newRelease(flows *flow.Registry, repo string) (store.NewRelease, error) {
	f, ok := flows.Latest(flow.NameRelease)
	if !ok {
		return store.NewRelease{}, errors.New("there is no flow of releases")
	}
	return store.NewRelease{
		Repo: repo, Flow: f.Name(), Version: f.Version(), Requested: flow.EventReleaseRequested,
		StepNew: flow.StepNew, Ended: flow.ReleaseEndSteps(),
	}, nil
}

// StopRelease takes the running release of a repository back: its flow ends it
// as stopped. It returns the release.
func StopRelease(ctx context.Context, s *store.Store, repo string) (store.ItemRef, error) {
	item, err := s.LatestRelease(ctx, repo)
	if errors.Is(err, store.ErrNotFound) || (err == nil && slices.Contains(flow.ReleaseEndSteps(), item.Step)) {
		return store.ItemRef{}, fmt.Errorf("no release of %s is running", repo)
	}
	if err != nil {
		return store.ItemRef{}, err
	}
	why, err := stopRefused(item)
	if err != nil {
		return store.ItemRef{}, err
	}
	if why != "" {
		return store.ItemRef{}, fmt.Errorf("%s %s", item.Ref, why)
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("release-stop/%s/%d", item.Ref, item.ProcessedPosition),
		Type: flow.EventReleaseStop, Item: &item.Ref,
	})
	return item.Ref, err
}

// releasePolicy returns the policy of the configuration for a release without
// a stored one, and stores it with the release. A repository without a release
// section gives a policy without a user, which ends the release as failed.
func (r *Reactor) releasePolicy(set ReactorRepositories, item *store.Item) (flow.Policy, error) {
	policy, err := set.ReleasePolicy(item.Ref.Repo)
	if errors.Is(err, flow.ErrRepoNotConfigured) {
		return flow.Policy{}, nil
	}
	if err != nil {
		return policy, err
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return policy, fmt.Errorf("policy: %w", err)
	}
	item.Policy, item.Owner = data, policy.User
	return policy, nil
}

// baseReadRequest is the payload of EventReleaseReadRequested.
type baseReadRequest struct {
	Request int64 `json:"request"`
}

// pendingBaseRead is a request without an answer and the key of its event.
type pendingBaseRead struct {
	baseReadRequest
	key string
}

// requestBaseRead records the read of the base that a decision asks for.
func (r *Reactor) requestBaseRead(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64) error {
	payload, err := json.Marshal(baseReadRequest{Request: position})
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, EventReleaseReadRequested, "base/"+ref.String()+"/"+strconv.FormatInt(position, 10), payload)
}

// readBase reads the commits a release may take. A read that fails is an
// answer with an error: the flow asks again later.
func (r *Reactor) readBase(ctx context.Context, held store.Held, ref store.ItemRef, q baseReadRequest) flow.BaseRead {
	answer := flow.BaseRead{Request: q.Request, Commits: []flow.ReleaseCommit{}}
	var milestone *flow.ReleaseMilestone
	commits, err := func() ([]flow.ReleaseCommit, error) {
		if r.releaseHost == nil {
			return nil, errNoCodeHost
		}
		var base string
		err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			item, err := r.store.GetItemTx(ctx, tx, ref)
			if err != nil {
				return err
			}
			var policy flow.Policy
			if err := json.Unmarshal(item.Policy, &policy); err != nil {
				return err
			}
			base = policy.Base
			var st flow.ReleaseState
			if len(item.State) > 0 {
				err = json.Unmarshal(item.State, &st)
			}
			milestone = st.Milestone
			return err
		})
		if err != nil {
			return nil, err
		}
		return releaseCommits(ctx, r.store, r.releaseHost, ref.Repo, base)
	}()
	if err != nil {
		answer.Error = err.Error()
		return answer
	}
	// An older commit holds no more than the newest green one.
	green := slices.IndexFunc(commits, func(c flow.ReleaseCommit) bool { return c.Checks == "success" })
	if milestone != nil && len(milestone.Merges) > 0 && green >= 0 {
		lacking, err := r.releaseHost.Lacking(ctx, ref.Repo, commits[green].Commit, milestone.Merges)
		if err != nil {
			answer.Error = err.Error()
			return answer
		}
		answer.Lacks = len(lacking) > 0
	}
	answer.Commits = append(answer.Commits, commits...)
	return answer
}

// releaseMergeStore reads the last release that was merged.
type releaseMergeStore interface {
	LastReleaseMerge(ctx context.Context, repo, typ string) (json.RawMessage, error)
}

// releaseCommitHost reads the commits of a base after one of them.
type releaseCommitHost interface {
	ReleaseCommits(ctx context.Context, repo, base, after string) ([]flow.ReleaseCommit, error)
}

// releaseCommits are the commits of the base after the last release that was
// merged.
func releaseCommits(ctx context.Context, s releaseMergeStore, host releaseCommitHost, repo, base string) ([]flow.ReleaseCommit, error) {
	last, err := s.LastReleaseMerge(ctx, repo, flow.EventReleaseMerged)
	if err != nil {
		return nil, err
	}
	var merged flow.ReleaseMerged
	if last != nil {
		if err := json.Unmarshal(last, &merged); err != nil {
			return nil, err
		}
	}
	return host.ReleaseCommits(ctx, repo, base, merged.Commit)
}

// runRequest is the payload of EventReleaseStartRequested,
// EventReleaseRunRequested and the requests about faults: Name is that of the run to start, Run the one to
// read.
type runRequest struct {
	Request int64  `json:"request"`
	Name    string `json:"name,omitempty"`
	Run     int64  `json:"run,omitempty"`
	Pull    int    `json:"pull,omitempty"`
	Commit  string `json:"commit"`
}

// pendingRun is a request without an answer, the type and key of its event.
// The requests about faults and release pull requests are done with those of
// runs.
type pendingRun struct {
	runRequest
	typ, key string
}

// requestRun records the start or the read of a run that a decision asks for.
func (r *Reactor) requestRun(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64, a flow.Action) error {
	payload, err := json.Marshal(runRequest{Request: position, Name: a.Name, Run: a.Run, Pull: a.Pull, Commit: a.Head})
	if err != nil {
		return err
	}
	typ, prefix := EventReleaseStartRequested, "start/"
	switch a.Kind {
	case flow.ActionStartCheck:
		typ, prefix = EventReleaseCheckRequested, "check/"
	case flow.ActionReadRun:
		typ, prefix = EventReleaseRunRequested, "run/"
	case flow.ActionReadReleaseRun:
		typ, prefix = EventReleaseFollowRequested, "release-run/"
	case flow.ActionWriteFaults:
		typ, prefix = EventReleaseFaultsWriteRequested, "faults-write/"
	case flow.ActionReadFaults:
		typ, prefix = EventReleaseFaultsReadRequested, "faults-read/"
	case flow.ActionOpenRelease:
		typ, prefix = EventReleaseOpenRequested, "release-open/"
	case flow.ActionReadRelease:
		typ, prefix = EventReleasePullRequested, "release-pull/"
	case flow.ActionMergeRelease:
		typ, prefix = EventReleaseMergeRequested, "release-merge/"
	}
	return r.appendTx(ctx, tx, ref, typ, prefix+ref.String()+"/"+strconv.FormatInt(position, 10), payload)
}

// releaseRun is what the start and the reads of a run need of a release: its
// policy, when it began and whether it still builds.
type releaseRun struct {
	base, workflow string
	// deploy is the release workflow.
	deploy   string
	since    time.Time
	building bool
}

func (r *Reactor) releaseRun(ctx context.Context, held store.Held, ref store.ItemRef) (releaseRun, error) {
	var out releaseRun
	if r.releaseHost == nil {
		return out, errNoCodeHost
	}
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		var policy flow.Policy
		if err := json.Unmarshal(item.Policy, &policy); err != nil {
			return err
		}
		if policy.Release == nil {
			return errors.New("the policy of the release has no release section")
		}
		out.base, out.workflow = policy.Base, policy.Release.CandidateWorkflow
		out.deploy = policy.Release.ReleaseWorkflow
		all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		if len(all) > 0 {
			out.since = all[0].Time.Add(-runSearchMargin)
		}
		// A stop that no flow has decided yet counts as well.
		out.building = item.Step == flow.StepBuilding && !slices.ContainsFunc(all, func(e store.Event) bool {
			return e.Source == store.SourceDispatcher && e.Type == flow.EventReleaseStop
		})
		return nil
	})
	return out, err
}

// startRun starts the run of a candidate, unless one of its name is there: a
// start whose record a stop cut off, or whose call failed after GitHub took it,
// is found and not repeated. No run is started for a release that was stopped.
func (r *Reactor) startRun(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.RunStarted {
	answer := flow.RunStarted{Request: q.Request}
	run, err := func() (*flow.ReleaseRun, error) {
		release, err := r.releaseRun(ctx, held, ref)
		if err != nil {
			return nil, err
		}
		if !release.building {
			return nil, errors.New("the release does not build any more")
		}
		find := func() (*flow.ReleaseRun, error) {
			return r.releaseHost.FindRun(ctx, ref.Repo, release.workflow, q.Name, release.since)
		}
		if run, err := find(); err != nil || run != nil {
			return run, err
		}
		run, err := r.releaseHost.StartRun(ctx, ref.Repo, release.workflow, release.base,
			map[string]string{"commit": q.Commit, "request": q.Name})
		if err != nil || run != nil {
			return run, err
		}
		run, err = find()
		if err == nil && run == nil {
			err = errors.New("GitHub started a run and does not list it yet")
		}
		return run, err
	}()
	if err != nil {
		answer.Error = err.Error()
		return answer
	}
	answer.Run = run
	return answer
}

// readRun reads a run and, once it succeeded, looks for its candidate.
func (r *Reactor) readRun(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.RunRead {
	var answer flow.RunRead
	err := func() error {
		if _, err := r.releaseRun(ctx, held, ref); err != nil {
			return err
		}
		read, err := r.releaseHost.ReadRun(ctx, ref.Repo, q.Run)
		if err != nil {
			return err
		}
		answer = read
		if read.Status != "completed" || read.Conclusion != "success" {
			return nil
		}
		answer.Candidate, err = r.releaseHost.FindCandidate(ctx, ref.Repo, q.Commit, q.Run)
		return err
	}()
	answer.Request = q.Request
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// readReleaseRun reads the run of the release workflow for the merge commit.
func (r *Reactor) readReleaseRun(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.ReleaseRunRead {
	answer, err := func() (flow.ReleaseRunRead, error) {
		release, err := r.releaseRun(ctx, held, ref)
		if err != nil {
			return flow.ReleaseRunRead{}, err
		}
		return r.releaseHost.ReadReleaseRun(ctx, ref.Repo, release.deploy, q.Commit)
	}()
	answer.Request = q.Request
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// stopRefused says why a release cannot be stopped, see flow.ReleaseStopRefused.
func stopRefused(item store.Item) (string, error) {
	var st flow.ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return "", fmt.Errorf("the state of %s: %w", item.Ref, err)
		}
	}
	return flow.ReleaseStopRefused(item.Step, st), nil
}
