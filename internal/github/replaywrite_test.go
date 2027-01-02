package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func replayWriter(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(server.Close)
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCreateReplayBranchOnce(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for _, test := range []struct {
		name   string
		status int
		at     string
		ok     bool
	}{
		{"created", http.StatusCreated, "", true},
		{"there already", http.StatusUnprocessableEntity, sha, true},
		{"there at another commit", http.StatusUnprocessableEntity, strings.Repeat("b", 40), false},
		{"refused", http.StatusUnprocessableEntity, "", false},
	} {
		c := replayWriter(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost:
				data, _ := io.ReadAll(r.Body)
				if got := string(data); got != `{"ref":"refs/heads/partition/replay-x-1","sha":"`+sha+`"}` {
					t.Errorf("body %s", got)
				}
				w.WriteHeader(test.status)
				fmt.Fprint(w, `{}`)
			case test.at != "":
				fmt.Fprintf(w, `{"object":{"sha":%q}}`, test.at)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		err := NewReplays(pullsOf(c)).CreateReplayBranch(context.Background(), "o/r", "partition/replay-x-1", sha)
		if (err == nil) != test.ok {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

func TestCreateReplayIssueWritesWhatIsNotThere(t *testing.T) {
	// Without an app no issue counts as written by it, as one of anybody else.
	posts := 0
	c := replayWriter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"number":8}`)
			return
		}
		fmt.Fprint(w, `[{"number":3,"body":"text\n\nMARK","user":{"login":"x","type":"User"}}]`)
	})
	n, err := NewReplays(pullsOf(c)).CreateReplayIssue(context.Background(), "o/r", "MARK", "t", "text\n\nMARK", time.Now())
	if err != nil || n != 8 || posts != 1 {
		t.Errorf("%d, %v, %d posts", n, err, posts)
	}
}

func TestCreateReplayIssueFindsTheOneOfTheApp(t *testing.T) {
	c := replayWriter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("a write: %s", r.Method)
		}
		if r.URL.Query().Get("since") != "2026-01-02T03:04:05Z" || r.URL.Query().Get("state") != "all" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `[{"number":5,"body":"text\r\n\r\nMARK","user":{"login":"app[bot]","type":"Bot"},"performed_via_github_app":{"id":1}}]`)
	})
	c.appID = "1"
	n, err := NewReplays(pullsOf(c)).CreateReplayIssue(context.Background(), "o/r", "MARK", "t", "text\n\nMARK",
		time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil || n != 5 {
		t.Errorf("%d, %v", n, err)
	}
}

// replayRepo answers the reads of a clean-up and records its writes.
func replayRepo(t *testing.T, ref, open, issue string) (*Client, *[]string) {
	t.Helper()
	var writes []string
	return replayWriter(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			data, _ := io.ReadAll(r.Body)
			writes = append(writes, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(data)))
			fmt.Fprint(w, `{}`)
		case strings.Contains(r.URL.Path, "/git/ref/"):
			if ref == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			fmt.Fprintf(w, `{"object":{"sha":%q}}`, ref)
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			fmt.Fprint(w, open)
		default:
			fmt.Fprint(w, issue)
		}
	}), &writes
}

func TestCloseReplayPullsClosesThoseOfTheBranchOfTheRepository(t *testing.T) {
	c, writes := replayRepo(t, "", `[{"number":4,"head":{"ref":"agent/7-delivery","repo":{"full_name":"o/r"}}},
		{"number":5,"head":{"ref":"agent/7-delivery","repo":{"full_name":"x/r"}}},
		{"number":6,"head":{"ref":"other","repo":{"full_name":"o/r"}}}]`, "")
	if err := NewReplays(pullsOf(c)).CloseReplayPulls(context.Background(), "o/r", "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if want := []string{`PATCH /repos/o/r/pulls/4 {"state":"closed"}`}; !slices.Equal(*writes, want) {
		t.Errorf("writes %q", *writes)
	}
}

func TestCloseReplayIssueClosesAnOpenOneAsNotPlanned(t *testing.T) {
	for state, want := range map[string]int{"open": 1, "closed": 0} {
		c, writes := replayRepo(t, "", "", `{"number":7,"state":"`+state+`"}`)
		if err := NewReplays(pullsOf(c)).CloseReplayIssue(context.Background(), "o/r", 7); err != nil {
			t.Fatal(err)
		}
		if len(*writes) != want || want == 1 && (*writes)[0] != `PATCH /repos/o/r/issues/7 {"state":"closed","state_reason":"not_planned"}` {
			t.Errorf("%s: writes %q", state, *writes)
		}
	}
}

func TestDeleteReplayBranch(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for _, test := range []struct {
		name, at, commit, open string
		deleted, ok            bool
	}{
		{"deleted", sha, "", `[]`, true, true},
		{"gone", "", "", `[]`, false, true},
		{"at its commit", sha, sha, `[]`, true, true},
		{"at another commit", sha, strings.Repeat("b", 40), `[]`, false, true},
		{"with an open pull request", sha, "", `[{"number":4}]`, false, false},
	} {
		c, writes := replayRepo(t, test.at, test.open, "")
		err := NewReplays(pullsOf(c)).DeleteReplayBranch(context.Background(), "o/r", "partition/replay-x-1", test.commit)
		if (err == nil) != test.ok || (len(*writes) == 1) != test.deleted {
			t.Errorf("%s: %v, writes %q", test.name, err, *writes)
		}
	}
}
