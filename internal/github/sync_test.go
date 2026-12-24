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
		got, err := newAppClient(t, f).Contains(context.Background(), repo, a, b)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v", status, got, err)
		}
	}
	if _, err := newAppClient(t, newFake(t)).Contains(context.Background(), repo, a, b); err == nil {
		t.Error("a comparison that failed is no error")
	}
}

func TestTheCommentOfAReleasePullRequestIsWrittenOnce(t *testing.T) {
	const mark = "<!-- partition: k -->"
	f := newFake(t)
	f.set("/issues/3/comments?per_page=100", []m{{"body": "a person"}})
	written := f.writes(t, map[string]string{}, nil)
	if err := newAppClient(t, f).CommentRelease(context.Background(), repo, 3, mark, "text"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || !strings.HasPrefix((*written)[0], "POST /issues/3/comments ") || !strings.Contains((*written)[0], "text") {
		t.Errorf("%q", *written)
	}
	f.set("/issues/3/comments?per_page=100", []m{{"body": mark + "\ntext"}})
	if err := newAppClient(t, f).CommentRelease(context.Background(), repo, 3, mark, "text"); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 {
		t.Errorf("written twice: %q", *written)
	}
}
