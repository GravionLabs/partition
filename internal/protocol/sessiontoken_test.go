package protocol

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// oldPullResponse is a pull response as a worker of the version before reads it.
type oldPullResponse struct {
	Header
	Job *struct {
		JobID   string  `json:"job_id"`
		Session Session `json:"session"`
	} `json:"job"`
}

func (oldPullResponse) definition() string { return PullResponse{}.definition() }

func TestAWorkerOfTheVersionBeforeIgnoresTheToken(t *testing.T) {
	token := &SessionToken{Token: "ghs_secret", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	data, err := Encode(&PullResponse{Header: Header{ProtocolVersion: Version}, Job: &Job{
		JobID: "job-1", LeaseID: "lease-1", FencingToken: 1, LeaseExpiresAt: token.ExpiresAt, User: "owner",
		Session: Session{Repo: "a/b", Item: "1", Role: "r", Prompt: "p", Ref: "main", Base: "main", Tier: "t",
			Harness: "claude", ResultSchema: "verdict"},
		GitHubToken: token,
	}})
	if err != nil {
		t.Fatal(err)
	}
	var old oldPullResponse
	if err := Decode(data, &old); err != nil || old.Job == nil || old.Job.JobID != "job-1" {
		t.Fatalf("old worker: %v", err)
	}
}

func TestASessionTokenIsNotPrinted(t *testing.T) {
	token := SessionToken{Token: "ghs_secret"}
	for _, printed := range []string{fmt.Sprint(token), fmt.Sprintf("%+v", &token), fmt.Sprintf("%#v", token), token.LogValue().String()} {
		if strings.Contains(printed, "ghs_secret") {
			t.Errorf("printed %s", printed)
		}
	}
}
