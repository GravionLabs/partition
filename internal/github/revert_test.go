package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const mergedPullAnswer = `{"data":{"repository":{"pullRequest":{"id":"PR_12","title":"feat: x (#7)","state":"MERGED",
"merged":true,"mergedAt":"2026-12-19T10:00:00Z","baseRefName":"release/next","mergeCommit":{"oid":"` + sha1 + `"}}}}}`

// revertGraphQL answers the read of pull request 12 and the mutation, and keeps
// the variables of the mutation.
func (f *fake) revertGraphQL(mutation string) *map[string]any {
	variables := map[string]any{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/graphql" {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		var in struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(data, &in)
		if !strings.HasPrefix(in.Query, "mutation") {
			fmt.Fprint(w, mergedPullAnswer)
			return true
		}
		for k, v := range in.Variables {
			variables[k] = v
		}
		fmt.Fprint(w, mutation)
		return true
	}
	return &variables
}

func TestARevertIsOpenedWithoutDeliveringAnItem(t *testing.T) {
	f := newFake(t)
	variables := f.revertGraphQL(`{"data":{"revertPullRequest":{"revertPullRequest":{"number":20,"url":"https://github.com/x/pull/20"}}}}`)
	c := newPerson(t, f)
	m, err := pullsOf(c).MergedPull(context.Background(), repo, 12)
	if err != nil || !m.Merged || m.Commit != sha1 || m.Base != "release/next" || m.Title != "feat: x (#7)" {
		t.Fatalf("MergedPull = %+v, %v", m, err)
	}
	reason := "It fixes #3, closes " + repo + "#4 and resolves #5.\n```\ncloses #6"
	got, err := pullsOf(c).Revert(context.Background(), m, item7, reason)
	if err != nil || got.Number != 20 || got.State != RevertOpen {
		t.Fatalf("Revert = %+v, %v", got, err)
	}
	body, _ := (*variables)["body"].(string)
	title, _ := (*variables)["title"].(string)
	if (*variables)["id"] != "PR_12" || !strings.Contains(body, "/pull/12") || strings.Contains(body, "/issues/\u200b") || !strings.Contains(body, "/issues/7\n") {
		t.Errorf("variables %q", *variables)
	}
	if closes.MatchString(body) || closes.MatchString(title) || strings.Contains(title, "#") {
		t.Errorf("title %q and body %q close an issue", title, body)
	}
	// GitHub names the branch revert-<n>-<branch>.
	var p pull
	p.Body = body
	p.Head.Ref = "revert-12-agent/7-delivery"
	p.Head.Repo = &struct {
		FullName string `json:"full_name"`
	}{repo}
	if item := p.item(repo); item != nil {
		t.Errorf("the reader takes the revert for the delivery of %s", item)
	}
}

func TestARevertThatIsThereIsFound(t *testing.T) {
	f := newFake(t)
	of := func(number int, state, head string, more m) m {
		p := m{"number": number, "state": state, "body": revertMark(12) + "\n", "html_url": fmt.Sprintf("u/%d", number),
			"head": m{"sha": sha2, "ref": "revert-12-x", "repo": m{"full_name": head}}, "base": m{"ref": "release/next"}}
		for k, v := range more {
			p[k] = v
		}
		return p
	}
	const path = "/pulls?state=all&sort=created&direction=desc&per_page=100&base=release%2Fnext"
	merged := MergedPull{Number: 12, Base: "release/next", repo: repo}
	c := newPerson(t, f)
	for want, pulls := range map[string][]m{
		"":            {of(30, "open", "someone/fork", nil), of(29, "closed", repo, nil)},
		"21 open":     {of(30, "open", "someone/fork", nil), of(21, "open", repo, nil)},
		"22 merged":   {of(22, "closed", repo, m{"merged_at": "2026-12-19T11:00:00Z"})},
		"another one": {of(23, "open", repo, m{"body": revertMark(1) + "\n"})},
	} {
		f.set(path, pulls)
		got, err := pullsOf(c).RevertOf(context.Background(), merged)
		if err != nil {
			t.Fatal(err)
		}
		found := ""
		if got != nil {
			found = fmt.Sprintf("%d %s", got.Number, got.State)
		}
		if want == "another one" {
			want = ""
		}
		if found != want {
			t.Errorf("found %q, want %q", found, want)
		}
	}
}

func TestAConflictNamesTheFilesInTheWay(t *testing.T) {
	f := newFake(t)
	f.revertGraphQL(`{"data":{"revertPullRequest":null},"errors":[{"type":"UNPROCESSABLE","message":"could not be reverted"}]}`)
	f.set("/compare/"+sha1+"...release%2Fnext", m{"files": []m{{"filename": "a.go"}, {"filename": "new.go", "previous_filename": "old.go"}, {"filename": "other.go"}}})
	f.set("/pulls/12/files?per_page=100", []m{{"filename": "a.go"}, {"filename": "old.go"}, {"filename": "untouched.go"}})
	c := newPerson(t, f)
	merged, err := pullsOf(c).MergedPull(context.Background(), repo, 12)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pullsOf(c).Revert(context.Background(), merged, item7, "broken")
	var conflict *ConflictError
	if !errors.As(err, &conflict) || !slices.Equal(conflict.Files, []string{"a.go", "old.go"}) {
		t.Fatalf("Revert = %v", err)
	}
	// Without a changed file it is not a conflict: the answer of GitHub stays.
	f.set("/compare/"+sha1+"...release%2Fnext", m{"files": []m{}})
	_, err = pullsOf(c).Revert(context.Background(), merged, item7, "broken")
	if err == nil || errors.As(err, &conflict) && conflict.Files == nil || !strings.Contains(err.Error(), "could not be reverted") {
		t.Errorf("Revert = %v", err)
	}
}

func TestAFailedRevertIsNoConflict(t *testing.T) {
	for name, fail := range map[string]func(http.ResponseWriter){
		"a 502": func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) },
		"a refused permission": func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"errors":[{"type":"FORBIDDEN","message":"may not revert"}]}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.revertGraphQL("")
			answerRead := f.override
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				data, _ := io.ReadAll(r.Body)
				if r.URL.Path == "/graphql" && strings.Contains(string(data), `"query":"mutation`) {
					fail(w)
					return true
				}
				r.Body = io.NopCloser(bytes.NewReader(data))
				return answerRead(w, r)
			}
			f.set("/compare/"+sha1+"...release%2Fnext", m{"files": []m{{"filename": "a.go"}}})
			f.set("/pulls/12/files?per_page=100", []m{{"filename": "a.go"}})
			c := newPerson(t, f)
			merged, err := pullsOf(c).MergedPull(context.Background(), repo, 12)
			if err != nil {
				t.Fatal(err)
			}
			_, err = pullsOf(c).Revert(context.Background(), merged, item7, "broken")
			var conflict *ConflictError
			if err == nil || errors.As(err, &conflict) {
				t.Errorf("Revert = %v, want the error of GitHub", err)
			}
		})
	}
}

func TestPutBackRemovesTheLabelsThenOpensAndCommentsOnce(t *testing.T) {
	f := readyFake(t, body7)
	f.set("/issues/7", issueJSON(7, "closed", body7, "ready", "agent:auto", "pbi"))
	writes := f.writable("owner")
	c := newPerson(t, f)
	revert := RevertPull{Number: 20, URL: "https://github.com/x/pull/20"}
	for range 2 {
		if err := pullsOf(c).PutBack(context.Background(), item7, []string{"agent:auto", "ready"}, revert, "broken"); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"DELETE /issues/7/labels/agent:auto", "DELETE /issues/7/labels/ready", "PATCH /issues/7", "POST /issues/7/comments"}
	if len(*writes) < 4 || !slices.Equal((*writes)[:4], want) {
		t.Fatalf("writes %q", *writes)
	}
	if n := len(slices.DeleteFunc(slices.Clone(*writes), func(w string) bool { return w != "POST /issues/7/comments" })); n != 1 {
		t.Errorf("%d comments, writes %q", n, *writes)
	}
}
