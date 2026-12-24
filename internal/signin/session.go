// The access tokens of a stored sign-in, for a process that runs long.

package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Session is a stored sign-in in use. It keeps the access token in memory.
type Session struct {
	file   string
	web    string
	client *http.Client

	mu     sync.Mutex
	access string
	until  time.Time
	// secrets are all tokens seen, for Redact.
	secrets []string
}

// Open reads the sign-in of a file.
func Open(file string) (*Session, error) {
	kept, err := read(file)
	if err != nil {
		return nil, err
	}
	c, err := client(kept.CAFile)
	if err != nil {
		return nil, err
	}
	return &Session{file: file, web: kept.Web, client: c, secrets: []string{kept.RefreshToken}}, nil
}

// Web is the address of the web listener the person signed in for.
func (s *Session) Web() string { return s.web }

// Client verifies the certificate of the web listener.
func (s *Session) Client() *http.Client { return s.client }

// Redact takes every token of the session out of a text.
func (s *Session) Redact(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, "[token]")
	}
	return text
}

func (s *Session) remember(secrets ...string) {
	for _, secret := range secrets {
		if secret != "" && !slices.Contains(s.secrets, secret) {
			s.secrets = append(s.secrets, secret)
		}
	}
}

// AccessToken returns an access token that is still valid, from the refresh
// token of the file when needed. A refresh token the provider replaces is
// stored before anything else happens.
func (s *Session) AccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access != "" && time.Now().Before(s.until) {
		// A sign-out ends the use of the token in memory too.
		if _, err := read(s.file); err != nil {
			s.access = ""
			return "", err
		}
		return s.access, nil
	}
	s.access = ""
	unlock, err := lock(s.file)
	if err != nil {
		return "", err
	}
	defer unlock()
	// Read under the lock: another process may have stored a new one.
	kept, err := read(s.file)
	if err != nil {
		return "", err
	}
	s.remember(kept.RefreshToken)
	// A token goes only where the person signed in for when this process
	// started.
	if kept.Web != s.web {
		return "", errors.New("the sign-in is for another dispatcher now; start this server again")
	}
	r, err := send(ctx, s.client, http.MethodPost, kept.TokenURL, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {kept.ClientID}, "refresh_token": {kept.RefreshToken},
	}, "")
	if err != nil {
		return "", fmt.Errorf("cannot reach the identity provider: %w", err)
	}
	if r.status != http.StatusOK {
		if r.errorCode() == "invalid_grant" {
			return "", ErrEnded
		}
		return "", fmt.Errorf("the identity provider refused to renew the sign-in (%d %s)", r.status, r.errorCode())
	}
	var got tokens
	if err := json.Unmarshal(r.body, &got); err != nil || got.Access == "" {
		return "", errors.New("the tokens of the identity provider cannot be read")
	}
	s.remember(got.Access, got.Refresh)
	if got.Refresh != "" && got.Refresh != kept.RefreshToken {
		kept.RefreshToken = got.Refresh
		if err := write(s.file, kept); err != nil {
			return "", err
		}
	}
	s.access, s.until = got.Access, time.Now().Add(time.Duration(got.ExpiresIn)*time.Second-early)
	return s.access, nil
}
