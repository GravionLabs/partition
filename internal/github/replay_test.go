package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheReadsOfAReplayCheck(t *testing.T) {
	sha := strings.Repeat("a", 40)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("a write: %s %s", r.Method, r.URL.Path)
		}
		switch strings.TrimPrefix(r.URL.Path, "/repos/o/r/") {
		case "issues/1":
			fmt.Fprint(w, `{"number":1,"state":"closed","repository_url":"https://api.example/repos/O/R"}`)
		case "issues/2":
			fmt.Fprint(w, `{"number":2,"state":"open","pull_request":{}}`)
		case "issues/3":
			fmt.Fprint(w, `{"number":9,"state":"closed","repository_url":"https://api.example/repos/o/other"}`)
		case "commits/" + sha, "commits/" + strings.Repeat("b", 40):
			fmt.Fprintf(w, `{"sha":%q,"commit":{"committer":{"date":"2026-01-01T00:00:00Z"}}}`, sha)
		case "commits/" + strings.Repeat("c", 40):
			w.WriteHeader(http.StatusUnprocessableEntity)
		case "commits/" + strings.Repeat("d", 40):
			w.WriteHeader(http.StatusNotFound)
		case "commits/" + strings.Repeat("e", 40):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for number, want := range map[int]ReplayIssue{1: {Closed: true}, 2: {PullRequest: true}} {
		if got, err := NewReplays(pullsOf(c)).ReplayIssue(ctx, "o/r", number); err != nil || got != want {
			t.Errorf("#%d: %+v %v", number, got, err)
		}
	}
	// Moved to another repository, and not there.
	for _, number := range []int{3, 4} {
		if _, err := NewReplays(pullsOf(c)).ReplayIssue(ctx, "o/r", number); !errors.Is(err, ErrNotFound) {
			t.Errorf("#%d: %v", number, err)
		}
	}
	// The second is a branch of that name.
	for digit, want := range map[string]bool{"a": true, "b": false, "c": false, "d": false} {
		if has, err := NewReplays(pullsOf(c)).HasCommit(ctx, "o/r", strings.Repeat(digit, 40)); err != nil || has != want {
			t.Errorf("%s: %v %v", digit, has, err)
		}
	}
	if _, err := NewReplays(pullsOf(c)).HasCommit(ctx, "o/r", strings.Repeat("e", 40)); err == nil {
		t.Error("a failed read is an answer")
	}
}
