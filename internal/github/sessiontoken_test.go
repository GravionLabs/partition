package github

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
)

// sessionApp is GitHub for the session app: it grants granted and keeps what a
// token asks for.
func sessionApp(t *testing.T, granted string) (*fake, *Client, *map[string]string) {
	f := newFake(t)
	asked := map[string]string{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/app":
			_, _ = io.WriteString(w, `{"slug":"sessions"}`)
		case "/repos/" + repo + "/installation":
			_, _ = io.WriteString(w, `{"id":9,"permissions":`+granted+`}`)
		case "/app/installations/9/access_tokens":
			var body struct {
				Repositories []string          `json:"repositories"`
				Permissions  map[string]string `json:"permissions"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Repositories) != 1 || body.Repositories[0] != "sandbox" {
				t.Errorf("the token is for %v: %v", body.Repositories, err)
			}
			clear(asked)
			maps.Copy(asked, body.Permissions)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"token":"ghs_session","expires_at":"2026-12-19T13:00:00Z"}`)
		default:
			return false
		}
		return true
	}
	c, err := NewClient(ClientOptions{AppID: "2", Key: testKey(), APIURL: f.server.URL, Now: f.Now})
	ok(t, err)
	return f, c, &asked
}

const sessionGranted = `{"contents":"write","pull_requests":"write","issues":"write","actions":"write","workflows":"write",` +
	`"checks":"read","metadata":"read","secret_scanning_alerts":"read","members":"read"}`

func TestASessionTokenAsksForWhatItsRoleNeeds(t *testing.T) {
	reads := map[string]string{"contents": "read", "pull_requests": "read", "issues": "read", "actions": "read", "checks": "read", "metadata": "read"}
	with := func(writes ...string) map[string]string {
		out := maps.Clone(reads)
		for _, p := range writes {
			out[p] = "write"
		}
		return out
	}
	for _, c := range []struct {
		role, schema string
		want         map[string]string
	}{
		{"implement", "pull_request", with("contents", "pull_requests", "workflows")},
		{"fix", "commits", with("contents", "pull_requests", "workflows")},
		{"repair", "verdict", with("contents", "pull_requests", "workflows", "issues", "actions")},
		{"sync", "pull_request", with("contents", "pull_requests", "workflows")},
		{"plan", "verdict", with("issues")},
		{"red-base", "verdict", with("issues")},
		{"acceptance", "verdict", with("issues")},
		{"review", "verdict", reads},
		{"research", "investigation", reads},
	} {
		t.Run(c.role, func(t *testing.T) {
			_, client, asked := sessionApp(t, sessionGranted)
			token, err := client.SessionToken(context.Background(), repo, c.role, c.schema)
			ok(t, err)
			if token.Token != "ghs_session" || token.ExpiresAt.IsZero() || !maps.Equal(*asked, c.want) {
				t.Errorf("token until %v asked for %v, want %v", token.ExpiresAt, *asked, c.want)
			}
		})
	}
}

func TestASessionTokenIsNewEachTime(t *testing.T) {
	f, client, _ := sessionApp(t, sessionGranted)
	for range 2 {
		_, err := client.SessionToken(context.Background(), repo, "implement", "pull_request")
		ok(t, err)
	}
	if n := f.count("POST /app/installations/9/access_tokens"); n != 2 {
		t.Errorf("%d tokens were made", n)
	}
}

func TestNoSessionTokenWithoutTheRightOrTheInstallation(t *testing.T) {
	f, client, _ := sessionApp(t, `{"contents":"write","pull_requests":"read"}`)
	grants := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/repos/GravionLabs/other/installation" {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		return grants(w, r)
	}
	_, err := client.SessionToken(context.Background(), repo, "fix", "commits")
	if err == nil || !strings.Contains(err.Error(), "may not write the pull requests") {
		t.Errorf("error %v", err)
	}
	_, err = client.SessionToken(context.Background(), "GravionLabs/other", "fix", "commits")
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("error %v", err)
	}
}

func TestAFailedRequestForASessionTokenRepeatsNoAnswer(t *testing.T) {
	for _, status := range []int{http.StatusCreated, http.StatusUnprocessableEntity} {
		f, client, _ := sessionApp(t, sessionGranted)
		grants := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/access_tokens") {
				return grants(w, r)
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"ghs_leak","token":"ghs_leak"`)
			return true
		}
		_, err := client.SessionToken(context.Background(), repo, "fix", "commits")
		if err == nil || strings.Contains(err.Error(), "ghs_leak") {
			t.Errorf("status %d: error %v", status, err)
		}
	}
}

func TestAPullRequestOfTheSessionAppIsThatOfTheItemOfItsBranch(t *testing.T) {
	for name, c := range map[string]struct {
		login, kind, branch, body string
		item                      int
	}{
		"the session app":                    {"sessions[bot]", "Bot", "agent/7-delivery", "Closes #7", 7},
		"the session app, body names others": {"Sessions[bot]", "Bot", "agent/7-delivery", "Closes #8", 7},
		"the session app, no branch of one":  {"sessions[bot]", "Bot", "topic", "Closes #7", 0},
		"the app of partition":               {"partition[bot]", "Bot", "topic", "Closes #7", 7},
		"another bot":                        {"other[bot]", "Bot", "agent/7-delivery", "Closes #7", 0},
		"a person":                           {"someone", "User", "topic", "Closes #7", 7},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			_, sessions, _ := sessionApp(t, sessionGranted)
			source, _ := newSource(t, f)
			source.client.UseSessionApp(sessions)
			var p pull
			data, err := json.Marshal(m{"number": 3, "body": c.body, "head": m{"ref": c.branch, "sha": sha1, "repo": m{"full_name": repo}},
				"base": m{"ref": "main"}, "user": m{"login": c.login, "type": c.kind}})
			ok(t, err)
			ok(t, json.Unmarshal(data, &p))
			item, err := source.itemOf(context.Background(), repo, p)
			ok(t, err)
			got := 0
			if item != nil {
				got = item.Number
			}
			if got != c.item {
				t.Errorf("item %d, want %d", got, c.item)
			}
		})
	}
}
