package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestOnlyAWorkflowThatRunsOnAPushToTrainsCounts(t *testing.T) {
	const branch = "partition/train/release/next/1"
	for workflow, want := range map[string]bool{
		"on: push":                 true,
		"on: [pull_request, push]": true,
		"on: pull_request":         false,
		"on:\n  push:\n":           true,
		"on:\n  push:\n    branches: [main, 'partition/train/**']": true,
		"on:\n  push:\n    branches: ['**']":                       true,
		"on:\n  push:\n    branches: ['partition/*']":              false,
		"on:\n  push:\n    branches: ['**', '!partition/**']":      false,
		"on:\n  push:\n    branches-ignore: ['partition/**']":      false,
		"on:\n  push:\n    branches-ignore: [docs]":                true,
		"on:\n  push:\n    tags: ['v*']":                           false,
		"on:\n  push:\n    paths: ['web/**']":                      false,
		"on:\n  push:\n    branches: [main]":                       false,
		": not yaml":                                               false,
	} {
		if got := runsOnPush([]byte(workflow), branch); got != want {
			t.Errorf("%q: %v, want %v", workflow, got, want)
		}
	}
}

// trainServer answers like GitHub and records the writes.
func trainServer(t *testing.T, answers map[string]func(w http.ResponseWriter)) (*Client, *[]string) {
	t.Helper()
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/installation"):
			_, _ = io.WriteString(w, `{"id":5,"permissions":{"contents":"write","pull_requests":"write","actions":"write"}}`)
			return
		case strings.HasSuffix(r.URL.Path, "/access_tokens"):
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"token":"ghs_1","expires_at":"2030-01-01T00:00:00Z","permissions":{"contents":"write","pull_requests":"write","actions":"write"}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.Path
		if r.Method != http.MethodGet {
			writes = append(writes, key+" "+string(body))
		}
		// Of the answers whose prefix matches, the most specific one counts.
		best := ""
		for match := range answers {
			if strings.HasPrefix(key+" "+string(body), match) && len(match) > len(best) {
				best = match
			}
		}
		if answer, ok := answers[best]; ok {
			answer(w)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	c, err := NewClient(ClientOptions{AppID: "1", Key: testKey(), APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c, &writes
}

func reply(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestATrainIsBuiltBesideItsBranchAndLeavesOutAConflict(t *testing.T) {
	base, a, b, merged := strings.Repeat("0", 40), strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	tree := strings.Repeat("e", 40)
	c, writes := trainServer(t, map[string]func(http.ResponseWriter){
		"DELETE /repos/o/r/git/refs/":    reply(http.StatusUnprocessableEntity, `{"message":"Reference does not exist"}`),
		"POST /repos/o/r/git/refs":       reply(http.StatusCreated, `{}`),
		"POST /repos/o/r/merges {\"base": reply(http.StatusCreated, `{"sha":"`+merged+`","commit":{"tree":{"sha":"`+tree+`"}}}`),
		"POST /repos/o/r/merges {\"base\":\"partition/train-build/main/1\",\"commit_message\":\"Merge " + b: reply(http.StatusConflict, `{}`),
	})
	built, err := NewTrains(c).BuildTrain(context.Background(), "o/r", "partition/train/main/1", base, []string{a, b}, nil, false)
	if err != nil || built.Commit != merged || built.Tree != tree || !slices.Equal(built.Conflicts, []int{1}) {
		t.Fatalf("%+v %v", built, err)
	}
	var refs []string
	for _, w := range *writes {
		if strings.HasPrefix(w, "POST /repos/o/r/git/refs") {
			refs = append(refs, w)
		}
	}
	want := []string{
		`POST /repos/o/r/git/refs {"ref":"refs/heads/partition/train-build/main/1","sha":"` + base + `"}`,
		`POST /repos/o/r/git/refs {"ref":"refs/heads/partition/train/main/1","sha":"` + merged + `"}`,
	}
	if !slices.Equal(refs, want) {
		t.Errorf("refs %q", refs)
	}
	if err := NewTrains(c).DeleteTrainBranch(context.Background(), "o/r", "main"); err == nil {
		t.Error("a branch that is no train was deleted")
	}
}

func TestAHeadThatConflictsIsLeftOut(t *testing.T) {
	base, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	c, writes := trainServer(t, map[string]func(http.ResponseWriter){
		"DELETE /repos/o/r/git/refs/": reply(http.StatusNoContent, ""),
		"POST /repos/o/r/git/refs":    reply(http.StatusCreated, `{}`),
		"POST /repos/o/r/merges":      reply(http.StatusConflict, `{"message":"Merge conflict"}`),
	})
	built, err := NewTrains(c).BuildTrain(context.Background(), "o/r", "partition/train/main/1", base, []string{a}, nil, false)
	if err != nil || built.Commit != "" || !slices.Equal(built.Conflicts, []int{0}) {
		t.Fatalf("%+v %v", built, err)
	}
	if slices.ContainsFunc(*writes, func(w string) bool { return strings.Contains(w, `"ref":"refs/heads/partition/train/main/1"`) }) {
		t.Error("an empty train has a branch")
	}
}

func TestABuildWithAKnownTreeGetsNoBranch(t *testing.T) {
	base, a, merged, tree := strings.Repeat("0", 40), strings.Repeat("a", 40), strings.Repeat("c", 40), strings.Repeat("e", 40)
	other := strings.Repeat("f", 40)
	merge := reply(http.StatusCreated, `{"sha":"`+merged+`","commit":{"tree":{"sha":"`+tree+`"}}}`)
	for name, c := range map[string]struct {
		merge  func(http.ResponseWriter)
		known  []string
		commit string
		pushed bool
	}{
		"a known tree": {merge, []string{other, tree}, merged, false},
		"another tree": {merge, []string{other}, merged, true},
		"a known tree of a head that is merged in": {reply(http.StatusNoContent, ""), []string{tree}, base, false},
	} {
		client, writes := trainServer(t, map[string]func(http.ResponseWriter){
			"DELETE /repos/o/r/git/refs/":        reply(http.StatusNoContent, ""),
			"POST /repos/o/r/git/refs":           reply(http.StatusCreated, `{}`),
			"POST /repos/o/r/merges":             c.merge,
			"GET /repos/o/r/git/commits/" + base: reply(http.StatusOK, `{"tree":{"sha":"`+tree+`"}}`),
		})
		built, err := NewTrains(client).BuildTrain(context.Background(), "o/r", "partition/train/main/1", base, []string{a}, c.known, false)
		if err != nil || built.Commit != c.commit || built.Tree != tree {
			t.Errorf("%s: %+v, %v", name, built, err)
		}
		pushed := slices.ContainsFunc(*writes, func(w string) bool {
			return strings.HasPrefix(w, "POST ") && strings.Contains(w, `"ref":"refs/heads/partition/train/`)
		})
		if pushed != c.pushed {
			t.Errorf("%s: pushed %v, want %v", name, pushed, c.pushed)
		}
	}
}

func TestTheBuildBranchIsDeletedOnEveryWayOut(t *testing.T) {
	base, a := strings.Repeat("0", 40), strings.Repeat("a", 40)
	for name, answers := range map[string]map[string]func(http.ResponseWriter){
		"the merge fails": {
			"POST /repos/o/r/git/refs": reply(http.StatusCreated, `{}`),
			"POST /repos/o/r/merges":   reply(http.StatusForbidden, `{}`),
		},
		"the merge makes no commit": {
			"POST /repos/o/r/git/refs": reply(http.StatusCreated, `{}`),
			"POST /repos/o/r/merges":   reply(http.StatusCreated, `{}`),
		},
		"the branch of the train cannot be created": {
			`POST /repos/o/r/git/refs {"ref":"refs/heads/partition/train/`:       reply(http.StatusForbidden, `{}`),
			`POST /repos/o/r/git/refs {"ref":"refs/heads/partition/train-build/`: reply(http.StatusCreated, `{}`),
			"POST /repos/o/r/merges":      reply(http.StatusNoContent, ""),
			"GET /repos/o/r/git/commits/": reply(http.StatusOK, `{"tree":{"sha":"`+base+`"}}`),
		},
		"the tree cannot be read": {
			"POST /repos/o/r/git/refs": reply(http.StatusCreated, `{}`),
			"POST /repos/o/r/merges":   reply(http.StatusNoContent, ""),
		},
	} {
		answers["DELETE /repos/o/r/git/refs/"] = reply(http.StatusNoContent, "")
		c, writes := trainServer(t, answers)
		if _, err := NewTrains(c).BuildTrain(context.Background(), "o/r", "partition/train/main/1", base, []string{a}, nil, false); err == nil {
			t.Errorf("%s: no error", name)
		}
		last := (*writes)[len(*writes)-1]
		if !strings.HasPrefix(last, "DELETE /repos/o/r/git/refs/heads/partition/train-build/main/1") {
			t.Errorf("%s: the last write is %q", name, last)
		}
	}
}

func TestTheChecksOfATrainNameARunAFailedOneFirst(t *testing.T) {
	run := func(id, status, conclusion string) string {
		return `{"id":` + id + `,"name":"ci` + id + `","status":"` + status + `","conclusion":"` + conclusion +
			`","run_attempt":1,"html_url":"https://github.com/o/r/actions/runs/` + id + `"}`
	}
	for name, c := range map[string]struct{ runs, want string }{
		"running":    {run("1", "in_progress", ""), "1"},
		"a red one":  {run("1", "completed", "success") + "," + run("2", "completed", "failure") + "," + run("3", "completed", "failure"), "2"},
		"all green":  {run("4", "completed", "success") + "," + run("5", "completed", "success"), "4"},
		"no run yet": {"", ""},
	} {
		client, _ := trainServer(t, map[string]func(http.ResponseWriter){
			"GET /repos/o/r/actions/runs": reply(http.StatusOK, `{"total_count":0,"workflow_runs":[`+c.runs+`]}`),
		})
		got, err := NewTrains(client).TrainChecks(context.Background(), "o/r", "partition/train/main/1", "abc", 1)
		want := ""
		if c.want != "" {
			want = "https://github.com/o/r/actions/runs/" + c.want
		}
		if err != nil || got.URL != want {
			t.Errorf("%s: %q, %v, want %q", name, got.URL, err, want)
		}
	}
}

func TestTheChecksOfATrainAreTheRunsOfItsPush(t *testing.T) {
	run := func(status, conclusion, attempt string) string {
		return `{"total_count":1,"workflow_runs":[{"id":9,"name":"ci","status":"` + status + `","conclusion":"` + conclusion + `","run_attempt":` + attempt + `}]}`
	}
	for name, c := range map[string]struct {
		runs          string
		attempt       int
		done, green   bool
		failed, rerun int
	}{
		"no run yet":            {`{"total_count":0}`, 1, false, false, 0, 0},
		"running":               {run("in_progress", "", "1"), 1, false, false, 0, 0},
		"green":                 {run("completed", "success", "1"), 1, true, true, 0, 0},
		"red":                   {run("completed", "failure", "1"), 1, true, false, 1, 0},
		"red, to be repeated":   {run("completed", "failure", "1"), 2, false, false, 0, 1},
		"red again":             {run("completed", "failure", "2"), 2, true, false, 1, 0},
		"green when repeated":   {run("completed", "success", "2"), 2, true, true, 0, 0},
		"cancelled by a person": {run("completed", "cancelled", "1"), 1, true, false, 1, 0},
	} {
		client, writes := trainServer(t, map[string]func(http.ResponseWriter){
			"GET /repos/o/r/actions/runs":     reply(http.StatusOK, c.runs),
			"POST /repos/o/r/actions/runs/9/": reply(http.StatusCreated, `{}`),
		})
		got, err := NewTrains(client).TrainChecks(context.Background(), "o/r", "partition/train/main/1", "abc", c.attempt)
		if err != nil || got.Done != c.done || got.Green != c.green || len(got.Failed) != c.failed || len(*writes) != c.rerun {
			t.Errorf("%s: %+v, %v, writes %v", name, got, err, *writes)
		}
	}
}

func TestOnlyTheOpenRunsOfADroppedTrainAreCanceled(t *testing.T) {
	const branch = "partition/train/main/1"
	run := func(id, status, event, branch string) string {
		return `{"id":` + id + `,"status":"` + status + `","event":"` + event + `","head_branch":"` + branch + `"}`
	}
	// GitHub is taken to answer more than it was asked for.
	runs := strings.Join([]string{
		run("1", "queued", "push", branch),
		run("2", "in_progress", "push", branch),
		run("3", "completed", "push", branch),
		run("4", "in_progress", "push", "partition/train/main/12"),
		run("5", "in_progress", "push", "main"),
		run("6", "in_progress", "workflow_dispatch", branch),
		run("7", "waiting", "push", branch),
	}, ",")
	listed := reply(http.StatusOK, `{"total_count":7,"workflow_runs":[`+runs+`]}`)
	cancels := []string{
		"POST /repos/o/r/actions/runs/1/cancel ", "POST /repos/o/r/actions/runs/2/cancel ", "POST /repos/o/r/actions/runs/7/cancel ",
	}
	for name, c := range map[string]struct {
		first  int
		failed string
	}{
		"canceled":           {http.StatusAccepted, ""},
		"it ended meanwhile": {http.StatusConflict, ""},
		"refused":            {http.StatusForbidden, "HTTP 403"},
	} {
		client, writes := trainServer(t, map[string]func(http.ResponseWriter){
			"GET /repos/o/r/actions/runs":           listed,
			"POST /repos/o/r/actions/runs/":         reply(http.StatusAccepted, `{}`),
			"POST /repos/o/r/actions/runs/1/cancel": reply(c.first, `{}`),
		})
		err := NewTrains(client).CancelTrainRuns(context.Background(), "o/r", branch)
		if c.failed == "" && err != nil || c.failed != "" && (err == nil || !strings.Contains(err.Error(), c.failed)) {
			t.Errorf("%s: %v, want %q", name, err, c.failed)
		}
		// A refused one does not keep the others running.
		if !slices.Equal(*writes, cancels) {
			t.Errorf("%s: writes %q, want %q", name, *writes, cancels)
		}
	}
}

func TestTheRunsOfABranchThatIsNoTrainAreNotCanceled(t *testing.T) {
	client, writes := trainServer(t, map[string]func(http.ResponseWriter){
		"GET /repos/o/r/actions/runs": reply(http.StatusOK,
			`{"total_count":1,"workflow_runs":[{"id":1,"status":"queued","event":"push","head_branch":"main"}]}`),
		"POST /repos/o/r/actions/runs/": reply(http.StatusAccepted, `{}`),
	})
	if err := NewTrains(client).CancelTrainRuns(context.Background(), "o/r", "main"); err == nil || len(*writes) != 0 {
		t.Errorf("error %v, writes %q", err, *writes)
	}
}
