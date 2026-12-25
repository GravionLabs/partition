package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const secretsPath = "/secret-scanning/alerts?state=open&hide_secret=true&per_page=100"

func TestTheSecretScanningAlertsAreReadAsNumbersAlone(t *testing.T) {
	f := newFake(t)
	f.set(secretsPath, []m{
		{"number": 1, "state": "open", "secret_type": "github_token", "secret": "ghp_x"},
		{"number": 2, "state": "resolved"},
		{"number": 3, "state": "open"},
	})
	c := newAppClient(t, f)
	for range 2 {
		got, err := c.SecretScanningAlerts(context.Background(), repo)
		if err != nil || got.Missing != "" || !slices.Equal(got.Open, []int{1, 3}) {
			t.Fatal(got, err)
		}
	}
	// The second read is conditional. The fake answers only the path with
	// hide_secret=true, so no secret is asked for.
	counted := false
	for _, n := range c.TakeCounts() {
		if strings.Contains(n.Route, "/secret-scanning/alerts") {
			counted = n.Calls == 2 && n.NotModified == 1
		}
	}
	if !counted {
		t.Errorf("the second read was not conditional")
	}
}

func TestWhatIsMissingForTheSecretScanningAlertsIsSaid(t *testing.T) {
	for _, tc := range []struct {
		status        int
		refusal, want string
	}{
		{http.StatusForbidden, "Resource not accessible by integration", "permission Secret scanning alerts: read"},
		{http.StatusNotFound, "Secret scanning is disabled on this repository.", "not enabled"},
		{http.StatusForbidden, "something else", ""},
		{http.StatusInternalServerError, "", ""},
	} {
		f := newFake(t)
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/secret-scanning/alerts") {
				return false
			}
			w.WriteHeader(tc.status)
			_ = json.NewEncoder(w).Encode(m{"message": tc.refusal})
			return true
		}
		got, err := newAppClient(t, f).SecretScanningAlerts(context.Background(), repo)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%d: no error", tc.status)
			}
		} else if err != nil || !strings.Contains(got.Missing, tc.want) {
			t.Errorf("%d: %q %v", tc.status, got.Missing, err)
		}
	}
}

func TestATokenAsksToReadSecretScanningAlertsOnlyWhenGranted(t *testing.T) {
	for _, granted := range []bool{true, false} {
		f := newFake(t)
		if granted {
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/installation") {
					return false
				}
				_, _ = w.Write([]byte(`{"id":5,"permissions":{"secret_scanning_alerts":"read"}}`))
				return true
			}
		}
		f.set(secretsPath, []m{})
		if _, err := newAppClient(t, f).SecretScanningAlerts(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(f.asked, " "), `"secret_scanning_alerts":"read"`); got != granted {
			t.Errorf("granted %v: asked %q", granted, f.asked)
		}
	}
}
