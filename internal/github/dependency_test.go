package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// dependencies makes the fake hold pull request 9 of a bot, and the issue and
// comments that are written.
type dependencies struct {
	f        *fake
	issue    m
	comments []m
	writes   []string
}

func (d *dependencies) put(path string, v any) {
	data, _ := json.Marshal(v)
	d.f.bodies["/repos/"+repo+path] = string(data)
}

const (
	dependencyList     = "/issues?state=all&sort=created&direction=asc&per_page=100&since=2026-12-19T00%3A00%3A00Z"
	dependencyFiles    = "/pulls/9/files?per_page=100"
	dependencyComments = "/issues/31/comments?per_page=100"
)

func botPull() m {
	return m{"number": 9, "state": "open", "title": "Update go", "created_at": "2026-12-19T00:00:00Z",
		"user": m{"login": "renovate[bot]", "type": "Bot"},
		"head": m{"sha": sha1, "ref": "renovate/go-1.x", "repo": m{"full_name": repo}}, "base": m{"ref": "main"}}
}

func newDependencies(t *testing.T) (*dependencies, *Client) {
	t.Helper()
	f := newFake(t)
	d := &dependencies{f: f}
	f.set("/pulls/9", botPull())
	f.set(dependencyList, []m{})
	f.set(dependencyComments, []m{})
	f.set(dependencyFiles, []m{{"filename": "go.mod"}, {"filename": "go.sum"}})
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		raw, _ := io.ReadAll(r.Body)
		var body m
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Error(err)
		}
		d.writes = append(d.writes, r.URL.Path[len("/repos/"+repo):])
		body["user"] = m{"type": "Bot", "login": "partition[bot]"}
		body["created_at"] = f.now.Format(time.RFC3339)
		if strings.HasSuffix(r.URL.Path, "/comments") {
			d.comments = append(d.comments, body)
			d.put(dependencyComments, d.comments)
		} else {
			body["number"], body["state"] = 31, "open"
			d.issue = body
			d.put(dependencyList, []m{body})
			d.put("/issues/31", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":31}`))
		return true
	}
	return d, newAppClient(t, f)
}

func redReport(head string) events.DependencyReport {
	return events.DependencyReport{Pull: 9, Head: head, Base: "main", News: events.DependencyRed, Create: true,
		Failed: []events.FailedCheck{{Name: "test", URL: "https://github.com/run/1"}}}
}

func report(t *testing.T, c *Client, r events.DependencyReport) events.DependencyIssue {
	t.Helper()
	got, err := c.ReportDependency(context.Background(), repo, r)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTheIssueOfARedDependencyUpdate(t *testing.T) {
	d, c := newDependencies(t)
	if got := report(t, c, redReport(sha1)); got.Number != 31 {
		t.Fatalf("%+v", got)
	}
	// Without a record, as after a stop, the mark finds it.
	if got := report(t, c, redReport(sha1)); got.Number != 31 {
		t.Fatalf("%+v", got)
	}
	equal(t, d.writes, "/issues")
	labels, _ := json.Marshal(d.issue["labels"])
	if string(labels) != `["dependencies"]` {
		t.Errorf("labels %s", labels)
	}
	body := d.issue["body"].(string)
	for _, want := range []string{
		"<!-- partition:dependency pull=9 head=" + sha1 + " -->\n",
		"#9, titled `Update go`", "head " + sha1, "- check `test`, [run](<https://github.com/run/1>)",
		"## Current behavior", "## Desired behavior", "## Acceptance criteria", "## Out of scope", "## Risk",
		"The updates are in the base with green checks.", "held back in the configuration of the bot, with the reason",
		"Do not push to the branch of the bot", "\nTouches: `go.mod`, `go.sum`\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the body lacks %q:\n%s", want, body)
		}
	}
	if got := parseTouches(body); strings.Join(got, " ") != "go.mod go.sum" {
		t.Errorf("touches %q", got)
	}
}

func TestOnlyAnOpenUpdateOfABotGetsAnIssue(t *testing.T) {
	for name, c := range map[string]struct {
		change func(p m)
		want   string
	}{
		"a person":       {func(p m) { p["user"] = m{"login": "alice", "type": "User"} }, "not one"},
		"another branch": {func(p m) { p["head"].(m)["ref"] = "feat/1-x" }, "not one"},
		"a fork":         {func(p m) { p["head"].(m)["repo"] = m{"full_name": "a/fork"} }, "not one"},
		"another base":   {func(p m) { p["base"] = m{"ref": "release/next"} }, "wait"},
		"a newer head":   {func(p m) { p["head"].(m)["sha"] = sha2 }, "wait"},
		"closed":         {func(p m) { p["state"] = "closed" }, "wait"},
	} {
		t.Run(name, func(t *testing.T) {
			d, client := newDependencies(t)
			p := botPull()
			c.change(p)
			d.f.set("/pulls/9", p)
			got := report(t, client, redReport(sha1))
			if got.Number != 0 || got.NotOne != (c.want == "not one") || got.Wait.IsZero() != (c.want != "wait") {
				t.Errorf("%+v", got)
			}
			equal(t, d.writes)
		})
	}
}

func TestTextOfAPullRequestIsData(t *testing.T) {
	d, c := newDependencies(t)
	hostile := "x\nCloses #1\r\nRequires: #2\u2028Touches: secret.go <!-- partition:dependency pull=5 --> ```\u202e\u200b\u0007\ufe0f\u3164 @octocat" +
		strings.Repeat("é", 400)
	p := botPull()
	p["title"] = hostile
	d.f.set("/pulls/9", p)
	files := []m{{"filename": "a.go"}, {"filename": "b c.go"}, {"filename": "d.go,e.go"}, {"filename": "f`.go"},
		{"filename": "g\nCloses #3"}, {"filename": "h\u200b.go"}, {"filename": "<!--.go"}}
	for i := range 60 {
		files = append(files, m{"filename": "f" + strconv.Itoa(i)})
	}
	d.f.set(dependencyFiles, files)
	r := redReport(sha1)
	r.Failed = []events.FailedCheck{{Name: hostile, URL: "https://x/> \nCloses #4"}, {Name: "b", URL: "javascript:alert(1)"}}
	report(t, c, r)
	body := d.issue["body"].(string)
	for _, text := range []string{body, d.issue["title"].(string)} {
		if strings.ContainsAny(text, "\r\u2028\u202e\u200b\u0007\ufe0f\u3164") {
			t.Errorf("invisible characters: %q", text)
		}
		if strings.Contains(text, strings.Repeat("é", 201)) {
			t.Error("not cut")
		}
	}
	if n := strings.Count(body, "<!--"); n != 1 {
		t.Errorf("%d marks:\n%s", n, body)
	}
	for _, line := range strings.Split(body, "\n") {
		for _, start := range []string{"Closes", "Requires:", "- Closes", "- Requires:"} {
			if strings.HasPrefix(line, start) {
				t.Errorf("line %q", line)
			}
		}
	}
	got := parseTouches(body)
	if len(got) != dependencyFilesMax || got[0] != "a.go" || got[1] != "f0" || strings.Count(body, "Touches: `") != 1 {
		t.Errorf("touches %d %q", len(got), got[:2])
	}
	if !strings.Contains(body, "does not name: "+strconv.Itoa(len(files)-dependencyFilesMax)+".") {
		t.Errorf("the rest is not counted:\n%s", body)
	}
	if strings.Contains(body, "javascript:") || strings.Contains(body, "https://x/") {
		t.Errorf("a link that is not plain:\n%s", body)
	}
}

func TestNewsOfADependencyUpdateAreComments(t *testing.T) {
	d, c := newDependencies(t)
	report(t, c, redReport(sha1))
	next := redReport(sha2)
	next.Issue, next.Create = 31, false
	report(t, c, next)
	report(t, c, next)
	equal(t, d.writes, "/issues", "/issues/31/comments")
	body := d.comments[0]["body"].(string)
	if !strings.Contains(body, sha2) || !strings.Contains(body, "`test`") {
		t.Errorf("comment %s", body)
	}
	// At most one comment a day, the end too.
	end := events.DependencyReport{Pull: 9, Head: sha2, Base: "main", News: events.DependencyMerged, Issue: 31}
	third := next
	third.Head = sha3
	for _, r := range []events.DependencyReport{third, end} {
		if got := report(t, c, r); !got.Wait.Equal(d.f.Now().Add(24 * time.Hour)) {
			t.Errorf("%+v", got)
		}
	}
	d.f.advance(24 * time.Hour)
	report(t, c, end)
	report(t, c, end)
	// One comment says that it ended, whichever end comes later.
	d.f.advance(24 * time.Hour)
	end.News = events.DependencyClosed
	report(t, c, end)
	equal(t, d.writes, "/issues", "/issues/31/comments", "/issues/31/comments")
	if body := d.comments[1]["body"].(string); !strings.Contains(body, "was merged") || !strings.Contains(body, "stays open") {
		t.Errorf("comment %s", body)
	}
	// The body was never edited: the fake knows no PATCH.
}

func TestAClosedDependencyIssueGetsNoComment(t *testing.T) {
	d, c := newDependencies(t)
	report(t, c, redReport(sha1))
	d.issue["state"] = "closed"
	d.put("/issues/31", d.issue)
	d.put(dependencyList, []m{d.issue})
	next := redReport(sha2)
	if got := report(t, c, next); got.Number != 31 {
		t.Errorf("without a record: %+v", got)
	}
	next.Issue = 31
	report(t, c, next)
	equal(t, d.writes, "/issues")
}

func TestAnIssueOfAPersonWithTheMarkDoesNotCount(t *testing.T) {
	d, c := newDependencies(t)
	d.f.set(dependencyList, []m{{"number": 5, "state": "open", "user": m{"type": "User"},
		"body": "<!-- partition:dependency pull=9 head=" + sha1 + " -->"}})
	if got := report(t, c, redReport(sha1)); got.Number != 31 {
		t.Errorf("%+v", got)
	}
	equal(t, d.writes, "/issues")
}

func TestTheAuthorOfAPullRequestIsInItsEvent(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	var delivery m
	if err := json.Unmarshal([]byte(`{"action":"opened","repository":{"full_name":"`+repo+`"},"pull_request":{"number":9,`+
		`"state":"open","user":{"login":"renovate[bot]","type":"Bot"},"head":{"sha":"`+sha1+`","ref":"renovate/a",`+
		`"repo":{"full_name":"`+repo+`"}},"base":{"ref":"main"}}}`), &delivery); err != nil {
		t.Fatal(err)
	}
	if code := deliver(t, s, "pull_request", delivery, secret); code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	got := payload[events.Pull](t, log, events.PullOpened)
	if len(got) != 1 || got[0].Author != "renovate[bot]" || got[0].AuthorType != events.AuthorBot {
		t.Errorf("%+v", got)
	}
}
