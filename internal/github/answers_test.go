package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

// answersSource is a source whose repository has the collecting issue 12 with
// the comments.
func answersSource(t *testing.T, f *fake, state string, comments ...m) (*Source, *memory) {
	t.Helper()
	f.issue12(state, "text", "partition:refinement")
	f.set("/issues/12/comments?per_page=100", append([]m{}, comments...))
	f.set("/collaborators/writer/permission", m{"permission": "write"})
	f.set("/collaborators/reader/permission", m{"permission": "read"})
	for _, label := range config.DefaultLabels().Accepts() {
		f.set("/issues?state=open&labels="+url.QueryEscape(label)+"&per_page=100", []m{})
	}
	source, log := newSource(t, f)
	source.UseCollecting(func(context.Context, string) ([]int, error) { return []int{12}, nil })
	return source, log
}

func answerComment(id int, login, kind, association, body string) m {
	return m{"id": id, "body": body, "author_association": association, "created_at": "2026-12-25T10:00:00Z",
		"user": m{"login": login, "type": kind}}
}

func recordedAnswers(t *testing.T, log *memory) []events.RefineComment {
	t.Helper()
	var out []events.RefineComment
	for _, ev := range log.events {
		if ev.Type != events.RefineCommented {
			continue
		}
		var c events.RefineComment
		if err := json.Unmarshal(ev.Payload, &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func TestOnlyACommentOfAnAuthorWithWriteAccessIsAnEventAndOnlyOnce(t *testing.T) {
	f := newFake(t)
	bot := answerComment(4, "app", "Bot", "OWNER", "from the app")
	bot["performed_via_github_app"] = m{"id": 1}
	// The app may write: its comment is left out for what it is.
	f.set("/collaborators/app/permission", m{"permission": "write"})
	source, log := answersSource(t, f, "open",
		answerComment(1, "writer", "User", "MEMBER", "1 yes"),
		answerComment(2, "reader", "User", "COLLABORATOR", "2 no"),
		answerComment(3, "stranger", "User", "NONE", "3 no"),
		bot)
	for range 2 {
		if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
			t.Fatal(err)
		}
	}
	// A later edit of the recorded comment appends nothing.
	f.set("/issues/12/comments?per_page=100", []m{answerComment(1, "writer", "User", "MEMBER", "1 no, edited")})
	if err := source.ObserveItem(context.Background(), ViaWebhook, repo, 12); err != nil {
		t.Fatal(err)
	}
	got := recordedAnswers(t, log)
	if len(got) != 1 || got[0].ID != 1 || got[0].Author != "writer" || got[0].Text != "1 yes" || got[0].Issue != 12 ||
		got[0].Repo != repo || got[0].At.IsZero() {
		t.Errorf("%+v", got)
	}
}

func TestTheCommentsAreReadAtEachSweepAndAtAWebhook(t *testing.T) {
	for name, read := range map[string]func(*testing.T, *Source){
		"sweep": func(t *testing.T, s *Source) {
			if err := s.reconcileItems(context.Background(), repo); err != nil {
				t.Fatal(err)
			}
		},
		"webhook": func(t *testing.T, s *Source) {
			body := `{"action":"created","repository":{"full_name":"` + repo + `"},"issue":{"number":12}}`
			r := httptest.NewRequest(http.MethodPost, WebhookPath, nil)
			handle := s.handler("issue_comment", repo, mustDelivery(t, body))
			if handle == nil {
				t.Fatal("the delivery is ignored")
			}
			if err := handle(r.Context()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			source, log := answersSource(t, f, "open", answerComment(1, "writer", "User", "OWNER", "yes"))
			read(t, source)
			if got := recordedAnswers(t, log); len(got) != 1 {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestTheCommentsOfAClosedOrAnotherIssueAreNoAnswers(t *testing.T) {
	comment := answerComment(1, "writer", "User", "OWNER", "yes")
	for name, c := range map[string]struct {
		state      string
		collecting []int
	}{"closed": {"closed", []int{12}}, "not a collecting issue": {"open", []int{13}}} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			source, log := answersSource(t, f, c.state, comment)
			source.UseCollecting(func(context.Context, string) ([]int, error) { return slices.Clone(c.collecting), nil })
			if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
				t.Fatal(err)
			}
			if got := recordedAnswers(t, log); len(got) != 0 {
				t.Errorf("%+v", got)
			}
		})
	}
}

func mustDelivery(t *testing.T, body string) delivery {
	t.Helper()
	var d delivery
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		t.Fatal(err)
	}
	return d
}
