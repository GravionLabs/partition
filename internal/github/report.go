package github

// The comment of a report (flow "report").

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// PublishReport writes the report as a comment of the issue, or changes the one
// with its mark that the app wrote, and closes the issue as completed. A report
// with a security flaw is withheld unless GitHub says that the repository is
// private: the comment says only that there is one and the issue stays open. An
// issue that is gone or transferred is left alone.
func (is *Issues) PublishReport(ctx context.Context, item store.ItemRef, report protocol.Report) (bool, error) {
	withheld := false
	if report.HasSecurity() {
		var repo struct {
			Private bool `json:"private"`
		}
		if err := is.client.get(ctx, item.Repo, "", "", &repo); err != nil {
			return false, err
		}
		withheld = !repo.Private
	}
	i, err := is.client.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return withheld, nil
	}
	if err != nil {
		return false, err
	}
	if i.repo() != "" && !strings.EqualFold(i.repo(), item.Repo) {
		return withheld, nil
	}
	n := strconv.Itoa(item.Number)
	comments, err := is.client.comments(ctx, item.Repo, item.Number)
	if err != nil {
		return false, err
	}
	body := map[string]any{"body": report.Comment(withheld)}
	// Anyone can write the mark; only the comment of the app is changed.
	var own int64
	for _, co := range comments {
		if !strings.HasPrefix(co.Body, protocol.ReportMark) {
			continue
		}
		ours, err := is.client.own(ctx, co.User, co.App)
		if err != nil {
			return false, err
		}
		if ours {
			own = co.ID
		}
	}
	if own != 0 {
		err = is.client.write(ctx, http.MethodPatch, item.Repo, "/issues/comments/{id}", "/issues/comments/"+strconv.FormatInt(own, 10), body)
	} else {
		err = is.client.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments", body)
	}
	if err != nil || withheld || i.State != "open" {
		return withheld, err
	}
	return false, is.client.write(ctx, http.MethodPatch, item.Repo, "/issues/{n}", "/issues/"+n,
		map[string]any{"state": "closed", "state_reason": "completed"})
}
