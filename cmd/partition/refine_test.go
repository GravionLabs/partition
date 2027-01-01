package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Not parallel: it sets environment variables and the address of GitHub.
func TestRefineStartShowAndDiscard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issue := func(number int, labels ...string) map[string]any {
			names := []map[string]any{}
			for _, l := range labels {
				names = append(names, map[string]any{"name": l})
			}
			return map[string]any{"number": number, "title": "T", "state": "open", "body": "b", "labels": names}
		}
		var answer any
		switch r.URL.Path {
		case "/repos/o/r/issues":
			answer = []any{issue(7, "partition:refine", "pbi"), issue(8, "partition:refine")}
		case "/repos/o/r/issues/9":
			answer = issue(9, "bug")
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	t.Setenv("GH_TOKEN", "gho_secret")
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	ran(t, 1, []string{"refine", "start", "o/r"}, "does not refine issues")
	ran(t, 1, []string{"settings", "repo", "set", "o/r", "--refine-issues", "--refine-label", "ready", "--by", "alice"},
		"is the accept label")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-issues", "--refine-limit", "5", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_issues":true,"refine_limit":5`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-proposals", "--review-proposals-limit", "3", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"review_proposals_limit":3,"refine_proposals":true`)
	ran(t, 1, []string{"settings", "repo", "set", "o/r", "--refine-issues=false", "--inherit", "refine-limit", "--by", "alice"}, "refine_proposals: has no effect")
	ran(t, 1, []string{"settings", "repo", "set", "o/r", "--review-proposals-limit", "0", "--by", "alice"}, "is not between 1 and 50")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--inherit", "review-proposals-limit", "--refine-proposals=false", "--by", "alice"})
	ran(t, 1, []string{"settings", "repo", "set", "o/r", "--open-items-limit", "101", "--by", "alice"}, "is not between 0 and 100")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--open-items-limit", "0", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"open_items_limit":0`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--inherit", "open-items-limit", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--delete-branches=false", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"delete_branches":false`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--delete-branches", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"delete_branches":true`)
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 0, []string{"settings", "repo", "on", "o/r", "--by", "alice"})
	ran(t, 0, []string{"refine", "show", "o/r"}, "No refine run of o/r is open.")
	ran(t, 0, []string{"refine", "start", "o/r"}, "Started refine run 1 of o/r", "took      #7\n",
		"left out  #8: it has neither the label pbi nor bug")
	ran(t, 1, []string{"refine", "start", "o/r", "--issue", "9"}, "run 1 of o/r is still open")
	ran(t, 0, []string{"refine", "show", "o/r"}, "Refine run 1 of o/r: running", "#7  not started")
	ran(t, 0, []string{"refine", "discard", "o/r"}, "Discarded run 1 of o/r")
	ran(t, 0, []string{"refine", "start", "o/r", "--issue", "9", "--issue", "10"}, "took      #9\n",
		"left out  #10: there is no such issue")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--inherit", "refine-limit", "--by", "alice"})

	ran(t, 0, []string{"refine", "show", "o/r"}, "Next run: none by itself")
	ran(t, 1, []string{"settings", "repo", "set", "o/r", "--refine-at", "07:00", "--by", "alice"}, "names no time zone")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-at", "07:00 UTC", "--refine-on-label", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_at":"07:00 UTC","refine_on_label":true`)
	ran(t, 0, []string{"refine", "show", "o/r"}, "Next run: none while run 2 is open.", "07:00 UTC; it is skipped")
	ran(t, 0, []string{"refine", "discard", "o/r"}, "Discarded run 2 of o/r")
	ran(t, 0, []string{"refine", "show", "o/r"}, "Next run: ", " 07:00 UTC, by refine_at")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-clears", "needs-refinement, needs-decision", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_clears":["needs-refinement","needs-decision"]`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-clears", "", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--refine-write=false", "--refine-split", "--by", "alice"})
	// Saving another setting keeps them.
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--flaky-issues", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_write":false,"refine_split":true`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--flaky-issues=false", "--refine-write", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_write":true,"refine_split":true`)
	// A line of the settings without the key is the repository without it.
	ran(t, 0, []string{"settings", "repo", "show", "o/r"}, `"refine_on_label":true,"refine_write"`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--inherit", "refine-at", "--refine-on-label=false", "--by", "alice"})
	ran(t, 0, []string{"refine", "show", "o/r"}, "Next run: none by itself")
}

func TestRefineUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"refine"}, {"refine", "stop", "o/r"}, {"refine", "start"}, {"refine", "show", "x"},
		{"refine", "show", "o/r", "--issue", "1"}, {"refine", "start", "o/r", "--issue", "0"}} {
		ran(t, 2, args)
	}
}
