// The read side for a signed-in person (ADR 0007, docs/read.md): the same
// state, stream and findings as for a read token, on the web listener. What a
// person sees is a store.Reader, so there is one visibility rule. What is only
// theirs is how long a stream holds and how many they may have open.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// DefaultPersonStreams is how many streams a person may have open at once.
const DefaultPersonStreams = 8

// The outcomes of a stream of a person that ended.
const (
	endedExpired     = streamEnded("token_expired")
	endedLink        = streamEnded("link_ended")
	endedDisabled    = streamEnded("user_disabled")
	endedRoleChanged = streamEnded("role_changed")
)

var (
	errTooManyStreams = errors.New("too many open streams")
	errOutdatedRoles  = errors.New("the roles of the account changed after the token was made")
)

// personStream is one open stream of a person.
type personStream struct {
	user  int64
	sub   string
	roles []string
	end   context.CancelCauseFunc
}

// seenRoles are the roles of the newest token of an account.
type seenRoles struct {
	issued time.Time
	roles  []string
}

// people knows the open streams of the signed-in persons and the roles of
// their newest tokens. It is kept in memory: a stop ends every stream anyway.
type people struct {
	mu    sync.Mutex
	limit int
	roles map[string]seenRoles // by sub
	open  map[*personStream]struct{}
}

func newPeople(limit int) *people {
	return &people{limit: limit, roles: map[string]seenRoles{}, open: map[*personStream]struct{}{}}
}

// see takes note of the roles of a token. A token that is not older than the
// newest one so far says what the roles are now: the open streams of the
// account with other roles end.
func (p *people) see(account webauth.Account) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if last, ok := p.roles[account.Sub]; ok && account.IssuedAt.Before(last.issued) {
		return
	}
	p.roles[account.Sub] = seenRoles{account.IssuedAt, account.Roles}
	for st := range p.open {
		if st.sub == account.Sub && !slices.Equal(st.roles, account.Roles) {
			st.end(endedRoleChanged)
		}
	}
}

// add counts a stream of an account that was seen. It refuses one whose roles
// are not those of the newest token, and one over the limit of its user.
func (p *people) add(st *personStream) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !slices.Equal(p.roles[st.sub].roles, st.roles) {
		return errOutdatedRoles
	}
	n := 0
	for other := range p.open {
		// A stream that was ended and has not returned yet holds no place.
		if other.user == st.user && !(other.sub == st.sub && !slices.Equal(other.roles, st.roles)) {
			n++
		}
	}
	if n >= p.limit {
		return errTooManyStreams
	}
	p.open[st] = struct{}{}
	return nil
}

func (p *people) remove(st *personStream) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.open, st)
}

// account checks the access token of the Authorization header; it answers a
// request without a good one itself.
func (s *Server) account(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (webauth.Account, bool) {
	rec := recordOf(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	unauthorized := func(reason string) {
		rec.set(func(r *record) { r.outcome = "refused:" + reason })
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpError(w, http.StatusUnauthorized, "a valid access token is required")
	}
	token, ok := bearer(r)
	if !ok {
		unauthorized("no_token")
		return webauth.Account{}, false
	}
	account, err := verifier.Verify(token)
	var refused *webauth.Refusal
	switch {
	case errors.As(err, &refused):
		unauthorized(refused.Reason)
	case err != nil:
		rec.set(func(r *record) { r.outcome = "keys_unavailable" })
		s.log.Error("sign-in not possible", "error", err)
		httpError(w, http.StatusServiceUnavailable, "sign-in is not possible at the moment")
	default:
		return account, true
	}
	return webauth.Account{}, false
}

// person is who the access token of a request signs in, and what they may
// read. An account without a link reads nothing.
func (s *Server) person(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (store.Reader, webauth.Account, bool) {
	account, ok := s.account(w, r, verifier)
	if !ok {
		return store.Reader{}, account, false
	}
	rec := recordOf(r.Context())
	reader, err := s.store.AccountReader(r.Context(), account.Sub, seesAll(account))
	if errors.Is(err, store.ErrNotFound) {
		rec.set(func(r *record) { r.outcome = codeNotLinked })
		writeJSON(w, http.StatusForbidden, map[string]string{"error": codeNotLinked, "sub": account.Sub})
		return store.Reader{}, account, false
	}
	if errors.Is(err, store.ErrUserDisabled) {
		rec.set(func(r *record) { r.outcome = codeUserDisabled })
		writeJSON(w, http.StatusForbidden, map[string]string{"error": codeUserDisabled})
		return store.Reader{}, account, false
	}
	if err != nil {
		s.internal(w, r, err)
		return store.Reader{}, account, false
	}
	rec.set(func(r *record) { r.user = reader.User })
	s.people.see(account)
	return reader, account, true
}

// seesAll reports whether a person sees what belongs to every user; the role
// operator alone shows nothing more.
func seesAll(account webauth.Account) bool { return slices.Contains(account.Roles, webauth.RoleAdmin) }

// personEvents serves GET /v1/events for a person. The stream holds as long as
// the token is accepted, the account is linked to the same user and no newer
// token names other roles; the reader goes on with a new token and its last
// position.
func (s *Server) personEvents(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) {
	reader, account, ok := s.person(w, r, verifier)
	if !ok {
		return
	}
	rec := recordOf(r.Context())
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	st := &personStream{user: reader.UserID, sub: account.Sub, roles: account.Roles, end: cancel}
	switch err := s.people.add(st); {
	case errors.Is(err, errOutdatedRoles):
		rec.set(func(r *record) { r.outcome = "outdated_roles" })
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpError(w, http.StatusUnauthorized, err.Error()+"; renew the token")
		return
	case err != nil:
		rec.set(func(r *record) { r.outcome = "too_many_streams" })
		httpError(w, http.StatusTooManyRequests,
			fmt.Sprintf("too many open streams: at most %d per person", s.people.limit))
		return
	}
	defer s.people.remove(st)

	// The end of what the verifier accepts.
	deadline := account.Expiry.Add(webauth.Leeway)
	expiry := time.AfterFunc(deadline.Sub(s.now()), func() { cancel(endedExpired) })
	defer expiry.Stop()
	s.writeStream(ctx, w, r, func(ctx context.Context) (store.Reader, error) {
		if s.now().After(deadline) {
			return store.Reader{}, endedExpired
		}
		now, err := s.store.AccountReader(ctx, account.Sub, reader.All)
		if errors.Is(err, store.ErrNotFound) || err == nil && now.UserID != reader.UserID {
			return store.Reader{}, endedLink
		}
		if errors.Is(err, store.ErrUserDisabled) {
			return store.Reader{}, endedDisabled
		}
		return now, err
	})
}
