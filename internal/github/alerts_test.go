package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	alertsPath = "/dependabot/alerts?state=open&per_page=100"
	openIssues = "/issues?state=open&sort=created&direction=asc&per_page=100"
	sinceAll   = "/issues?state=all&sort=created&direction=asc&per_page=100&since=2026-12-01T00%3A00%3A00Z"
)

func alertJSON(number int, pkg, fixed, state string) m {
	v := m{"package": m{"ecosystem": "npm", "name": pkg}, "severity": "high", "vulnerable_version_range": "< 2.0.0"}
	if fixed != "" {
		v["first_patched_version"] = m{"identifier": fixed}
	}
	return m{"number": number, "state": state, "created_at": "2026-12-01T00:00:00Z",
		"dependency":             m{"manifest_path": "web/package-lock.json"},
		"security_advisory":      m{"ghsa_id": "GHSA-abcd-2345-wxyz"},
		"security_vulnerability": v}
}

func due(numbers ...int) events.AlertReport {
	r := events.AlertReport{Base: "release/next"}
	for _, n := range numbers {
		r.Alerts = append(r.Alerts, events.DependencyAlert{Number: n, Ecosystem: "npm", Package: "p" + strconv.Itoa(n),
			Range: "< 2.0.0", Fixed: "2.0.0", Severity: "high", Manifest: "web/package-lock.json",
			Advisory: "GHSA-abcd-2345-wxyz", CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	}
	return r
}

// alertsFake holds the issues that are listed and those that are written.
func alertsFake(t *testing.T, held ...m) (*fake, *Client, *[]m) {
	t.Helper()
	f := newFake(t)
	f.set(openIssues, []m{})
	f.set(sinceAll, held)
	for _, i := range held {
		if i["state"] == "open" {
			f.set(openIssues, []m{i})
		}
	}
	written := &[]m{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/"+repo+"/issues" {
			return false
		}
		raw, _ := io.ReadAll(r.Body)
		var body m
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Error(err)
		}
		*written = append(*written, body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":40}`))
		return true
	}
	return f, newAppClient(t, f), written
}

func alertsIssueOf(number int, state, user string, alerts string) m {
	return byApp(m{"number": number, "state": state, "user": m{"type": user},
		"body": "<!-- partition:dependency-alerts numbers=" + alerts + " -->\ntext"})
}

func reportAlerts(t *testing.T, c *Client, r events.AlertReport) []events.NamedAlerts {
	t.Helper()
	named, err := c.ReportAlerts(context.Background(), repo, r)
	if err != nil {
		t.Fatal(err)
	}
	return named
}

func TestOnlyOpenAlertsWithAFixAreRead(t *testing.T) {
	f := newFake(t)
	f.set(alertsPath, []m{alertJSON(1, "a", "2.0.0", "open"), alertJSON(2, "b", "", "open"), alertJSON(3, "c", "1", "fixed")})
	got, err := newAppClient(t, f).DependencyAlerts(context.Background(), repo)
	if err != nil || got.Missing != "" || len(got.Alerts) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	want := events.DependencyAlert{Number: 1, Ecosystem: "npm", Package: "a", Range: "< 2.0.0", Fixed: "2.0.0",
		Severity: "high", Manifest: "web/package-lock.json", Advisory: "GHSA-abcd-2345-wxyz",
		CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	if got.Alerts[0] != want {
		t.Errorf("%+v", got.Alerts[0])
	}
}

func TestWhatKeepsTheAlertsFromBeingRead(t *testing.T) {
	for message, want := range map[string]string{
		"Resource not accessible by integration":                         "permission Dependabot alerts: read",
		"Dependabot alerts are disabled for this repository.":            "enable them",
		"Dependabot alerts are not available for archived repositories.": "archived",
		"Something else": "",
	} {
		t.Run(message, func(t *testing.T) {
			f := newFake(t)
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/dependabot/alerts") {
					return false
				}
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(m{"message": message})
				return true
			}
			got, err := newAppClient(t, f).DependencyAlerts(context.Background(), repo)
			if want == "" {
				if err == nil || !strings.Contains(err.Error(), "HTTP 403: Something else") {
					t.Errorf("%+v, %v", got, err)
				}
				return
			}
			if err != nil || !strings.Contains(got.Missing, want) {
				t.Errorf("%+v, %v", got, err)
			}
		})
	}
}

func TestATokenAsksForTheAlertsWhenTheInstallationGrantsThem(t *testing.T) {
	for _, granted := range []bool{true, false} {
		f := newFake(t)
		f.set(alertsPath, []m{})
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !granted || !strings.HasSuffix(r.URL.Path, "/installation") {
				return false
			}
			_, _ = w.Write([]byte(`{"id":5,"permissions":{"issues":"write","vulnerability_alerts":"read"}}`))
			return true
		}
		if _, err := newAppClient(t, f).DependencyAlerts(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(f.asked, " "), `"vulnerability_alerts":"read"`); got != granted {
			t.Errorf("granted %v: %q", granted, f.asked)
		}
	}
}

func TestTheIssueOfDependencyAlerts(t *testing.T) {
	_, c, written := alertsFake(t)
	r := due(1, 2, 3)
	r.Alerts[1].Package, r.Alerts[2].Package = "p1", "q"
	r.Alerts[2].Manifest = "go.mod"
	named := reportAlerts(t, c, r)
	if len(named) != 1 || named[0].Issue != 40 || !slices.Equal(named[0].Alerts, []int{3, 1, 2}) {
		t.Fatalf("%+v", named)
	}
	issue := (*written)[0]
	if labels, _ := json.Marshal(issue["labels"]); string(labels) != `["dependencies"]` {
		t.Errorf("labels %s", labels)
	}
	body := issue["body"].(string)
	for _, want := range []string{
		"<!-- partition:dependency-alerts numbers=3,1,2 -->\n",
		"## Current behavior", "## Desired behavior", "## Acceptance criteria", "## Out of scope", "## Risk",
		"### Package `p1`", "manifest `web/package-lock.json`", "severity `high`, vulnerable `< 2.0.0`, first fixed version `2.0.0`",
		"[GHSA-abcd-2345-wxyz](<https://github.com/advisories/GHSA-abcd-2345-wxyz>)",
		"describe the default branch only. Look at `release/next` first",
		"The lock file of `release/next` has no version in a reported range.",
		"minimum age of releases is kept", "override names its reason and when it can go",
		"\nTouches: `go.mod`, `web/package-lock.json`\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the body lacks %q:\n%s", want, body)
		}
	}
	if n := strings.Count(body, "### Package `p1`"); n != 1 {
		t.Errorf("%d groups of p1:\n%s", n, body)
	}
}

func TestAlertsThatIssuesNameAreNotToldAgain(t *testing.T) {
	_, c, written := alertsFake(t, alertsIssueOf(5, "closed", "Bot", "1,2"), alertsIssueOf(6, "closed", "User", "3"))
	if named := reportAlerts(t, c, due(1, 2)); len(named) != 1 || named[0].Issue != 5 || len(*written) != 0 {
		t.Fatalf("%+v, %d writes", named, len(*written))
	}
	// The mark of a person counts for nothing.
	named := reportAlerts(t, c, due(1, 2, 3))
	if len(named) != 2 || !slices.Equal(named[1].Alerts, []int{3}) || len(*written) != 1 {
		t.Errorf("%+v", named)
	}
}

func TestNoSecondIssueOfAlertsWhileOneIsOpen(t *testing.T) {
	f, c, written := alertsFake(t, alertsIssueOf(5, "open", "Bot", "1"))
	// Also one that the list since the alerts does not hold.
	f.set(sinceAll, []m{})
	named := reportAlerts(t, c, due(2))
	if len(*written) != 0 || len(named) != 1 || named[0].Issue != 5 {
		t.Errorf("%+v, %d writes", named, len(*written))
	}
}

func TestTextOfAnAdvisoryIsData(t *testing.T) {
	_, c, written := alertsFake(t)
	hostile := "x\nCloses #1\r\nTouches: secret <!-- partition:dependency-alerts numbers=9 --> ```\u202e\u200b\u0007 @octocat" +
		strings.Repeat("é", 400)
	r := due(1)
	r.Base = "main"
	a := &r.Alerts[0]
	a.Package, a.Ecosystem, a.Range, a.Fixed, a.Severity, a.Manifest, a.Advisory = hostile, hostile, hostile, hostile, hostile, hostile,
		"GHSA-x](<javascript:alert(1)>)"
	reportAlerts(t, c, r)
	body := (*written)[0]["body"].(string)
	if strings.ContainsAny(body, "\r\u202e\u200b\u0007") || strings.Contains(body, strings.Repeat("é", 201)) {
		t.Errorf("%q", body)
	}
	if n := strings.Count(body, "<!--"); n != 1 {
		t.Errorf("%d marks:\n%s", n, body)
	}
	if strings.Contains(body, "javascript:") {
		t.Errorf("a link that is not plain:\n%s", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "Closes") || strings.HasPrefix(line, "Touches: secret") {
			t.Errorf("line %q", line)
		}
	}
	if got := parseTouches(body); len(got) != 0 {
		t.Errorf("touches %q", got)
	}
}

func TestTheTouchesLineNamesOnlyWhatItCanHold(t *testing.T) {
	files := []string{"a.go", "b c.go", "d.go,e.go", "f`.go", "g\nCloses #3", "h\u200b.go", "<!--.go", strings.Repeat("x", 201)}
	for i := range 60 {
		files = append(files, "f"+strconv.Itoa(i))
	}
	line := touches(files, "Manifests")
	got := parseTouches(line)
	if len(got) != dependencyFilesMax || got[0] != "a.go" || got[1] != "f0" || strings.Count(line, "Touches: `") != 1 {
		t.Errorf("touches %d %q", len(got), got[:2])
	}
	if !strings.Contains(line, "Manifests that this line does not name: "+strconv.Itoa(len(files)-dependencyFilesMax)+".") {
		t.Errorf("the rest is not counted:\n%s", line)
	}
}

func TestAlertsThatDoNotFitWaitForTheNextIssue(t *testing.T) {
	_, c, written := alertsFake(t)
	var numbers []int
	for i := range 600 {
		numbers = append(numbers, i+1)
	}
	named := reportAlerts(t, c, due(numbers...))
	body := (*written)[0]["body"].(string)
	got := len(named[0].Alerts)
	if len(body) > 65536 || got == 0 || got >= 600 || !slices.Equal(alertsNamed(body), named[0].Alerts) ||
		!strings.Contains(body, "wait for the next issue: "+strconv.Itoa(600-got)+".") {
		t.Errorf("%d characters, %d alerts", len(body), got)
	}
}
