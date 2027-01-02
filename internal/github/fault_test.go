package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

func TestFaultIssuesAreThoseOfAnAppWithTheMarkAndTheKnownOnes(t *testing.T) {
	f := newFake(t)
	mark := events.FaultMark{Release: 4, Candidate: 1, Fault: 2}
	issue := func(number int, state, user, body string) m {
		return byApp(m{"number": number, "state": state, "body": body, "user": m{"type": user},
			"repository_url": "https://api.github.com/repos/" + repo})
	}
	since := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f.set("/issues?state=all&since=2026-12-19T12%3A00%3A00Z&per_page=100", []m{
		issue(1, "open", "Bot", mark.String()+"\ntext"),
		issue(2, "open", "User", mark.String()+"\ntext"),
		issue(3, "open", "Bot", "an unrelated issue"),
	})
	f.set("/issues/4", issue(4, "closed", "User", "a person's issue"))

	got, err := NewReleases(checksOf(newAppClient(t, f))).FaultIssues(context.Background(), repo, events.FaultMark{Release: 4}, since, []int{1, 4, 9})
	if err != nil {
		t.Fatal(err)
	}
	// #2 has the mark of a person, which counts for nothing; #9 is gone.
	if len(got) != 3 || got[0] != (events.FaultIssue{Number: 1, Open: true, Mark: mark}) ||
		got[1] != (events.FaultIssue{Number: 2, Open: true}) || got[2] != (events.FaultIssue{Number: 4}) {
		t.Errorf("%+v", got)
	}
}

func TestACommentOnAFaultIssueIsMadeOnce(t *testing.T) {
	f := newFake(t)
	mark := events.FaultMark{Release: 4, Candidate: 1, Fault: 2}
	var sent []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/"+repo+"/issues/7/comments" {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		var body struct {
			Body string `json:"body"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			t.Error(err)
		}
		sent = append(sent, body.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
		return true
	}
	client := newAppClient(t, f)
	comment := func() {
		t.Helper()
		if err := NewReleases(checksOf(client)).CommentFault(context.Background(), repo, 7, mark, mark.String()+"\nseen"); err != nil {
			t.Fatal(err)
		}
	}
	// The mark of a person counts for nothing.
	f.set("/issues/7/comments?per_page=100", []m{{"body": mark.String() + "\nmine", "user": m{"type": "User"}}})
	comment()
	f.set("/issues/7/comments?per_page=100", []m{byApp(m{"body": mark.String() + "\nseen", "user": m{"type": "Bot"}})})
	comment()
	if len(sent) != 1 || !strings.HasSuffix(sent[0], "seen") {
		t.Errorf("sent %q", sent)
	}
}
