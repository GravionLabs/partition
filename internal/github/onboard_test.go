package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPullTextReadsWhatAPullRequestSays(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var answer any
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("%s %s", r.Method, r.URL.Path)
		case r.URL.Path == "/repos/o/r/pulls/4":
			answer = map[string]any{"title": "t", "body": "b", "head": map[string]any{"ref": "agent/task-3"}, "base": map[string]any{"ref": "main"}}
		case r.URL.Path == "/repos/o/r/pulls/4/commits":
			answer = []any{map[string]any{"commit": map[string]any{"message": "one"}}, map[string]any{"commit": map[string]any{"message": "two"}}}
		}
		if answer == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer server.Close()
	client, err := NewPersonClient("token", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	got, err := issuesOf(client).PullText(context.Background(), "o/r", 4)
	if err != nil || got.Title != "t" || got.Body != "b" || got.Branch != "agent/task-3" || got.Base != "main" ||
		!slices.Equal(got.Commits, []string{"one", "two"}) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := issuesOf(client).PullText(context.Background(), "o/r", 5); err == nil {
		t.Error("no error of a pull request that is not there")
	}
}
