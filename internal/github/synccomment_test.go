package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// commentTokens records the permissions of the token of each comment that is
// written, as the client asked for them.
func (f *fake) commentTokens() *[]string {
	out := &[]string{}
	byToken := map[string]string{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/comments") {
			return false
		}
		for i, asked := range f.asked {
			byToken["Bearer ghs_"+string(rune('1'+i))] = asked
		}
		*out = append(*out, byToken[r.Header.Get("Authorization")])
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "{}")
		return true
	}
	return out
}

func TestACommentHasATokenThatMayWriteWhereItGoesAndNothingElse(t *testing.T) {
	for name, tc := range map[string]struct {
		write func(c *Client) error
		want  string
	}{
		"a pull request": {func(c *Client) error {
			return pullsOf(c).CommentRelease(context.Background(), repo, 3, "<!-- k -->", "text")
		}, `"permissions":{"pull_requests":"write"}`},
		"the issue of a proposal": {func(c *Client) error {
			return c.CommentProposal(context.Background(), repo, 3, "<!-- k -->", "text")
		}, `"permissions":{"issues":"write"}`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.set("/issues/3/comments?per_page=100", []m{})
			tokens := f.commentTokens()
			if err := tc.write(newAppClient(t, f)); err != nil {
				t.Fatal(err)
			}
			if len(*tokens) != 1 || !strings.Contains((*tokens)[0], tc.want) {
				t.Errorf("the token of the comment asked for %q, want %s", *tokens, tc.want)
			}
		})
	}
}

// What a repeat does not change is told apart from a rate limit, which GitHub
// answers with 403 too.
func TestWhyACommentOnAPullRequestFails(t *testing.T) {
	const denied = `{"message":"Resource not accessible by integration"}`
	for name, tc := range map[string]struct {
		status                       int
		header                       [2]string
		body                         string
		forbidden, notFound, limited bool
	}{
		"a missing permission":   {status: 403, body: denied, forbidden: true},
		"gone":                   {status: 410, body: `{}`, notFound: true},
		"not there":              {status: 404, body: `{}`, notFound: true},
		"the quota is used up":   {status: 403, header: [2]string{"X-RateLimit-Remaining", "0"}, body: `{"message":"API rate limit exceeded"}`, limited: true},
		"a secondary rate limit": {status: 403, header: [2]string{"Retry-After", "30"}, body: `{"message":"slow down"}`, limited: true},
		"GitHub is down":         {status: 502, body: ``},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.set("/issues/3/comments?per_page=100", []m{})
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/comments") {
					return false
				}
				if tc.header[0] != "" {
					w.Header().Set(tc.header[0], tc.header[1])
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
				return true
			}
			err := pullsOf(newAppClient(t, f)).CommentRelease(context.Background(), repo, 3, "<!-- k -->", "text")
			var limit *RateLimitError
			if err == nil || errors.Is(err, ErrForbidden) != tc.forbidden || errors.Is(err, ErrNotFound) != tc.notFound ||
				errors.As(err, &limit) != tc.limited {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestAPermissionTheInstallationDoesNotGrantIsForbiddenWithoutAWrite(t *testing.T) {
	f := newFake(t)
	f.set("/issues/3/comments?per_page=100", []m{})
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/installation") {
			return false
		}
		_, _ = io.WriteString(w, `{"id":5,"permissions":{"issues":"write","pull_requests":"read"}}`)
		return true
	}
	err := pullsOf(newAppClient(t, f)).CommentRelease(context.Background(), repo, 3, "<!-- k -->", "text")
	if !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "may not write the pull requests of "+repo) {
		t.Errorf("%v", err)
	}
	if n := f.count("POST /repos/"); n != 0 {
		t.Errorf("%d writes", n)
	}
}
