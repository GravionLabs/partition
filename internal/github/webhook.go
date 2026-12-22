package github

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/store"
)

// WebhookPath is where the GitHub App delivers.
const WebhookPath = "/webhooks/github"

// maxDelivery is the largest payload GitHub sends.
const maxDelivery = 25 << 20

type delivery struct {
	Action     string `json:"action"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Issue *struct {
		Number      int       `json:"number"`
		PullRequest *struct{} `json:"pull_request"`
	} `json:"issue"`
	PullRequest *pull     `json:"pull_request"`
	CheckSuite  *checkRef `json:"check_suite"`
	CheckRun    *checkRef `json:"check_run"`
}

type checkRef struct {
	HeadSHA string `json:"head_sha"`
	Pulls   []struct {
		Number int `json:"number"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Repo struct {
				URL string `json:"url"`
			} `json:"repo"`
		} `json:"base"`
	} `json:"pull_requests"`
}

// signed checks X-Hub-Signature-256 in constant time.
func signed(secret, body []byte, header string) bool {
	digest, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(digest)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// Webhook serves the deliveries of the app. Nothing is read or stored before
// the signature holds; a failed read or append answers 500.
func (s *Source) Webhook(secret []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDelivery))
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}
		if len(secret) == 0 || !signed(secret, body, r.Header.Get("X-Hub-Signature-256")) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		event := r.Header.Get("X-GitHub-Event")
		var d delivery
		if err := json.Unmarshal(body, &d); err != nil {
			http.Error(w, "the payload is not JSON", http.StatusBadRequest)
			return
		}
		repo, configured := s.repos[strings.ToLower(d.Repository.FullName)]
		handle := s.handler(event, repo, d)
		if !configured || handle == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if err := handle(r.Context()); err != nil {
			log := logs.Context(s.logger, slog.String("repo", repo))
			// Only the deliveries of issues and their comments name an issue.
			if d.Issue != nil {
				item := store.ItemRef{Repo: repo, Number: d.Issue.Number}
				log = logs.Context(log, slog.String("item", item.String()))
			}
			log.Error("webhook failed", "event", event, "action", d.Action,
				"delivery", r.Header.Get("X-GitHub-Delivery"), "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// handler returns what a delivery does, nil for one that is ignored. For an
// item and for checks a payload only says where to look: both are read again.
// A pull request event carries all of its change.
func (s *Source) handler(event, repo string, d delivery) func(context.Context) error {
	is := func(actions ...string) bool {
		for _, a := range actions {
			if d.Action == a {
				return true
			}
		}
		return false
	}
	item := func() func(context.Context) error {
		if d.Issue == nil || d.Issue.PullRequest != nil || d.Issue.Number <= 0 {
			return nil
		}
		return func(ctx context.Context) error { return s.ObserveItem(ctx, ViaWebhook, repo, d.Issue.Number) }
	}
	switch {
	case event == "issues" && is("labeled", "unlabeled", "edited", "closed"),
		event == "issue_comment" && is("created", "edited"):
		return item()
	case event == "pull_request" && d.PullRequest != nil && is("opened", "synchronize"):
		return func(ctx context.Context) error { return s.observeHead(ctx, ViaWebhook, repo, *d.PullRequest) }
	case event == "pull_request" && d.PullRequest != nil && is("closed"):
		return func(ctx context.Context) error { return s.observeClosed(ctx, ViaWebhook, repo, *d.PullRequest) }
	case event == "check_suite" && d.CheckSuite != nil && is("completed"):
		return s.checks(repo, *d.CheckSuite)
	case event == "check_run" && d.CheckRun != nil && is("completed"):
		return s.checks(repo, *d.CheckRun)
	}
	return nil
}

// checks looks at the pull requests of the repository whose head the check is
// on. Those of a fork are not listed; the reader finds them.
func (s *Source) checks(repo string, c checkRef) func(context.Context) error {
	var numbers []int
	for _, p := range c.Pulls {
		if p.Head.SHA == c.HeadSHA && p.Number > 0 &&
			strings.HasSuffix(strings.ToLower(p.Base.Repo.URL), "/repos/"+strings.ToLower(repo)) {
			numbers = append(numbers, p.Number)
		}
	}
	if len(numbers) == 0 || !commit.MatchString(c.HeadSHA) {
		return nil
	}
	return func(ctx context.Context) error {
		var failures []error
		for _, n := range numbers {
			failures = append(failures, s.observeChecks(ctx, ViaWebhook, repo, n, c.HeadSHA))
		}
		return errors.Join(failures...)
	}
}
