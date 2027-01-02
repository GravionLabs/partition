package github

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// pictureFiles are the extensions of the files of flow.PicturesBranch that are
// looked for in a pull request.
var pictureFiles = []string{".png", ".jpg", ".jpeg", ".gif", ".webp"}

// CarriesPictures says why the merge of the pull request would bring something
// of flow.PicturesBranch into its base, or nothing: it holds commits of that
// branch the base lacks, or it adds or changes a picture whose content is a
// file of it. A repository without the branch costs one request. More files
// than GitHub lists are not looked at: such a pull request is left to a person
// by WorkflowFiles.
func (ps *Pulls) CarriesPictures(ctx context.Context, repo string, number int, facts events.PullState) (string, error) {
	tip, err := ps.client.refHead(ctx, repo, flow.PicturesBranch)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	shared, err := ps.mergeBase(ctx, repo, tip, facts.Head)
	if err != nil {
		return "", err
	}
	if shared != "" {
		// A branch of pictures that was not started empty shares commits of the
		// base with every pull request; only those the base lacks count.
		var pr struct {
			Base struct {
				Ref string `json:"ref"`
			} `json:"base"`
		}
		if err := ps.client.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(number), &pr); err != nil {
			return "", err
		}
		var compare struct {
			Status string `json:"status"`
		}
		if err := ps.client.get(ctx, repo, "/compare/{base}...{head}",
			"/compare/"+url.PathEscape(pr.Base.Ref)+"..."+url.PathEscape(shared)+"?per_page=1", &compare); err != nil {
			return "", err
		}
		if compare.Status != "behind" && compare.Status != "identical" {
			return fmt.Sprintf("pull request #%d holds commits of the branch %s, which is never merged; a person has to look",
				number, flow.PicturesBranch), nil
		}
	}
	if facts.ChangedFiles > maxFiles {
		return "", nil
	}
	added := map[string]string{} // by content
	err = ps.changedFiles(ctx, repo, number, facts, func(f changedName) {
		changed := f.Status == "added" || f.Status == "modified" || f.Status == "copied" || f.Status == "changed"
		if changed && slices.Contains(pictureFiles, strings.ToLower(path.Ext(f.Name))) {
			added[f.SHA] = f.Name
		}
	})
	if err != nil || len(added) == 0 {
		return "", err
	}
	var tree struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := ps.client.get(ctx, repo, "/git/trees/{sha}", "/git/trees/"+tip+"?recursive=1", &tree); err != nil {
		return "", err
	}
	for _, entry := range tree.Tree {
		if name := added[entry.SHA]; name != "" && entry.Type == "blob" {
			return fmt.Sprintf("pull request #%d adds `%s`, a file of the branch %s, which is never merged; a person has to look",
				number, strings.ReplaceAll(strings.Trim(strconv.Quote(name), `"`), "`", "'"), flow.PicturesBranch), nil
		}
	}
	if tree.Truncated {
		return fmt.Sprintf("pull request #%d adds pictures and GitHub lists the branch %s only in part, so they cannot be told apart; a person has to look",
			number, flow.PicturesBranch), nil
	}
	return "", nil
}

// mergeBase is the newest commit both have, empty when they share none.
func (ps *Pulls) mergeBase(ctx context.Context, repo, one, other string) (string, error) {
	var compare struct {
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	err := ps.client.get(ctx, repo, "/compare/{base}...{head}",
		"/compare/"+url.PathEscape(one)+"..."+url.PathEscape(other)+"?per_page=1", &compare)
	if errors.Is(err, ErrNotFound) {
		// Histories without a common commit.
		return "", nil
	}
	return compare.MergeBase.SHA, err
}
