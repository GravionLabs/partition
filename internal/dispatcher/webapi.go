package dispatcher

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/webauth"
)

// The paths of the API of the web listener.
const (
	pathWebConfig = "/config.json"
	pathMe        = "/v1/me"
)

// codeNotLinked is the fixed code of an account without a link to a user.
const codeNotLinked = "account_not_linked"

// WebOptions configure who signs in to the web app.
type WebOptions struct {
	// Verifier checks the access tokens. Required.
	Verifier *webauth.Verifier
	// Issuer and ClientID are what the app signs in with; IssuerOrigin is the
	// origin of Issuer, which the app may connect to.
	Issuer       string
	IssuerOrigin string
	ClientID     string
}

// webHandler is the handler of the web listener. Only the access token of a
// person signs in here: no exchange of workers and no read token exists.
func (s *Server) webHandler(opts *WebOptions) http.Handler {
	var connect []string
	mux := http.NewServeMux()
	if opts != nil {
		connect = []string{opts.IssuerOrigin}
		mux.HandleFunc("GET "+pathWebConfig, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"issuer": opts.Issuer, "client_id": opts.ClientID})
		})
		mux.HandleFunc("GET "+pathMe, s.me(opts.Verifier))
	}
	// Nothing else under /v1/ is a page of the app.
	mux.Handle("/v1/", http.NotFoundHandler())
	mux.Handle("/", web.Handler(connect...))

	bounded := http.TimeoutHandler(mux, s.timeout, `{"error":"request timeout"}`)
	return s.logged(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Set for every answer; the app sets it again with the nonce of its
		// page.
		h := w.Header()
		h.Set("Content-Security-Policy", web.Policy("none", connect...))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		bounded.ServeHTTP(w, r)
	}))
}

// me answers who the access token of the Authorization header signs in: the
// user its account is linked to, and the roles. Nothing is made by a sign-in.
func (s *Server) me(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
			return
		}
		account, err := verifier.Verify(token)
		var refused *webauth.Refusal
		switch {
		case errors.As(err, &refused):
			unauthorized(refused.Reason)
			return
		case err != nil:
			rec.set(func(r *record) { r.outcome = "keys_unavailable" })
			s.log.Error("sign-in not possible", "error", err)
			httpError(w, http.StatusServiceUnavailable, "sign-in is not possible at the moment")
			return
		}
		user, err := s.store.AccountUser(r.Context(), account.Sub)
		if errors.Is(err, store.ErrNotFound) {
			rec.set(func(r *record) { r.outcome = codeNotLinked })
			writeJSON(w, http.StatusForbidden, map[string]string{"error": codeNotLinked, "sub": account.Sub})
			return
		}
		if err != nil {
			s.internal(w, r, err)
			return
		}
		rec.set(func(r *record) { r.user, r.outcome = user, "ok" })
		writeJSON(w, http.StatusOK, struct {
			User  string   `json:"user"`
			Roles []string `json:"roles"`
		}{user, account.Roles})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
