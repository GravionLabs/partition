package github

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheOpenIssuesAreListedByNumberWithoutPullRequests(t *testing.T) {
	f := newFake(t)
	pull := issueJSON(6, "open", "")
	pull["pull_request"] = m{}
	f.set("/issues?state=open&per_page=100", []m{
		issueJSON(9, "open", "nine", "bug", "partition:refine"), pull, issueJSON(2, "open", "two"), issueJSON(9, "open", "nine"),
	})
	list, err := issuesOf(newAppClient(t, f)).OpenIssues(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Number != 2 || list[1].Number != 9 {
		t.Fatalf("%+v", list)
	}
	if i := list[1]; i.Title != "[PBI] feat: x" || !slices.Equal(i.Labels, []string{"bug", "partition:refine"}) ||
		!i.CreatedAt.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || i.Refine {
		t.Errorf("%+v", i)
	}
	// Each comes with the hash of its title and text.
	if i := list[1]; i.TextSHA256 != protocol.TextSHA256("[PBI] feat: x", "nine") {
		t.Errorf("hash %q", i.TextSHA256)
	}
	if list[0].Labels == nil {
		t.Error("labels of an issue without one are null")
	}
}

func TestTheTextOfAnOpenIssueHasTheHashOfTheReadyMark(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", body7, "bug"))
	c := newAppClient(t, f)
	got, labels, err := issuesOf(c).OpenIssue(context.Background(), repo, 7)
	if err != nil {
		t.Fatal(err)
	}
	// The hash of the text with LF line endings.
	if got.Number != 7 || got.Title != "[PBI] feat: x" || got.Body != body7 ||
		got.BodySHA256 != bodyHash("## Acceptance\n- it works\n") || !slices.Equal(labels, []string{"bug"}) {
		t.Errorf("%+v %v", got, labels)
	}
	// It is read from GitHub each time.
	f.set("/issues/7", issueJSON(7, "open", "changed"))
	if got, _, err = issuesOf(c).OpenIssue(context.Background(), repo, 7); err != nil || got.Body != "changed" {
		t.Errorf("after a change: %q %v", got.Body, err)
	}
}

func TestOnlyAnOpenIssueOfTheRepositoryHasAText(t *testing.T) {
	f := newFake(t)
	pull := issueJSON(2, "open", "")
	pull["pull_request"] = m{}
	moved := issueJSON(3, "open", "")
	moved["repository_url"] = "https://api.github.com/repos/other/repo"
	f.set("/issues/1", issueJSON(1, "closed", ""))
	f.set("/issues/2", pull)
	f.set("/issues/3", moved)
	for _, number := range []int{1, 2, 3, 4} {
		if _, _, err := issuesOf(newAppClient(t, f)).OpenIssue(context.Background(), repo, number); !errors.Is(err, ErrNotFound) {
			t.Errorf("#%d: %v", number, err)
		}
	}
}

// The list is read from GitHub with either reader: the copy of pinax names no
// title and is not asked.
func TestBothReadersGiveTheSameOpenIssues(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&per_page=100", []m{issueJSON(2, "open", ""), issueJSON(9, "open", "", "bug")})
	client := newAppClient(t, f)
	rest, err := NewSource(checksOf(client), issuesOf(client), &memory{}, []string{repo}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	p := newFakePinax(t)
	p.list(listed(5, []string{"ready"}))
	pinax, _, log := pinaxSource(t, f, Pinax{})
	want, err := rest.issues.OpenIssues(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pinax.issues.OpenIssues(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("pinax %+v, rest %+v", got, want)
	}
	if strings.Contains(log.String(), "pinax") {
		t.Errorf("the copy was asked:\n%s", log.String())
	}
}
