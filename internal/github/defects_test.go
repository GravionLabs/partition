package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const bugsPath = "/issues?state=all&labels=bug&sort=created&direction=asc&per_page=100"

var reportedAt = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func bugJSON(number int, state, body string, labels ...string) m {
	i := issueJSON(number, state, body, labels...)
	i["created_at"] = reportedAt.Format(time.RFC3339)
	return i
}

// bugs sets the list of the bug issues.
func (f *fake) bugs(issues ...m) {
	if issues == nil {
		issues = []m{}
	}
	f.set(bugsPath, issues)
}

// quiet sets up a repository with nothing but bug issues.
func quiet(t *testing.T) (*fake, *Source, *memory) {
	t.Helper()
	f := newFake(t)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.pulls()
	s, log := newSource(t, f)
	return f, s, log
}

// defectsOf lists the events as "+issue:item" and "-issue:item".
func defectsOf(t *testing.T, log *memory) []string {
	t.Helper()
	var out []string
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, ev := range log.events {
		sign := ""
		switch ev.Type {
		case events.DefectReported:
			sign = "+"
		case events.DefectWithdrawn:
			sign = "-"
		default:
			continue
		}
		if ev.Item != nil {
			t.Errorf("%s is of an item, so it would wake a flow", ev.Key)
		}
		var p events.Defect
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Repo != repo || !p.CreatedAt.Equal(reportedAt) {
			t.Errorf("payload %+v", p)
		}
		out = append(out, fmt.Sprintf("%s%d:%d", sign, p.Issue, p.Item))
	}
	return out
}

func TestABugIssueIsReportedOncePerPairWithoutTheAcceptLabel(t *testing.T) {
	f, s, log := quiet(t)
	f.bugs(
		bugJSON(20, "open", "It breaks.\r\nCaused by: #7\r\n- Caused by: `#8`\r\nCaused by: #7\r\n", "bug"),
		bugJSON(21, "closed", "no cause", "Bug"),
	)
	reconcile(t, s)
	reconcile(t, s)
	equal(t, defectsOf(t, log), "+20:7", "+20:8", "+21:0")
}

func TestTheCausedByLineIsReadOutsideExamples(t *testing.T) {
	for body, want := range map[string][]int{
		"Caused by: #7":                         {7},
		"  * Caused by:#7  ":                    {7},
		"```\nCaused by: #7\n```":               nil,
		"<!--\nCaused by: #7\n-->":              nil,
		"This was Caused by: #7":                nil,
		"Caused by: #7 and #8":                  nil,
		"Caused by: GravionLabs/other#7":        nil,
		"<!-- Caused by: #1 -->\nCaused by: #2": {2},
	} {
		if got := parseCausedBy(body); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", body, got, want)
		}
	}
}

func TestABugIssueIsWithdrawnAndALineThatComesBackIsReportedAgain(t *testing.T) {
	f, s, log := quiet(t)
	line := "Caused by: #7"
	step := func(want ...string) {
		t.Helper()
		before := len(defectsOf(t, log))
		reconcile(t, s)
		reconcile(t, s)
		equal(t, defectsOf(t, log)[before:], want...)
	}
	f.bugs(bugJSON(20, "open", line, "bug"))
	step("+20:7")
	f.bugs(bugJSON(20, "closed", line, "bug"))
	step()
	notPlanned := bugJSON(20, "closed", line, "bug")
	notPlanned["state_reason"] = "not_planned"
	f.bugs(notPlanned)
	step("-20:7")
	f.bugs(bugJSON(20, "open", line, "bug"))
	step("+20:7")
	f.bugs(bugJSON(20, "open", "no line", "bug"))
	step("-20:7", "+20:0")
	f.bugs(bugJSON(20, "open", line, "bug"))
	step("-20:0", "+20:7")
	// Without the label the list no longer holds it.
	f.bugs()
	f.set("/issues/20", bugJSON(20, "open", line))
	step("-20:7")
	f.bugs(bugJSON(20, "open", line, "bug"))
	step("+20:7")
}

func TestABugIssueTheListMissesIsReadBeforeItIsWithdrawn(t *testing.T) {
	f, s, log := quiet(t)
	f.bugs(bugJSON(20, "open", "Caused by: #7", "bug"))
	reconcile(t, s)
	f.bugs()
	f.set("/issues/20", bugJSON(20, "open", "Caused by: #7", "bug"))
	reconcile(t, s)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/repos/"+repo+"/issues/20" {
			return false
		}
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	if err := s.Reconcile(context.Background()); err == nil {
		t.Error("the failed read is not reported")
	}
	equal(t, defectsOf(t, log), "+20:7")
	// A deleted issue is gone.
	f.override = nil
	f.mu.Lock()
	delete(f.bodies, "/repos/"+repo+"/issues/20")
	f.mu.Unlock()
	reconcile(t, s)
	equal(t, defectsOf(t, log), "+20:7", "-20:7")
}

func TestAnUnchangedListOfBugIssuesCostsNoQuota(t *testing.T) {
	f, s, _ := quiet(t)
	f.bugs(bugJSON(20, "open", "Caused by: #7", "bug"))
	reconcile(t, s)
	s.client.TakeCounts()
	reconcile(t, s)
	found := false
	for _, n := range s.client.TakeCounts() {
		if n.Route == "GET /repos/{repo}/issues" {
			found = true
			// The candidates and the bug issues are one route.
			if n.Calls != 2 || n.NotModified != 2 {
				t.Errorf("%+v", n)
			}
		}
	}
	if !found || f.count("GET /repos/"+repo+"/issues/20") != 0 {
		t.Errorf("calls %q", f.calls)
	}
}
