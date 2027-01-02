package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestTheReadsOfTheRepositoryCheck(t *testing.T) {
	var asked []string
	encoded := base64.StdEncoding.EncodeToString([]byte("run the gate"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		body := map[string]string{
			"/repos/o/r/installation":                        `{"id":5,"permissions":{"contents":"write","checks":"read"}}`,
			"/repos/o/gone/installation":                     "",
			"/repos/o/off/installation":                      `{"id":6,"permissions":{},"suspended_at":"2026-01-01T00:00:00Z"}`,
			"/app/installations/5/access_tokens":             `{"token":"ghs_1","expires_at":"2030-01-01T00:00:00Z"}`,
			"/repos/o/r/labels?per_page=100":                 `[{"name":"ready"},{"name":"bug"}]`,
			"/repos/o/r/commits/abc/check-runs?per_page=1":   `{"total_count":3,"check_runs":[]}`,
			"/repos/o/r/commits/abc/status?per_page=1":       `{"total_count":2,"statuses":[]}`,
			"/repos/o/r/contents/AGENTS.md?ref=abc":          `{"type":"file","encoding":"base64","content":"` + encoded[:4] + `\n` + encoded[4:] + `\n"}`,
			"/repos/o/r/contents/.github/workflows/c%20.yml": `{"type":"file","encoding":"none","content":""}`,
			"/repos/o/r/contents/dir":                        `[{"name":"a"}]`,
		}[r.URL.RequestURI()]
		if body == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	c, err := NewClient(ClientOptions{AppID: "1", Key: testKey(), APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if i, err := NewRepoCheck(c).Installation(ctx, "o/r"); err != nil || i.Suspended || i.Permissions["contents"] != "write" {
		t.Errorf("%+v, %v", i, err)
	}
	if _, err := NewRepoCheck(c).Installation(ctx, "o/gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("not installed: %v", err)
	}
	if i, err := NewRepoCheck(c).Installation(ctx, "o/off"); err != nil || !i.Suspended {
		t.Errorf("%+v, %v", i, err)
	}
	if names, err := NewRepoCheck(c).Labels(ctx, "o/r"); err != nil || !slices.Equal(names, []string{"ready", "bug"}) {
		t.Errorf("%v, %v", names, err)
	}
	if n, err := NewRepoCheck(c).CheckRunCount(ctx, "o/r", "abc"); err != nil || n != 3 {
		t.Errorf("%d, %v", n, err)
	}
	if n, err := NewRepoCheck(c).StatusCount(ctx, "o/r", "abc"); err != nil || n != 2 {
		t.Errorf("%d, %v", n, err)
	}
	if data, err := NewRepoCheck(c).File(ctx, "o/r", "AGENTS.md", "abc"); err != nil || string(data) != "run the gate" {
		t.Errorf("%q, %v", data, err)
	}
	for _, path := range []string{".github/workflows/c .yml", "dir"} {
		if data, err := NewRepoCheck(c).File(ctx, "o/r", path, ""); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %q, %v", path, data, err)
		}
	}
	if _, err := NewRepoCheck(c).File(ctx, "o/r", "none", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("no file: %v", err)
	}
	for _, call := range asked {
		if strings.HasPrefix(call, "POST") && call != "POST /app/installations/5/access_tokens" {
			t.Errorf("a write: %s", call)
		}
	}
}

func TestTheMergeSettingsAreReadWithATokenThatMayWriteContents(t *testing.T) {
	on := true
	for name, c := range map[string]struct {
		contents, repository string
		asked                string
		want                 *bool
	}{
		"may write": {"write", `{"default_branch":"main","delete_branch_on_merge":true}`, `{"contents":"write"}`, &on},
		"may read":  {"read", `{"default_branch":"main"}`, `{"contents":"read"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var permissions string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /repos/o/r/installation":
					io.WriteString(w, `{"id":5,"permissions":{"contents":"`+c.contents+`"}}`)
				case "POST /app/installations/5/access_tokens":
					var body struct {
						Permissions json.RawMessage `json:"permissions"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					permissions = string(body.Permissions)
					w.WriteHeader(http.StatusCreated)
					io.WriteString(w, `{"token":"ghs_1","expires_at":"2030-01-01T00:00:00Z"}`)
				case "GET /repos/o/r":
					io.WriteString(w, c.repository)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(server.Close)
			client, err := NewClient(ClientOptions{AppID: "1", Key: testKey(), APIURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			got, err := NewRepoCheck(client).MergeSettings(context.Background(), "o/r")
			if err != nil || got.DefaultBranch != "main" || (got.DeleteBranchOnMerge == nil) != (c.want == nil) ||
				c.want != nil && *got.DeleteBranchOnMerge != *c.want {
				t.Errorf("%+v, %v", got, err)
			}
			if permissions != c.asked {
				t.Errorf("the token asks for %s, want %s", permissions, c.asked)
			}
		})
	}
}
