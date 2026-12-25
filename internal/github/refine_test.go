package github

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestTheIssuesOfARefineRunAreReadOldestFirst(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&labels=partition%3Arefine&per_page=100", []m{
		{"number": 9, "title": "nine", "state": "open", "created_at": "2026-12-02T00:00:00Z", "labels": []m{{"name": "PBI"}}},
		{"number": 4, "title": "a pull", "state": "open", "created_at": "2026-12-01T00:00:00Z", "pull_request": m{}},
		{"number": 8, "title": "eight", "body": "b", "state": "open", "created_at": "2026-12-01T00:00:00Z"},
	})
	client := newAppClient(t, f)
	got, err := client.LabeledIssues(context.Background(), repo, "partition:refine")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Number != 8 || got[0].Body != "b" || got[1].Number != 9 || !slices.Equal(got[1].Labels, []string{"PBI"}) {
		t.Errorf("%+v", got)
	}
}

func TestOneIssueOfARefineRunIsRead(t *testing.T) {
	f := newFake(t)
	f.issue12("closed", "one", "bug")
	f.set("/issues/13", m{"number": 13, "repository_url": "https://api.github.com/repos/other/repo"})
	f.set("/issues/14", m{"number": 14, "state": "open", "pull_request": m{}, "repository_url": "https://api.github.com/repos/" + repo})
	client := newAppClient(t, f)
	i, err := client.RefineIssue(context.Background(), repo, 12)
	if err != nil || i.Title != "[PBI] feat: x" || i.Body != "one" || i.State != "closed" || i.Pull {
		t.Errorf("%+v, %v", i, err)
	}
	if i, err = client.RefineIssue(context.Background(), repo, 14); err != nil || !i.Pull {
		t.Errorf("%+v, %v", i, err)
	}
	for _, number := range []int{13, 99} {
		if _, err := client.RefineIssue(context.Background(), repo, number); !errors.Is(err, ErrNotFound) {
			t.Errorf("#%d: %v", number, err)
		}
	}
}
