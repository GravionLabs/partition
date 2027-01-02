package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// reportable makes the fake keep the comments of issue 7, one of a person with
// the mark among them. fail answers the next n closes with 502.
func reportable(f *fake, private bool, fail int) *[]string {
	var got []string
	comments := []m{{"id": 1, "body": protocol.ReportMark + " by hand", "user": m{"login": "eve", "type": "User"}}}
	const path = "/repos/" + repo + "/issues/"
	put := func(uri string, v any) {
		data, _ := json.Marshal(v)
		f.bodies[uri] = string(data)
	}
	put(path+"7/comments?per_page=100", comments)
	put(path+"7", issueJSON(7, "open", "x"))
	put("/repos/"+repo, m{"private": private})
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, path) {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, path)+" "+string(data))
		var c struct {
			Body string `json:"body"`
		}
		_ = json.Unmarshal(data, &c)
		switch {
		case r.Method == http.MethodPost:
			comments = append(comments, m{"id": 2, "body": c.Body, "user": m{"login": "partition[bot]", "type": "Bot"}})
			put(path+"7/comments?per_page=100", comments)
		case r.URL.Path == path+"7":
			if fail > 0 {
				fail--
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			put(path+"7", issueJSON(7, "closed", "x"))
		}
		fmt.Fprint(w, `{}`)
		return true
	}
	return &got
}

func TestASecondWriteOfAReportChangesItsComment(t *testing.T) {
	f := newFake(t)
	got := reportable(f, false, 1)
	c := newAppClient(t, f)
	item := store.ItemRef{Repo: repo, Number: 7}
	report := protocol.Report{Summary: "The answer."}
	if _, err := issuesOf(c).PublishReport(context.Background(), item, report); err == nil {
		t.Fatal("no error of the close")
	}
	withheld, err := issuesOf(c).PublishReport(context.Background(), item, report)
	if err != nil || withheld {
		t.Fatal(withheld, err)
	}
	var methods []string
	for _, w := range *got {
		methods = append(methods, strings.Join(strings.Fields(w)[:2], " "))
	}
	want := "POST 7/comments,PATCH 7,PATCH comments/2,PATCH 7"
	if strings.Join(methods, ",") != want || !strings.Contains((*got)[3], `"state_reason":"completed"`) {
		t.Errorf("writes %q, want %s", *got, want)
	}
}

func TestASecurityFlawIsWithheldFromAPublicRepository(t *testing.T) {
	report := protocol.Report{Summary: "Secret summary.", Findings: []protocol.ReportFinding{{Security: true, Title: "Secret title"}}}
	for name, private := range map[string]bool{"public": false, "private": true} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			got := reportable(f, private, 0)
			withheld, err := issuesOf(newAppClient(t, f)).PublishReport(context.Background(), store.ItemRef{Repo: repo, Number: 7}, report)
			if err != nil || withheld == private {
				t.Fatal(withheld, err)
			}
			all := strings.Join(*got, "\n")
			if strings.Contains(all, "Secret") != private || strings.Contains(all, "completed") != private {
				t.Errorf("writes %q", all)
			}
		})
	}
}

func TestAReportIsNotWrittenWhileTheVisibilityIsUnknown(t *testing.T) {
	f := newFake(t)
	got := reportable(f, false, 0)
	delete(f.bodies, "/repos/"+repo)
	report := protocol.Report{Security: true}
	if _, err := issuesOf(newAppClient(t, f)).PublishReport(context.Background(), store.ItemRef{Repo: repo, Number: 7}, report); err == nil || len(*got) != 0 {
		t.Fatal(err, *got)
	}
}
