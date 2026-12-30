package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// renewBefore is how long before its expiry an installation token is replaced.
const renewBefore = 10 * time.Minute

// reads are the read permissions a token asks for, of those the installation
// grants.
var reads = []string{"contents", "issues", "pull_requests", "metadata", "checks", "statuses", "actions", "vulnerability_alerts"}

type installationToken struct {
	value   string
	expires time.Time
}

// parseKey reads the private key of the app. No error repeats the content.
func parseKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("github: the app key is not a PEM file")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if key, ok := parsed.(*rsa.PrivateKey); err == nil && ok {
		return key, nil
	}
	return nil, errors.New("github: the app key is not an RSA private key")
}

// jwt signs the short-lived token of the app itself.
func (c *Client) jwt() (string, error) {
	now := c.now().Unix()
	part := func(v any) string {
		data, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(data)
	}
	unsigned := part(map[string]string{"alg": "RS256", "typ": "JWT"}) + "." +
		part(map[string]any{"iat": now - 60, "exp": now + 540, "iss": c.appID})
	sum := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", errors.New("github: cannot sign with the app key")
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// scope is what a token may do besides reading.
type scope int

const (
	// scopeRead reads and writes nothing.
	scopeRead scope = iota
	// scopeIssues writes issues and nothing else: the handover and
	// the close.
	scopeIssues
	// scopeMerge writes contents and pull requests and nothing else: the
	// merge of a pull request.
	scopeMerge
	// scopeWorkflows is scopeMerge with workflow files: the merge of a pull
	// request that changes some the accepted text releases, and the branch of a
	// merge train with one. Every other merge has a token that cannot write them.
	scopeWorkflows
	// scopePulls writes pull requests and nothing else: a comment on one. GitHub
	// refuses that to a token that may write issues only, although the comment
	// goes to the path of an issue.
	scopePulls
	// scopeActions writes Actions and nothing else: the start of a candidate
	// workflow, the second start of the failed runs of a merge train and the
	// cancel of the runs of a dropped one.
	scopeActions
	// scopeSettings may write contents and nothing else; it writes nothing.
	// GitHub shows the merge settings of a repository to no lesser token.
	scopeSettings
	// scopeStatuses writes commit statuses and nothing else: the one of a pull
	// request whose merge train is green.
	scopeStatuses
)

// writes are the write permissions of a scope; a token of the scope asks for
// them alone.
var writes = map[scope][]string{
	scopeIssues:    {"issues"},
	scopeMerge:     {"contents", "pull_requests"},
	scopeWorkflows: {"contents", "pull_requests", "workflows"},
	scopePulls:     {"pull_requests"},
	scopeActions:   {"actions"},
	scopeSettings:  {"contents"},
	scopeStatuses:  {"statuses"},
}

// errNoActionsWrite names the right a start of a workflow needs.
var errNoActionsWrite = errors.New("the app needs the permission Actions: write; add it to the app and accept it on the installation")

// errNoWorkflowsWrite names the right a merge of workflow files needs.
var errNoWorkflowsWrite = errors.New("the app needs the permission Workflows: write; add it to the app and accept it on the installation")

// tokenKey names the token of a repository and scope.
func tokenKey(repo string, s scope) string {
	key := strings.ToLower(repo)
	for _, p := range writes[s] {
		key += " " + p + ":write"
	}
	return key
}

// errNoSettingsRight says that the installation gives no token of
// scopeSettings.
var errNoSettingsRight = errors.New("the app has no permission Contents: write")

// notGrantedError says that the installation does not grant a write permission.
// It is an ErrForbidden that needed no request.
type notGrantedError struct{ permission, repo string }

func (e notGrantedError) Error() string {
	return fmt.Sprintf("github: the app may not write the %s of %s", strings.ReplaceAll(e.permission, "_", " "), e.repo)
}

func (e notGrantedError) Is(target error) bool { return target == ErrForbidden }

// token returns an installation token limited to the repository and to read
// permissions, or to the write permissions of the scope, and mints a new one
// before the held one expires. Callers that need the same token wait for one
// mint; a repository whose mint is slow holds up no other one.
func (c *Client) token(ctx context.Context, repo string, s scope) (string, error) {
	key := tokenKey(repo, s)
	unlock, err := c.asking.lock(ctx, "token "+key)
	if err != nil {
		return "", fmt.Errorf("github: token for %s: %w", repo, err)
	}
	defer unlock()
	if value, ok := c.heldToken(key); ok {
		return value, nil
	}
	jwt, err := c.jwt()
	if err != nil {
		return "", err
	}
	id, granted, err := c.installationOf(ctx, jwt, repo)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", unreachableError{err}
		}
		return "", err
	}
	permissions := map[string]string{}
	for _, p := range reads {
		if _, ok := granted[p]; ok {
			permissions[p] = "read"
		}
	}
	if s != scopeRead {
		permissions = map[string]string{}
		for _, p := range writes[s] {
			if granted[p] != "write" {
				if s == scopeSettings {
					return "", fmt.Errorf("github: %w on %s", errNoSettingsRight, repo)
				}
				if p == "actions" {
					return "", fmt.Errorf("github: %w on %s", errNoActionsWrite, repo)
				}
				if p == "workflows" {
					return "", fmt.Errorf("github: %w on %s", errNoWorkflowsWrite, repo)
				}
				return "", notGrantedError{permission: p, repo: repo}
			}
			permissions[p] = "write"
		}
	}
	created, err := c.createToken(ctx, jwt, repo, id, permissions)
	if err != nil {
		return "", err
	}
	c.mintMu.Lock()
	defer c.mintMu.Unlock()
	c.tokens[key] = created
	return created.value, nil
}

// heldToken is the held token of a key, unless it is about to expire.
func (c *Client) heldToken(key string) (string, bool) {
	c.mintMu.Lock()
	defer c.mintMu.Unlock()
	held, ok := c.tokens[key]
	return held.value, ok && c.now().Before(held.expires.Add(-renewBefore))
}

// installationOf reads the installation of the app on a repository: its id and
// the permissions it grants.
func (c *Client) installationOf(ctx context.Context, jwt, repo string) (int64, map[string]string, error) {
	owner, name, _ := strings.Cut(repo, "/")
	var installation struct {
		ID          int64             `json:"id"`
		Permissions map[string]string `json:"permissions"`
	}
	err := c.app(ctx, jwt, request{
		method: http.MethodGet, route: "/repos/{repo}/installation",
		url: c.apiURL + "/repos/" + owner + "/" + name + "/installation",
	}, &installation)
	if err != nil {
		return 0, nil, fmt.Errorf("github: installation of the app on %s: %w", repo, err)
	}
	return installation.ID, installation.Permissions, nil
}

// createToken makes a token of an installation for the one repository and the
// permissions.
func (c *Client) createToken(ctx context.Context, jwt, repo string, installation int64, permissions map[string]string) (installationToken, error) {
	_, name, _ := strings.Cut(repo, "/")
	body, err := json.Marshal(map[string]any{"repositories": []string{name}, "permissions": permissions})
	if err != nil {
		return installationToken{}, err
	}
	var created struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	err = c.app(ctx, jwt, request{
		method: http.MethodPost, route: "/app/installations/{id}/access_tokens",
		url:  fmt.Sprintf("%s/app/installations/%d/access_tokens", c.apiURL, installation),
		body: body,
	}, &created)
	if err != nil {
		return installationToken{}, fmt.Errorf("github: token for %s: %w", repo, err)
	}
	if created.Token == "" {
		return installationToken{}, fmt.Errorf("github: token for %s: no token in the answer", repo)
	}
	if created.ExpiresAt.IsZero() {
		created.ExpiresAt = c.now().Add(time.Hour)
	}
	return installationToken{value: created.Token, expires: created.ExpiresAt}, nil
}

// app sends a request of the app itself, signed with its JWT.
func (c *Client) app(ctx context.Context, jwt string, r request, out any) error {
	r.bearer, r.tokenName, r.quota = jwt, "app", "app/core"
	answer, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	// The parse error of a body can quote it, and the body can hold a token.
	if json.Unmarshal(answer.body, out) != nil {
		return errors.New("github: an answer is not the expected JSON")
	}
	return nil
}

// forget drops a token of a repository after GitHub refused it.
func (c *Client) forget(repo string, s scope) {
	c.mintMu.Lock()
	defer c.mintMu.Unlock()
	delete(c.tokens, tokenKey(repo, s))
}
