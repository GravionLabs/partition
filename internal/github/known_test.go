package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestKnownIssuesAreTheOpenAndTheNotPlannedOnes(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var page []map[string]any
		add := func(n int, title, reason string) {
			page = append(page, map[string]any{"number": n, "title": title, "state_reason": reason})
		}
		switch {
		case r.URL.Query().Get("state") == "open" && r.URL.Query().Get("page") == "":
			add(9, "first", "")
			page = append(page, map[string]any{"number": 8, "title": "a pull request", "pull_request": map[string]any{}})
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/o/r/issues?state=open&page=2>; rel="next"`, server.URL))
		case r.URL.Query().Get("state") == "open":
			add(7, "second page", "")
		default:
			add(6, "declined", "not_planned")
			add(5, "done", "completed")
			add(4, "twice", "duplicate")
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer server.Close()
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	open, declined, err := issuesOf(c).KnownIssues(context.Background(), "o/r")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(open); got != "{[{9 first} {7 second page}] false}" {
		t.Errorf("open %s", got)
	}
	if got := fmt.Sprint(declined); got != "{[{6 declined}] false}" {
		t.Errorf("declined %s", got)
	}
}

func TestKnownIssuesAreBounded(t *testing.T) {
	var server *httptest.Server
	pages := 0
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var page []map[string]any
		for i := range 100 {
			page = append(page, map[string]any{"number": i + 1, "title": "t", "state_reason": "not_planned"})
		}
		pages++
		// The list never ends.
		w.Header().Set("Link", fmt.Sprintf(`<%s/repos/o/r/issues?state=%s&page=%d>; rel="next"`,
			server.URL, r.URL.Query().Get("state"), pages+1))
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer server.Close()
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	open, declined, err := issuesOf(c).KnownIssues(context.Background(), "o/r")
	if err != nil {
		t.Fatal(err)
	}
	if len(open.Issues) != MaxKnownIssues || !open.More || len(declined.Issues) != MaxKnownIssues || !declined.More {
		t.Errorf("%d %v, %d %v", len(open.Issues), open.More, len(declined.Issues), declined.More)
	}
}
