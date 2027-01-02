package github

// The reads of partition repo check: what the app may do on a repository and
// what the repository holds. None of them writes.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// RepoCheck is what partition repo check reads on GitHub, with the calls of the
// client; TrainCI is in train.go.
type RepoCheck struct {
	client *Client
}

// NewRepoCheck returns the check of a repository on top of the client.
func NewRepoCheck(c *Client) *RepoCheck { return &RepoCheck{client: c} }

// Installation is what GitHub says about the installation of the app on a
// repository.
type Installation struct {
	// Permissions maps a permission, such as "contents", to its level.
	Permissions map[string]string
	Suspended   bool
}

// Installation reads the installation of the app on a repository; ErrNotFound
// when the app is not installed for it.
func (rc *RepoCheck) Installation(ctx context.Context, repo string) (Installation, error) {
	var none Installation
	if rc.client.key == nil {
		return none, errors.New("github: a client without an app has no installations")
	}
	jwt, err := rc.client.jwt()
	if err != nil {
		return none, err
	}
	var answer struct {
		Permissions map[string]string `json:"permissions"`
		SuspendedAt *string           `json:"suspended_at"`
	}
	owner, name, _ := strings.Cut(repo, "/")
	err = rc.client.app(ctx, jwt, request{
		method: http.MethodGet, route: "/repos/{repo}/installation",
		url: rc.client.apiURL + "/repos/" + owner + "/" + name + "/installation",
	}, &answer)
	if err != nil {
		return none, fmt.Errorf("github: installation of the app on %s: %w", repo, err)
	}
	return Installation{Permissions: answer.Permissions, Suspended: answer.SuspendedAt != nil}, nil
}

// BranchHead returns the commit a branch is at; ErrNotFound when there is none.
func (rc *RepoCheck) BranchHead(ctx context.Context, repo, branch string) (string, error) {
	return rc.client.refHead(ctx, repo, branch)
}

// MergeSettings is what a repository does with branches on a merge.
type MergeSettings struct {
	DefaultBranch string
	// DeleteBranchOnMerge is nil when GitHub does not name the setting.
	DeleteBranchOnMerge *bool
}

// MergeSettings reads the merge settings of a repository. GitHub leaves them
// out for a token that may not write contents, so this read, which writes
// nothing, asks for such a token; without that right of the app it reads with
// the read token.
func (rc *RepoCheck) MergeSettings(ctx context.Context, repo string) (MergeSettings, error) {
	var none MergeSettings
	r := request{method: http.MethodGet, route: "/repos/{repo}", url: rc.client.apiURL + "/repos/" + repo, scope: scopeSettings}
	a, err := rc.client.installation(ctx, repo, "core", r)
	if errors.Is(err, errNoSettingsRight) {
		r.scope = scopeRead
		a, err = rc.client.installation(ctx, repo, "core", r)
	}
	if err != nil {
		return none, err
	}
	var out struct {
		DefaultBranch       string `json:"default_branch"`
		DeleteBranchOnMerge *bool  `json:"delete_branch_on_merge"`
	}
	if err := json.Unmarshal(a.body, &out); err != nil {
		return none, fmt.Errorf("github: /repos/{repo}: %w", err)
	}
	return MergeSettings{DefaultBranch: out.DefaultBranch, DeleteBranchOnMerge: out.DeleteBranchOnMerge}, nil
}

// Labels returns the names of the labels of a repository.
func (rc *RepoCheck) Labels(ctx context.Context, repo string) ([]string, error) {
	found, err := list[label](ctx, rc.client, repo, "/labels", "/labels?per_page=100")
	if err != nil {
		return nil, err
	}
	names := make([]string, len(found))
	for i, l := range found {
		names[i] = l.Name
	}
	return names, nil
}

// CheckRunCount returns how many check runs a commit has.
func (rc *RepoCheck) CheckRunCount(ctx context.Context, repo, sha string) (int, error) {
	var out struct {
		Total int `json:"total_count"`
	}
	err := rc.client.get(ctx, repo, "/commits/{sha}/check-runs", "/commits/"+sha+"/check-runs?per_page=1", &out)
	return out.Total, err
}

// StatusCount returns how many commit statuses a commit has.
func (rc *RepoCheck) StatusCount(ctx context.Context, repo, sha string) (int, error) {
	var out struct {
		Total int `json:"total_count"`
	}
	err := rc.client.get(ctx, repo, "/commits/{sha}/status", "/commits/"+sha+"/status?per_page=1", &out)
	return out.Total, err
}

// File returns the content of a file at ref, the default branch when ref is
// empty; ErrNotFound when there is none.
func (rc *RepoCheck) File(ctx context.Context, repo, path, ref string) ([]byte, error) {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	query := ""
	if ref != "" {
		query = "?ref=" + url.QueryEscape(ref)
	}
	var raw json.RawMessage
	if err := rc.client.get(ctx, repo, "/contents/{path}", "/contents/"+strings.Join(parts, "/")+query, &raw); err != nil {
		return nil, err
	}
	var file struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	// A directory is answered as an array.
	if json.Unmarshal(raw, &file) != nil || file.Type != "file" || file.Encoding != "base64" {
		return nil, fmt.Errorf("github: %s of %s is no file that can be read", path, repo)
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
	if err != nil {
		return nil, fmt.Errorf("github: %s of %s: %w", path, repo, err)
	}
	return data, nil
}
