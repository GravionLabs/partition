package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// triageHub serves the issue #1, pull requests and as many open and closed
// issues as asked; a later closed one was closed earlier.
func triageHub(t *testing.T, open, closed int) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues/1":
			fmt.Fprint(w, `{"number":1,"title":"It breaks","body":"The text","state":"open"}`)
			return
		case "/repos/o/r/issues/2":
			fmt.Fprint(w, `{"number":2,"title":"Old","state":"closed"}`)
			return
		case "/repos/o/r/issues/3":
			fmt.Fprint(w, `{"number":3,"title":"A change","state":"open","pull_request":{}}`)
			return
		}
		page := []map[string]any{{"number": 1, "title": "itself"}, {"number": 3, "title": "a pull request", "pull_request": map[string]any{}}}
		if r.URL.Query().Get("state") == "open" {
			for i := range open {
				page = append(page, map[string]any{"number": 1000 - i, "title": "open"})
			}
		} else {
			// Updated last is not closed last.
			for i := closed - 1; i >= 0; i-- {
				page = append(page, map[string]any{"number": 5000 + i, "title": "closed",
					"closed_at": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour)})
			}
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(server.Close)
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestATriageIsGivenAtMostAHundredOtherIssues(t *testing.T) {
	for _, c := range []struct{ open, closed, wantOpen, wantClosed int }{
		{open: 2, closed: 1, wantOpen: 2, wantClosed: 1},
		{open: 150, closed: 150, wantOpen: 70, wantClosed: 30},
		{open: 150, closed: 5, wantOpen: 95, wantClosed: 5},
		{open: 5, closed: 150, wantOpen: 5, wantClosed: 95},
	} {
		got, err := triageHub(t, c.open, c.closed).TriageIssue(context.Background(), "o/r", 1)
		if err != nil {
			t.Fatal(err)
		}
		var open, closed int
		for _, o := range got.Others {
			switch o.Title {
			case "open":
				open++
			case "closed":
				closed++
			default:
				t.Errorf("%d/%d: got %+v", c.open, c.closed, o)
			}
		}
		if open != c.wantOpen || closed != c.wantClosed || got.Title != "It breaks" || got.Body != "The text" {
			t.Errorf("%d/%d: %d open and %d closed", c.open, c.closed, open, closed)
		}
		// The one closed last comes first of the closed.
		if closed > 0 && got.Others[open].Number != 5000 {
			t.Errorf("%d/%d: first closed #%d", c.open, c.closed, got.Others[open].Number)
		}
	}
}

func TestOnlyAnOpenIssueIsTriaged(t *testing.T) {
	c := triageHub(t, 0, 0)
	for number, want := range map[int]string{2: "closed", 3: "pull request"} {
		if _, err := c.TriageIssue(context.Background(), "o/r", number); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("#%d: %v", number, err)
		}
	}
}
