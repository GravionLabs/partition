package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// The prefixes of the tag of a candidate and of its artifact; the version
// follows.
const (
	candidateTag      = "candidate/"
	candidateArtifact = "candidate-"
)

// workflowRun is a run as GitHub answers it.
type workflowRun struct {
	ID         int64     `json:"id"`
	Title      string    `json:"display_title"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	HTMLURL    string    `json:"html_url"`
	Created    time.Time `json:"created_at"`
	Updated    time.Time `json:"updated_at"`
}

func (r workflowRun) release() *flow.ReleaseRun {
	return &flow.ReleaseRun{ID: r.ID, URL: r.HTMLURL, Started: r.Created.UTC()}
}

var errStopPages = errors.New("enough pages")

// FindRun returns the newest run of the workflow, started by a dispatch and not
// before since, whose name holds request; nil when there is none.
func (rs *Releases) FindRun(ctx context.Context, repo, workflow, request string, since time.Time) (*flow.ReleaseRun, error) {
	var found *flow.ReleaseRun
	// The newest run comes first: an older one than since ends the search.
	// Filtering by created would search an index that may lag behind.
	err := rs.client.pages(ctx, repo, "/actions/workflows/{workflow}/runs",
		"/actions/workflows/"+url.PathEscape(workflow)+"/runs?event=workflow_dispatch&per_page=100", true, func(body []byte) error {
			var page struct {
				Runs []workflowRun `json:"workflow_runs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, r := range page.Runs {
				if r.Created.Before(since) {
					return errStopPages
				}
				if namesRequest(r.Title, request) {
					found = r.release()
					return errStopPages
				}
			}
			return nil
		})
	if err != nil && !errors.Is(err, errStopPages) {
		return nil, err
	}
	return found, nil
}

// namesRequest reports whether the name of a run holds the request, and not
// that of a request with a longer number.
func namesRequest(title, request string) bool {
	for rest := title; ; {
		i := strings.Index(rest, request)
		if i < 0 {
			return false
		}
		rest = rest[i+len(request):]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return true
		}
	}
}

// StartRun starts the workflow on the branch ref with the inputs, with a token
// that may write Actions and nothing else. It returns the run, or nil without
// an error when GitHub started one and did not name it. A call that fails may
// have started a run all the same: look for it with FindRun before another.
func (rs *Releases) StartRun(ctx context.Context, repo, workflow, ref string, inputs map[string]string) (*flow.ReleaseRun, error) {
	body, err := json.Marshal(map[string]any{"ref": ref, "inputs": inputs, "return_run_details": true})
	if err != nil {
		return nil, err
	}
	a, err := rs.client.installation(ctx, repo, "core", request{
		method: http.MethodPost, route: "/repos/{repo}/actions/workflows/{workflow}/dispatches",
		url:  rs.client.apiURL + "/repos/" + repo + "/actions/workflows/" + url.PathEscape(workflow) + "/dispatches",
		body: body, scope: scopeActions,
	})
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, fmt.Errorf("%w: %s has to be a workflow on the default branch", err, workflow)
	case err != nil && strings.Contains(err.Error(), "HTTP 403"):
		return nil, fmt.Errorf("%w (%w)", err, errNoActionsWrite)
	case err != nil:
		return nil, err
	}
	var started struct {
		ID      int64  `json:"workflow_run_id"`
		HTMLURL string `json:"html_url"`
	}
	if len(a.body) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(a.body, &started); err != nil {
		return nil, fmt.Errorf("github: the start of %s: %w", workflow, err)
	}
	if started.ID == 0 {
		return nil, nil
	}
	return &flow.ReleaseRun{ID: started.ID, URL: started.HTMLURL}, nil
}

// ReadRun returns how far a run is.
func (rs *Releases) ReadRun(ctx context.Context, repo string, id int64) (flow.RunRead, error) {
	var r workflowRun
	if err := rs.client.get(ctx, repo, "/actions/runs/{run}", "/actions/runs/"+strconv.FormatInt(id, 10), &r); err != nil {
		return flow.RunRead{}, err
	}
	return flow.RunRead{Status: r.Status, Conclusion: r.Conclusion, Updated: r.Updated.UTC()}, nil
}

// FindCandidate returns the candidate a succeeded run built from the commit,
// nil when there is none: the pre-release whose tag candidate/… points at the
// commit, with its assets; for a commit that changes workflow files against
// the default branch, which gets no pre-release, the artifact of the run.
func (rs *Releases) FindCandidate(ctx context.Context, repo, commit string, run int64) (*flow.Candidate, error) {
	changed, err := rs.changesWorkflows(ctx, repo, commit)
	if err != nil {
		return nil, err
	}
	if changed {
		return rs.artifactCandidate(ctx, repo, commit, run)
	}
	return rs.releaseCandidate(ctx, repo, commit)
}

// changesWorkflows reports whether the commit adds or changes a file below
// .github/workflows/ against the default branch. It compares the two trees, so
// no number of changed files limits it.
func (rs *Releases) changesWorkflows(ctx context.Context, repo, commit string) (bool, error) {
	at, main, err := rs.workflowTrees(ctx, repo, commit)
	if err != nil {
		return false, err
	}
	for name, sha := range at {
		if main[name] != sha {
			return true, nil
		}
	}
	return false, nil
}

// workflowTrees returns the files below .github/workflows/ of the commit and of
// the default branch, by name with their hashes.
func (rs *Releases) workflowTrees(ctx context.Context, repo, commit string) (at, main map[string]string, err error) {
	entries := func(query string) (map[string]string, error) {
		var list []struct {
			Name string `json:"name"`
			SHA  string `json:"sha"`
		}
		path := "/contents/" + strings.TrimSuffix(workflowDir, "/")
		err := rs.client.get(ctx, repo, "/contents/.github/workflows", path+query, &list)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		out := map[string]string{}
		for _, e := range list {
			out[e.Name] = e.SHA
		}
		return out, nil
	}
	if at, err = entries("?ref=" + url.QueryEscape(commit)); err != nil {
		return nil, nil, err
	}
	// Without a ref GitHub answers for the default branch.
	if main, err = entries(""); err != nil {
		return nil, nil, err
	}
	return at, main, nil
}

type gitObject struct {
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

// releaseCandidate returns the pre-release with assets whose candidate tag
// points at the commit.
func (rs *Releases) releaseCandidate(ctx context.Context, repo, commit string) (*flow.Candidate, error) {
	refs, err := list[struct {
		Ref    string    `json:"ref"`
		Object gitObject `json:"object"`
	}](ctx, rs.client, repo, "/git/matching-refs/tags/candidate/", "/git/matching-refs/tags/"+candidateTag)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		object := ref.Object
		if object.Type == "tag" { // annotated
			var tag struct {
				Object gitObject `json:"object"`
			}
			if err := rs.client.get(ctx, repo, "/git/tags/{sha}", "/git/tags/"+url.PathEscape(object.SHA), &tag); err != nil {
				return nil, err
			}
			object = tag.Object
		}
		if object.SHA != commit {
			continue
		}
		name := strings.TrimPrefix(ref.Ref, "refs/tags/")
		var release struct {
			Prerelease bool   `json:"prerelease"`
			Draft      bool   `json:"draft"`
			HTMLURL    string `json:"html_url"`
			Assets     []struct {
				Name string `json:"name"`
			} `json:"assets"`
		}
		err := rs.client.get(ctx, repo, "/releases/tags/{tag}", "/releases/tags/"+url.PathEscape(name), &release)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !release.Prerelease || release.Draft || len(release.Assets) == 0 {
			continue
		}
		candidate := &flow.Candidate{
			Commit: commit, Version: strings.TrimPrefix(name, candidateTag), URL: release.HTMLURL, Tag: name,
		}
		for _, a := range release.Assets {
			candidate.Assets = append(candidate.Assets, a.Name)
		}
		return candidate, nil
	}
	return nil, nil
}

// artifactCandidate returns the artifact candidate-<version> of the run.
func (rs *Releases) artifactCandidate(ctx context.Context, repo, commit string, run int64) (*flow.Candidate, error) {
	var found *flow.Candidate
	err := rs.client.pages(ctx, repo, "/actions/runs/{run}/artifacts",
		"/actions/runs/"+strconv.FormatInt(run, 10)+"/artifacts?per_page=100", true, func(body []byte) error {
			var page struct {
				Artifacts []struct {
					Name    string `json:"name"`
					Expired bool   `json:"expired"`
				} `json:"artifacts"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, a := range page.Artifacts {
				if version, ok := strings.CutPrefix(a.Name, candidateArtifact); ok && version != "" && !a.Expired {
					found = &flow.Candidate{Commit: commit, Version: version, Artifact: a.Name}
					return errStopPages
				}
			}
			return nil
		})
	if err != nil && !errors.Is(err, errStopPages) {
		return nil, err
	}
	return found, nil
}
