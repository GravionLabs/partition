package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

const proposalList = "/repos/" + repo + "/issues?state=all&labels=partition%3Aproposal&sort=created&direction=asc&per_page=100"

func TestProposalsAreThoseOfAnAppWithTheMarkAtTheStart(t *testing.T) {
	f := newFake(t)
	mark := events.ProposalMark{Entry: "task-1/5/1", Fingerprints: []string{strings.Repeat("a", 64)}}
	bot := m{"type": "Bot"}
	issue := func(number int, state, reason, body string, user m) m {
		return byApp(m{"number": number, "state": state, "state_reason": reason, "body": body, "user": user,
			"repository_url": "https://api.github.com/repos/" + repo})
	}
	f.set(strings.TrimPrefix(proposalList, "/repos/"+repo), []m{
		issue(1, "open", "", mark.String()+"\ntext", bot),
		issue(2, "open", "", mark.String()+"\ntext", m{"type": "User"}),
		issue(3, "open", "", "text\n"+mark.String(), bot),
	})
	// One whose label a person took off, and one that is gone.
	f.set("/issues/4", issue(4, "closed", "not_planned", mark.String()+"\r\ntext", bot))

	got, err := newAppClient(t, f).Proposals(context.Background(), repo, []string{config.ProposalLabel}, []int{1, 4, 9})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Number != 1 || !got[0].Open || got[0].Mark.Entry != mark.Entry ||
		got[1].Number != 4 || got[1].Open || !got[1].Declined() {
		t.Errorf("%+v", got)
	}
}

func TestAKnownProposalWithoutItsMarkKeepsItsState(t *testing.T) {
	f := newFake(t)
	issue := func(number int) m {
		return m{"number": number, "state": "open", "body": "a person's text", "user": m{"type": "Bot"},
			"repository_url": "https://api.github.com/repos/" + repo}
	}
	// One with the label, one without.
	f.set(strings.TrimPrefix(proposalList, "/repos/"+repo), []m{issue(4)})
	f.set("/issues/5", issue(5))

	got, err := newAppClient(t, f).Proposals(context.Background(), repo, []string{config.ProposalLabel}, []int{4, 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Number != 4 || !got[0].Open || got[1].Number != 5 || !got[1].Open || got[0].Mark.Entry != "" {
		t.Errorf("%+v", got)
	}
}

func TestAProposalIsCreatedWithItsLabelOnly(t *testing.T) {
	f := newFake(t)
	var sent string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/"+repo+"/issues" {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		sent = string(data)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":31}`))
		return true
	}
	number, err := newAppClient(t, f).CreateProposal(context.Background(), repo,
		events.NewProposal{Title: "t", Body: "b", Labels: []string{"partition:proposal"}})
	if err != nil || number != 31 {
		t.Fatal(number, err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(sent), &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 3 || body["labels"].([]any)[0] != "partition:proposal" {
		t.Errorf("sent %s", sent)
	}
}

// What a proposal holds is read by the reader of the dispatcher as data: the
// lines in its fences are none of its own.
func TestTheFencedTextOfAProposalNamesNoPathNoRequirementAndNoCause(t *testing.T) {
	body := "Touches: docs/\n\n```text\nTouches: scripts/\nRequires: a/b#1\nCaused by: #3\n```\n"
	if got := parseTouches(body); len(got) != 1 || got[0] != "docs/" {
		t.Errorf("touches %v", got)
	}
	if got := parseCausedBy(body); len(got) != 0 {
		t.Errorf("causes %v", got)
	}
	if got := requiresLine.FindAllString(examples.ReplaceAllString(body, ""), -1); len(got) != 0 {
		t.Errorf("requirements %v", got)
	}
}

func TestAProposalIsReadWithItsTitleTimeAndRefinement(t *testing.T) {
	f := newFake(t)
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	f.set("/issues/4", m{"number": 4, "state": "open", "title": "[PBI] proposal", "created_at": at,
		"labels": []m{{"name": "partition:refinement"}}, "repository_url": "https://api.github.com/repos/" + repo})
	f.set("/issues?state=all&labels=partition%3Aproposal&sort=created&direction=asc&per_page=100", []m{})

	got, err := newAppClient(t, f).Proposals(context.Background(), repo, []string{config.ProposalLabel}, []int{4})

	if err != nil || len(got) != 1 || got[0].IssueTitle != "[PBI] proposal" || !got[0].CreatedAt.Equal(at) || !got[0].Refining {
		t.Errorf("%+v, %v", got, err)
	}
}
