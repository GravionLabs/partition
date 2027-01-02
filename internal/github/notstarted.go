package github

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// NotStartedChecks returns the failed checks of the commit whose job GitHub did
// not start: it failed without a runner and without steps. Only check runs of
// GitHub Actions are jobs, and those of a run that a newer one replaced do not
// count; of at most events.MaxFailedChecks of them the job is
// read, and the message of the first of them that has one. What it found is
// returned also with an error, which says what could not be read.
func (cs *Checks) NotStartedChecks(ctx context.Context, repo, head string) ([]flow.NotStartedCheck, error) {
	if !commit.MatchString(head) {
		return nil, errors.New("github: the head is no commit")
	}
	type run struct {
		ID, Suite int64
		Name      string
	}
	var failed []run
	suites := map[int64]bool{}
	err := cs.client.pages(ctx, repo, "/commits/{sha}/check-runs", "/commits/"+head+"/check-runs?filter=latest&per_page=100",
		true, func(body []byte) error {
			var page struct {
				Runs []struct {
					ID         int64  `json:"id"`
					Name       string `json:"name"`
					Conclusion string `json:"conclusion"`
					App        struct {
						ID int64 `json:"id"`
					} `json:"app"`
					Suite struct {
						ID int64 `json:"id"`
					} `json:"check_suite"`
				} `json:"check_runs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, r := range page.Runs {
				if r.App.ID != actionsApp {
					continue
				}
				suites[r.Suite.ID] = true
				if r.Conclusion == "failure" {
					failed = append(failed, run{r.ID, r.Suite.ID, r.Name})
				}
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(failed) > 0 && len(suites) > 1 {
		runs, err := cs.workflowRuns(ctx, repo, head)
		if err != nil {
			return nil, err
		}
		order := orderRuns(runs)
		failed = slices.DeleteFunc(failed, func(r run) bool { return order.replaced[r.Suite] })
	}
	failed = failed[:min(len(failed), events.MaxFailedChecks)]
	var found []flow.NotStartedCheck
	var unread []error
	message := ""
	for _, r := range failed {
		id := strconv.FormatInt(r.ID, 10)
		var job struct {
			Conclusion string `json:"conclusion"`
			RunnerName string `json:"runner_name"`
			Steps      []struct {
				Name string `json:"name"`
			} `json:"steps"`
		}
		// The id of a check run of GitHub Actions is that of its job.
		if err := cs.client.get(ctx, repo, "/actions/jobs/{job}", "/actions/jobs/"+id, &job); err != nil {
			unread = append(unread, err)
			continue
		}
		if job.Conclusion != "failure" || job.RunnerName != "" || len(job.Steps) > 0 {
			continue
		}
		check := flow.NotStartedCheck{Name: r.Name}
		if message == "" {
			if message, err = cs.failureAnnotation(ctx, repo, id); err != nil {
				unread = append(unread, err)
			}
			check.Message = message
		}
		found = append(found, check)
	}
	return found, errors.Join(unread...)
}

// failureAnnotation returns the message of the first annotation of the level
// failure of a check run, empty without one.
func (cs *Checks) failureAnnotation(ctx context.Context, repo, checkRun string) (string, error) {
	var annotations []struct {
		Level   string `json:"annotation_level"`
		Message string `json:"message"`
	}
	if err := cs.client.get(ctx, repo, "/check-runs/{check}/annotations", "/check-runs/"+checkRun+"/annotations", &annotations); err != nil {
		return "", err
	}
	for _, a := range annotations {
		if a.Level == "failure" {
			return a.Message, nil
		}
	}
	return "", nil
}
