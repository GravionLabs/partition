package github

// The repositories the app can reach: those of each of its installations.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// missingNote says when a repository is not in the list.
const missingNote = "A repository is missing when the app is not installed for it: not on its account, or on selected repositories only."

type appInstallation struct {
	ID      int64  `json:"id"`
	URL     string `json:"html_url"`
	Account struct {
		Login string `json:"login"`
	} `json:"account"`
	Selection string `json:"repository_selection"`
}

// ReachableRepositories reads the repositories of all installations of the app,
// every page, sorted by name. An installation that cannot be read is named in
// Unread and the others are listed. It fails when the app or its installations
// cannot be read, and when ctx ends. Version, ReadAt and Stored are not set.
//
// The token of an installation may read metadata and nothing else; it is used
// for this read alone, neither held nor logged.
func (c *Client) ReachableRepositories(ctx context.Context) (protocol.ReachableRepositories, error) {
	var none protocol.ReachableRepositories
	if c.key == nil {
		return none, errors.New("github: a client without an app has no installations")
	}
	jwt, err := c.jwt()
	if err != nil {
		return none, err
	}
	var app struct {
		URL string `json:"html_url"`
	}
	err = c.app(ctx, jwt, request{method: http.MethodGet, route: "/app", url: c.apiURL + "/app"}, &app)
	if err != nil {
		return none, fmt.Errorf("github: the app: %w", err)
	}
	var installations []appInstallation
	err = c.everyPage(ctx, request{
		method: http.MethodGet, route: "/app/installations", url: c.apiURL + "/app/installations?per_page=100",
		bearer: jwt, tokenName: "app", quota: "app/core",
	}, func(body []byte) error {
		var page []appInstallation
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		installations = append(installations, page...)
		return nil
	})
	if err != nil {
		return none, fmt.Errorf("github: installations of the app: %w", err)
	}

	out := protocol.ReachableRepositories{
		Repositories: []protocol.ReachableRepository{}, Unread: []protocol.UnreadInstallation{},
		Missing: protocol.MissingRepositories{Note: missingNote, Selected: []protocol.SelectedInstallation{}},
	}
	if app.URL != "" {
		out.Missing.InstallURL = strings.TrimSuffix(app.URL, "/") + "/installations/new"
	}
	for _, i := range installations {
		if i.Selection == "selected" {
			out.Missing.Selected = append(out.Missing.Selected, protocol.SelectedInstallation{Account: i.Account.Login, URL: i.URL})
		}
		repos, err := c.installationRepositories(ctx, i)
		// What was not read in time is no fault of one installation.
		if ctx.Err() != nil {
			return none, fmt.Errorf("github: repositories of the app: %w", ctx.Err())
		}
		if err != nil {
			c.log.Warn("GitHub installation not read", "account", i.Account.Login, "error", err)
			out.Unread = append(out.Unread, protocol.UnreadInstallation{Account: i.Account.Login, URL: i.URL, Error: err.Error()})
			continue
		}
		out.Repositories = append(out.Repositories, repos...)
	}
	slices.SortFunc(out.Repositories, func(a, b protocol.ReachableRepository) int {
		return cmp.Compare(strings.ToLower(a.Repo), strings.ToLower(b.Repo))
	})
	return out, nil
}

// installationRepositories reads every page of the repositories of an
// installation.
func (c *Client) installationRepositories(ctx context.Context, i appInstallation) ([]protocol.ReachableRepository, error) {
	jwt, err := c.jwt()
	if err != nil {
		return nil, err
	}
	// No repositories: the token is for all of the installation.
	var created struct {
		Token string `json:"token"`
	}
	err = c.app(ctx, jwt, request{
		method: http.MethodPost, route: "/app/installations/{id}/access_tokens",
		url:  fmt.Sprintf("%s/app/installations/%d/access_tokens", c.apiURL, i.ID),
		body: []byte(`{"permissions":{"metadata":"read"}}`),
	}, &created)
	if err != nil {
		return nil, fmt.Errorf("github: token of the installation: %w", err)
	}
	if created.Token == "" {
		return nil, errors.New("github: token of the installation: no token in the answer")
	}
	var all []protocol.ReachableRepository
	err = c.everyPage(ctx, request{
		method: http.MethodGet, route: "/installation/repositories", url: c.apiURL + "/installation/repositories?per_page=100",
		bearer: created.Token, tokenName: "installation-list", quota: strings.ToLower(i.Account.Login) + "/core",
		uncached: true,
	}, func(body []byte) error {
		var page struct {
			Repositories []struct {
				FullName      string `json:"full_name"`
				DefaultBranch string `json:"default_branch"`
				Archived      bool   `json:"archived"`
			} `json:"repositories"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return errors.New("github: an answer is not the expected JSON")
		}
		for _, r := range page.Repositories {
			all = append(all, protocol.ReachableRepository{Repo: r.FullName, DefaultBranch: r.DefaultBranch, Archived: r.Archived})
		}
		return nil
	})
	return all, err
}

// everyPage sends r for each page from its URL on and hands each body to
// decode.
func (c *Client) everyPage(ctx context.Context, r request, decode func([]byte) error) error {
	for page := 0; r.url != ""; page++ {
		if page == maxPages {
			return fmt.Errorf("github: %s: more than %d pages", r.route, maxPages)
		}
		a, err := c.send(ctx, r)
		if err != nil {
			return err
		}
		if err := decode(a.body); err != nil {
			return fmt.Errorf("github: %s: %w", r.route, err)
		}
		r.url = nextPage(a.link)
		// The token goes only to the API.
		if r.url != "" && !strings.HasPrefix(r.url, c.apiURL+"/") {
			return fmt.Errorf("github: %s: the next page is elsewhere", r.route)
		}
	}
	return nil
}
