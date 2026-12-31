package github

// The tokens of the session app (ADR 0015): the dispatcher gives a session one
// for the one repository of its job, with what its role needs.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// sessionReads are the read permissions a session token asks for, of those the
// installation grants.
var sessionReads = []string{"contents", "issues", "pull_requests", "metadata", "checks", "statuses", "actions"}

// sessionGrant is what a session may write: every permission of required, and
// those of optional the installation grants.
type sessionGrant struct{ required, optional []string }

// grantOf is the grant of a session. Implement, fix and repair sessions, and
// every one that delivers commits or a pull request, write contents and pull
// requests, and workflow files where the session app may. A repair session
// also runs checks again; it may still write issues, although its prompt
// forbids that since the dispatcher writes the issues of its faults. A plan
// session writes one comment, a red-base and an acceptance session open bug
// issues or comment on open ones. Every other session only reads.
func grantOf(role, resultSchema string) sessionGrant {
	var g sessionGrant
	switch {
	case role == "implement" || role == "fix" || role == "repair" ||
		resultSchema == protocol.ResultPullRequest || resultSchema == protocol.ResultCommits:
		g.required = []string{"contents", "pull_requests"}
		g.optional = []string{"workflows"}
		if role == "repair" {
			g.optional = append(g.optional, "issues", "actions")
		}
	case role == "plan" || role == "red-base" || role == "acceptance":
		g.required = []string{"issues"}
	}
	return g
}

// UseSessionApp names the client of the session app: with it, a pull request of
// its bot is that of the item its branch names, and one of another bot is that
// of no item. It is called before the first observation.
func (c *Client) UseSessionApp(sessions *Client) { c.sessions = sessions }

// SessionToken makes a new token of the app of the client, the session app, for
// a session: limited to the repository and to what the role needs. It is not
// kept, so that each one is valid as long as GitHub gives it. No error holds
// the token.
func (c *Client) SessionToken(ctx context.Context, repo, role, resultSchema string) (protocol.SessionToken, error) {
	var none protocol.SessionToken
	jwt, err := c.jwt()
	if err != nil {
		return none, err
	}
	id, granted, err := c.installationOf(ctx, jwt, repo)
	if errors.Is(err, ErrNotFound) {
		return none, fmt.Errorf("github: the session app is not installed on %s: %w", repo, err)
	}
	if err != nil {
		return none, err
	}
	grant := grantOf(role, resultSchema)
	permissions := map[string]string{}
	for _, p := range sessionReads {
		if _, ok := granted[p]; ok {
			permissions[p] = "read"
		}
	}
	for _, p := range grant.required {
		if granted[p] != "write" {
			return none, fmt.Errorf("github: the session app may not write the %s of %s", strings.ReplaceAll(p, "_", " "), repo)
		}
	}
	for _, p := range slices.Concat(grant.required, grant.optional) {
		if granted[p] == "write" {
			permissions[p] = "write"
		}
	}
	token, err := c.createToken(ctx, jwt, repo, id, permissions)
	if err != nil {
		return none, err
	}
	return protocol.SessionToken{Token: token.value, ExpiresAt: token.expires}, nil
}
