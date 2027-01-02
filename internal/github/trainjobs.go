package github

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
)

// runAddress finds the number of a run in its address.
var runAddress = regexp.MustCompile(`/actions/runs/([0-9]+)(?:/|$)`)

// failedJobs are the conclusions of a job that failed. A cancelled one is none:
// another that failed may have ended it.
var failedJobs = map[string]bool{"failure": true, "timed_out": true, "startup_failure": true, "action_required": true}

// FailedJobs names the jobs that failed in the newest attempt of the run with
// the address, each name once, at most events.MaxFailedChecks.
func (t *Trains) FailedJobs(ctx context.Context, repo, run string) ([]string, error) {
	id := runAddress.FindStringSubmatch(run)
	if id == nil {
		return nil, fmt.Errorf("github: %q is not the address of a run", run)
	}
	var failed []string
	err := t.client.pages(ctx, repo, "/actions/runs/{run}/jobs", "/actions/runs/"+id[1]+"/jobs?filter=latest&per_page=100", true, func(body []byte) error {
		var page struct {
			Jobs []struct {
				Name       string `json:"name"`
				Conclusion string `json:"conclusion"`
			} `json:"jobs"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		for _, job := range page.Jobs {
			if failedJobs[job.Conclusion] && len(failed) < events.MaxFailedChecks && !slices.Contains(failed, job.Name) {
				failed = append(failed, job.Name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return failed, nil
}
