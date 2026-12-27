package dispatcher

// The tokens of the session app (ADR 0015): a job carries one, and the worker
// that holds its lease gets a new one. None is stored or logged.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// sessionTokenTimeout bounds the wait for GitHub: a claim is open meanwhile.
	sessionTokenTimeout = 5 * time.Second
	// sessionTokenRetry is how long after a failure no pull asks GitHub again
	// for the same repository and role.
	sessionTokenRetry = time.Minute
)

// SessionTokens makes a token of the session app for a session, see
// github.Client.SessionToken. No error of it holds a token.
type SessionTokens func(ctx context.Context, repo, role, resultSchema string) (protocol.SessionToken, error)

// tokenFailures are the last failures to get a token, by repository and role.
type tokenFailures struct {
	mu    sync.Mutex
	until map[string]time.Time
	errs  map[string]error
}

func (s *Server) makeSessionToken(ctx context.Context, repo string, session protocol.Session) (*protocol.SessionToken, error) {
	ctx, cancel := context.WithTimeout(ctx, sessionTokenTimeout)
	defer cancel()
	token, err := s.sessionTokens(ctx, repo, session.Role, session.ResultSchema)
	if err != nil {
		return nil, err
	}
	return &token, nil
}

// admitToken is makeSessionToken for a claim: a failure is logged and keeps the
// jobs of that repository and role in the queue for sessionTokenRetry.
func (s *Server) admitToken(ctx context.Context, repo string, session protocol.Session) (*protocol.SessionToken, error) {
	key := strings.ToLower(repo) + " " + session.Role + " " + session.ResultSchema
	f := &s.tokenFailures
	f.mu.Lock()
	until, err := f.until[key], f.errs[key]
	f.mu.Unlock()
	if s.now().Before(until) {
		return nil, err
	}
	token, err := s.makeSessionToken(ctx, repo, session)
	// A claim that was given up says nothing about GitHub.
	if err == nil || ctx.Err() != nil {
		return token, err
	}
	s.log.Warn("no token of the session app, the job waits", "repo", repo, "role", session.Role, "error", err)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.until == nil {
		f.until, f.errs = map[string]time.Time{}, map[string]error{}
	}
	f.until[key], f.errs[key] = s.now().Add(sessionTokenRetry), err
	return nil, err
}

// token gives the worker that holds the lease of a job a new token for it.
func (s *Server) token(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.TokenRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	lost := func() {
		rec.set(func(r *record) { r.outcome = "lease_lost" })
		s.reply(w, r, http.StatusOK, &protocol.TokenResponse{Header: header, Status: protocol.StatusLeaseLost})
	}
	ref, ok := leaseRef(req.Lease)
	if !ok {
		lost()
		return
	}
	info, known := s.leaseJob(r, id, ref)
	// held answers when the lease does not hold.
	held := func() bool {
		err := s.store.CheckLease(r.Context(), id.WorkerID, ref)
		switch {
		case errors.Is(err, store.ErrLeaseLost):
			lost()
		case err != nil:
			s.internal(w, r, err)
		}
		return err == nil
	}
	if !held() {
		return
	}
	// A lease that holds and could not be read is a failure of the store, not a
	// lost one.
	if !known {
		s.internal(w, r, errors.New("dispatcher: the job of the lease could not be read"))
		return
	}
	if req.JobID != jobPrefix+strconv.FormatInt(info.JobID, 10) {
		lost()
		return
	}
	if s.sessionTokens == nil {
		rec.set(func(r *record) { r.outcome = "no_session_app" })
		httpError(w, http.StatusNotFound, "no session app is configured")
		return
	}
	if info.Session.NoTools != nil {
		rec.set(func(r *record) { r.outcome = "no_tools" })
		httpError(w, http.StatusNotFound, "a session without tools gets no token")
		return
	}
	token, err := s.makeSessionToken(r.Context(), info.Item.Repo, info.Session)
	if err != nil {
		rec.set(func(r *record) { r.outcome = "no_session_token" })
		rec.context(s.log).Warn("no token of the session app", "repo", info.Item.Repo, "role", info.Session.Role, "error", err)
		httpError(w, http.StatusServiceUnavailable, "GitHub gave no token")
		return
	}
	// The lease may have ended while GitHub was asked.
	if !held() {
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	s.reply(w, r, http.StatusOK, &protocol.TokenResponse{Header: header, Status: protocol.StatusOK, GitHubToken: token})
}
