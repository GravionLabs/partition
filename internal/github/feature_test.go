package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyAnOpenFeatureIsBrokenDown(t *testing.T) {
	issues := map[string]string{
		"1": `{"number":1,"title":"[Feature] a thing","body":"Text","state":"open"}`,
		"2": `{"number":2,"title":"a thing","state":"open","labels":[{"name":"feature"}]}`,
		"3": `{"number":3,"title":"[Feature] old","state":"closed"}`,
		"4": `{"number":4,"title":"[Feature] a pull","state":"open","pull_request":{}}`,
		"5": `{"number":5,"title":"[PBI] small","state":"open"}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/repos/o/r/issues/"), "/")
		switch {
		case rest == "sub_issues" && number == "1":
			fmt.Fprint(w, `[{"number":8,"title":"Part","state":"closed"}]`)
		case rest == "sub_issues":
			fmt.Fprint(w, `[]`)
		case issues[number] != "":
			fmt.Fprint(w, issues[number])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	c, err := NewPersonClient("t", ClientOptions{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f, err := issuesOf(c).Feature(ctx, "o/r", 1)
	if err != nil || f.Title != "[Feature] a thing" || f.Body != "Text" || fmt.Sprint(f.SubIssues) != "[{8 Part closed}]" {
		t.Errorf("%+v %v", f, err)
	}
	if f, err = issuesOf(c).Feature(ctx, "o/r", 2); err != nil || len(f.SubIssues) != 0 {
		t.Errorf("by its label: %+v %v", f, err)
	}
	for number, why := range map[int]string{3: "closed", 4: "pull request", 5: "not a Feature", 6: ""} {
		if _, err := issuesOf(c).Feature(ctx, "o/r", number); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("#%d: %v", number, err)
		}
	}
}
