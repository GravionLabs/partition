package github

// A release pull request, from a release/* branch into the default branch, is
// no item, so nothing else reads whether it conflicts. The reader records when
// it does, once per pair of heads, and when it is clean again. The heads are
// read with conditional REST, so an unchanged pair costs no quota; the one
// GraphQL query is asked only for a pair without a known answer.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// releasePrefix starts the name of every release branch.
const releasePrefix = "release/"

// Pauses says what is paused; *store.Store is one.
type Pauses interface {
	Pauses(ctx context.Context) (store.Pauses, error)
}

// UsePauses makes a pause hold back the watch of the release pull requests. It
// is called before the first observation.
func (s *Source) UsePauses(pauses Pauses) {
	s.pauses = pauses
}

// releaseHeads are the heads of a release pull request: that of its branch
// and that of the default branch.
type releaseHeads struct{ head, base string }

// release says whether the pull request merges a release branch of the
// repository itself into its default branch.
func (p pull) release(repo string) bool {
	return !p.fork(repo) && strings.HasPrefix(p.Head.Ref, releasePrefix) &&
		p.Base.Repo != nil && p.Base.Ref == p.Base.Repo.DefaultBranch
}

// reconcileReleases records the state of the release pull requests among the
// open ones of a repository that is switched on and not paused. A pair of
// heads without a known answer is asked again at the next read, so an unknown
// one is never taken as clean.
func (s *Source) reconcileReleases(ctx context.Context, repo string, open []pull) error {
	ctx, set := s.pin(ctx)
	releases := slices.DeleteFunc(slices.Clone(open), func(p pull) bool { return !p.release(repo) })
	if len(releases) == 0 || !set.Accepting(repo) {
		return nil
	}
	if s.pauses != nil {
		held, err := s.pauses.Pauses(ctx)
		if err != nil {
			return err
		}
		if _, paused := held.Covering(repo); paused {
			return nil
		}
	}
	// Every release pull request goes into the same branch.
	base, err := s.client.refHead(ctx, repo, releases[0].Base.Ref)
	if err != nil {
		return fmt.Errorf("release pull requests: %w", err)
	}
	var failures []error
	for _, p := range releases {
		err := s.observeRelease(ctx, repo, p, releaseHeads{p.Head.SHA, base})
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("release pull request #%d: %w", p.Number, err))
		}
	}
	return errors.Join(failures...)
}

// observeRelease asks whether the pull request conflicts, unless the answer
// for these heads is known, and appends release.conflicting or, after a
// conflict, release.clean.
func (s *Source) observeRelease(ctx context.Context, repo string, p pull, seen releaseHeads) error {
	defer s.lock(repo, p.Number)()
	key := fmt.Sprintf("%s#%d", repo, p.Number)
	s.mu.Lock()
	known := s.releases[key] == seen
	s.mu.Unlock()
	if known {
		return nil
	}
	// The read keeps nothing in the releases, so these need not be the ones of the process.
	state, heads, err := NewReleases(s.client).mergeable(ctx, repo, p.Number)
	if err != nil {
		return err
	}
	if state != events.Conflicting && state != events.Mergeable {
		return nil
	}
	latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.ReleaseConflicting, events.ReleaseClean)
	if err != nil {
		return err
	}
	last := latest[p.Number]
	payload := events.ReleasePull{Repo: repo, Pull: p.Number, Branch: p.Head.Ref, Head: heads.head,
		BaseBranch: p.Base.Ref, Base: heads.base}
	switch {
	case state == events.Conflicting:
		err = s.emit(ctx, ViaReader, events.ReleaseConflicting,
			events.ReleaseConflictKey(repo, p.Number, heads.head, heads.base), nil, payload)
	case last.Type == events.ReleaseConflicting:
		err = s.emit(ctx, ViaReader, events.ReleaseClean,
			events.ReleaseCleanKey(repo, p.Number, last.Position), nil, payload)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releases[key] = heads
	return nil
}

const mergeableQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
state mergeable headRefOid baseRef{target{oid}}}}}`

// mergeable reads in one query whether an open pull request conflicts and the
// heads that answer is of. The answer of a pull request that is not open is
// empty. Unlike PullState it reads no checks, of which a release pull request
// may have more than PullState takes.
func (rs *Releases) mergeable(ctx context.Context, repo string, number int) (string, releaseHeads, error) {
	var data struct {
		Repository struct {
			PullRequest *struct {
				State      string `json:"state"`
				Mergeable  string `json:"mergeable"`
				HeadRefOid string `json:"headRefOid"`
				BaseRef    *struct {
					Target gitTarget `json:"target"`
				} `json:"baseRef"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", releaseHeads{}, errors.New("github: a repository is owner/name")
	}
	err := rs.client.graphql(ctx, repo, "mergeable", mergeableQuery,
		map[string]any{"owner": owner, "name": name, "number": number}, &data)
	if err != nil {
		return "", releaseHeads{}, err
	}
	p := data.Repository.PullRequest
	if p == nil {
		return "", releaseHeads{}, fmt.Errorf("github: pull request %s#%d: %w", repo, number, ErrNotFound)
	}
	if p.State != events.StateOpen || p.BaseRef == nil {
		return "", releaseHeads{}, nil
	}
	heads := releaseHeads{p.HeadRefOid, p.BaseRef.Target.OID}
	if !commit.MatchString(heads.head) || !commit.MatchString(heads.base) {
		return "", releaseHeads{}, fmt.Errorf("github: pull request %s#%d has no heads", repo, number)
	}
	return p.Mergeable, heads, nil
}

type gitTarget struct {
	OID string `json:"oid"`
}
