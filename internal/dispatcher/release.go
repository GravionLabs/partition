// Releases (ADR 0008). The reaction loop runs them like items; here they are
// started and stopped, and the base is read for them. A release writes nothing
// to the tracker or code host.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventReleaseReadRequested records a read of the base a release asks for; its
// outcome is flow.EventBaseRead.
const EventReleaseReadRequested = "release.read_requested"

// keyBaseRead is the prefix of the key of the answer to such a request.
const keyBaseRead = "baseanswer/"

// ReleaseHost is what a release reads of the code host.
type ReleaseHost interface {
	// ReleaseCommits returns the commits of the base that are not in the
	// default branch, along the first parents from the head, the newest first.
	// It stops before since, a commit; empty names none.
	ReleaseCommits(ctx context.Context, repo, base, since string) ([]flow.ReleaseCommit, error)
}

// ErrNoReleaseSection says that a repository has no release section.
var ErrNoReleaseSection = errors.New("has no release section in partition.yaml")

// StartRelease starts a release of a repository on the latest version of the
// flow. It returns the release and whether it was started now; else one of the
// repository is running. A repository without a release section, as the
// dispatcher that started last saw it, is refused.
func StartRelease(ctx context.Context, s *store.Store, flows *flow.Registry, repo string) (store.ItemRef, bool, error) {
	f, ok := flows.Latest(flow.NameRelease)
	if !ok {
		return store.ItemRef{}, false, errors.New("there is no flow of releases")
	}
	configured, err := s.HasReleaseSection(ctx, repo)
	if err != nil {
		return store.ItemRef{}, false, err
	}
	if !configured {
		return store.ItemRef{}, false, fmt.Errorf("%s %w, as the dispatcher that started last read it; add one and restart the dispatcher",
			repo, ErrNoReleaseSection)
	}
	return s.StartRelease(ctx, store.NewRelease{
		Repo: repo, Flow: f.Name(), Version: f.Version(), Requested: flow.EventReleaseRequested,
		StepNew: flow.StepNew, Ended: flow.ReleaseEndSteps(),
	})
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
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "release-stop/" + item.Ref.String(), Type: flow.EventReleaseStop, Item: &item.Ref,
	})
	return item.Ref, err
}

// releasePolicy returns the policy of the configuration for a release without
// a stored one, and stores it with the release. A repository without a release
// section gives a policy without a user, which ends the release as failed.
func (r *Reactor) releasePolicy(item *store.Item) (flow.Policy, error) {
	policy, err := r.releases(item.Ref.Repo)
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
			err = json.Unmarshal(item.Policy, &policy)
			base = policy.Base
			return err
		})
		if err != nil {
			return nil, err
		}
		// The items of a release are those after the last one that was merged.
		last, err := r.store.LastReleaseMerge(ctx, ref.Repo, flow.EventReleaseMerged)
		if err != nil {
			return nil, err
		}
		var merged flow.ReleaseMerged
		if last != nil {
			if err := json.Unmarshal(last, &merged); err != nil {
				return nil, err
			}
		}
		return r.releaseHost.ReleaseCommits(ctx, ref.Repo, base, merged.Commit)
	}()
	if err != nil {
		answer.Error = err.Error()
		return answer
	}
	answer.Commits = append(answer.Commits, commits...)
	return answer
}
