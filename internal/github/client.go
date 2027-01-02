// Package github is the GitHub adapter of the dispatcher: the event source
// (webhooks and a reconciling reader), the reads of the tracker and the code
// host, the handover of an item, the merge of an approved commit and the close
// of its issue. It uses installation tokens of a GitHub App, except for the
// ready mark, which a person sets with their own login (NewPersonClient). Of the
// app it asks: read tokens,
// for the handover and the close a token that may write issues and nothing else, for a comment on a release
// pull request one that may write pull requests and nothing else, and for the merge one that may
// write contents and pull requests and nothing else. A client of the session app
// makes the tokens of the sessions (SessionToken).
package github

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIURL = "https://api.github.com"
	httpTimeout   = 20 * time.Second
	maxAnswer     = 32 << 20
	maxPages      = 100
	// secondaryWait is the wait of a secondary rate limit that names none.
	secondaryWait = time.Minute
)

// ErrNotFound is a 404 or 410 of GitHub.
var ErrNotFound = errors.New("github: not found")

// RateLimitError says that a quota is used up: nothing is sent for it before
// Reset.
type RateLimitError struct {
	Quota string
	Reset time.Time
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("github: rate limit of %s until %s", e.Quota, e.Reset.UTC().Format(time.RFC3339))
}

// ClientOptions configure a Client.
type ClientOptions struct {
	// AppID and Key (PEM) of the GitHub App. Required.
	AppID string
	Key   []byte
	// APIURL is https://api.github.com when empty.
	APIURL string
	// HTTP is a client with a timeout of its own when nil.
	HTTP *http.Client
	// Now is time.Now when nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Client reads GitHub with the app. It caches answers by ETag per token and
// URL, respects rate limits and counts its calls. It is the transport of the
// parts on top of it, Releases, Replays and Trains. There is one for an app in
// a process, so that the parts share its tokens, kept answers and waits.
type Client struct {
	appID  string
	key    *rsa.PrivateKey
	apiURL string
	http   *http.Client
	now    func() time.Time
	log    *slog.Logger

	// mintMu guards tokens and is not held during a request; asking is.
	mintMu sync.Mutex
	tokens map[string]installationToken
	asking keyedLock

	// person is the token of a person; a client with one uses no app.
	person string
	// sessions is the client of the session app, see UseSessionApp.
	sessions *Client
	// trainSteps is nil until UseTrainSteps.
	trainSteps func(ctx context.Context, repo string) (map[string]bool, error)

	mu sync.Mutex
	// bot is the login of the bot of the app, empty until it was read.
	bot     string
	cache   map[string]cached
	blocked map[string]time.Time
	counts  map[routeToken]*CallCount
	// releases holds the release checks of blocked issues, by Feature.
	releases map[string]release
	// missing holds what the requirements of blocked issues name in vain, with
	// the hash of the body that names it.
	missing map[requirement]string
}

type cached struct {
	etag string
	body []byte
	link string
}

type routeToken struct{ route, token string }

// CallCount counts the calls of one route with one token.
type CallCount struct {
	Route, Token       string
	Calls, NotModified int
}

// NewClient returns a client of the app.
func NewClient(opts ClientOptions) (*Client, error) {
	if opts.AppID == "" {
		return nil, errors.New("github: a client needs an app id")
	}
	key, err := parseKey(opts.Key)
	if err != nil {
		return nil, err
	}
	c := newClient(opts)
	c.appID, c.key = opts.AppID, key
	return c, nil
}

// NewPersonClient returns a client that reads and writes with the token of a
// person and never with an app. AppID and Key of the options are not used.
func NewPersonClient(token string, opts ClientOptions) (*Client, error) {
	if token == "" {
		return nil, errors.New("github: a client needs a token")
	}
	c := newClient(opts)
	c.person = token
	return c, nil
}

func newClient(opts ClientOptions) *Client {
	c := &Client{
		apiURL: strings.TrimSuffix(opts.APIURL, "/"),
		http:   opts.HTTP, now: opts.Now, log: opts.Logger,
		tokens: map[string]installationToken{}, cache: map[string]cached{},
		blocked: map[string]time.Time{}, counts: map[routeToken]*CallCount{},
		releases: map[string]release{}, missing: map[requirement]string{},
	}
	if c.apiURL == "" {
		c.apiURL = defaultAPIURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: httpTimeout}
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	return c
}

// request is one HTTP call. route is the template that names it in counts and
// errors.
type request struct {
	method, route, url       string
	body                     []byte
	bearer, tokenName, quota string
	// scope is what the token may write; scopeRead for a read.
	scope scope
	// uncached keeps the answer of a large read that is not repeated out of
	// the cache.
	uncached bool
}

type answer struct {
	body []byte
	link string
}

func (c *Client) send(ctx context.Context, r request) (answer, error) {
	c.mu.Lock()
	until := c.blocked[r.quota]
	held, have := c.cache[r.tokenName+" "+r.url]
	c.mu.Unlock()
	if c.now().Before(until) {
		return answer{}, &RateLimitError{Quota: r.quota, Reset: until}
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, bytes.NewReader(r.body))
	if err != nil {
		return answer{}, fmt.Errorf("github: %s %s: %w", r.method, r.route, err)
	}
	req.Header.Set("Authorization", "Bearer "+r.bearer)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "partition-dispatcher")
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	conditional := have && !r.uncached && r.method == http.MethodGet && r.tokenName != "app"
	if conditional {
		req.Header.Set("If-None-Match", held.etag)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.count(r, false)
		return answer{}, fmt.Errorf("github: %s %s: %w", r.method, r.route, err)
	}
	defer res.Body.Close()
	c.count(r, res.StatusCode == http.StatusNotModified)
	if res.StatusCode == http.StatusNotModified && conditional {
		return answer{body: held.body, link: held.link}, nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err == nil && len(body) > maxAnswer {
		err = errors.New("the answer is too large")
	}
	if err != nil {
		return answer{}, fmt.Errorf("github: %s %s: %w", r.method, r.route, err)
	}
	if limit := c.rateLimit(r, res, body); limit != nil {
		return answer{}, limit
	}
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return answer{}, fmt.Errorf("github: %s %s: %w", r.method, r.route, ErrNotFound)
	case res.StatusCode == http.StatusUnauthorized:
		return answer{}, fmt.Errorf("github: %s %s: %w", r.method, r.route, errUnauthorized)
	case res.StatusCode >= 300:
		return answer{}, &statusError{method: r.method, route: r.route, status: res.StatusCode, refusal: refusal(r, body)}
	}
	out := answer{body: body, link: res.Header.Get("Link")}
	if etag := res.Header.Get("ETag"); etag != "" && !r.uncached && r.method == http.MethodGet && r.tokenName != "app" {
		c.mu.Lock()
		c.cache[r.tokenName+" "+r.url] = cached{etag: etag, body: out.body, link: out.link}
		c.mu.Unlock()
	}
	return out, nil
}

var errUnauthorized = errors.New("HTTP 401")

// statusError is a refusal of GitHub that is none of the others.
type statusError struct {
	method, route, refusal string
	status                 int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("github: %s %s: HTTP %d%s", e.method, e.route, e.status, e.refusal)
}

// maxRefusal bounds the message of a refusal in an error.
const maxRefusal = 200

// refusal returns ": <message>" of a refused installation request, the reason
// GitHub gives, e.g. why a pull request cannot be merged. A request of the
// app itself gives none: its answers can hold a token.
func refusal(r request, body []byte) string {
	if r.tokenName == "app" {
		return ""
	}
	var answer struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.Message == "" {
		return ""
	}
	message := strings.Join(strings.Fields(answer.Message), " ")
	if runes := []rune(message); len(runes) > maxRefusal {
		message = string(runes[:maxRefusal]) + "…"
	}
	return ": " + message
}

// rateLimit turns a rate limit answer into an error and blocks its quota.
func (c *Client) rateLimit(r request, res *http.Response, body []byte) error {
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	var reset time.Time
	if seconds, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil {
		reset = c.now().Add(time.Duration(seconds) * time.Second)
	}
	if res.Header.Get("X-RateLimit-Remaining") == "0" {
		if epoch, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			if at := time.Unix(epoch, 0); at.After(reset) {
				reset = at
			}
		}
	}
	if reset.IsZero() {
		text := strings.ToLower(string(body))
		if res.StatusCode != http.StatusTooManyRequests && !strings.Contains(text, "rate limit") {
			return nil
		}
		reset = c.now().Add(secondaryWait)
	}
	return c.block(r.quota, reset)
}

func (c *Client) block(quota string, reset time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if reset.After(c.blocked[quota]) {
		c.blocked[quota] = reset
		c.log.Warn("GitHub rate limit", "quota", quota, "reset", reset.UTC().Format(time.RFC3339))
	}
	return &RateLimitError{Quota: quota, Reset: c.blocked[quota]}
}

func (c *Client) count(r request, notModified bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := routeToken{r.method + " " + r.route, r.tokenName}
	n := c.counts[key]
	if n == nil {
		n = &CallCount{Route: key.route, Token: key.token}
		c.counts[key] = n
	}
	n.Calls++
	if notModified {
		n.NotModified++
	}
}

// TakeCounts returns the counts since the last call and starts again.
func (c *Client) TakeCounts() []CallCount {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CallCount, 0, len(c.counts))
	for _, n := range c.counts {
		out = append(out, *n)
	}
	clear(c.counts)
	return out
}

// installation sends a request with the token of the repository, once more
// with a new token when GitHub refuses the held one.
func (c *Client) installation(ctx context.Context, repo, resource string, r request) (answer, error) {
	owner, _, _ := strings.Cut(strings.ToLower(repo), "/")
	if c.person != "" {
		r.tokenName, r.quota, r.bearer = "person", owner+"/"+resource, c.person
		return c.send(ctx, r)
	}
	r.tokenName, r.quota = "installation:"+tokenKey(repo, r.scope), owner+"/"+resource
	for attempt := 0; ; attempt++ {
		token, err := c.token(ctx, repo, r.scope)
		if err != nil {
			return answer{}, err
		}
		r.bearer = token
		a, err := c.send(ctx, r)
		if errors.Is(err, errUnauthorized) && attempt == 0 {
			c.forget(repo, r.scope)
			continue
		}
		// The permission may have been taken from the app since the token was
		// made. The next one is made anew, which finds that out.
		if err != nil && r.scope == scopeWorkflows {
			c.forget(repo, r.scope)
		}
		return a, err
	}
}

// get reads one resource of a repository. path follows /repos/<repo>, route is
// its template.
func (c *Client) get(ctx context.Context, repo, route, path string, out any) error {
	a, err := c.installation(ctx, repo, "core", request{
		method: http.MethodGet, route: "/repos/{repo}" + route, url: c.apiURL + "/repos/" + repo + path,
	})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(a.body, out); err != nil {
		return fmt.Errorf("github: /repos/{repo}%s: %w", route, err)
	}
	return nil
}

// post is write with POST.
func (c *Client) post(ctx context.Context, repo, route, path string, body any) error {
	return c.write(ctx, http.MethodPost, repo, route, path, body)
}

// write writes to a resource of a repository with the token that may write
// issues. path follows /repos/<repo>, route is its template.
func (c *Client) write(ctx context.Context, method, repo, route, path string, body any) error {
	_, err := c.writeAnswer(ctx, method, repo, route, path, body)
	return err
}

// writeAnswer is write and returns what GitHub answered.
func (c *Client) writeAnswer(ctx context.Context, method, repo, route, path string, body any) (answer, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return answer{}, err
	}
	return c.installation(ctx, repo, "core", request{
		method: method, route: "/repos/{repo}" + route, url: c.apiURL + "/repos/" + repo + path,
		body: data, scope: scopeIssues,
	})
}

// pages reads every page of a resource and hands each body to decode; uncached
// reads them without the cache.
func (c *Client) pages(ctx context.Context, repo, route, path string, uncached bool, decode func([]byte) error) error {
	next := c.apiURL + "/repos/" + repo + path
	for page := 0; next != ""; page++ {
		if page == maxPages {
			return fmt.Errorf("github: /repos/{repo}%s: more than %d pages", route, maxPages)
		}
		a, err := c.installation(ctx, repo, "core", request{
			method: http.MethodGet, route: "/repos/{repo}" + route, url: next, uncached: uncached,
		})
		if err != nil {
			return err
		}
		if err := decode(a.body); err != nil {
			return fmt.Errorf("github: /repos/{repo}%s: %w", route, err)
		}
		next = nextPage(a.link)
		// The token goes only to the API.
		if next != "" && !strings.HasPrefix(next, c.apiURL+"/") {
			return fmt.Errorf("github: /repos/{repo}%s: the next page is elsewhere", route)
		}
	}
	return nil
}

// list reads every page of an array.
func list[T any](ctx context.Context, c *Client, repo, route, path string) ([]T, error) {
	var all []T
	err := c.pages(ctx, repo, route, path, false, func(body []byte) error {
		var page []T
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		all = append(all, page...)
		return nil
	})
	return all, err
}

func nextPage(link string) string {
	for _, part := range strings.Split(link, ",") {
		url, rel, ok := strings.Cut(part, ";")
		if ok && strings.Contains(rel, `rel="next"`) {
			return strings.Trim(strings.TrimSpace(url), "<>")
		}
	}
	return ""
}

// graphqlError is an error GitHub answered in the result of a query.
type graphqlError struct{ name, kind, message string }

func (e *graphqlError) Error() string {
	return fmt.Sprintf("github: graphql %s: %s", e.name, e.message)
}

// refused reports that the login or its token may not do what was asked.
func (e *graphqlError) refused() bool {
	return e.kind == "FORBIDDEN" || e.kind == "INSUFFICIENT_SCOPES"
}

// graphql runs one query with the token of the repository.
func (c *Client) graphql(ctx context.Context, repo, name, query string, variables map[string]any, data any) error {
	return c.graphqlAs(ctx, scopeRead, repo, name, query, variables, data)
}

// graphqlAs is graphql with the token of a scope, for a mutation.
func (c *Client) graphqlAs(ctx context.Context, s scope, repo, name, query string, variables map[string]any, data any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	owner, _, _ := strings.Cut(strings.ToLower(repo), "/")
	a, err := c.installation(ctx, repo, "graphql", request{
		method: http.MethodPost, route: "/graphql:" + name, url: c.apiURL + "/graphql", body: body, scope: s,
	})
	if err != nil {
		return err
	}
	var result struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(a.body, &result); err != nil {
		return fmt.Errorf("github: graphql %s: %w", name, err)
	}
	if len(result.Errors) > 0 {
		if result.Errors[0].Type == "RATE_LIMITED" {
			return c.block(owner+"/graphql", c.now().Add(secondaryWait))
		}
		if result.Errors[0].Type == "NOT_FOUND" {
			return fmt.Errorf("github: graphql %s: %w", name, ErrNotFound)
		}
		return &graphqlError{name: name, kind: result.Errors[0].Type, message: result.Errors[0].Message}
	}
	return json.Unmarshal(result.Data, data)
}
