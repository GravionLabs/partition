package github

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestWhatIsLinkedToASplitIssueLeavesOutItsParts(t *testing.T) {
	f := newFake(t)
	parent := issueJSON(105, "open", "")
	parent["title"] = "[Feature] f"
	f.set("/issues/12/parent", parent)
	other := issueJSON(40, "open", "")
	other["repository_url"] = "https://api.github.com/repos/o/other"
	part := func(n int, author string) m {
		i := issueJSON(n, "open", events.SplitPartMark(repo, 12, 2, "0123456789abcdef")+"\ntext")
		i["user"] = m{"type": author}
		return byApp(i)
	}
	f.set("/issues/12/dependencies/blocked_by?per_page=100", []m{issueJSON(3, "open", ""), issueJSON(4, "closed", "")})
	// Anybody can write the mark, so only that of an app counts.
	f.set("/issues/12/dependencies/blocking?per_page=100", []m{other, part(50, "Bot"), part(51, "User")})
	got, err := newAppClient(t, f).SplitContext(context.Background(), repo, 12)
	if err != nil {
		t.Fatal(err)
	}
	if got.Parent != repo+"#105" || got.ParentKind != "Feature" || !slices.Equal(got.Blockers, []string{repo + "#3"}) ||
		!slices.Equal(got.Blocking, []string{"o/other#40", repo + "#51"}) {
		t.Errorf("%+v", got)
	}
}

func TestASplitIssueWithoutAParentHasNone(t *testing.T) {
	f := newFake(t)
	f.set("/issues/12/dependencies/blocked_by?per_page=100", []m{})
	f.set("/issues/12/dependencies/blocking?per_page=100", []m{})
	got, err := newAppClient(t, f).SplitContext(context.Background(), repo, 12)
	if err != nil || got.Parent != "" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestASubIssueIsLinkedWithItsDatabaseIDOnce(t *testing.T) {
	f := newFake(t)
	child := issueJSON(60, "open", "")
	child["id"] = 1060
	f.set("/issues/60", child)
	sent := writesTo(f, nil)
	client := newAppClient(t, f)
	if err := client.LinkSubIssue(context.Background(), repo+"#105", repo, 60); err != nil {
		t.Fatal(err)
	}
	equal(t, *sent, `POST /issues/105/sub_issues {"sub_issue_id":1060}`)
	f.set("/issues/60/parent", issueJSON(105, "open", ""))
	if err := client.LinkSubIssue(context.Background(), repo+"#105", repo, 60); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 {
		t.Errorf("linked again: %q", *sent)
	}
	if err := client.LinkSubIssue(context.Background(), repo+"#106", repo, 60); !errors.Is(err, events.ErrRefineRefused) {
		t.Errorf("another parent: %v", err)
	}
}

func TestARefusedSubIssueIsFinalAndAFailureIsNot(t *testing.T) {
	for status, final := range map[int]bool{http.StatusUnprocessableEntity: true, http.StatusBadGateway: false} {
		f := newFake(t)
		f.set("/issues/60", issueJSON(60, "open", ""))
		writesTo(f, func(*http.Request) int { return status })
		err := newAppClient(t, f).LinkSubIssue(context.Background(), repo+"#105", repo, 60)
		if err == nil || errors.Is(err, events.ErrRefineRefused) != final {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestOnlyTheMissingBlockersAreAdded(t *testing.T) {
	f, client := refined(t)
	sent := writesTo(f, nil)
	if err := client.AddBlockers(context.Background(), repo, 12, []string{repo + "#5", "#6"}); err != nil {
		t.Fatal(err)
	}
	equal(t, *sent, `POST /issues/12/dependencies/blocked_by {"issue_id":1006}`)
}
