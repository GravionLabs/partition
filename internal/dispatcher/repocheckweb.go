// What a repository lacks to be delivered, for an admin on the web listener
// (docs/read.md). It is the list of partition repo check. What was read of
// GitHub is kept; what the store holds is asked for each answer.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/webauth"
)

// repoCheckKept is how long what was read of GitHub is kept.
const repoCheckKept = time.Hour

// RepositoryCheckSource is what the check of a repository is made of, as of
// partition repo check.
type RepositoryCheckSource struct {
	// Settings are partition.yaml with what the store holds.
	Settings func(config.Stored) (*config.File, error)
	GitHub   RepositoryReader
}

// repositoryCheckStore is what the check asks of the store for each answer;
// *store.Store is one.
type repositoryCheckStore interface {
	repositorySettings
	userGrantStore
}

// repositoryChecks answers for what a repository lacks to be delivered.
type repositoryChecks struct {
	callers *callers
	store   repositoryCheckStore
	// source is nil without a GitHub App.
	source *RepositoryCheckSource
	now    func() time.Time
	// A read of GitHub ends after timeout, or when stopping does.
	timeout  time.Duration
	stopping context.Context

	// The kept answers and the reads that run, by the name of the repository
	// in lower case.
	mu      sync.Mutex
	kept    map[string]*checkRead
	running map[string]*checkRead
}

// checkRead is one read of GitHub; lines, base, readAt and answered are set
// when done closes.
type checkRead struct {
	// key is what of the settings of the repository the read was made with.
	key      string
	done     chan struct{}
	lines    []RepositoryLine
	base     string
	readAt   time.Time
	answered bool
}

// checkKey changes with every setting that the lines of GitHub depend on. The
// user does not: its line is made for each answer.
func checkKey(current *config.File, repo config.Repo) (string, error) {
	repo.Repo, repo.User = strings.ToLower(repo.Repo), ""
	key, err := json.Marshal([]any{repo, current.Labels(repo.Repo), current.ReviewProposals(repo.Repo)})
	return string(key), err
}

// checkedRepository is the kept read while it is young and was made with the
// same settings, unless anew, and else the read that runs or a new one. The
// read does not end with the request that started it, but after the request
// timeout.
func (c *repositoryChecks) checkedRepository(ctx context.Context, check RepositoryCheck, key string, anew bool) (*checkRead, error) {
	name := strings.ToLower(check.Repo.Repo)
	c.mu.Lock()
	if kept := c.kept[name]; !anew && kept != nil && kept.key == key && c.now().Sub(kept.readAt) < repoCheckKept {
		c.mu.Unlock()
		return kept, nil
	}
	read := c.running[name]
	if read == nil || read.key != key {
		read = &checkRead{key: key, done: make(chan struct{})}
		if c.running == nil {
			c.running, c.kept = map[string]*checkRead{}, map[string]*checkRead{}
		}
		c.running[name] = read
		go c.readCheck(read, name, check)
	}
	c.mu.Unlock()
	select {
	case <-read.done:
		return read, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *repositoryChecks) readCheck(read *checkRead, name string, check RepositoryCheck) {
	ctx, cancel := context.WithTimeout(c.stopping, c.timeout)
	defer cancel()
	answering := &answeringReader{reader: check.GitHub}
	check.GitHub = answering
	read.lines, read.base = checkRepository(ctx, check)
	read.readAt = c.now().UTC()
	// A read that was cut off, or of which GitHub answered nothing, failed.
	read.answered = answering.answered && ctx.Err() == nil
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running[name] == read {
		delete(c.running, name)
	}
	if read.answered {
		for other, kept := range c.kept {
			if c.now().Sub(kept.readAt) >= repoCheckKept {
				delete(c.kept, other)
			}
		}
		c.kept[name] = read
	}
	close(read.done)
}

// answeringReader notes whether GitHub answered any read; that something is
// not there is an answer.
type answeringReader struct {
	reader   RepositoryReader
	answered bool
}

func (a *answeringReader) note(err error) {
	if err == nil || errors.Is(err, github.ErrNotFound) {
		a.answered = true
	}
}

func (a *answeringReader) Installation(ctx context.Context, repo string) (github.Installation, error) {
	v, err := a.reader.Installation(ctx, repo)
	a.note(err)
	return v, err
}

func (a *answeringReader) BranchHead(ctx context.Context, repo, branch string) (string, error) {
	v, err := a.reader.BranchHead(ctx, repo, branch)
	a.note(err)
	return v, err
}

func (a *answeringReader) Labels(ctx context.Context, repo string) ([]string, error) {
	v, err := a.reader.Labels(ctx, repo)
	a.note(err)
	return v, err
}

func (a *answeringReader) MergeSettings(ctx context.Context, repo string) (github.MergeSettings, error) {
	v, err := a.reader.MergeSettings(ctx, repo)
	a.note(err)
	return v, err
}

func (a *answeringReader) CheckRunCount(ctx context.Context, repo, sha string) (int, error) {
	v, err := a.reader.CheckRunCount(ctx, repo, sha)
	a.note(err)
	return v, err
}

func (a *answeringReader) StatusCount(ctx context.Context, repo, sha string) (int, error) {
	v, err := a.reader.StatusCount(ctx, repo, sha)
	a.note(err)
	return v, err
}

func (a *answeringReader) File(ctx context.Context, repo, path, ref string) ([]byte, error) {
	v, err := a.reader.File(ctx, repo, path, ref)
	a.note(err)
	return v, err
}

// repositoryCheckHandler serves GET /v1/github/repository-check to an admin.
func (c *repositoryChecks) repositoryCheckHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, account, ok := c.callers.person(w, r, verifier)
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
		name, anew := r.URL.Query().Get("repo"), r.URL.Query().Get("refresh")
		if !ValidRepositoryName(name) || anew != "" && anew != "true" && anew != "false" {
			refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		if c.source == nil {
			refuse(http.StatusNotFound, protocol.RefusedNoGitHub)
			return
		}
		settings, err := c.store.Settings(r.Context())
		if err != nil {
			c.callers.internal(w, r, err)
			return
		}
		stored, err := DecodeRepositories(settings)
		if err != nil {
			c.callers.internal(w, r, err)
			return
		}
		current, err := c.source.Settings(stored)
		if err != nil {
			c.callers.internal(w, r, err)
			return
		}
		check := RepositoryCheck{
			Settings: current, Repo: RepositoryToCheck(current, name),
			GitHub: c.source.GitHub, Grant: StoreGrant(c.store),
		}
		key, err := checkKey(current, check.Repo)
		if err != nil {
			c.callers.internal(w, r, err)
			return
		}
		read, err := c.checkedRepository(r.Context(), check, key, anew == "true")
		if err != nil {
			// The request ended before the read.
			refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
			return
		}
		// The kept lines are shared.
		lines := slices.Clone(read.lines)
		user := userLine(r.Context(), check)
		if i := slices.IndexFunc(lines, func(l RepositoryLine) bool { return l.Name == user.Name }); i >= 0 {
			lines[i] = user
		}
		answer := protocol.RepositoryCheck{
			Version: protocol.ReadVersion, Repo: check.Repo.Repo, Base: read.base,
			Lines: make([]protocol.RepositoryCheckLine, len(lines)), ReadAt: read.readAt,
		}
		for i, l := range lines {
			answer.Lines[i] = protocol.RepositoryCheckLine{
				Requirement: l.Name, Required: l.Required, State: l.State, Reason: l.Reason, Do: l.Do, Doc: l.Doc,
			}
		}
		rec.set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, answer)
	}
}

func (a *answeringReader) TrainCI(ctx context.Context, repo, ref string) (bool, error) {
	v, err := a.reader.TrainCI(ctx, repo, ref)
	a.note(err)
	return v, err
}
