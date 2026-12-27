package github

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

func TestACollectingIssueIsThatOfAnAppWithTheMarkAtTheStart(t *testing.T) {
	f := newFake(t)
	mark := events.RefinementMark(1, "abc")
	issue := func(number int, body, user string) m {
		return byApp(m{"number": number, "body": body, "user": m{"type": user}})
	}
	f.set("/issues?state=all&since=2026-12-24T00%3A00%3A00Z&per_page=100", []m{
		issue(1, mark+"\ntext", "User"),
		issue(2, "text\n"+mark, "Bot"),
		issue(3, events.RefinementMark(2, "abc"), "Bot"),
		issue(5, mark+"\r\ntext", "Bot"),
	})
	client := newAppClient(t, f)
	since := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if n, err := client.FindRefinement(context.Background(), repo, mark, since); err != nil || n != 5 {
		t.Errorf("%d, %v", n, err)
	}
	if n, err := client.FindRefinement(context.Background(), repo, events.RefinementMark(3, "abc"), since); err != nil || n != 0 {
		t.Errorf("%d, %v", n, err)
	}
}

func TestAnIssueOfARunIsReadAsItIsNow(t *testing.T) {
	f := newFake(t)
	f.issue12("closed", "one", "bug")
	client := newAppClient(t, f)
	i, err := client.RefinedIssue(context.Background(), repo, 12)
	if err != nil || i.Open || i.Gone || i.Body != "one" || i.Title != "[PBI] feat: x" {
		t.Errorf("%+v, %v", i, err)
	}
	if i, err = client.RefinedIssue(context.Background(), repo, 99); err != nil || !i.Gone {
		t.Errorf("%+v, %v", i, err)
	}
}

func TestTheBodyAndTheCommentsOfACollectingIssueAreWritten(t *testing.T) {
	f := newFake(t)
	first := events.RefinementCommentMark(1, "issue=3 version=1", 1, 2)
	second := events.RefinementCommentMark(1, "issue=3 version=1", 2, 2)
	// The mark of a person counts for nothing.
	f.set("/issues/30/comments?per_page=100", []m{
		byApp(m{"id": 1, "body": first + "\nx", "user": m{"type": "Bot", "login": "app"}}),
		{"id": 2, "body": second + "\nx", "user": m{"type": "User", "login": "someone"}},
	})
	var sent []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost && r.Method != http.MethodPatch || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(data))
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = w.Write([]byte(`{}`))
		return true
	}
	client := newAppClient(t, f)
	for _, body := range []string{first + "\none", second + "\ntwo"} {
		if err := client.CommentRefinement(context.Background(), repo, 30, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.SetIssueBody(context.Background(), repo, 30, "new"); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !strings.HasPrefix(sent[0], "POST /repos/"+repo+"/issues/30/comments ") ||
		!strings.Contains(sent[0], "two") || sent[1] != "PATCH /repos/"+repo+`/issues/30 {"body":"new"}` {
		t.Errorf("sent %q", sent)
	}
}

func TestACollectingIssueIsNeverAccepted(t *testing.T) {
	shown := Shown{Labels: []string{"ready", "partition:refinement"}}
	got := shown.SkipLabels(config.DefaultLabels())
	if len(got) != 1 || got[0] != config.RefinementLabel {
		t.Errorf("%q", got)
	}
}
