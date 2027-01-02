package github

// The guard of the merge of the solution of a conflict of a release pull
// request (#448).

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// symlinkMode is the mode of a symbolic link in a tree.
const symlinkMode = "120000"

// SyncNeedsPerson says why the dispatcher may not merge the pull request of a
// session that resolved a conflict, and is empty when it may: it has to be the
// pull request from the branch of the session into the release branch, contain
// both heads of the conflict, and each file below .github/workflows/ it touches
// has to be that of the head of the default branch that was merged in, or
// absent there and in the pull request. A link is not taken for the same.
func (ps *Pulls) SyncNeedsPerson(ctx context.Context, repo string, number int, facts events.PullState, sync flow.SyncMerge) (string, string, error) {
	var p struct {
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			Ref  string `json:"ref"`
			SHA  string `json:"sha"`
			Repo *struct {
				Name string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
	}
	if err := ps.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return "", "", err
	}
	if p.Head.SHA != facts.Head {
		return "", "", fmt.Errorf("github: pull request %s#%d: its head is %q, not %s", repo, number, p.Head.SHA, facts.Head)
	}
	if p.Base.Ref != sync.Base || p.Head.Ref != sync.Branch || p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.Name, repo) {
		return flow.RefusedNotTheSync, fmt.Sprintf("pull request #%d is not the one from %s into %s",
			number, events.Code(sync.Branch), events.Code(sync.Base)), nil
	}
	for _, commit := range []string{sync.Release, sync.Default} {
		ok, err := ps.Contains(ctx, repo, commit, facts.Head)
		if err != nil {
			return "", "", err
		}
		if !ok {
			return flow.RefusedNotTheSync, fmt.Sprintf("pull request #%d does not contain both heads of the conflict: "+
				"%s was rebased, squashed or left out", number, commit), nil
		}
	}
	found, why, err := ps.WorkflowFiles(ctx, repo, number, facts)
	found = slices.DeleteFunc(found, func(name string) bool { return !inWorkflowDir(name) })
	if err != nil || why != "" {
		return flow.RefusedWorkflowFiles, why, err
	}
	if len(found) == 0 {
		return "", "", nil
	}
	theirs, complete, err := ps.workflowTree(ctx, repo, sync.Default)
	if err != nil {
		return "", "", err
	}
	ours, whole, err := ps.workflowTree(ctx, repo, facts.Head)
	if err != nil {
		return "", "", err
	}
	if !complete || !whole {
		return flow.RefusedWorkflowFiles, fmt.Sprintf("pull request #%d changes workflow files and GitHub does not list all of them; "+
			"a person has to merge it", number), nil
	}
	found = slices.DeleteFunc(found, func(path string) bool {
		name := strings.TrimPrefix(path, workflowDir)
		a, b := ours[name], theirs[name]
		return a == b && a.Mode != symlinkMode
	})
	if len(found) == 0 {
		return "", "", nil
	}
	return flow.RefusedWorkflowFiles, fmt.Sprintf("pull request #%d changes %s, which is not as in the default branch at %s; "+
		"workflows run with the secrets of the repository, so a person has to merge it", number, quotedPaths(found), sync.Default), nil
}

type treeEntry struct {
	Mode, Type, SHA string
}

// workflowTree returns the entries below .github/workflows/ at a commit, by
// their path below it, and whether GitHub listed all of them. A commit without
// that folder has none.
func (ps *Pulls) workflowTree(ctx context.Context, repo, commit string) (map[string]treeEntry, bool, error) {
	type tree struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"tree"`
	}
	read := func(sha, query string) (tree, error) {
		var t tree
		err := ps.client.get(ctx, repo, "/git/trees/{sha}", "/git/trees/"+sha+query, &t)
		return t, err
	}
	sha := commit
	for _, folder := range strings.Split(strings.TrimSuffix(workflowDir, "/"), "/") {
		t, err := read(sha, "")
		if err != nil {
			return nil, false, err
		}
		i := slices.IndexFunc(t.Tree, func(e struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			SHA  string `json:"sha"`
		}) bool {
			return e.Path == folder && e.Type == "tree"
		})
		if i < 0 {
			return nil, !t.Truncated, nil
		}
		sha = t.Tree[i].SHA
	}
	t, err := read(sha, "?recursive=1")
	if err != nil {
		return nil, false, err
	}
	entries := map[string]treeEntry{}
	for _, e := range t.Tree {
		entries[e.Path] = treeEntry{Mode: e.Mode, Type: e.Type, SHA: e.SHA}
	}
	return entries, !t.Truncated, nil
}
