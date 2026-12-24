// Package signintest is a stand-in of an identity provider for tests: the
// device flow, refresh tokens that are replaced at each use, and their end, over
// HTTPS. It signs access tokens with the keys of a webauthtest issuer, and
// answers as a web listener too, for a test without a dispatcher.
package signintest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

// ClientID is the client of the command line.
const ClientID = "partition-cli"

// Provider is the stand-in.
type Provider struct {
	// URL is the iss of its tokens and the address of its web listener.
	URL  string
	Keys *webauthtest.Issuer

	mu     sync.Mutex
	state  State
	issued int
	// refresh holds the refresh tokens that are good now.
	refresh map[string]bool
}

// State is what a test tells the provider to do.
type State struct {
	// Claims are added to those of the access tokens of "account-1".
	Claims map[string]any
	// Answers are the refusals of the polls before the tokens are given.
	Answers []string
	// ExpiresIn is the life of a device code, in seconds.
	ExpiresIn int
	// NoClient: the provider has no client of the command line.
	NoClient bool
	// NoCLIClient: the web listener names none.
	NoCLIClient bool
	// Down: the addresses that end a session fail.
	Down bool
}

// New starts a provider.
func New(t *testing.T) *Provider {
	t.Helper()
	p := &Provider{Keys: webauthtest.New(t), refresh: map[string]bool{}, state: State{ExpiresIn: 600}}
	server := httptest.NewTLSServer(http.HandlerFunc(p.serve))
	t.Cleanup(server.Close)
	p.URL = server.URL
	return p
}

// Set changes what the provider does.
func (p *Provider) Set(change func(*State)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(&p.state)
}

// EndSessions ends every refresh token.
func (p *Provider) EndSessions() {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.refresh)
}

// Sessions counts the refresh tokens that are good.
func (p *Provider) Sessions() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.refresh)
}

func (p *Provider) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	answer := func(status int, value any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	refuse := func(code string) { answer(http.StatusBadRequest, map[string]string{"error": code}) }
	tokens := func() {
		p.issued++
		refresh := fmt.Sprintf("refresh-SECRET-%d", p.issued)
		p.refresh[refresh] = true
		claims := map[string]any{"iss": p.URL}
		maps.Copy(claims, p.state.Claims)
		answer(http.StatusOK, map[string]any{
			"access_token": p.Keys.Token("account-1", time.Now(), claims), "refresh_token": refresh, "expires_in": 300,
		})
	}
	form := r.PostFormValue
	switch r.URL.Path {
	case "/config.json":
		config := map[string]string{"issuer": p.URL, "client_id": "partition-web"}
		if !p.state.NoCLIClient {
			config["cli_client_id"] = ClientID
		}
		answer(http.StatusOK, config)
	case "/v1/me":
		answer(http.StatusOK, map[string]any{"user": "alice", "roles": []string{"admin"}})
	case "/.well-known/openid-configuration":
		answer(http.StatusOK, map[string]string{
			"issuer": p.URL, "device_authorization_endpoint": p.URL + "/device", "token_endpoint": p.URL + "/token",
			"end_session_endpoint": p.URL + "/logout", "revocation_endpoint": p.URL + "/revoke",
		})
	case "/device":
		if p.state.NoClient || form("client_id") != ClientID {
			answer(http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
			return
		}
		answer(http.StatusOK, map[string]any{
			"device_code": "device-SECRET", "user_code": "ABCD-EFGH", "verification_uri": p.URL + "/verify",
			"interval": 1, "expires_in": p.state.ExpiresIn,
		})
	case "/token":
		if form("grant_type") == "refresh_token" {
			// A refresh token is good once.
			if !p.refresh[form("refresh_token")] {
				refuse("invalid_grant")
				return
			}
			delete(p.refresh, form("refresh_token"))
			tokens()
			return
		}
		if len(p.state.Answers) > 0 {
			code := p.state.Answers[0]
			p.state.Answers = p.state.Answers[1:]
			refuse(code)
			return
		}
		tokens()
	case "/logout", "/revoke":
		if p.state.Down {
			answer(http.StatusInternalServerError, map[string]string{"error": "server_error"})
			return
		}
		delete(p.refresh, form("refresh_token"))
		delete(p.refresh, form("token"))
		answer(http.StatusOK, map[string]string{})
	default:
		http.NotFound(w, r)
	}
}
