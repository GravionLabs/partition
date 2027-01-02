// The writes of a signed-in person on an issue that is no item (ADR 0014,
// docs/read.md): POST /v1/ready releases the text they saw, as
// ReleaseIssue does, and POST /v1/refine adds the refine label. They have the
// rights of the priority, and also those of an operator with a grant.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// webReleaseReason is the reason of a release record of the web app.
const webReleaseReason = "marked as ready in the web app"

// IssueWrites carries out the writes of a person on an issue; *IssueReleases is
// one. by is the user who asks, whose rights the caller has checked. A refusal
// is an *IssueRefusal, and then nothing is written.
type IssueWrites interface {
	ReadyIssue(ctx context.Context, request protocol.ReadyRequest, by string) (protocol.ReadyResponse, error)
	GiveToRefinement(ctx context.Context, request protocol.RefineRequest) (protocol.RefineResponse, error)
}

// IssueWriteHost is what these writes ask of GitHub.
type IssueWriteHost interface {
	RefineIssue(ctx context.Context, repo string, number int) (github.RefineIssue, error)
	IssueHolds(ctx context.Context, repo string, number int) (blockers, requires []string, err error)
	MarkStands(ctx context.Context, item store.ItemRef, bodySHA256 string, released func(string) (bool, error)) (bool, error)
	AddIssueLabel(ctx context.Context, repo string, number int, label string) error
}

// IssueRefusal is why a write on an issue is refused: the status and the code
// of the answer. Err is what GitHub said, if it was GitHub.
type IssueRefusal struct {
	Status int
	Code   string
	Err    error
}

func (e *IssueRefusal) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("dispatcher: %s: %v", e.Code, e.Err)
	}
	return "dispatcher: " + e.Code
}

func (e *IssueRefusal) Unwrap() error { return e.Err }

func refuseIssue(status int, code string) error { return &IssueRefusal{Status: status, Code: code} }

func githubFailed(code string, err error) error {
	return &IssueRefusal{Status: http.StatusBadGateway, Code: code, Err: err}
}

// writableIssue reads the issue of a write and refuses one that nothing may be
// written to. It returns the issue and its repository as the store spells it.
func (r *IssueReleases) writableIssue(ctx context.Context, set ReactorRepositories, repo string, number int) (store.ItemRef, github.RefineIssue, error) {
	var issue github.RefineIssue
	name, known := set.Name(repo)
	item := store.ItemRef{Repo: name, Number: number}
	switch {
	case !known:
		return item, issue, refuseIssue(http.StatusNotFound, protocol.RefusedNoRepo)
	case r.writes == nil || r.marks == nil:
		return item, issue, refuseIssue(http.StatusNotFound, protocol.RefusedNoGitHub)
	}
	_, err := r.store.GetItem(ctx, item)
	if err == nil {
		return item, issue, refuseIssue(http.StatusConflict, protocol.RefusedAlreadyItem)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return item, issue, err
	}
	issue, err = r.writes.RefineIssue(ctx, name, number)
	switch {
	case errors.Is(err, github.ErrNotFound):
		return item, issue, refuseIssue(http.StatusNotFound, protocol.RefusedNoIssue)
	case err != nil:
		return item, issue, githubFailed(protocol.RefusedGitHubRead, err)
	case issue.Pull:
		return item, issue, refuseIssue(http.StatusConflict, protocol.RefusedPullRequest)
	case issue.State != "open":
		return item, issue, refuseIssue(http.StatusConflict, protocol.RefusedIssueClosed)
	}
	collecting, err := r.isCollecting(ctx, item, issue)
	if err != nil {
		return item, issue, err
	}
	if collecting {
		return item, issue, refuseIssue(http.StatusConflict, protocol.RefusedCollecting)
	}
	return item, issue, nil
}

// isCollecting reports whether the issue is the collecting issue of a refine
// run, also one whose label a person removed.
func (r *IssueReleases) isCollecting(ctx context.Context, item store.ItemRef, issue github.RefineIssue) (bool, error) {
	if hasName(issue.Labels, config.RefinementLabel) {
		return true, nil
	}
	collecting, err := r.store.CollectingIssues(ctx, store.SourceDispatcher, item.Repo, EventRefineListed, EventRefineClosed)
	return slices.Contains(collecting, item.Number), err
}

// ReadyIssue releases the text of an issue that the person by saw: it records
// the release and writes the accept label and the ready mark with the app.
// When the write fails, the answer says that the mark is pending, and the
// routine accept writes it. A mark that stands with its label is not written
// again.
func (r *IssueReleases) ReadyIssue(ctx context.Context, request protocol.ReadyRequest, by string) (protocol.ReadyResponse, error) {
	var out protocol.ReadyResponse
	ctx, set := r.repositories.pin(ctx)
	// Held from the read of the issue to the end of the write, so that two
	// calls record one release.
	r.mu.Lock()
	defer r.mu.Unlock()
	item, issue, err := r.writableIssue(ctx, set, request.Repo, request.Number)
	if err != nil {
		return out, err
	}
	if !set.Accepting(item.Repo) {
		return out, refuseIssue(http.StatusConflict, protocol.RefusedRepositoryOff)
	}
	digest := sha256.Sum256([]byte(strings.ReplaceAll(issue.Body, "\r\n", "\n")))
	sum := hex.EncodeToString(digest[:])
	if issue.Title != request.Title || sum != request.BodySHA256 {
		return out, refuseIssue(http.StatusConflict, protocol.RefusedIssueChanged)
	}
	labels := set.Labels(item.Repo)
	// Read before anything is written, so that a failed read records nothing.
	blockers, requires, err := r.writes.IssueHolds(ctx, item.Repo, item.Number)
	if err != nil {
		return out, githubFailed(protocol.RefusedGitHubRead, err)
	}
	interactive := hasName(issue.Labels, interactiveLabel)
	skip := github.Shown{Labels: issue.Labels}.SkipLabels(labels)
	// It gets no accept label, whatever the skip labels are.
	if interactive && !hasName(skip, interactiveLabel) {
		skip = append(skip, interactiveLabel)
	}
	out = protocol.ReadyResponse{
		Version: protocol.ReadVersion, Repo: item.Repo, Number: item.Number, Mark: protocol.MarkWritten,
		SkipLabels: append([]string{}, skip...), Blockers: append([]string{}, blockers...), Requires: append([]string{}, requires...),
	}
	labeled := interactive
	for _, name := range labels.Accepts() {
		labeled = labeled || hasName(issue.Labels, name)
	}

	open, _, err := r.releaseState(ctx, item.Repo, item.Number, sum, math.MaxInt64)
	if err != nil {
		return out, err
	}
	if !open && labeled {
		stands, err := r.writes.MarkStands(ctx, item, sum, r.recordedRelease(ctx, item))
		if err != nil {
			return out, githubFailed(protocol.RefusedGitHubRead, err)
		}
		if stands {
			return out, nil
		}
	}
	record, err := r.recordRelease(ctx, events.Release{
		Repo: item.Repo, Issue: item.Number, BodySHA256: sum, By: by, ByKind: events.ByUser, Reason: webReleaseReason, NoAccept: interactive,
	})
	if err != nil {
		return out, err
	}
	switch err := r.writeRelease(ctx, record); {
	case errors.Is(err, events.ErrReleaseEnded):
		return out, &IssueRefusal{Status: http.StatusConflict, Code: protocol.RefusedReleaseEnded, Err: err}
	case err != nil:
		r.log.Warn("the ready mark is written later", "item", item.String(), "error", err)
		out.Mark = protocol.MarkPending
	}
	return out, nil
}

// recordedRelease says whether the log holds a release of a text of the issue,
// so that a mark of the app counts.
func (r *IssueReleases) recordedRelease(ctx context.Context, item store.ItemRef) func(bodySHA256 string) (bool, error) {
	return func(hash string) (bool, error) {
		record, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseKey(item.Repo, item.Number, hash))
		return record != nil, err
	}
}

// GiveToRefinement adds the refine label of the repository to the issue, which
// releases nothing: a refine run collects it.
func (r *IssueReleases) GiveToRefinement(ctx context.Context, request protocol.RefineRequest) (protocol.RefineResponse, error) {
	var out protocol.RefineResponse
	ctx, set := r.repositories.pin(ctx)
	item, issue, err := r.writableIssue(ctx, set, request.Repo, request.Number)
	if err != nil {
		return out, err
	}
	refinement, on := set.Refinement(item.Repo)
	if !on {
		return out, refuseIssue(http.StatusConflict, protocol.RefusedRefinementOff)
	}
	out = protocol.RefineResponse{
		Version: protocol.ReadVersion, Repo: item.Repo, Number: item.Number, Label: refinement.Label,
	}
	if hasName(issue.Labels, refinement.Label) {
		return out, nil
	}
	if err := r.writes.AddIssueLabel(ctx, item.Repo, item.Number, refinement.Label); err != nil {
		return out, githubFailed(protocol.RefusedGitHubWrite, err)
	}
	out.Added = true
	return out, nil
}

// issueRequestStore is what the writes of a person on an issue ask of the
// store; *store.Store is one.
type issueRequestStore interface {
	grantStore
	refineRunStore
	appendStore
}

// issueRequests carries out the writes of a person on issues: ready, refine and
// the answers to a refine run, whose questions it lists.
type issueRequests struct {
	callers *callers
	store   issueRequestStore
	// writes is nil without a GitHub App.
	writes       IssueWrites
	repositories func() ReadRepositories
	now          func() time.Time
	log          *slog.Logger
}

// issueHandler serves a write on an issue: it checks the rights, those of the
// priority, and answers what do says.
func issueHandler[T, A any](p *issueRequests, verifier *webauth.Verifier, decode func([]byte) (T, error),
	repoOf func(T) string, do func(ctx context.Context, request T, by string) (A, store.ItemRef, error)) http.HandlerFunc {
	return issueHandlerUpTo(p, verifier, protocol.MaxWriteBytes, decode, repoOf, do)
}

// issueHandlerUpTo is issueHandler with a limit of the body.
func issueHandlerUpTo[T, A any](p *issueRequests, verifier *webauth.Verifier, limit int64, decode func([]byte) (T, error),
	repoOf func(T) string, do func(ctx context.Context, request T, by string) (A, store.ItemRef, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !mayWrite(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBodyUpTo(q, limit, decode)
		if !ok {
			return
		}
		if !isAdmin(q.account) {
			may, err := p.userOrGranted(r.Context(), q.reader.User, repoOf(request))
			if err != nil {
				p.callers.internal(w, r, err)
				return
			}
			if !may {
				q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
				return
			}
		}
		if p.writes == nil {
			q.refuse(http.StatusNotFound, protocol.RefusedNoGitHub)
			return
		}
		out, item, err := do(r.Context(), request, q.reader.User)
		var refusal *IssueRefusal
		switch {
		case errors.As(err, &refusal):
			if refusal.Err != nil {
				p.log.Warn("a write on an issue failed", "code", refusal.Code, "error", refusal.Err)
			}
			q.refuse(refusal.Status, refusal.Code)
		case err != nil:
			p.callers.internal(w, r, err)
		default:
			q.done(item.String(), out)
		}
	}
}

// readyHandler serves POST /v1/ready.
func (p *issueRequests) readyHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return issueHandler(p, verifier, protocol.DecodeReady,
		func(r protocol.ReadyRequest) string { return r.Repo },
		func(ctx context.Context, r protocol.ReadyRequest, by string) (protocol.ReadyResponse, store.ItemRef, error) {
			out, err := p.writes.ReadyIssue(ctx, r, by)
			return out, store.ItemRef{Repo: out.Repo, Number: out.Number}, err
		})
}

// refineHandler serves POST /v1/refine.
func (p *issueRequests) refineHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return issueHandler(p, verifier, protocol.DecodeRefine,
		func(r protocol.RefineRequest) string { return r.Repo },
		func(ctx context.Context, r protocol.RefineRequest, _ string) (protocol.RefineResponse, store.ItemRef, error) {
			out, err := p.writes.GiveToRefinement(ctx, r)
			return out, store.ItemRef{Repo: out.Repo, Number: out.Number}, err
		})
}

// userOrGranted reports whether the person is the user of the repository or
// has a grant for it. A repository that is not known has neither.
func (p *issueRequests) userOrGranted(ctx context.Context, user, repo string) (bool, error) {
	for name, of := range p.repositories().Users() {
		if !strings.EqualFold(name, repo) {
			continue
		}
		if of == user {
			return true, nil
		}
		return p.store.Granted(ctx, user, name)
	}
	return false, nil
}
