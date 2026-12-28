package github

// What partition takes for a text of its own: only what the app of the client
// wrote. Anybody can write one of its marks, another app too.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// author is who GitHub says wrote a text or did something.
type author struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

// viaApp is the GitHub App something was done through.
type viaApp struct {
	ID       int64  `json:"id"`
	ClientID string `json:"client_id"`
}

// own reports whether the app of the client wrote what the author did, through
// app. The app is told by its App ID or client ID, whichever the client was
// given; where GitHub names no app, by the login of its bot. A failed read of
// that login is an error, never "not its own": it would write a text twice.
func (c *Client) own(ctx context.Context, by *author, app *viaApp) (bool, error) {
	if c.appID == "" || by == nil || by.Type != events.AuthorBot {
		return false, nil
	}
	if app != nil {
		return strconv.FormatInt(app.ID, 10) == c.appID || app.ClientID == c.appID, nil
	}
	login, err := c.botLogin(ctx)
	return err == nil && strings.EqualFold(by.Login, login), err
}

// ownComment reports whether a comment of the app starts with the mark.
func (c *Client) ownComment(ctx context.Context, comments []comment, mark string) (bool, error) {
	for _, co := range comments {
		if !strings.HasPrefix(co.Body, mark) {
			continue
		}
		if own, err := c.own(ctx, co.User, co.App); err != nil || own {
			return own, err
		}
	}
	return false, nil
}

// botLogin is the login of the bot of the app, read once.
func (c *Client) botLogin(ctx context.Context) (string, error) {
	unlock, err := c.asking.lock(ctx, "bot")
	if err != nil {
		return "", fmt.Errorf("github: the app: %w", err)
	}
	defer unlock()
	c.mu.Lock()
	login := c.bot
	c.mu.Unlock()
	if login != "" {
		return login, nil
	}
	jwt, err := c.jwt()
	if err != nil {
		return "", err
	}
	var app struct {
		Slug string `json:"slug"`
	}
	if err := c.app(ctx, jwt, request{method: http.MethodGet, route: "/app", url: c.apiURL + "/app"}, &app); err != nil {
		return "", fmt.Errorf("github: the app: %w", err)
	}
	if app.Slug == "" {
		return "", errors.New("github: the app: no slug in the answer")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bot = app.Slug + "[bot]"
	return c.bot, nil
}
