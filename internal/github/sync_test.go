package github

import (
	"context"
	"strings"
	"testing"
)

func TestContainsIsAComparisonWithTheCommit(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for status, want := range map[string]bool{"ahead": true, "identical": true, "behind": false, "diverged": false} {
		f := newFake(t)
		f.set("/compare/"+a+"..."+b+"?per_page=1", m{"status": status})
		got, err := pullsOf(newAppClient(t, f)).Contains(context.Background(), repo, a, b)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v", status, got, err)
		}
	}
	if _, err := pullsOf(newAppClient(t, newFake(t))).Contains(context.Background(), repo, a, b); err == nil {
		t.Error("a comparison that failed is no error")
	}
}

func TestAReleasePullRequestIsOpenUntilItIsClosedOrMerged(t *testing.T) {
	for state, want := range map[string]bool{"open": true, "closed": false} {
		f := newFake(t)
		f.set("/pulls/3", m{"state": state})
		got, err := pullsOf(newAppClient(t, f)).PullOpen(context.Background(), repo, 3)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v", state, got, err)
		}
	}
	if _, err := pullsOf(newAppClient(t, newFake(t))).PullOpen(context.Background(), repo, 3); err == nil {
		t.Error("a read that failed is no error")
	}
}

func TestTheCommentOfAReleasePullRequestIsWrittenOnce(t *testing.T) {
	const mark = "<!-- partition: k -->"
	f := newFake(t)
	f.set("/issues/3/comments?per_page=100", []m{{"body": "a person"}})
	written := f.writes(t, map[string]string{}, nil)
	if err := pullsOf(newAppClient(t, f)).CommentRelease(context.Background(), repo, 3, mark, "text"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || !strings.HasPrefix((*written)[0], "POST /issues/3/comments ") || !strings.Contains((*written)[0], "text") {
		t.Errorf("%q", *written)
	}
	f.set("/issues/3/comments?per_page=100", []m{byApp(m{"body": mark + "\ntext", "user": m{"type": "Bot"}})})
	if err := pullsOf(newAppClient(t, f)).CommentRelease(context.Background(), repo, 3, mark, "text"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 {
		t.Errorf("written twice: %q", *written)
	}
}

func TestTheCommentOfAProposalIsWrittenOncePerMark(t *testing.T) {
	const mark = "<!-- partition:pattern through=4 -->"
	f := newFake(t)
	f.set("/issues/3/comments?per_page=100", []m{})
	written := f.writes(t, map[string]string{}, nil)
	if err := newAppClient(t, f).CommentProposal(context.Background(), repo, 3, mark, "figures"); err != nil {
		t.Fatal(err)
	}
	f.set("/issues/3/comments?per_page=100", []m{byApp(m{"body": mark + "\nfigures", "user": m{"type": "Bot"}})})
	if err := newAppClient(t, f).CommentProposal(context.Background(), repo, 3, mark, "figures"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || !strings.Contains((*written)[0], "figures") {
		t.Errorf("%q", *written)
	}
}
