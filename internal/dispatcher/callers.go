package dispatcher

// Who asks and how they are answered: what the handlers of both listeners
// share. It knows none of the parts that use it.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// callerStore tells who a token or an account is; *store.Store is one.
type callerStore interface {
	Authenticate(ctx context.Context, token string) (store.Identity, error)
	AuthenticateReader(ctx context.Context, token string) (store.Reader, error)
	AccountReader(ctx context.Context, sub string, all bool) (store.Reader, error)
}

// callers checks who sends a request and answers the one it refuses. Each part
// of the API gets it, and a handler asks it before it reads anything.
type callers struct {
	store callerStore
	log   *slog.Logger
	// people are told the roles of each token of a person.
	people *people
}

// authenticated checks the token before the handler runs: a missing, unknown
// or revoked token is 401. User and worker come from the token only.
func (c *callers) authenticated(next func(http.ResponseWriter, *http.Request, store.Identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := recordOf(r.Context())
		token, ok := bearer(r)
		if !ok {
			rec.set(func(r *record) { r.outcome = "no_token" })
			httpError(w, http.StatusUnauthorized, "a bearer token is required")
			return
		}
		id, err := c.store.Authenticate(r.Context(), token)
		switch {
		case errors.Is(err, store.ErrUnknownToken):
			rec.set(func(r *record) { r.outcome = "unknown_token" })
			httpError(w, http.StatusUnauthorized, "unknown token")
			return
		case errors.Is(err, store.ErrRevokedToken):
			rec.set(func(r *record) { r.outcome = "revoked_token" })
			httpError(w, http.StatusUnauthorized, "revoked token")
			return
		case err != nil:
			c.internal(w, r, err)
			return
		}
		rec.set(func(r *record) { r.user, r.worker = id.User, id.Worker })
		next(w, r, id)
	}
}

// reader checks the read token of a request; a missing, unknown, revoked or
// worker token is 401.
func (c *callers) reader(w http.ResponseWriter, r *http.Request) (store.Reader, string, bool) {
	rec := recordOf(r.Context())
	token, ok := bearer(r)
	if !ok {
		rec.set(func(r *record) { r.outcome = "no_token" })
		httpError(w, http.StatusUnauthorized, "a bearer token is required")
		return store.Reader{}, "", false
	}
	reader, err := c.store.AuthenticateReader(r.Context(), token)
	switch {
	case errors.Is(err, store.ErrUnknownToken):
		rec.set(func(r *record) { r.outcome = "unknown_token" })
		httpError(w, http.StatusUnauthorized, "unknown token")
	case errors.Is(err, store.ErrRevokedToken):
		rec.set(func(r *record) { r.outcome = "revoked_token" })
		httpError(w, http.StatusUnauthorized, "revoked token")
	case err != nil:
		c.internal(w, r, err)
	default:
		rec.set(func(r *record) { r.user = reader.User })
		return reader, token, true
	}
	return store.Reader{}, "", false
}

// account checks the access token of the Authorization header; it answers a
// request without a good one itself.
func (c *callers) account(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (webauth.Account, bool) {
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
		c.log.Error("sign-in not possible", "error", err)
		httpError(w, http.StatusServiceUnavailable, "sign-in is not possible at the moment")
	default:
		return account, true
	}
	return webauth.Account{}, false
}

// person is who the access token of a request signs in, and what they may
// read. An account without a link reads nothing.
func (c *callers) person(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (store.Reader, webauth.Account, bool) {
	account, ok := c.account(w, r, verifier)
	if !ok {
		return store.Reader{}, account, false
	}
	rec := recordOf(r.Context())
	reader, err := c.store.AccountReader(r.Context(), account.Sub, seesAll(account))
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
		c.internal(w, r, err)
		return store.Reader{}, account, false
	}
	rec.set(func(r *record) { r.user = reader.User })
	c.people.see(account)
	return reader, account, true
}

// asWriter is a read whose answer depends on whether the person has a role that
// changes anything.
func (c *callers) asWriter(verifier *webauth.Verifier,
	write func(http.ResponseWriter, *http.Request, store.Reader, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if reader, account, ok := c.person(w, r, verifier); ok {
			write(w, r, reader, mayWrite(account))
		}
	}
}

// decode reads the body as the message m; an invalid message is 400.
func (c *callers) decode(w http.ResponseWriter, r *http.Request, m protocol.Message) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		err = protocol.Decode(body, m)
	}
	if err != nil {
		recordOf(r.Context()).set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

// reply writes a protocol message with a status.
func (c *callers) reply(w http.ResponseWriter, r *http.Request, status int, m protocol.Message) {
	data, err := protocol.Encode(m)
	if err != nil {
		c.internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func (c *callers) internal(w http.ResponseWriter, r *http.Request, err error) {
	recordOf(r.Context()).set(func(r *record) { r.outcome = "error" })
	recordOf(r.Context()).context(c.log).Error("request failed", "exchange", exchange(r), "error", err)
	httpError(w, http.StatusInternalServerError, "internal error")
}

func httpError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
