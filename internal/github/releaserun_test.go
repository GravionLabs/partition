package github

import (
	"context"
	"testing"
	"time"
)

const deployRuns = "/actions/workflows/release.yml/runs?head_sha=abc&per_page=100"

func deployJSON(id, attempt int, status, conclusion, began string) m {
	return m{"id": id, "run_attempt": attempt, "status": status, "conclusion": conclusion, "html_url": "https://x/run",
		"created_at": "2026-12-19T11:00:00Z", "run_started_at": began, "updated_at": began}
}

func TestReadReleaseRunTakesTheRunThatStartedLast(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	read := func() (int64, string) {
		t.Helper()
		got, err := NewReleases(checksOf(c)).ReadReleaseRun(context.Background(), repo, "release.yml", "abc")
		if err != nil {
			t.Fatal(err)
		}
		if got.Run == nil {
			return 0, ""
		}
		return got.Run.ID, got.Status
	}
	// No workflow of the name: the run never appears.
	if id, _ := read(); id != 0 {
		t.Errorf("run %d of a missing workflow", id)
	}
	f.set(deployRuns, m{"workflow_runs": []m{
		deployJSON(3, 1, "completed", "skipped", "2026-12-19T11:40:00Z"),
		deployJSON(2, 1, "completed", "failure", "2026-12-19T11:20:00Z"),
		deployJSON(1, 2, "in_progress", "", "2026-12-19T11:30:00Z"),
	}})
	if id, status := read(); id != 1 || status != "in_progress" {
		t.Errorf("run %d %s", id, status)
	}
}

func TestReadReleaseRunNamesTheFailedJobOrTheVersion(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	ctx := context.Background()
	f.set(deployRuns, m{"workflow_runs": []m{deployJSON(7, 2, "completed", "failure", "2026-12-19T11:20:00Z")}})
	f.set("/actions/runs/7/jobs?filter=latest&per_page=100", m{"jobs": []m{
		{"name": "stopped", "conclusion": "cancelled", "html_url": "https://x/job/1"},
		{"name": "publish", "conclusion": "failure", "html_url": "https://x/job/2"},
	}})
	got, err := NewReleases(checksOf(c)).ReadReleaseRun(ctx, repo, "release.yml", "abc")
	if err != nil || got.Job == nil || got.Job.Name != "publish" || got.Job.URL != "https://x/job/2" ||
		got.Run.Attempt != 2 || !got.Run.Started.Equal(time.Date(2026, 12, 19, 11, 20, 0, 0, time.UTC)) {
		t.Errorf("%+v, %v", got, err)
	}
	f.set(deployRuns, m{"workflow_runs": []m{deployJSON(8, 1, "completed", "success", "2026-12-19T11:20:00Z")}})
	f.set("/tags?per_page=100", []m{
		{"name": "v1", "commit": m{"sha": "abc"}},
		{"name": "v1.4.0", "commit": m{"sha": "abc"}},
		{"name": "candidate/1.4.0", "commit": m{"sha": "abc"}},
		{"name": "v1.3.0", "commit": m{"sha": "old"}},
	})
	f.set("/releases/tags/v1.4.0", m{"html_url": "https://x/releases/v1.4.0"})
	got, err = NewReleases(checksOf(c)).ReadReleaseRun(ctx, repo, "release.yml", "abc")
	if err != nil || got.Version != "v1.4.0" || got.URL != "https://x/releases/v1.4.0" {
		t.Errorf("%+v, %v", got, err)
	}
}
