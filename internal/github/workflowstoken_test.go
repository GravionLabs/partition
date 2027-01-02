package github

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	mayMerge     = `"contents":"write","pull_requests":"write"`
	mayWorkflows = mayMerge + `,"workflows":"write"`
)

// workflowsFake answers the merge of pull request 12 and the writes of a train,
// for an app with the permissions.
func workflowsFake(t *testing.T, permissions *string, status *int) *fake {
	t.Helper()
	f := newFake(t)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if installed(f, *permissions)(w, r) {
			return true
		}
		if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		w.WriteHeader(*status)
		fmt.Fprintf(w, `{"merged":true,"sha":%q,"commit":{"tree":{"sha":%q}}}`, sha2, sha2)
		return true
	}
	return f
}

// tokensWithWorkflows says of each token that was made whether it may write
// workflow files.
func tokensWithWorkflows(f *fake) []bool {
	var out []bool
	for _, asked := range f.asked {
		out = append(out, strings.Contains(asked, `"workflows":"write"`))
	}
	return out
}

func TestOnlyTheMergeOfWorkflowFilesAsksForTheRight(t *testing.T) {
	permissions, status := mayWorkflows, http.StatusOK
	f := workflowsFake(t, &permissions, &status)
	c := newAppClient(t, f)
	if _, err := pullsOf(c).Merge(t.Context(), repo, 12, sha1, "squash"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewTrains(c).BuildTrain(t.Context(), repo, "partition/train/main/1", sha1, []string{sha2}, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := tokensWithWorkflows(f); !slices.Equal(got, []bool{false}) {
		t.Fatalf("tokens %q", f.asked)
	}
	if commit, err := pullsOf(c).MergeWorkflows(t.Context(), repo, 12, sha1, "squash"); err != nil || commit != sha2 {
		t.Fatalf("%q, %v", commit, err)
	}
	if got := tokensWithWorkflows(f); !slices.Equal(got, []bool{false, true}) {
		t.Errorf("tokens %q", f.asked)
	}
	// The other merges keep their own token.
	if _, err := pullsOf(c).Merge(t.Context(), repo, 12, sha1, "squash"); err != nil || len(f.asked) != 2 {
		t.Errorf("%v, tokens %q", err, f.asked)
	}
}

func TestTheBranchOfATrainWithWorkflowFilesAsksForTheRight(t *testing.T) {
	permissions, status := mayWorkflows, http.StatusOK
	f := workflowsFake(t, &permissions, &status)
	built, err := NewTrains(newAppClient(t, f)).BuildTrain(t.Context(), repo, "partition/train/main/1", sha1, []string{sha2}, nil, true)
	if err != nil || built.Commit != sha2 {
		t.Fatalf("%+v, %v", built, err)
	}
	// The other one deletes the branches.
	if got := tokensWithWorkflows(f); !slices.Equal(got, []bool{false, true}) {
		t.Errorf("tokens %q", f.asked)
	}
}

func TestAnAppWithoutTheRightSaysSoAndMergesTheRest(t *testing.T) {
	permissions, status := mayMerge, http.StatusOK
	f := workflowsFake(t, &permissions, &status)
	c := newAppClient(t, f)
	if why, err := pullsOf(c).MayMergeWorkflows(t.Context(), repo); err != nil || !strings.Contains(why, "Workflows: write") {
		t.Fatalf("%q, %v", why, err)
	}
	if _, err := pullsOf(c).MergeWorkflows(t.Context(), repo, 12, sha1, "squash"); err == nil || len(f.asked) != 0 {
		t.Errorf("%v, tokens %q", err, f.asked)
	}
	if _, err := pullsOf(c).Merge(t.Context(), repo, 12, sha1, "squash"); err != nil {
		t.Error(err)
	}
	// It counts as soon as the installation grants it.
	permissions = mayWorkflows
	if why, err := pullsOf(c).MayMergeWorkflows(t.Context(), repo); err != nil || why != "" {
		t.Errorf("%q, %v", why, err)
	}
}

// Another failure than the missing right is no reason to hand an item over.
func TestAFailedReadOfTheRightIsAnError(t *testing.T) {
	permissions, status := `"workflows":"write","contents":"read"`, http.StatusOK
	f := workflowsFake(t, &permissions, &status)
	if why, err := pullsOf(newAppClient(t, f)).MayMergeWorkflows(t.Context(), repo); err == nil || why != "" {
		t.Errorf("%q, %v", why, err)
	}
}

func TestARightThatIsTakenAwayIsFoundAfterARefusedWrite(t *testing.T) {
	permissions, status := mayWorkflows, http.StatusOK
	f := workflowsFake(t, &permissions, &status)
	c := newAppClient(t, f)
	if why, err := pullsOf(c).MayMergeWorkflows(t.Context(), repo); err != nil || why != "" {
		t.Fatalf("%q, %v", why, err)
	}
	permissions, status = mayMerge, http.StatusForbidden
	if _, err := pullsOf(c).MergeWorkflows(t.Context(), repo, 12, sha1, "squash"); err == nil {
		t.Fatal("no error")
	}
	if why, err := pullsOf(c).MayMergeWorkflows(t.Context(), repo); err != nil || !strings.Contains(why, "Workflows: write") {
		t.Errorf("%q, %v", why, err)
	}
}
