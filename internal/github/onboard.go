package github

// The reads of the pull request of an onboard task. Neither writes.

import (
	"context"
	"strconv"

	"github.com/GravionLabs/partition/internal/events"
)

// PullText returns what a pull request says: its title, body, branches and the
// messages of its commits.
func (is *Issues) PullText(ctx context.Context, repo string, number int) (events.PullText, error) {
	var pr struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		Head  struct {
			Ref string `json:"ref"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	path := "/pulls/" + strconv.Itoa(number)
	if err := is.client.get(ctx, repo, "/pulls/{number}", path, &pr); err != nil {
		return events.PullText{}, err
	}
	commits, err := list[struct {
		Commit struct {
			Message string `json:"message"`
		} `json:"commit"`
	}](ctx, is.client, repo, "/pulls/{number}/commits", path+"/commits?per_page=100")
	if err != nil {
		return events.PullText{}, err
	}
	text := events.PullText{Title: pr.Title, Body: pr.Body, Branch: pr.Head.Ref, Base: pr.Base.Ref}
	for _, commit := range commits {
		text.Commits = append(text.Commits, commit.Commit.Message)
	}
	return text, nil
}
