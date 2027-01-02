// GET /v1/open-issues and /v1/open-issue (docs/read.md): the open issues of one
// repository that partition does not have yet, and the text of an issue that
// can be handed over.
// GitHub is asked for the list when it is asked for, once for requests at the
// same time, and an answer is kept; for a text it is asked at each request.
// What partition has is asked of the store for each answer, never kept.

package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// openIssuesKept is how long a list of GitHub is kept.
const openIssuesKept = 5 * time.Minute

// OpenIssueReader reads the open issues on GitHub; *github.Client is one.
type OpenIssueReader interface {
	OpenIssues(ctx context.Context, repo string) ([]protocol.ReadListedIssue, error)
	OpenIssue(ctx context.Context, repo string, number int) (protocol.ReadOpenIssue, []string, error)
}

// openIssueStore is what the open issues ask of the store for each answer;
// *store.Store is one.
type openIssueStore interface {
	grantStore
	collectingStore
	repoEventStore
	refinedStore
	ItemIssues(ctx context.Context, repo string) ([]int, error)
}

// grantStore says whether a user was granted a repository.
type grantStore interface {
	Granted(ctx context.Context, user, repo string) (bool, error)
}

// openIssues answers for the open issues of a repository.
type openIssues struct {
	callers *callers
	store   openIssueStore
	// github is nil without a GitHub App, and held may be nil.
	github       OpenIssueReader
	held         func(repos []string) ([]store.HeldIssue, []string)
	repositories func() ReadRepositories
	now          func() time.Time
	log          *slog.Logger
	// A read of GitHub ends after timeout, or when stopping does.
	timeout  time.Duration
	stopping context.Context

	// The kept lists and the reads that run, by the name of the repository in
	// lower case.
	mu      sync.Mutex
	kept    map[string]openList
	running map[string]*openRead
}

type openList struct {
	issues []protocol.ReadListedIssue
	readAt time.Time
}

// openRead is one read of GitHub; list and err are set when done closes.
type openRead struct {
	done chan struct{}
	list openList
	err  error
}

// listOpen is the kept list of the repository while it is young, unless anew,
// and else that of the read that runs or of a new one. The read does not end
// with the request that started it, but after the request timeout.
func (o *openIssues) listOpen(ctx context.Context, repo string, anew bool) (openList, error) {
	key := strings.ToLower(repo)
	o.mu.Lock()
	if kept, ok := o.kept[key]; ok && !anew && o.now().Sub(kept.readAt) < openIssuesKept {
		o.mu.Unlock()
		return kept, nil
	}
	read := o.running[key]
	if read == nil {
		read = &openRead{done: make(chan struct{})}
		if o.running == nil {
			o.running, o.kept = map[string]*openRead{}, map[string]openList{}
		}
		o.running[key] = read
		go o.readOpen(read, repo)
	}
	o.mu.Unlock()
	select {
	case <-read.done:
		return read.list, read.err
	case <-ctx.Done():
		return openList{}, ctx.Err()
	}
}

func (o *openIssues) readOpen(read *openRead, repo string) {
	ctx, cancel := context.WithTimeout(o.stopping, o.timeout)
	defer cancel()
	read.list.issues, read.err = o.github.OpenIssues(ctx, repo)
	read.list.readAt = o.now().UTC()
	key := strings.ToLower(repo)
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.running, key)
	if read.err == nil {
		o.kept[key] = read.list
	}
	close(read.done)
}

// openRequest is a request for the open issues of a repository the reader may
// see.
type openRequest struct {
	set ReadRepositories
	// repo is the configured spelling.
	repo   string
	refuse func(status int, code string)
}

// openRepo is the configured spelling of the repository when the reader may see
// its open issues, empty when not or when it accepts nothing.
func openRepo(ctx context.Context, grants grantStore, set ReadRepositories, reader store.Reader, operator bool, asked string) (string, error) {
	for name, user := range set.Users() {
		if !strings.EqualFold(name, asked) {
			continue
		}
		may := reader.All || user == reader.User
		// An operator with a grant hands its issues over.
		if !may && operator {
			granted, err := grants.Granted(ctx, reader.User, name)
			if err != nil {
				return "", err
			}
			may = granted
		}
		if may && slices.ContainsFunc(set.Accepted(), func(a string) bool { return strings.EqualFold(a, name) }) {
			return name, nil
		}
	}
	return "", nil
}

// openRequest refuses a request without a repository, for one the reader may
// not see or that accepts nothing, as for one that does not exist, and without
// a GitHub App.
func (o *openIssues) openRequest(w http.ResponseWriter, r *http.Request, reader store.Reader, operator bool) (openRequest, bool) {
	rec := recordOf(r.Context())
	out := openRequest{set: o.repositories(), refuse: func(status int, code string) {
		rec.set(func(r *record) { r.outcome = code })
		httpError(w, status, code)
	}}
	asked := r.URL.Query().Get("repo")
	if asked == "" {
		out.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
		return out, false
	}
	name, err := openRepo(r.Context(), o.store, out.set, reader, operator, asked)
	if err != nil {
		o.callers.internal(w, r, err)
		return out, false
	}
	if out.repo = name; name == "" {
		out.refuse(http.StatusNotFound, protocol.RefusedNoRepo)
		return out, false
	}
	if o.github == nil {
		out.refuse(http.StatusNotFound, protocol.RefusedNoGitHub)
		return out, false
	}
	return out, true
}

// takenIssue says which issues of the repository take no handover: the items
// and the collecting issues. Their text is not given.
func (o *openIssues) takenIssue(ctx context.Context, q openRequest) (func(number int, labels []string) bool, error) {
	numbers := map[int]bool{}
	add := func(found []int, err error) error {
		for _, n := range found {
			numbers[n] = true
		}
		return err
	}
	if err := add(o.store.ItemIssues(ctx, q.repo)); err != nil {
		return nil, err
	}
	if err := add(CollectingIssues(ctx, o.store, q.repo)); err != nil {
		return nil, err
	}
	return func(number int, labels []string) bool {
		return numbers[number] || hasName(labels, config.RefinementLabel)
	}, nil
}

// hasIssue says which issues of the repository partition has: those that take
// no handover, the proposals that are not refined and those of the intake. An
// issue with the accept label is one of them, at the latest after the next read
// of the reader.
func (o *openIssues) hasIssue(ctx context.Context, q openRequest) (func(number int, labels []string, refined bool) bool, error) {
	taken, err := o.takenIssue(ctx, q)
	if err != nil {
		return nil, err
	}
	numbers, proposed := map[int]bool{}, map[int]bool{}
	log, err := proposalEvents(ctx, o.store)
	if err != nil {
		return nil, err
	}
	proposals, err := openProposals(log, q.repo)
	if err != nil {
		return nil, err
	}
	for n := range proposals {
		proposed[n] = true
	}
	if o.held != nil {
		held, _ := o.held([]string{q.repo})
		for _, i := range held {
			numbers[i.Ref.Number] = true
		}
	}
	accepts, marked := q.set.Labels(q.repo).Accepts(), q.set.ProposalLabels(q.repo)
	return func(number int, labels []string, refined bool) bool {
		has := func(names []string) bool {
			return slices.ContainsFunc(labels, func(l string) bool { return hasName(names, l) })
		}
		return taken(number, labels) || numbers[number] || has(accepts) || !refined && (proposed[number] || has(marked))
	}, nil
}

func (o *openIssues) openIssues(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := o.callers.reader(w, r); ok {
		o.writeOpenIssues(w, r, reader, false)
	}
}

// writeOpenIssues answers GET /v1/open-issues for a reader, on either
// listener.
func (o *openIssues) writeOpenIssues(w http.ResponseWriter, r *http.Request, reader store.Reader, operator bool) {
	q, ok := o.openRequest(w, r, reader, operator)
	if !ok {
		return
	}
	anew := r.URL.Query().Get("refresh")
	if anew != "" && anew != "true" && anew != "false" {
		q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
		return
	}
	list, err := o.listOpen(r.Context(), q.repo, anew == "true")
	if err != nil {
		o.log.Error("open issues not read", "repo", q.repo, "error", err)
		q.refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
		return
	}
	has, err := o.hasIssue(r.Context(), q)
	if err != nil {
		o.callers.internal(w, r, err)
		return
	}
	marks, err := refinedMarks(r.Context(), o.store, q.repo)
	if err != nil {
		o.callers.internal(w, r, err)
		return
	}
	_, refinement := q.set.Refinement(q.repo)
	refine, _ := q.set.RefineLabels(q.repo)
	out := protocol.ReadOpenIssues{
		Version: protocol.ReadVersion, Repo: q.repo, ReadAt: list.readAt, Refinement: refinement,
		Issues: []protocol.ReadListedIssue{},
	}
	// The kept list is shared: nothing of it is changed.
	for _, i := range list.issues {
		i.Refined = marks[i.Number].refined(i.TextSHA256)
		if has(i.Number, i.Labels, i.Refined) {
			continue
		}
		i.Refine = hasName(i.Labels, refine)
		out.Issues = append(out.Issues, i)
	}
	writeFresh(w, r, out)
}

func (o *openIssues) openIssue(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := o.callers.reader(w, r); ok {
		o.writeOpenIssue(w, r, reader, false)
	}
}

// writeOpenIssue answers GET /v1/open-issue for a reader, on either listener.
func (o *openIssues) writeOpenIssue(w http.ResponseWriter, r *http.Request, reader store.Reader, operator bool) {
	q, ok := o.openRequest(w, r, reader, operator)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number < 1 {
		q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
		return
	}
	out, labels, err := o.github.OpenIssue(r.Context(), q.repo, number)
	if errors.Is(err, github.ErrNotFound) {
		q.refuse(http.StatusNotFound, protocol.RefusedNoIssue)
		return
	}
	if err != nil {
		o.log.Error("open issue not read", "repo", q.repo, "number", number, "error", err)
		q.refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
		return
	}
	// A proposal and an issue of the intake are handed over too, so their text
	// is given, though the list leaves them out.
	taken, err := o.takenIssue(r.Context(), q)
	if err != nil {
		o.callers.internal(w, r, err)
		return
	}
	if taken(number, labels) {
		q.refuse(http.StatusNotFound, protocol.RefusedNoIssue)
		return
	}
	out.Version, out.Repo, out.ReadAt = protocol.ReadVersion, q.repo, o.now().UTC()
	_, out.Refinement = q.set.Refinement(q.repo)
	if out.Refined, err = readRefined(r.Context(), o.store, q.repo, number, out.Title, out.Body); err != nil {
		o.callers.internal(w, r, err)
		return
	}
	writeFresh(w, r, out)
}

// writeFresh answers 200 with what no cache may keep.
func writeFresh(w http.ResponseWriter, r *http.Request, value any) {
	recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, value)
}
