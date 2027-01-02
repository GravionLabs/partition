package github

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// Commit returns the full id of a commit, named by its id or a start of it,
// and when it was committed.
func (ps *Pulls) Commit(ctx context.Context, repo, ref string) (string, time.Time, error) {
	var out struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := ps.client.get(ctx, repo, "/commits/{ref}", "/commits/"+url.PathEscape(ref), &out); err != nil {
		return "", time.Time{}, err
	}
	if out.SHA == "" || out.Commit.Committer.Date.IsZero() {
		return "", time.Time{}, errors.New("github: a commit without an id or a date")
	}
	return out.SHA, out.Commit.Committer.Date, nil
}
