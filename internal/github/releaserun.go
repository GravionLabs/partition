// The run of the release workflow (ADR 0008): the one for the merge commit, its
// failed job or the version it made.

package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// ReadReleaseRun returns the run of the workflow for the commit, started by any
// event, whose latest attempt started last; no run when there is none. A skipped
// run is none. A failed one comes with its first failed job, a succeeded one with
// the tag on the commit and the release of that tag.
func (rs *Releases) ReadReleaseRun(ctx context.Context, repo, workflow, sha string) (flow.ReleaseRunRead, error) {
	var out flow.ReleaseRunRead
	err := rs.client.pages(ctx, repo, "/actions/workflows/{workflow}/runs",
		"/actions/workflows/"+url.PathEscape(workflow)+"/runs?head_sha="+url.QueryEscape(sha)+"&per_page=100", true, func(body []byte) error {
			var page struct {
				Runs []struct {
					workflowRun
					Attempt int       `json:"run_attempt"`
					Began   time.Time `json:"run_started_at"`
				} `json:"workflow_runs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, r := range page.Runs {
				started := r.Began
				if started.IsZero() {
					started = r.Created
				}
				if r.Conclusion == "skipped" || out.Run != nil && !started.After(out.Run.Started) {
					continue
				}
				out.Run = r.release()
				out.Run.Started, out.Run.Attempt = started.UTC(), r.Attempt
				out.Status, out.Conclusion = r.Status, r.Conclusion
			}
			return nil
		})
	switch {
	case errors.Is(err, ErrNotFound):
		// A wrong file name: the run never appears.
		return flow.ReleaseRunRead{}, nil
	case err != nil:
		return flow.ReleaseRunRead{}, err
	case out.Run == nil || out.Status != "completed":
		return out, nil
	case out.Conclusion != "success":
		out.Job, err = rs.failedJob(ctx, repo, out.Run.ID)
	default:
		out.Version, out.URL, err = rs.versionOf(ctx, repo, sha)
	}
	if err != nil {
		return flow.ReleaseRunRead{}, err
	}
	return out, nil
}

// failedJob returns the first job of the latest attempt that failed or ran out
// of time, else the first cancelled one, nil for none.
func (rs *Releases) failedJob(ctx context.Context, repo string, run int64) (*flow.ReleaseJob, error) {
	var failed, cancelled *flow.ReleaseJob
	err := rs.client.pages(ctx, repo, "/actions/runs/{run}/jobs",
		"/actions/runs/"+strconv.FormatInt(run, 10)+"/jobs?filter=latest&per_page=100", true, func(body []byte) error {
			var page struct {
				Jobs []struct {
					Name       string `json:"name"`
					Conclusion string `json:"conclusion"`
					HTMLURL    string `json:"html_url"`
				} `json:"jobs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, j := range page.Jobs {
				job := &flow.ReleaseJob{Name: j.Name, URL: j.HTMLURL}
				switch {
				case failed == nil && (j.Conclusion == "failure" || j.Conclusion == "timed_out"):
					failed = job
				case cancelled == nil && j.Conclusion == "cancelled":
					cancelled = job
				}
			}
			return nil
		})
	if failed == nil {
		failed = cancelled
	}
	return failed, err
}

// versionOf returns the tag on the commit, not one of a candidate, and the page
// of its release. Of several tags the longest with a release wins, so v1.2.3 is
// taken before a moving v1. Both are empty without a tag.
func (rs *Releases) versionOf(ctx context.Context, repo, sha string) (version, page string, err error) {
	tags, err := list[struct {
		Name   string `json:"name"`
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}](ctx, rs.client, repo, "/tags", "/tags?per_page=100")
	if err != nil {
		return "", "", err
	}
	for _, t := range tags {
		if t.Commit.SHA != sha || strings.HasPrefix(t.Name, candidateTag) {
			continue
		}
		var release struct {
			HTMLURL string `json:"html_url"`
		}
		err := rs.client.get(ctx, repo, "/releases/tags/{tag}", "/releases/tags/"+url.PathEscape(t.Name), &release)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", "", err
		}
		better := len(t.Name) > len(version)
		if (release.HTMLURL != "") != (page != "") {
			better = release.HTMLURL != ""
		}
		if better {
			version, page = t.Name, release.HTMLURL
		}
	}
	return version, page, nil
}
