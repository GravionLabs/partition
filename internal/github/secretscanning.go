package github

// The secret scanning alerts of a repository. Only their numbers leave this
// file: a security flaw goes to no public place, and the dispatcher only
// counts them and tells the owner that there is one.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// How to add what a read of the secret scanning alerts misses.
const (
	missingSecretsRead = "the app needs the permission Secret scanning alerts: read; " +
		"add it under Permissions of the app and accept the request on the installation"
	missingSecretsOn = "secret scanning is not enabled for this repository; " +
		"enable it in its settings under Advanced Security"
)

// SecretScanningAlerts reads the numbers of the open secret scanning alerts of
// the repository. GitHub is asked to leave the secrets out of its answer.
func (c *Client) SecretScanningAlerts(ctx context.Context, repo string) (events.SecretScanningAlerts, error) {
	var out events.SecretScanningAlerts
	raw, err := list[struct {
		Number int    `json:"number"`
		State  string `json:"state"`
	}](ctx, c, repo, "/secret-scanning/alerts", "/secret-scanning/alerts?state=open&hide_secret=true&per_page=100")
	// GitHub answers 404 for a repository without secret scanning.
	if errors.Is(err, ErrNotFound) {
		out.Missing = missingSecretsOn
		return out, nil
	}
	var refused *statusError
	if errors.As(err, &refused) && refused.status == http.StatusForbidden &&
		strings.Contains(refused.refusal, "not accessible by integration") {
		out.Missing = missingSecretsRead
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for _, a := range raw {
		if a.State == "open" {
			out.Open = append(out.Open, a.Number)
		}
	}
	return out, nil
}
