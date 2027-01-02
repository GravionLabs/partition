// The repositories the GitHub App of the instance can reach, for an admin on
// the web listener (docs/read.md). GitHub is asked only when the list is asked
// for, once for requests at the same time, and an answer is kept.

package dispatcher

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// reachableKept is how long an answer of GitHub is kept.
const reachableKept = 5 * time.Minute

// repositorySettings are what the store holds of the repositories;
// *store.Store is one.
type repositorySettings interface {
	Settings(ctx context.Context) ([]store.Setting, error)
}

// reachable answers for the repositories the GitHub App can reach.
type reachable struct {
	callers *callers
	store   repositorySettings
	// list reads GitHub; nil without a GitHub App.
	list func(context.Context) (protocol.ReachableRepositories, error)
	now  func() time.Time
	log  *slog.Logger
	// A read of GitHub ends after timeout, or when stopping does.
	timeout  time.Duration
	stopping context.Context

	// The kept list and the read that runs.
	mu      sync.Mutex
	kept    *protocol.ReachableRepositories
	running *reachableRead
}

// reachableRead is one read of GitHub; list and err are set when done closes.
type reachableRead struct {
	done chan struct{}
	list protocol.ReachableRepositories
	err  error
}

// reachableRepositories is the kept list while it is young, unless anew, and
// else that of the read that runs or of a new one. The read does not end with
// the request that started it, but after the request timeout.
func (a *reachable) reachableRepositories(ctx context.Context, anew bool) (protocol.ReachableRepositories, error) {
	a.mu.Lock()
	if !anew && a.kept != nil && a.now().Sub(a.kept.ReadAt) < reachableKept {
		kept := *a.kept
		a.mu.Unlock()
		return kept, nil
	}
	read := a.running
	if read == nil {
		read = &reachableRead{done: make(chan struct{})}
		a.running = read
		go a.readReachable(read)
	}
	a.mu.Unlock()
	select {
	case <-read.done:
		return read.list, read.err
	case <-ctx.Done():
		return protocol.ReachableRepositories{}, ctx.Err()
	}
}

func (a *reachable) readReachable(read *reachableRead) {
	ctx, cancel := context.WithTimeout(a.stopping, a.timeout)
	defer cancel()
	read.list, read.err = a.list(ctx)
	read.list.Version, read.list.ReadAt = protocol.ReadVersion, a.now().UTC()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running = nil
	// A list of which nothing could be read is not kept as an empty one.
	if read.err == nil && (len(read.list.Unread) == 0 || len(read.list.Repositories) > 0) {
		a.kept = &read.list
	}
	close(read.done)
}

// repositoriesHandler serves GET /v1/github/repositories to an admin.
func (a *reachable) repositoriesHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, account, ok := a.callers.person(w, r, verifier)
		if !ok {
			return
		}
		rec := recordOf(r.Context())
		refuse := func(status int, code string) {
			rec.set(func(r *record) { r.outcome = code })
			httpError(w, status, code)
		}
		if !isAdmin(account) {
			refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		anew := r.URL.Query().Get("refresh")
		if anew != "" && anew != "true" && anew != "false" {
			refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		if a.list == nil {
			refuse(http.StatusNotFound, protocol.RefusedNoGitHub)
			return
		}
		list, err := a.reachableRepositories(r.Context(), anew == "true")
		if err != nil {
			a.log.Error("repositories of the GitHub App not read", "error", err)
			refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
			return
		}
		// What the store holds is asked for each answer, not kept.
		settings, err := a.store.Settings(r.Context())
		if err != nil {
			a.callers.internal(w, r, err)
			return
		}
		stored, err := DecodeRepositories(settings)
		if err != nil {
			a.callers.internal(w, r, err)
			return
		}
		held := map[string]bool{}
		for _, repo := range stored.Repos {
			held[strings.ToLower(repo.Repo)] = true
		}
		// The kept list is shared.
		list.Repositories = slices.Clone(list.Repositories)
		for i := range list.Repositories {
			list.Repositories[i].Stored = held[strings.ToLower(list.Repositories[i].Repo)]
		}
		rec.set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, list)
	}
}
