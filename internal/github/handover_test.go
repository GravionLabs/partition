package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

// posts captures the POST requests of the fake with their bodies and
// tokens.
func posts(f *fake) *[]string {
	var got []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Type") != "application/json" {
			f.t.Errorf("%s without a JSON content type", r.URL.Path)
		}
		got = append(got, r.Header.Get("Authorization")+" "+r.URL.Path+" "+string(body))
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{}`))
		return true
	}
	return &got
}

func TestHandoverLabelsAndCommentsWithATokenThatWritesIssuesOnly(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7", issueJSON(7, "open", "x"))
	got := posts(f)
	c := newAppClient(t, f)
	// A read first, so the write needs a token of its own.
	if _, err := c.issue(context.Background(), repo, 7); err != nil {
		t.Fatal(err)
	}
	if err := c.Handover(context.Background(), store.ItemRef{Repo: repo, Number: 7}, "the budget of 5 worker sessions is used"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Bearer ghs_2 /repos/" + repo + `/issues/7/labels {"labels":["agent:handover"]}`,
		"Bearer ghs_2 /repos/" + repo + `/issues/7/comments {"body":"Handed over to a person by the partition dispatcher: the budget of 5 worker sessions is used."}`,
	}
	if strings.Join(*got, "\n") != strings.Join(want, "\n") {
		t.Errorf("posts:\n%s\nwant\n%s", strings.Join(*got, "\n"), strings.Join(want, "\n"))
	}
	if len(f.asked) != 2 {
		t.Fatalf("tokens asked: %v", f.asked)
	}
	var write struct {
		Permissions map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(f.asked[1]), &write); err != nil {
		t.Fatal(err)
	}
	if len(write.Permissions) != 1 || write.Permissions["issues"] != "write" {
		t.Errorf("the write token asks for %v, want issues:write alone", write.Permissions)
	}
	// The read token stays a read token.
	if strings.Contains(f.asked[0], "write") {
		t.Errorf("the read token asks for %s", f.asked[0])
	}
	if err := c.Handover(context.Background(), store.ItemRef{Repo: repo, Number: 7}, "again"); err != nil {
		t.Fatal(err)
	}
	if f.tokens != 2 {
		t.Errorf("%d tokens, want the write token held", f.tokens)
	}
}

func TestHandoverFailsWhenTheCommentFails(t *testing.T) {
	f := newFake(t)
	var labels int
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/labels"):
			labels++
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[]`))
			return true
		case strings.HasSuffix(r.URL.Path, "/comments") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	}
	err := newAppClient(t, f).Handover(context.Background(), store.ItemRef{Repo: repo, Number: 7}, "r")
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") || labels != 1 {
		t.Errorf("Handover = %v after %d label posts, want the 502 of the comment", err, labels)
	}
}

func TestHandoverNeedsAnAppThatMayWriteIssues(t *testing.T) {
	f := newFake(t)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/installation") {
			w.Write([]byte(`{"id":5,"permissions":{"issues":"read","contents":"read"}}`))
			return true
		}
		return false
	}
	err := newAppClient(t, f).Handover(context.Background(), store.ItemRef{Repo: repo, Number: 7}, "r")
	if err == nil || !strings.Contains(err.Error(), "may not write the issues") {
		t.Errorf("Handover = %v", err)
	}
	if f.count("POST /repos/") != 0 {
		t.Error("a write was sent")
	}
}

func TestMirrorWritesNothingOnGitHub(t *testing.T) {
	f := newFake(t)
	if err := newAppClient(t, f).Mirror(context.Background(), store.ItemRef{Repo: repo, Number: 7}, "review"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls %v", f.calls)
	}
}

func TestResumeRemovesTheLabelAndToleratesThatItIsGone(t *testing.T) {
	for status, wantErr := range map[int]bool{http.StatusOK: false, http.StatusNotFound: false, http.StatusBadGateway: true} {
		f := newFake(t)
		var deleted []string
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodDelete {
				return false
			}
			deleted = append(deleted, r.URL.Path)
			w.WriteHeader(status)
			w.Write([]byte(`[]`))
			return true
		}
		err := newAppClient(t, f).Resume(context.Background(), store.ItemRef{Repo: repo, Number: 7})
		if (err != nil) != wantErr {
			t.Errorf("HTTP %d: Resume = %v", status, err)
		}
		if want := "/repos/" + repo + "/issues/7/labels/agent:handover"; len(deleted) == 0 || deleted[0] != want {
			t.Errorf("deleted %v, want %s", deleted, want)
		}
		if !strings.Contains(f.asked[0], `"issues":"write"`) {
			t.Errorf("token asked: %v", f.asked)
		}
	}
}

func TestMarkAddsTheLabelWithoutAComment(t *testing.T) {
	f := newFake(t)
	got := posts(f)
	if err := newAppClient(t, f).Mark(context.Background(), store.ItemRef{Repo: repo, Number: 7}); err != nil {
		t.Fatal(err)
	}
	want := "/repos/" + repo + `/issues/7/labels {"labels":["agent:handover"]}`
	if len(*got) != 1 || !strings.HasSuffix((*got)[0], want) {
		t.Errorf("posts %v", *got)
	}
}
