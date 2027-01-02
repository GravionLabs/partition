package github

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// recorded is an answer of GitHub of testdata/notstarted.
func recorded(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/notstarted/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const (
	jobURI = "/repos/" + repo + "/actions/jobs/"
)

// Of a job GitHub did not start, one that ran and failed, a cancelled one and a
// check of another app, only the first is one that was not started.
func TestNotStartedChecksTellsAJobThatWasNotStartedFromTheOthers(t *testing.T) {
	f := newFake(t)
	f.set("/commits/"+sha1+"/check-runs?filter=latest&per_page=100", json.RawMessage(recorded(t, "check_runs.json")))
	f.set("/actions/jobs/101", json.RawMessage(recorded(t, "job_not_started.json")))
	f.set("/actions/jobs/102", json.RawMessage(recorded(t, "job_ran.json")))
	f.set("/check-runs/101/annotations", json.RawMessage(recorded(t, "annotations.json")))
	got, err := checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1)
	if err != nil {
		t.Fatal(err)
	}
	want := []flow.NotStartedCheck{{Name: "test", Message: "The job was not started because recent account payments have failed " +
		"or your spending limit needs to be increased. Please check the 'Billing & plans' section in your settings"}}
	if !slices.Equal(got, want) {
		t.Errorf("NotStartedChecks = %+v, want %+v", got, want)
	}
	// Neither the cancelled job nor the check of the other app is read.
	for _, id := range []string{"103", "104"} {
		if n := f.count("GET " + jobURI + id); n != 0 {
			t.Errorf("the job %s was read %d times", id, n)
		}
	}
}

// A job that was skipped, or that has a runner or steps, was not left out by
// GitHub.
func TestNotStartedChecksNeedsNoRunnerAndNoSteps(t *testing.T) {
	for name, job := range map[string]string{
		"skipped":  `{"conclusion":"skipped","runner_name":"","steps":[]}`,
		"a runner": `{"conclusion":"failure","runner_name":"r","steps":[]}`,
		"steps":    `{"conclusion":"failure","runner_name":"","steps":[{"name":"a"}]}`,
	} {
		f := newFake(t)
		f.set("/commits/"+sha1+"/check-runs?filter=latest&per_page=100", json.RawMessage(recorded(t, "check_runs.json")))
		f.set("/actions/jobs/101", json.RawMessage(job))
		f.set("/actions/jobs/102", json.RawMessage(recorded(t, "job_ran.json")))
		got, err := checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1)
		if err != nil || len(got) != 0 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestNotStartedChecksSaysWhatItCouldNotRead(t *testing.T) {
	// The check runs cannot be read.
	f := newFake(t)
	if got, err := checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1); err == nil || got != nil {
		t.Errorf("without the check runs: %+v, %v", got, err)
	}
	// The jobs cannot be read.
	f.set("/commits/"+sha1+"/check-runs?filter=latest&per_page=100", json.RawMessage(recorded(t, "check_runs.json")))
	got, err := checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1)
	if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "/actions/jobs/") {
		t.Errorf("without the jobs: %+v, %v", got, err)
	}
	// Only the annotations cannot be read: the check is found all the same.
	f.set("/actions/jobs/101", json.RawMessage(recorded(t, "job_not_started.json")))
	f.set("/actions/jobs/102", json.RawMessage(recorded(t, "job_ran.json")))
	got, err = checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1)
	if err == nil || !slices.Equal(got, []flow.NotStartedCheck{{Name: "test"}}) {
		t.Errorf("without the annotations: %+v, %v", got, err)
	}
}
