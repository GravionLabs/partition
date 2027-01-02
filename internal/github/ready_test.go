package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store"
)

const personToken = "gho_person"

var item7 = store.ItemRef{Repo: repo, Number: 7}

// writable makes the fake take the writes of comments and labels of issue 7 and
// returns them. The comments are served as they stand after each write.
func (f *fake) writable(login string, comments ...m) *[]string {
	var writes []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		base := "/repos/" + repo
		if r.Method == http.MethodGet {
			if r.URL.RequestURI() != base+"/issues/7/comments?per_page=100" {
				return false
			}
			if comments == nil {
				comments = []m{}
			}
			_ = json.NewEncoder(w).Encode(comments)
			return true
		}
		if !strings.HasPrefix(r.URL.Path, base+"/issues/") {
			return false
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+personToken {
			f.t.Errorf("wrote with %q, not with the login of the person", got)
		}
		writes = append(writes, r.Method+" "+strings.TrimPrefix(r.URL.Path, base))
		data, _ := io.ReadAll(r.Body)
		var in struct {
			Body string `json:"body"`
		}
		_ = json.Unmarshal(data, &in)
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/comments"):
			comments = append(comments, m{"id": 100 + len(comments), "body": in.Body, "author_association": "OWNER", "user": m{"login": login}})
		case r.Method == http.MethodPatch:
			for _, co := range comments {
				if strings.HasSuffix(r.URL.Path, fmt.Sprintf("/%v", co["id"])) {
					co["body"] = in.Body
				}
			}
		}
		fmt.Fprint(w, `{}`)
		return true
	}
	return &writes
}

func newPerson(t *testing.T, f *fake) *Client {
	t.Helper()
	c, err := NewPersonClient(personToken, ClientOptions{APIURL: f.server.URL, Now: f.Now})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// readyFake is issue 7 with the labels, not marked, by owner who may write.
func readyFake(t *testing.T, body string, labels ...string) *fake {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", body, labels...))
	f.set("/collaborators/owner/permission", m{"permission": "admin"})
	f.set("/collaborators/other/permission", m{"permission": "write"})
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{})
	return f
}

func setReady(t *testing.T, c *Client) Marked {
	t.Helper()
	shown, err := issuesOf(c).Show(context.Background(), item7)
	if err != nil {
		t.Fatal(err)
	}
	done, err := issuesOf(c).SetReady(context.Background(), item7, shown, []string{"ready"}, "owner", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return done
}

func TestSetReadyWritesAMarkTheReaderHoldsAndOnlyOnce(t *testing.T) {
	f := readyFake(t, body7)
	writes := f.writable("owner")
	c := newPerson(t, f)

	if done := setReady(t, c); done != (Marked{Comment: "added", Label: true}) {
		t.Errorf("done = %+v", done)
	}
	equal(t, *writes, "POST /issues/7/comments", "POST /issues/7/labels")
	// The check of the reader, with the app.
	holds, err := issuesOf(newAppClient(t, f)).markHolds(context.Background(), repo, 7, bodyHash(body7), nil)
	if err != nil || !holds {
		t.Errorf("the mark does not hold: %v %v", holds, err)
	}

	*writes = nil
	f.set("/issues/7", issueJSON(7, "open", body7, "ready"))
	if done := setReady(t, c); done != (Marked{}) {
		t.Errorf("the second run did %+v", done)
	}
	equal(t, *writes)
}

// The comment of ready-mark.mts of GravionLabs/skills, with the SHA-256 of
// "## Acceptance\n- it works\n" computed apart from this code.
func TestAMarkOfTheScriptHolds(t *testing.T) {
	const script = "<!-- ready: sha256=%s -->\nReady: checked on 2026-12-22, accepted by the owner."
	const sum = "c057872824f13e8c9cda4c70b51448080130e36fd18e3a971b858391594edc63"
	f := readyFake(t, body7, "ready")
	writes := f.writable("owner", m{"id": 1, "body": fmt.Sprintf(script, sum), "author_association": "OWNER", "user": m{"login": "owner"}})
	holds, err := issuesOf(newAppClient(t, f)).markHolds(context.Background(), repo, 7, bodyHash(body7), nil)
	if err != nil || !holds {
		t.Fatalf("the mark does not hold: %v %v", holds, err)
	}
	if done := setReady(t, newPerson(t, f)); done != (Marked{}) {
		t.Errorf("done = %+v", done)
	}
	equal(t, *writes)
}

func TestSetReadyEditsItsOwnMarkOnlyWhileThatCounts(t *testing.T) {
	old := func(id int, login string) m {
		co := markJSON("old", "OWNER", login)
		co["id"] = id
		return co
	}
	for _, tt := range []struct {
		name     string
		comments []m
		want     string
	}{
		{"own", []m{old(5, "owner")}, "PATCH /issues/comments/5"},
		{"own after another", []m{old(4, "other"), old(5, "owner")}, "PATCH /issues/comments/5"},
		{"another after own", []m{old(5, "owner"), old(6, "other")}, "POST /issues/7/comments"},
		{"only another", []m{old(6, "other")}, "POST /issues/7/comments"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := readyFake(t, body7, "ready")
			writes := f.writable("owner", tt.comments...)
			setReady(t, newPerson(t, f))
			equal(t, *writes, tt.want)
		})
	}
}

func TestSetReadyWritesNothingWhenTheIssueChanged(t *testing.T) {
	changed := issueJSON(7, "open", body7)
	changed["title"] = "[PBI] feat: y"
	for name, now := range map[string]m{"body": issueJSON(7, "open", "do something else"), "title": changed} {
		t.Run(name, func(t *testing.T) {
			f := readyFake(t, body7)
			writes := f.writable("owner")
			c := newPerson(t, f)
			shown, err := issuesOf(c).Show(context.Background(), item7)
			if err != nil {
				t.Fatal(err)
			}
			f.set("/issues/7", now)
			_, err = issuesOf(c).SetReady(context.Background(), item7, shown, []string{"ready"}, "owner", time.Now())
			if !errors.Is(err, ErrChanged) {
				t.Errorf("err = %v", err)
			}
			equal(t, *writes)
		})
	}
}

func TestReadinessNamesEveryReason(t *testing.T) {
	labels := config.DefaultLabels()
	f := readyFake(t, body7, "ready")
	f.writable("owner", markJSON(body7, "OWNER", "owner"))
	reasons, _, _, err := issuesOf(newPerson(t, f)).Readiness(context.Background(), item7, labels)
	if err != nil || len(reasons) != 0 {
		t.Fatalf("reasons = %q, %v", reasons, err)
	}

	body := "Requires: GravionLabs/sandbox@M001 released\n"
	f = readyFake(t, body, "interactive")
	f.writable("owner", markJSON("another text", "OWNER", "owner"))
	f.set("/issues/7", issueJSON(7, "closed", body, "interactive"))
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{issueJSON(6, "open", "")})
	f.set("/milestones?state=all&per_page=100", []m{})
	reasons, _, _, err = issuesOf(newPerson(t, f)).Readiness(context.Background(), item7, labels)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range reasons {
		kind, _, _ := strings.Cut(r, ":")
		kinds = append(kinds, kind)
	}
	want := []string{"closed", "label", "skip label", "mark", "blocker", "Requires"}
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds = %q, want %q", kinds, want)
	}
}

func TestReadinessNamesTheOpenBlockers(t *testing.T) {
	f := readyFake(t, body7, "ready")
	f.writable("owner", markJSON(body7, "OWNER", "owner"))
	other := issueJSON(2, "open", "")
	other["repository_url"] = "https://api.github.com/repos/acme/lib"
	f.set("/issues/7/dependencies/blocked_by?per_page=100",
		[]m{issueJSON(3, "open", ""), issueJSON(4, "closed", ""), other})

	reasons, _, _, err := issuesOf(newPerson(t, f)).Readiness(context.Background(), item7, config.DefaultLabels())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, reasons, "blocker: open issues block it: "+repo+"#3, acme/lib#2")
}

func TestTheTextOfAnIssueIsItsTitleAndBody(t *testing.T) {
	f := readyFake(t, body7)
	title, body, err := issuesOf(newAppClient(t, f)).IssueText(context.Background(), repo, 7)
	if err != nil || title == "" || body != body7 {
		t.Errorf("%q %q %v", title, body, err)
	}
}
