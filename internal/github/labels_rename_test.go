package github

// The command that changes a repository over to partition:<action> (#600).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type hubIssue struct {
	state  string
	pull   bool
	labels []string
}

// labelHub serves the labels of the repository and of its issues, and takes
// their writes. What it does not know it leaves to the fake.
type labelHub struct {
	t      *testing.T
	labels []string
	issues map[int]*hubIssue
	writes []string
}

func newLabelHub(t *testing.T, f *fake, labels []string, issues map[int]*hubIssue) *labelHub {
	h := &labelHub{t: t, labels: labels, issues: issues}
	f.override = h.serve
	return h
}

func (h *labelHub) json(i int) m {
	issue := h.issues[i]
	out := issueJSON(i, issue.state, body7, issue.labels...)
	if issue.pull {
		out["pull_request"] = m{}
	}
	return out
}

func has(labels []string, name string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, name) })
}

func (h *labelHub) serve(w http.ResponseWriter, r *http.Request) bool {
	path, ok := strings.CutPrefix(r.URL.Path, "/repos/"+repo)
	if !ok {
		return false
	}
	answer := func(v any) bool { _ = json.NewEncoder(w).Encode(v); return true }
	var in struct {
		Name    string   `json:"name"`
		NewName string   `json:"new_name"`
		Labels  []string `json:"labels"`
	}
	data, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(data, &in)
	if r.Method != http.MethodGet {
		h.writes = append(h.writes, r.Method+" "+path)
	}
	number, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(path, "/issues/")+"/", "/")[0])
	switch {
	case r.Method == http.MethodGet && path == "/labels":
		var all []m
		for _, l := range h.labels {
			all = append(all, m{"name": l})
		}
		return answer(all)
	case r.Method == http.MethodGet && path == "/issues":
		q, all := r.URL.Query(), []m{}
		for i := range 100 {
			if issue := h.issues[i]; issue != nil && (q.Get("state") == "all" || q.Get("state") == issue.state) && has(issue.labels, q.Get("labels")) {
				all = append(all, h.json(i))
			}
		}
		return answer(all)
	case r.Method == http.MethodGet && h.issues[number] != nil && path == fmt.Sprintf("/issues/%d", number):
		return answer(h.json(number))
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/labels/"):
		old := strings.TrimPrefix(path, "/labels/")
		swap := func(labels []string) {
			for i, l := range labels {
				if l == old {
					labels[i] = in.NewName
				}
			}
		}
		swap(h.labels)
		for _, issue := range h.issues {
			swap(issue.labels)
		}
		return answer(m{})
	case r.Method == http.MethodPost && path == "/labels":
		h.labels = append(h.labels, in.Name)
		w.WriteHeader(http.StatusCreated)
		return answer(m{})
	case r.Method == http.MethodPost && h.issues[number] != nil && path == fmt.Sprintf("/issues/%d/labels", number):
		h.issues[number].labels = append(h.issues[number].labels, in.Labels...)
		return answer([]m{})
	case r.Method != http.MethodGet:
		h.t.Errorf("unexpected write %s %s", r.Method, path)
	}
	return false
}

func steps(t *testing.T, c *Client, back bool) []LabelStep {
	t.Helper()
	out, err := issuesOf(c).LabelSteps(context.Background(), repo, back)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func apply(t *testing.T, c *Client, steps []LabelStep) {
	t.Helper()
	for _, s := range steps {
		if _, err := issuesOf(c).DoLabelStep(context.Background(), repo, s); err != nil {
			t.Fatal(s, err)
		}
	}
}

func texts(steps []LabelStep) []string {
	var out []string
	for _, s := range steps {
		out = append(out, s.String())
	}
	return out
}

func TestTheLabelsAreRenamedAndTheMissingCreatedAndBack(t *testing.T) {
	f := newFake(t)
	h := newLabelHub(t, f, []string{"Agent:Auto", "agent:plan", "bug"}, map[int]*hubIssue{})
	c := newAppClient(t, f)
	all := steps(t, c, false)
	equal(t, texts(all), "rename the label agent:auto to partition:auto", "rename the label agent:plan to partition:plan",
		"create the label partition:proposal")
	// Interrupted after the first step, the next run does the rest.
	h.labels[0] = "agent:auto"
	apply(t, c, all[:1])
	rest := steps(t, c, false)
	equal(t, texts(rest), texts(all[1:])...)
	apply(t, c, rest)
	equal(t, h.labels, "partition:auto", "partition:plan", "bug", "partition:proposal")
	if again := steps(t, c, false); len(again) != 0 {
		t.Errorf("after a finished run: %v", again)
	}
	apply(t, c, steps(t, c, true))
	equal(t, h.labels, "agent:auto", "agent:plan", "bug", "agent:proposal")
	if again := steps(t, c, true); len(again) != 0 {
		t.Errorf("after a finished way back: %v", again)
	}
	// Back creates nothing.
	h.labels = nil
	if back := steps(t, c, true); len(back) != 0 {
		t.Errorf("%v", back)
	}
}

func TestWithBothLabelsTheIssuesGetTheOtherAndNoneIsDeleted(t *testing.T) {
	f := newFake(t)
	h := newLabelHub(t, f, []string{"agent:auto", "partition:auto", "partition:plan", "partition:proposal"}, map[int]*hubIssue{
		1: {state: "open", labels: []string{"agent:auto"}},
		2: {state: "closed", labels: []string{"agent:auto"}},
		3: {state: "open", labels: []string{"agent:auto", "partition:auto"}},
		4: {state: "open", pull: true, labels: []string{"agent:auto"}},
		5: {state: "open", labels: []string{"agent:auto"}},
	})
	c := newAppClient(t, f)
	all := steps(t, c, false)
	equal(t, texts(all), "add partition:auto to #1, which has agent:auto", "add partition:auto to #2, which has agent:auto",
		"add partition:auto to #5, which has agent:auto")
	// The label was taken off since: it is not given back.
	h.issues[5].labels = nil
	for i, want := range []bool{true, true, false} {
		wrote, err := issuesOf(c).DoLabelStep(context.Background(), repo, all[i])
		if err != nil || wrote != want {
			t.Errorf("step %d: %t, %v", i, wrote, err)
		}
	}
	equal(t, h.issues[1].labels, "agent:auto", "partition:auto")
	equal(t, h.writes, "POST /issues/1/labels", "POST /issues/2/labels")
	if again := steps(t, c, false); len(again) != 0 {
		t.Errorf("after a finished run: %v", again)
	}
	// The way back gives the old label to those that have only the new one.
	h.issues[6] = &hubIssue{state: "open", labels: []string{"partition:auto"}}
	equal(t, texts(steps(t, c, true)), "add agent:auto to #6, which has partition:auto",
		"rename the label partition:plan to agent:plan", "rename the label partition:proposal to agent:proposal")
}

func TestNoIssueIsWithdrawnOrAcceptedAgainByTheRename(t *testing.T) {
	for name, repoLabels := range map[string][]string{
		"renamed":     {"agent:auto"},
		"both labels": {"agent:auto", "partition:auto"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.set("/issues/7/events?per_page=100", []m{})
			newLabelHub(t, f, repoLabels, map[int]*hubIssue{7: {state: "open", labels: []string{"agent:auto"}}})
			s, log := newSource(t, f)
			changeover(t, s, false)
			observe(t, s, 7)
			c := newAppClient(t, f)
			apply(t, c, steps(t, c, false))
			observe(t, s, 7)
			apply(t, c, steps(t, c, true))
			observe(t, s, 7)
			equal(t, log.keys(), accepted(hash7))
		})
	}
}

func TestOpenIssuesWithAnOldLabel(t *testing.T) {
	f := newFake(t)
	newLabelHub(t, f, nil, map[int]*hubIssue{
		1: {state: "open", labels: []string{"agent:auto"}},
		2: {state: "closed", labels: []string{"agent:auto"}},
		3: {state: "open", labels: []string{"agent:plan", "partition:plan"}},
		4: {state: "open", labels: []string{"partition:auto"}},
		5: {state: "open", pull: true, labels: []string{"agent:proposal"}},
	})
	old, err := issuesOf(newAppClient(t, f)).OldLabeledIssues(context.Background(), repo)
	want := []OldLabeled{{Issue: 1, Label: "agent:auto", Without: true}, {Issue: 3, Label: "agent:plan"}}
	if err != nil || !slices.Equal(old, want) {
		t.Errorf("%+v, %v", old, err)
	}
}
