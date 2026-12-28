package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

// labelsHub is o/r with the accept label and one open issue, 7, that has it.
type labelsHub struct {
	mu            sync.Mutex
	push, fail    bool
	labels, issue []string
	writes        int
}

func newLabelsHub(t *testing.T) *labelsHub {
	h := &labelsHub{push: true, labels: []string{"agent:auto"}, issue: []string{"agent:auto"}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	t.Setenv("GH_TOKEN", "gho_secret")
	return h
}

func (h *labelsHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	var in struct {
		Name    string   `json:"name"`
		NewName string   `json:"new_name"`
		Labels  []string `json:"labels"`
	}
	data, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(data, &in)
	named := func(names []string) []map[string]any {
		out := []map[string]any{}
		for _, n := range names {
			out = append(out, map[string]any{"name": n})
		}
		return out
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r":
		answer(map[string]any{"permissions": map[string]any{"push": h.push}})
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/labels":
		answer(named(h.labels))
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/issues":
		if slices.Contains(h.issue, r.URL.Query().Get("labels")) {
			answer([]any{map[string]any{"number": 7, "state": "open", "labels": named(h.issue)}})
			return
		}
		answer([]any{})
	case h.fail && r.Method != http.MethodGet && h.writes == 1:
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodPatch:
		h.writes++
		old := strings.TrimPrefix(r.URL.Path, "/repos/o/r/labels/")
		for _, names := range [][]string{h.labels, h.issue} {
			if i := slices.Index(names, old); i >= 0 {
				names[i] = in.NewName
			}
		}
		answer(map[string]any{})
	case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/labels":
		h.writes++
		h.labels = append(h.labels, in.Name)
		answer(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runLabels(stdin string, args ...string) (int, string) {
	var out bytes.Buffer
	code := renameLabelsCommand(append([]string{"rename"}, args...), strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestLabelsRename(t *testing.T) {
	h := newLabelsHub(t)
	s := database(t)
	ran(t, 0, []string{"settings", "labels", "--accept", "agent:auto", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--plan-issues", "--plan-label", "agent:plan", "--by", "alice"})
	setting := func() string {
		t.Helper()
		var out bytes.Buffer
		if run([]string{"settings", "repo", "show", "o/r"}, &out, &out) != 0 {
			t.Fatal(out.String())
		}
		return out.String()
	}
	expect := func(code, want int, out string, parts ...string) {
		t.Helper()
		if code != want {
			t.Fatalf("exit %d, want %d: %s", code, want, out)
		}
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("no %q in: %s", p, out)
			}
		}
		if strings.Contains(out, "gho_secret") {
			t.Error("the token was printed")
		}
	}

	// It shows what it will do and does nothing without a yes.
	before := setting()
	code, out := runLabels("n\n", "o/r", "--by", "alice")
	expect(code, 1, out, "rename the label agent:auto to partition:auto", "create the label partition:plan",
		"set accept_label of the repository to partition:auto", "set plan_label of the repository to partition:plan", "nothing was written")
	if h.writes != 0 || setting() != before {
		t.Fatalf("written without a yes: %d, %s", h.writes, setting())
	}
	h.push = false
	code, out = runLabels("", "o/r", "--yes", "--by", "alice")
	expect(code, 1, out, "no write access")
	h.push = true
	code, out = runLabels("", "o/r", "--yes", "--by", "nobody")
	expect(code, 1, out, `no user "nobody"`)
	code, out = runLabels("", "o/other", "--yes", "--by", "alice")
	expect(code, 1, out, "not in the store")
	if h.writes != 0 {
		t.Fatalf("%d writes", h.writes)
	}

	// The end names the open issues with an old label and stops.
	code, out = runLabels("", "--end", "o/r", "--yes", "--by", "alice")
	expect(code, 1, out, "#7 agent:auto (lacks the new one", "--force")
	if strings.Contains(setting(), `"old_labels_ended":true`) {
		t.Fatal("ended")
	}

	// Interrupted by a failure, the next run finishes.
	h.fail = true
	code, out = runLabels("", "o/r", "--yes", "--by", "alice")
	expect(code, 1, out, "run the command again")
	if setting() != before {
		t.Fatalf("settings written: %s", setting())
	}
	h.fail = false
	code, out = runLabels("y\n", "o/r", "--by", "alice")
	expect(code, 0, out, "Done: the settings")
	if want := []string{"partition:auto", "partition:plan", "partition:proposal"}; !slices.Equal(h.labels, want) || !slices.Equal(h.issue, []string{"partition:auto"}) {
		t.Fatalf("labels %v, issue %v", h.labels, h.issue)
	}
	if got := setting(); !strings.Contains(got, `"accept_label":"partition:auto"`) || !strings.Contains(got, `"plan_label":"partition:plan"`) {
		t.Fatalf("%s", got)
	}
	// The label of the instance stays.
	settings, err := s.Settings(t.Context())
	if err != nil || !slices.ContainsFunc(settings, func(x store.Setting) bool {
		return x.Name == "accept_label" && string(x.Value) == `"agent:auto"`
	}) {
		t.Errorf("instance: %+v %v", settings, err)
	}
	writes := h.writes
	code, out = runLabels("", "o/r", "--by", "alice")
	expect(code, 0, out, "Nothing to change")

	// Back, and over again.
	code, out = runLabels("", "--back", "o/r", "--yes", "--by", "alice")
	expect(code, 0, out, "rename the label partition:auto to agent:auto")
	if got := setting(); !strings.Contains(got, `"accept_label":"agent:auto"`) || !slices.Equal(h.issue, []string{"agent:auto"}) || h.writes == writes {
		t.Fatalf("%s %v", got, h.issue)
	}
	code, out = runLabels("", "o/r", "--yes", "--by", "alice")
	expect(code, 0, out)

	// No old label is left, so the end needs no --force; after it nothing goes back.
	code, out = runLabels("", "--end", "o/r", "--yes", "--by", "alice")
	expect(code, 0, out, "has ended")
	if !strings.Contains(setting(), `"old_labels_ended":true`) {
		t.Fatal(setting())
	}
	writes = h.writes
	code, out = runLabels("", "--back", "o/r", "--yes", "--by", "alice")
	expect(code, 1, out, "has ended")
	code, out = runLabels("", "--end", "o/r", "--by", "alice")
	expect(code, 0, out, "ended already")
	code, out = runLabels("", "o/r", "--by", "alice")
	expect(code, 0, out, "Nothing to change")
	// An old label that turns up after the end is not renamed: that would accept its issues again.
	h.labels, h.issue = []string{"agent:auto"}, []string{"agent:auto"}
	code, out = runLabels("", "o/r", "--yes", "--by", "alice")
	expect(code, 1, out, "has ended", "--old-labels-ended=false")
	if h.writes != writes {
		t.Errorf("%d writes after the end", h.writes-writes)
	}
	code, out = runLabels("", "--end", "o/r", "--by", "alice")
	expect(code, 0, out, "ended already")
	// A setting with an old name alone takes the new one also then.
	h.labels, h.issue = []string{"partition:auto", "partition:plan", "partition:proposal"}, []string{"partition:auto"}
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--accept-label", "agent:auto", "--by", "alice"})
	code, out = runLabels("", "o/r", "--yes", "--by", "alice")
	expect(code, 0, out, "Done: the settings")
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestLabelsRenameEndsWithForce(t *testing.T) {
	newLabelsHub(t)
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	code, out := runLabels("", "--end", "--force", "--yes", "o/r", "--by", "alice")
	if code != 0 || !strings.Contains(out, "#7 agent:auto") || !strings.Contains(out, "has ended") {
		t.Fatalf("%d %s", code, out)
	}
}

func TestLabelsRenameUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"o/r"}, {"--by", "a"}, {"o/r", "o/s", "--by", "a"},
		{"o/r", "--by", "a", "--back", "--end"}, {"o/r", "--by", "a", "--force"}} {
		if code, out := runLabels("", args...); code != 2 {
			t.Errorf("%q: exit %d %s", args, code, out)
		}
	}
	ran(t, 2, []string{"labels"}, "usage:")
	ran(t, 2, []string{"labels", "other"}, "usage:")
}
