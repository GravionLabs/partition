package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

const (
	candidateRuns = "/actions/workflows/candidate.yml/runs?event=workflow_dispatch&per_page=100"
	wfPath        = "/contents/.github/workflows"
	refsPath      = "/git/matching-refs/tags/candidate/"
	artifacts     = "/actions/runs/77/artifacts?per_page=100"
)

func runJSON(id int, title, created string) m {
	return m{"id": id, "display_title": title, "status": "completed", "conclusion": "success",
		"html_url": "https://github.com/x/runs/" + title, "created_at": created, "updated_at": created}
}

func TestFindRunTakesTheRunOfTheRequestAndStopsAtOlderOnes(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	since := time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)
	f.set(candidateRuns, m{"workflow_runs": []m{
		runJSON(3, "Candidate release-1-10", "2026-12-19T11:30:00Z"),
		runJSON(2, "Candidate release-1-1", "2026-12-19T11:20:00Z"),
		runJSON(1, "Candidate release-2-1", "2026-12-18T11:00:00Z"),
	}})
	run, err := NewReleases(checksOf(c)).FindRun(context.Background(), repo, "candidate.yml", "release-1-1", since)
	if err != nil || run == nil || run.ID != 2 {
		t.Errorf("%+v, %v", run, err)
	}
	// One from before the release is another one of the same name.
	if run, err = NewReleases(checksOf(c)).FindRun(context.Background(), repo, "candidate.yml", "release-2-1", since); err != nil || run != nil {
		t.Errorf("an old run: %+v, %v", run, err)
	}
}

func TestStartRunDispatchesWithATokenThatMayWriteOnlyActions(t *testing.T) {
	f := newFake(t)
	var sent string
	status := http.StatusOK
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/installation"):
			_, _ = io.WriteString(w, `{"id":5,"permissions":{"actions":"write","contents":"write","issues":"write"}}`)
		case strings.HasSuffix(r.URL.Path, "/dispatches"):
			body, _ := io.ReadAll(r.Body)
			sent = r.Method + " " + r.URL.Path + " " + string(body)
			w.WriteHeader(status)
			switch status {
			case http.StatusOK:
				_, _ = io.WriteString(w, `{"workflow_run_id":77,"html_url":"https://github.com/x/runs/77"}`)
			case http.StatusForbidden:
				_, _ = io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
			}
		default:
			return false
		}
		return true
	}
	c := newAppClient(t, f)
	start := func() (*flow.ReleaseRun, error) {
		return NewReleases(checksOf(c)).StartRun(context.Background(), repo, "candidate.yml", "release/next",
			map[string]string{"commit": sha1, "request": "release-1-1"})
	}
	run, err := start()
	if err != nil || run == nil || run.ID != 77 || run.URL != "https://github.com/x/runs/77" {
		t.Fatalf("%+v, %v", run, err)
	}
	want := "POST /repos/" + repo + `/actions/workflows/candidate.yml/dispatches {"inputs":{"commit":"` + sha1 +
		`","request":"release-1-1"},"ref":"release/next","return_run_details":true}`
	if sent != want {
		t.Errorf("sent %s", sent)
	}
	var token struct {
		Permissions map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(f.asked[len(f.asked)-1]), &token); err != nil ||
		!reflect.DeepEqual(token.Permissions, map[string]string{"actions": "write"}) {
		t.Errorf("the token asks for %v, %v", token.Permissions, err)
	}
	status = http.StatusNoContent
	if run, err = start(); run != nil || err != nil {
		t.Errorf("without details: %+v, %v", run, err)
	}
	status = http.StatusForbidden
	if _, err = start(); err == nil || !strings.Contains(err.Error(), "Actions: write") {
		t.Errorf("forbidden: %v", err)
	}
}

func TestStartRunWithoutTheRightNamesIt(t *testing.T) {
	// The installation of the fake does not grant Actions.
	f := newFake(t)
	c := newAppClient(t, f)
	_, err := NewReleases(checksOf(c)).StartRun(context.Background(), repo, "candidate.yml", "release/next", nil)
	if err == nil || !strings.Contains(err.Error(), "Actions: write") {
		t.Errorf("error %v", err)
	}
	for _, call := range f.calls {
		if strings.Contains(call, "dispatches") || strings.Contains(call, "access_tokens") {
			t.Errorf("called %s", call)
		}
	}
}

func TestTheCandidateIsThePreReleaseOfTheTagAtTheCommit(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	f.set(wfPath+"?ref="+sha1, []m{{"name": "ci.yml", "sha": "a"}})
	f.set(wfPath, []m{{"name": "ci.yml", "sha": "a"}, {"name": "old.yml", "sha": "b"}})
	f.set(refsPath, []m{
		{"ref": "refs/tags/candidate/1.0.0", "object": m{"type": "commit", "sha": sha2}},
		{"ref": "refs/tags/candidate/1.1.0", "object": m{"type": "tag", "sha": "annotated"}},
	})
	f.set("/git/tags/annotated", m{"object": m{"type": "commit", "sha": sha1}})
	f.set("/releases/tags/candidate%2F1.1.0", m{
		"prerelease": true, "html_url": "https://github.com/x/releases/1.1.0",
		"assets": []m{{"name": "shop.zip"}, {"name": "shop.zip.sha256"}},
	})
	got, err := NewReleases(checksOf(c)).FindCandidate(context.Background(), repo, sha1, 77)
	want := &flow.Candidate{Commit: sha1, Version: "1.1.0", URL: "https://github.com/x/releases/1.1.0",
		Tag: "candidate/1.1.0", Assets: []string{"shop.zip", "shop.zip.sha256"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	// A tag without a release, or a release that is no pre-release, is none.
	f.set(wfPath+"?ref="+sha2, []m{})
	if got, err = NewReleases(checksOf(c)).FindCandidate(context.Background(), repo, sha2, 77); err != nil || got != nil {
		t.Errorf("without a release: %+v, %v", got, err)
	}
}

func TestTheCandidateOfACommitThatChangesWorkflowsIsTheArtifact(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	f.set(wfPath+"?ref="+sha1, []m{{"name": "ci.yml", "sha": "changed"}})
	f.set(wfPath, []m{{"name": "ci.yml", "sha": "a"}})
	f.set(artifacts, m{"artifacts": []m{{"name": "logs"}, {"name": "candidate-1.2.0"}}})
	got, err := NewReleases(checksOf(c)).FindCandidate(context.Background(), repo, sha1, 77)
	want := &flow.Candidate{Commit: sha1, Version: "1.2.0", Artifact: "candidate-1.2.0"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	f.set(artifacts, m{"artifacts": []m{{"name": "candidate-1.2.0", "expired": true}}})
	f.advance(time.Minute)
	if got, err = NewReleases(checksOf(c)).FindCandidate(context.Background(), repo, sha1, 77); err != nil || got != nil {
		t.Errorf("expired: %+v, %v", got, err)
	}
}

func TestReadRunSaysHowFarARunIs(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	f.set("/actions/runs/77", runJSON(77, "t", "2026-12-19T11:30:00Z"))
	got, err := NewReleases(checksOf(c)).ReadRun(context.Background(), repo, 77)
	want := flow.RunRead{Status: "completed", Conclusion: "success", Updated: time.Date(2026, 12, 19, 11, 30, 0, 0, time.UTC)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := NewReleases(checksOf(c)).ReadRun(context.Background(), repo, 78); !errors.Is(err, ErrNotFound) {
		t.Errorf("error %v", err)
	}
}
