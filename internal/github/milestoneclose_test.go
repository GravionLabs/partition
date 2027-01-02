package github

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// An issue that requires a milestone of its own repository waits for the close,
// which is a PATCH with the token that may write issues.
func TestAnIssueIsAcceptedAfterItsMilestoneIsClosed(t *testing.T) {
	const body = "Requires: " + repo + "@M2 released"
	for _, closes := range []bool{false, true} {
		f := newFake(t)
		f.ready(body)
		f.set("/milestones?state=all&per_page=100", []m{{"title": "M2", "state": "open"}})
		var sent string
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPatch || r.URL.Path != "/repos/"+repo+"/milestones/2" {
				return false
			}
			data, _ := io.ReadAll(r.Body)
			sent = string(data)
			f.bodies["/repos/"+repo+"/milestones?state=all&per_page=100"] = `[{"title":"M2","state":"closed"}]`
			_, _ = w.Write([]byte("{}"))
			return true
		}
		if closes {
			if err := NewReleases(checksOf(newAppClient(t, f))).CloseMilestone(context.Background(), repo, 2); err != nil {
				t.Fatal(err)
			}
			if sent != `{"state":"closed"}` {
				t.Errorf("sent %q", sent)
			}
			if !slices.ContainsFunc(f.asked, func(a string) bool { return strings.Contains(a, `"issues":"write"`) }) {
				t.Errorf("tokens asked: %q", f.asked)
			}
		}
		s, log := newSource(t, f)
		if code := deliver(t, s, "issues", "issues_labeled.json", secret); code != http.StatusOK {
			t.Fatalf("code %d", code)
		}
		var want []string
		if closes {
			want = []string{accepted(bodyHash(body))}
		}
		if got := log.keys(); !slices.Equal(got, want) {
			t.Errorf("closed %v: events = %q, want %q", closes, got, want)
		}
	}
}
