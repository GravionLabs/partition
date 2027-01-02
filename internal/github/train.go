package github

// The writes and reads of a merge train (docs/github-app.md#merge-train): the
// branches of a train, the runs of its CI and the workflows that start them.
// The branches are written with the token of the merge, that of a merge of
// workflow files when a pull request on the train changes some; a failed run is started
// again, and one of a dropped train canceled, with the token that may write
// Actions.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/train"
)

// trainBuildPrefix starts the branch the heads of a train are merged on before
// its branch is put at the result, so that CI runs once. It is not below
// train.BranchPrefix, which CI is told to run on.
const trainBuildPrefix = "partition/train-build/"

// Trains is what a merge train reads and writes on GitHub, with the calls of the
// client.
type Trains struct {
	client *Client
}

// NewTrains returns the trains on top of the client.
func NewTrains(c *Client) *Trains { return &Trains{client: c} }

// writeRepo sends a write of a repository with the token of a scope.
func (c *Client) writeRepo(ctx context.Context, s scope, method, repo, route, path string, body any) (answer, error) {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return answer{}, err
		}
	}
	return c.installation(ctx, repo, "core", request{
		method: method, route: "/repos/{repo}" + route, url: c.apiURL + "/repos/" + repo + path, body: data, scope: s,
	})
}

func escapeBranch(branch string) string {
	parts := strings.Split(branch, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// deleteRef deletes a branch; one that is gone is no error. GitHub answers 422
// for a reference that does not exist.
func (c *Client) deleteRef(ctx context.Context, repo, branch string) error {
	_, err := c.writeRepo(ctx, scopeMerge, http.MethodDelete, repo, "/git/refs/heads/{branch}", "/git/refs/heads/"+escapeBranch(branch), nil)
	var refused *statusError
	if errors.Is(err, ErrNotFound) || errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity {
		return nil
	}
	return err
}

func (t *Trains) createRef(ctx context.Context, s scope, repo, branch, sha string) error {
	if err := t.client.deleteRef(ctx, repo, branch); err != nil {
		return err
	}
	_, err := t.client.writeRepo(ctx, s, http.MethodPost, repo, "/git/refs", "/git/refs",
		map[string]string{"ref": "refs/heads/" + branch, "sha": sha})
	return err
}

// BuildTrain merges the heads one after the other onto the commit base and
// puts the branch at the result. A head GitHub answers 409 for conflicts and is
// left out, by its index. A result whose tree is one of known gets no branch, so
// that no CI starts for it. With workflows, a head changes workflow files the
// accepted text releases, and the token may write them.
func (t *Trains) BuildTrain(ctx context.Context, repo, branch, base string, heads, known []string, workflows bool) (out events.TrainBuild, err error) {
	s := scopeMerge
	if workflows {
		s = scopeWorkflows
	}
	build := trainBuildPrefix + strings.TrimPrefix(branch, train.BranchPrefix)
	if err := t.createRef(ctx, s, repo, build, base); err != nil {
		return out, err
	}
	// Deleted on every way out: a later build may have another number, so
	// nothing would replace it.
	defer func() {
		if failed := t.client.deleteRef(context.WithoutCancel(ctx), repo, build); failed != nil {
			err = errors.Join(err, failed)
		}
	}()
	at, tree := base, ""
	var conflicts []int
	for i, head := range heads {
		a, err := t.client.writeRepo(ctx, s, http.MethodPost, repo, "/merges", "/merges",
			map[string]string{"base": build, "head": head, "commit_message": "Merge " + head + " into " + branch})
		var refused *statusError
		switch {
		case errors.As(err, &refused) && refused.status == http.StatusConflict:
			conflicts = append(conflicts, i)
			continue
		case err != nil:
			return out, err
		}
		// 204, no content: the head is merged already.
		if len(a.body) == 0 {
			continue
		}
		var merged struct {
			SHA    string `json:"sha"`
			Commit struct {
				Tree struct {
					SHA string `json:"sha"`
				} `json:"tree"`
			} `json:"commit"`
		}
		if err := json.Unmarshal(a.body, &merged); err != nil || !commit.MatchString(merged.SHA) {
			return out, fmt.Errorf("github: the merge of %s into %s made no commit", head, build)
		}
		at, tree = merged.SHA, merged.Commit.Tree.SHA
	}
	if len(conflicts) == len(heads) {
		return events.TrainBuild{Conflicts: conflicts}, nil
	}
	if tree == "" {
		// Every head was merged already, so no answer named the tree.
		if tree, err = t.CommitTree(ctx, repo, at); err != nil {
			return out, err
		}
	}
	if !slices.Contains(known, tree) {
		if err := t.createRef(ctx, s, repo, branch, at); err != nil {
			return out, err
		}
	}
	return events.TrainBuild{Commit: at, Tree: tree, Conflicts: conflicts}, nil
}

// DeleteTrainBranch deletes the branch of a train. It deletes no other branch.
func (t *Trains) DeleteTrainBranch(ctx context.Context, repo, branch string) error {
	if !strings.HasPrefix(branch, train.BranchPrefix) {
		return fmt.Errorf("github: %s is no branch of a train", branch)
	}
	return t.client.deleteRef(ctx, repo, branch)
}

// CommitTree returns the tree of a commit.
func (t *Trains) CommitTree(ctx context.Context, repo, sha string) (string, error) {
	var out struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := t.client.get(ctx, repo, "/git/commits/{sha}", "/git/commits/"+url.PathEscape(sha), &out); err != nil {
		return "", err
	}
	if !commit.MatchString(out.Tree.SHA) {
		return "", fmt.Errorf("github: the commit %s of %s has no tree", sha, repo)
	}
	return out.Tree.SHA, nil
}

// failedRuns are the conclusions of a run of a workflow that fail a train.
var failedRuns = map[string]bool{"failure": true, "cancelled": true, "timed_out": true, "startup_failure": true, "action_required": true}

// TrainChecks reads the runs of the workflows a push of the commit to the
// branch started. They are done once there is one and all have ended. With
// attempt 2, a run that failed in the first is started again.
func (t *Trains) TrainChecks(ctx context.Context, repo, branch, sha string, attempt int) (events.TrainChecks, error) {
	var none events.TrainChecks
	var out struct {
		Total int `json:"total_count"`
		Runs  []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			Attempt    int    `json:"run_attempt"`
			URL        string `json:"html_url"`
		} `json:"workflow_runs"`
	}
	query := url.Values{"head_sha": {sha}, "branch": {branch}, "event": {"push"}, "per_page": {"100"}}
	if err := t.client.get(ctx, repo, "/actions/runs", "/actions/runs?"+query.Encode(), &out); err != nil {
		return none, err
	}
	if out.Total > len(out.Runs) {
		return none, fmt.Errorf("github: %s of %s has more than %d runs", sha, repo, len(out.Runs))
	}
	done := len(out.Runs) > 0
	var failed []string
	// link is that of the first run, or of the first that failed.
	link, linkFailed := "", false
	for _, run := range out.Runs {
		isFailed := run.Status == "completed" && failedRuns[run.Conclusion]
		if link == "" || isFailed && !linkFailed {
			link, linkFailed = run.URL, isFailed
		}
		switch {
		case run.Status != "completed":
			done = false
		case !failedRuns[run.Conclusion]:
		case run.Attempt < attempt:
			done = false
			path := "/actions/runs/" + strconv.FormatInt(run.ID, 10) + "/rerun-failed-jobs"
			if _, err := t.client.writeRepo(ctx, scopeActions, http.MethodPost, repo, "/actions/runs/{run}/rerun-failed-jobs", path, nil); err != nil {
				return none, err
			}
		case !slices.Contains(failed, run.Name):
			failed = append(failed, run.Name)
		}
	}
	if !done {
		return events.TrainChecks{URL: link}, nil
	}
	return events.TrainChecks{Done: true, Green: len(failed) == 0, Failed: failed, URL: link}, nil
}

// CancelTrainRuns cancels the runs a push to the branch of a train started and
// that have not ended. It cancels none of another branch. One that cannot be
// canceled does not keep the others running.
func (t *Trains) CancelTrainRuns(ctx context.Context, repo, branch string) error {
	if !strings.HasPrefix(branch, train.BranchPrefix) {
		return fmt.Errorf("github: %s is no branch of a train", branch)
	}
	var out struct {
		Total int `json:"total_count"`
		Runs  []struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
			Event  string `json:"event"`
			Branch string `json:"head_branch"`
		} `json:"workflow_runs"`
	}
	query := url.Values{"branch": {branch}, "event": {"push"}, "per_page": {"100"}}
	if err := t.client.get(ctx, repo, "/actions/runs", "/actions/runs?"+query.Encode(), &out); err != nil {
		return err
	}
	var failed []error
	if out.Total > len(out.Runs) {
		failed = append(failed, fmt.Errorf("github: %s of %s has more than %d runs", branch, repo, len(out.Runs)))
	}
	for _, run := range out.Runs {
		// The filter of the query is not relied on: a wrong cancel stops a train
		// that is still needed.
		if run.Branch != branch || run.Event != "push" || run.Status == "completed" {
			continue
		}
		path := "/actions/runs/" + strconv.FormatInt(run.ID, 10) + "/cancel"
		_, err := t.client.writeRepo(ctx, scopeActions, http.MethodPost, repo, "/actions/runs/{run}/cancel", path, nil)
		var refused *statusError
		if errors.As(err, &refused) && refused.status == http.StatusConflict {
			// It ended since it was read.
			continue
		}
		if err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// TrainCI reports whether a workflow at the ref runs on a push to the branch of
// a train of ref. A workflow with a filter of paths does not count: a train of
// other paths would wait for it without an end.
func (t *Trains) TrainCI(ctx context.Context, repo, ref string) (bool, error) {
	var entries []struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}
	err := t.client.get(ctx, repo, "/contents/{path}", "/contents/.github/workflows?ref="+url.QueryEscape(ref), &entries)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Type != "file" || !strings.HasSuffix(e.Name, ".yml") && !strings.HasSuffix(e.Name, ".yaml") {
			continue
		}
		data, err := t.client.File(ctx, repo, e.Path, ref)
		if err != nil {
			return false, err
		}
		if runsOnPush(data, train.Branch(ref, 1)) {
			return true, nil
		}
	}
	return false, nil
}

// runsOnPush reports whether the workflow runs on a push to the branch. One
// that cannot be read does not.
func runsOnPush(workflow []byte, branch string) bool {
	var file struct {
		On yaml.Node `yaml:"on"`
	}
	if yaml.Unmarshal(workflow, &file) != nil {
		return false
	}
	switch file.On.Kind {
	case yaml.ScalarNode:
		return file.On.Value == "push"
	case yaml.SequenceNode:
		var names []string
		return file.On.Decode(&names) == nil && slices.Contains(names, "push")
	}
	var on map[string]yaml.Node
	if file.On.Decode(&on) != nil {
		return false
	}
	node, ok := on["push"]
	if !ok {
		return false
	}
	var push struct {
		Branches       []string `yaml:"branches"`
		BranchesIgnore []string `yaml:"branches-ignore"`
		Tags           []string `yaml:"tags"`
		TagsIgnore     []string `yaml:"tags-ignore"`
		Paths          []string `yaml:"paths"`
		PathsIgnore    []string `yaml:"paths-ignore"`
	}
	if node.Decode(&push) != nil || len(push.Paths) > 0 || len(push.PathsIgnore) > 0 {
		return false
	}
	switch {
	case push.Branches != nil:
		// The last pattern that matches decides.
		runs := false
		for _, p := range push.Branches {
			if pattern, not := strings.CutPrefix(p, "!"); matchesBranch(pattern, branch) {
				runs = !not
			}
		}
		return runs
	case push.BranchesIgnore != nil:
		return !slices.ContainsFunc(push.BranchesIgnore, func(p string) bool { return matchesBranch(p, branch) })
	}
	// Only a filter of tags leaves the pushes of branches out.
	return push.Tags == nil && push.TagsIgnore == nil
}

// matchesBranch matches a branch filter of GitHub: ** is any text, * any
// without a slash.
func matchesBranch(pattern, branch string) bool {
	expr := regexp.QuoteMeta(pattern)
	expr = strings.ReplaceAll(expr, `\*\*`, `.*`)
	expr = strings.ReplaceAll(expr, `\*`, `[^/]*`)
	ok, err := regexp.MatchString("^"+expr+"$", branch)
	return err == nil && ok
}
