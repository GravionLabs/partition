package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const scanningPath = "/code-scanning/alerts?state=open&per_page=100"

func scanningAlert(number int, security, severity, state string) m {
	rule := m{"id": "js/sql-injection", "severity": severity}
	if security != "" {
		rule["security_severity_level"] = security
	}
	return m{"number": number, "state": state, "created_at": "2026-12-01T00:00:00Z", "rule": rule,
		"most_recent_instance": m{"location": m{"path": "secret/place.js", "start_line": 4242}}}
}

func TestTheCodeScanningAlertsAreRead(t *testing.T) {
	f := newFake(t)
	f.set(scanningPath, []m{
		scanningAlert(1, "critical", "error", "open"), scanningAlert(2, "", "error", "open"),
		scanningAlert(3, "", "warning", "open"), scanningAlert(4, "", "note", "open"),
		scanningAlert(5, "", "none", "open"), scanningAlert(6, "high", "error", "fixed"),
	})
	c := newAppClient(t, f)
	got, err := c.CodeScanningAlerts(context.Background(), repo)
	if err != nil || got.Missing != "" {
		t.Fatal(got, err)
	}
	var severities []string
	for _, a := range got.Alerts {
		severities = append(severities, a.Severity)
	}
	if want := []string{"critical", "high", "medium", "low", ""}; !slices.Equal(severities, want) {
		t.Errorf("severities %q", severities)
	}
	want := events.CodeScanningAlert{Number: 1, Severity: "critical", Rule: "js/sql-injection",
		Path: "secret/place.js", Line: 4242, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	if got.Alerts[0] != want {
		t.Errorf("%+v", got.Alerts[0])
	}
	// A second read is conditional.
	if again, err := c.CodeScanningAlerts(context.Background(), repo); err != nil || len(again.Alerts) != 5 {
		t.Error(again, err)
	}
}

func TestWhatIsMissingForTheCodeScanningAlertsIsSaid(t *testing.T) {
	for refusal, want := range map[string]string{
		"Resource not accessible by integration":                          "permission Code scanning alerts: read",
		"Advanced Security must be enabled for this repository to use it": "enable it",
		"Code scanning is not enabled for this repository.":               "enable it",
		"Code scanning is not available for archived repositories.":       "archived",
		"": "",
	} {
		f := newFake(t)
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/code-scanning/alerts") {
				return false
			}
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(m{"message": refusal})
			return true
		}
		got, err := newAppClient(t, f).CodeScanningAlerts(context.Background(), repo)
		if want == "" {
			if err == nil {
				t.Error("a refusal that is not known is no error")
			}
		} else if err != nil || !strings.Contains(got.Missing, want) {
			t.Errorf("%s: %q %v", refusal, got.Missing, err)
		}
	}
	// No analysis yet is a 404.
	got, err := newAppClient(t, newFake(t)).CodeScanningAlerts(context.Background(), repo)
	if err != nil || !strings.Contains(got.Missing, "not analyzed") {
		t.Error(got.Missing, err)
	}
}

func TestATokenAsksToReadSecurityEventsOnlyWhenGranted(t *testing.T) {
	for _, granted := range []bool{true, false} {
		f := newFake(t)
		if granted {
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/installation") {
					return false
				}
				_, _ = w.Write([]byte(`{"id":5,"permissions":{"issues":"write","security_events":"read"}}`))
				return true
			}
		}
		f.set(scanningPath, []m{})
		if _, err := newAppClient(t, f).CodeScanningAlerts(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(f.asked, " "), `"security_events":"read"`); got != granted {
			t.Errorf("granted %v: asked %q", granted, f.asked)
		}
	}
}

// reportScanning writes the issue of three alerts in a repository of the
// visibility that GitHub answers, none when private is nil.
func reportScanning(t *testing.T, private any) (title, body string, labels []any, err error) {
	t.Helper()
	f := newFake(t)
	if private != nil {
		f.set("", m{"private": private})
	}
	written := 0
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/"+repo+"/issues" {
			return false
		}
		raw, _ := io.ReadAll(r.Body)
		var got m
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Error(err)
		}
		title, body, labels, written = got["title"].(string), got["body"].(string), got["labels"].([]any), written+1
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":40}`))
		return true
	}
	alert := func(n int, severity string) events.CodeScanningAlert {
		return events.CodeScanningAlert{Number: n, Severity: severity, Rule: "js/sql-injection", Path: "secret/place.js", Line: 4242}
	}
	number, err := newAppClient(t, f).ReportCodeScanning(context.Background(), repo, events.CodeScanningReport{
		Batch: "b1", Label: "security", Alerts: []events.CodeScanningAlert{alert(71, "high"), alert(72, "critical"), alert(73, "high")},
	})
	if err == nil && (number != 40 || written != 1) {
		t.Errorf("issue %d, %d writes", number, written)
	}
	if err != nil && written != 0 {
		t.Error("written although the visibility was not read")
	}
	return title, body, labels, err
}

func TestTheIssueOfAPublicRepositoryHoldsCountSeveritiesAndALinkOnly(t *testing.T) {
	title, body, labels, err := reportScanning(t, false)
	if err != nil {
		t.Fatal(err)
	}
	want := "<!-- partition:code-scanning batch=b1 -->\n" +
		"## Current behavior\n\n" +
		"GitHub code scanning reports open alerts. Count: 3. Severities: 1 critical, 2 high.\n\n" +
		"Alerts: https://github.com/" + repo + "/security/code-scanning\n\n" +
		"## Desired behavior\n\nThe alerts this issue counts are fixed.\n\n" +
		"## Acceptance criteria\n\n1. The alerts this issue counts are fixed, each with a test.\n\n" +
		"## Out of scope\n\nClosing or dismissing alerts.\n\n" +
		"## Risk\n\nLevel: high. Security: do not put details of an alert where others can read them than those who see the alerts.\n"
	if body != want || title != "Open code scanning alerts: 3" || !slices.Equal(labels, []any{"security"}) {
		t.Errorf("%q %v\n%s", title, labels, body)
	}
}

func TestTheIssueOfAPrivateRepositoryNamesTheAlerts(t *testing.T) {
	_, body, _, err := reportScanning(t, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"js/sql-injection", "secret/place.js", "line 4242", "/security/code-scanning/72>", "Touches: `secret/place.js`"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
}

func TestWithoutTheVisibilityNoCodeScanningIssueIsWritten(t *testing.T) {
	if _, _, _, err := reportScanning(t, nil); err == nil {
		t.Error("no error")
	}
}

func TestTheIssuesOfCodeScanningAlertsAreThoseOfAnApp(t *testing.T) {
	f := newFake(t)
	issue := func(number int, state, user, body string) m {
		return byApp(m{"number": number, "state": state, "user": m{"type": user}, "body": body})
	}
	mark := "<!-- partition:code-scanning batch=b1 -->\r\ntext"
	f.set(openIssues, []m{issue(1, "open", "Bot", mark), issue(2, "open", "User", mark), issue(3, "open", "Bot", "text\n"+mark)})
	f.set(sinceAll, []m{issue(1, "open", "Bot", mark), issue(4, "closed", "Bot", mark)})
	c := newAppClient(t, f)
	got, err := c.CodeScanningIssues(context.Background(), repo, time.Time{})
	if err != nil || !slices.Equal(got, []events.CodeScanningIssue{{Number: 1, Batch: "b1", Open: true}}) {
		t.Fatal(got, err)
	}
	got, err = c.CodeScanningIssues(context.Background(), repo, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || !slices.Equal(got, []events.CodeScanningIssue{{Number: 1, Batch: "b1", Open: true}, {Number: 4, Batch: "b1"}}) {
		t.Fatal(got, err)
	}
}
