package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/store"
)

// Via is the path an observation came by.
type Via string

const (
	// ViaWebhook is a delivery, posted or read from the delivery log.
	ViaWebhook Via = "webhook"
	ViaReader  Via = "reader"
)

// Source turns the state of GitHub into events. The webhook endpoint and the
// reader share it, so both derive the same events with the same keys.
type Source struct {
	client *Client
	log    events.Log
	// list are the repositories of NewSource; current gives those the source
	// works with, see UseRepositories.
	list    []string
	current func() Repositories
	logger  *slog.Logger
	// pinax is nil with the REST reader, see UsePinax.
	pinax *Pinax
	// deliveries is nil without the delivery log, see UseDeliveries.
	deliveries *deliveryLog
	// labels gives the accept and skip labels of a repository, see UseLabels.
	labels func(repo string) config.Labels
	// base gives the base branch of a repository, see UseBases; nil lets a
	// pull request into any branch deliver an item.
	base func(repo string) string
	// planLabel gives the plan label of a repository, see UsePlanLabels.
	planLabel func(repo string) string
	// breakdownLabel gives the breakdown label of a repository, see
	// UseBreakdownLabels.
	breakdownLabel func(repo string) string
	// notFeatures are, by repository in lower case, the open issues with the
	// breakdown label that are no Feature.
	notFeatures map[string]map[int]bool

	// lastRead is when Reconcile last ended without an error.
	lastRead atomic.Pointer[time.Time]

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	counts map[Via]*SourceCount
	// releasers is nil until UseReleasers.
	releasers Releasers
	// items is nil until UseItems; reopened holds the items closed before
	// whose issue was seen open.
	items    Items
	reopened map[string]map[int]bool
	// open holds the pull requests of the last list of each repository.
	open map[string]map[int]bool
	// releases are the heads of each release pull request with a known answer
	// to whether it conflicts, see reconcileReleases.
	releases map[string]releaseHeads
	// pauses is nil until UsePauses.
	pauses Pauses
	// collecting is nil until UseCollecting.
	collecting func(ctx context.Context, repo string) ([]int, error)
	// due holds the repositories Wake named that no read has begun for since.
	due map[string]bool
	// blocked holds the issues that wait only for open blockers, read those
	// repositories whose items were read completely once. seen counts the
	// changes of blocked and held, see dropBlocked. held holds all issues with
	// the accept label that are not accepted, see HeldOf.
	held    map[string]map[int]heldIssue
	blocked map[string]map[int]blockedIssue
	read    map[string]bool
	seen    uint64
	// unreadable holds the repositories whose last read failed, by their name
	// in lower case, see noteRead.
	unreadable map[string]store.UnreadableRepo
	// changed are the repositories last given to KeepUnreadable, nil before.
	changed Repositories

	// woken tells Run that due is not empty.
	woken chan struct{}

	// unrecorded are the calls since the last record of them, which was at
	// recordedAt; recordEvery is RecordEvery, shorter in tests.
	unrecorded  map[routeToken]CallCount
	recordedAt  time.Time
	recordEvery time.Duration
	// handoverEvery is HandoverEvery, shorter in tests.
	handoverEvery time.Duration
}

// SourceCount counts the events of one path.
type SourceCount struct{ New, Duplicate int }

// NewSource returns the source of the repositories.
func NewSource(client *Client, log events.Log, repositories []string, logger *slog.Logger) (*Source, error) {
	if client == nil || log == nil {
		return nil, errors.New("github: a source needs a client and a log")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Source{
		client: client, log: log, logger: logger, list: repositories,
		locks:  map[string]*sync.Mutex{},
		counts: map[Via]*SourceCount{}, open: map[string]map[int]bool{}, reopened: map[string]map[int]bool{},
		releases: map[string]releaseHeads{},
		due:      map[string]bool{}, woken: make(chan struct{}, 1), recordEvery: RecordEvery,
		handoverEvery: HandoverEvery,
		blocked:       map[string]map[int]blockedIssue{}, held: map[string]map[int]heldIssue{}, read: map[string]bool{},
		unreadable:  map[string]store.UnreadableRepo{},
		labels:      func(string) config.Labels { return config.DefaultLabels() },
		planLabel:   func(string) string { return "" },
		notFeatures: map[string]map[int]bool{},
	}
	s.current = func() Repositories { return fixed{s} }
	return s, nil
}

// UseLabels makes the source judge the issues of each repository by the labels
// of returns, instead of config.DefaultLabels. It is called before the first
// observation.
func (s *Source) UseLabels(of func(repo string) config.Labels) {
	s.labels = of
}

// UseBases makes only a pull request into the base branch of returns for its
// repository deliver an item. It is called before the first observation.
func (s *Source) UseBases(of func(repo string) string) {
	s.base = of
}

// UsePlanLabels makes an open issue with the label of returns for its
// repository ask for a plan; an empty label asks for none. It is called before
// the first observation.
func (s *Source) UsePlanLabels(of func(repo string) string) {
	s.planLabel = of
}

// UseBreakdownLabels makes an open Feature with the label of returns for its
// repository ask for a breakdown; an empty label asks for none. It is called
// before the first observation.
func (s *Source) UseBreakdownLabels(of func(repo string) string) {
	s.breakdownLabel = of
}

// Items is what a source asks the store about the items; *store.Store is one.
type Items interface {
	// WatchedItems returns the numbers of the items of a repository whose
	// issue a close still matters for.
	WatchedItems(ctx context.Context, repo string) ([]int, error)
	// ItemBase returns the base branch an item was accepted with; empty when
	// none is stored.
	ItemBase(ctx context.Context, item store.ItemRef) (string, error)
	// HandoverPulls returns the pull requests of the handed-over items.
	HandoverPulls(ctx context.Context) ([]store.ItemPull, error)
}

// UseItems makes the reader watch the issues of the watched items until it has
// seen them closed, also those whose acceptance was withdrawn before, and
// makes a pull request deliver an item by the base the item was accepted with,
// also after the base of its repository has changed. Run reads the pull
// requests of the handed-over items every HandoverEvery. It is called before
// the first observation.
func (s *Source) UseItems(items Items) {
	s.items = items
}

// UseCollecting makes the source read the comments of the open collecting
// issues of refine runs, whose numbers of returns for a repository, at each
// read and webhook. It is called before the first observation.
func (s *Source) UseCollecting(of func(ctx context.Context, repo string) ([]int, error)) {
	s.collecting = of
}

// lock serializes the reads and appends of one item or pull request, so an
// older snapshot never overtakes a newer one. A withdrawal cannot be taken
// back: only a new acceptance follows it.
func (s *Source) lock(repo string, number int) func() {
	key := repo + "#" + strconv.Itoa(number)
	s.mu.Lock()
	m := s.locks[key]
	if m == nil {
		m = &sync.Mutex{}
		s.locks[key] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

func (s *Source) emit(ctx context.Context, via Via, typ, key string, item *store.ItemRef, payload any) error {
	_, err := s.emitAt(ctx, via, typ, key, item, payload)
	return err
}

// emitAt is emit and returns the position of the event.
func (s *Source) emitAt(ctx context.Context, via Via, typ, key string, item *store.ItemRef, payload any) (int64, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	position, duplicate, err := s.log.AppendEvent(ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: key, Type: typ, Item: item, Payload: data,
	})
	if err != nil {
		return 0, fmt.Errorf("github: append %s: %w", key, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.counts[via]
	if n == nil {
		n = &SourceCount{}
		s.counts[via] = n
	}
	if duplicate {
		n.Duplicate++
	} else {
		n.New++
		log := s.logger
		if item != nil {
			log = logs.Context(log, slog.String("repo", item.Repo), slog.String("item", item.String()))
		}
		log.Info("event", "type", typ, "key", key, "via", string(via))
	}
	return position, nil
}

// TakeCounts returns the counts since the last call and starts again.
func (s *Source) TakeCounts() map[Via]SourceCount {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[Via]SourceCount{}
	for via, n := range s.counts {
		out[via] = *n
	}
	clear(s.counts)
	return out
}

// acceptance is the last thing the log says about the acceptance of an item.
type acceptance struct {
	// standing says that it is accepted; hash and key are those of the
	// acceptance then.
	standing  bool
	hash, key string
	// withdrawal is the position of the withdrawal when it is not.
	withdrawal int64
}

// acceptances returns the last acceptance or withdrawal of each item.
func (s *Source) acceptances(ctx context.Context, repo string) (map[int]acceptance, error) {
	latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.ItemAccepted, events.ItemWithdrawn)
	if err != nil {
		return nil, err
	}
	out := map[int]acceptance{}
	for number, ev := range latest {
		if ev.Type != events.ItemAccepted {
			out[number] = acceptance{withdrawal: ev.Position}
			continue
		}
		var payload events.Item
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return nil, fmt.Errorf("github: event %s: %w", ev.Key, err)
		}
		out[number] = acceptance{standing: true, hash: payload.BodySHA256, key: ev.Key}
	}
	return out, nil
}

// released asks the log for the releases of an issue. A failed read is an
// error, never "no release".
func (s *Source) released(ctx context.Context, repo string, number int) releases {
	return func(bodySHA256 string) (bool, error) {
		key := events.ReleaseKey(repo, number, bodySHA256)
		ev, err := s.log.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil {
			return false, fmt.Errorf("github: the release %s: %w", key, err)
		}
		return ev != nil && ev.Type == events.IssueReleased, nil
	}
}

// observeAsked appends what an issue asks for beside its delivery: the answers
// of a collecting issue, a plan, a breakdown and a refine run.
func (s *Source) observeAsked(ctx context.Context, via Via, repo string, number int, i issue) error {
	for _, observe := range []func(context.Context, Via, string, int, issue) error{
		s.observeAnswers, s.observePlan, s.observeBreakdown, s.observeRefine,
	} {
		if err := observe(ctx, via, repo, number, i); err != nil {
			return err
		}
	}
	return nil
}

// ObserveItem reads an issue and appends what follows: item.withdrawn when a
// standing acceptance no longer holds (closed, accept label gone, a skip label,
// mark no longer for the body), item.closed when the issue of an accepted or
// withdrawn item is closed, item.accepted when the mark holds and nothing holds it back. An
// issue its kind of work refuses is not accepted and gets one comment. A
// blocker that appears after the acceptance does not withdraw it. An issue that
// only open blockers hold back appends nothing and is listed by Blocked. An
// open issue with the accept label that is not accepted is listed by HeldOf
// with the first reason.
func (s *Source) ObserveItem(ctx context.Context, via Via, repo string, number int) error {
	ctx, set := s.pin(ctx)
	defer s.lock(repo, number)()
	i, err := s.client.issue(ctx, repo, number)
	gone := errors.Is(err, ErrNotFound)
	if err != nil && !gone {
		return err
	}
	// A transferred issue answers from another repository.
	gone = gone || (i.repo() != "" && !strings.EqualFold(i.repo(), repo))
	if !gone && i.PullRequest != nil {
		return nil
	}
	if !gone {
		if err := s.observeAsked(ctx, via, repo, number, i); err != nil {
			return err
		}
	}
	// A closed issue has no priority any more, accepted or not.
	if !gone && i.State == "closed" {
		if p, ok := s.priorities(); ok {
			if err := p.EndPriority(ctx, store.ItemRef{Repo: repo, Number: number}, store.EndClosed); err != nil {
				return err
			}
		}
	}
	all, err := s.acceptances(ctx, repo)
	if err != nil {
		return err
	}
	last := all[number]
	current := bodyHash(i.Body)
	labels := set.Labels(repo)
	// A candidate waits for a person when it is not accepted; one a refine run
	// collects is held by partition itself.
	candidate := !gone && i.State == "open" && slices.ContainsFunc(labels.Accepts(), i.hasLabel) && !i.hasLabel(config.RefinementLabel)
	ready, reason := candidate, ""
	var counted comment
	if candidate && slices.ContainsFunc(labels.Skip, i.hasLabel) {
		ready, reason = false, store.IntakeSkipped
	}
	if ready {
		marked, by, err := s.client.markBy(ctx, repo, number, s.released(ctx, repo, number))
		counted = by
		if err != nil {
			return err
		}
		switch marked {
		case current:
		case "":
			ready, reason = false, store.IntakeNoMark
		default:
			ready, reason = false, store.IntakeMarkOutdated
		}
	}
	// An acceptance that stands for this text is not judged again: a label set
	// later changes nothing.
	refusal := ""
	if ready && !(last.standing && last.hash == current) {
		if refusal, err = s.refusal(ctx, set, store.ItemRef{Repo: repo, Number: number}, i); err != nil {
			return err
		}
		if refusal != "" {
			ready, reason = false, store.IntakeKind
		}
	}
	item := &store.ItemRef{Repo: repo, Number: number}
	if last.standing && (!ready || last.hash != current) {
		last.withdrawal, err = s.emitAt(ctx, via, events.ItemWithdrawn, events.WithdrawalOf(last.key), item,
			events.Item{Number: number, BodySHA256: last.hash})
		if err != nil {
			return err
		}
	}
	if !gone && i.State == "closed" && i.ClosedAt != nil && (last.standing || last.withdrawal != 0) {
		if err := s.emit(ctx, via, events.ItemClosed, events.IssueClosedKey(repo, number, *i.ClosedAt), item,
			events.Closed{Number: number, Reason: i.StateReason, ClosedAt: i.ClosedAt.UTC()}); err != nil {
			return err
		}
	}
	if !ready || (last.standing && last.hash == current) {
		s.unblock(ctx, repo, number)
		if reason != "" && set.Accepting(repo) {
			s.hold(ctx, repo, number, i, reason)
		} else {
			s.unhold(ctx, repo, number)
		}
		if refusal != "" && set.Accepting(repo) {
			return s.client.sayRefused(ctx, repo, number, current, refusal)
		}
		return nil
	}
	if !set.Accepting(repo) {
		s.unblock(ctx, repo, number)
		s.unhold(ctx, repo, number)
		return nil
	}
	blockers, err := s.client.openBlockers(ctx, repo, number)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return s.observeBlocked(ctx, repo, i, number, blockers)
	}
	if p, ok := s.priorities(); ok {
		if err := p.ForgetBlockers(ctx, store.ItemRef{Repo: repo, Number: number}); err != nil {
			return err
		}
	}
	met, err := s.client.requiresMet(ctx, repo, i)
	if err != nil {
		return err
	}
	if !met {
		s.unblock(ctx, repo, number)
		s.hold(ctx, repo, number, i, store.IntakeRequires)
		return nil
	}
	// The number only orders the queue: a failed read does not hold the item
	// back, but a rate limit stops the read as everywhere.
	waiting, err := s.client.waiting(ctx, repo, i)
	var limit *RateLimitError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &limit):
		return limit
	case err != nil:
		s.logger.Warn("counting the issues that wait failed", "item", item.String(), "waiting", waiting, "error", err)
	}
	key := events.AcceptedKey(repo, number, current)
	if last.withdrawal != 0 {
		key = events.AcceptedAgainKey(repo, number, current, last.withdrawal)
	}
	if err := s.emitAccepted(ctx, via, set, key, item, i, counted, waiting); err != nil {
		return err
	}
	// Only now: the dispatcher reads this list, and an issue that left it
	// before its acceptance was appended would look as if nobody released it.
	s.unblock(ctx, repo, number)
	s.unhold(ctx, repo, number)
	return nil
}

// emitAccepted appends item.accepted of the issue i, whose counting mark is
// mark, with who released its text.
func (s *Source) emitAccepted(ctx context.Context, via Via, set Repositories, key string, item *store.ItemRef,
	i issue, mark comment, waiting int,
) error {
	accepted := events.Item{
		Number: item.Number, BodySHA256: bodyHash(i.Body), Title: i.Title, RequiredTags: i.requiredTags(), Labels: i.labelNames(),
		Waiting: waiting, Paths: parseTouches(i.Body), CostLimitUSD: parseCostLimit(i.Body),
		Tier: parseTier(i.Body),
	}
	if err := s.releaser(ctx, set, item.Repo, accepted.BodySHA256, mark, &accepted); err != nil {
		return err
	}
	return s.emit(ctx, via, events.ItemAccepted, key, item, accepted)
}

// pull is a pull request as REST and the webhooks show it.
type pull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Body   string `json:"body"`
	Merged bool   `json:"merged"`
	// MergedAt is set in lists, which have no merged.
	MergedAt *string `json:"merged_at"`
	Head     struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
		// Repo is set in lists and deliveries of GitHub.
		Repo *struct {
			DefaultBranch string `json:"default_branch"`
		} `json:"repo"`
	} `json:"base"`
	// User is who opened the pull request.
	User *struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

var (
	closes   = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?[ \t]+#([1-9]\d*)`)
	branchOf = regexp.MustCompile(`^[a-z]+/([1-9]\d*)-`)
	// taskBranch is the branch of a task's session, agent/task-<n>.
	taskBranch = regexp.MustCompile(`^agent/task-[1-9]\d*$`)
)

func (p pull) fork(repo string) bool {
	return p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, repo)
}

// itemOf is the item of a pull request, what pull.item finds: none when its
// base is not the one the item was accepted with or, for an item without a
// stored one, that of the repository, as with a release pull request.
func (s *Source) itemOf(ctx context.Context, repo string, p pull) (*store.ItemRef, error) {
	item, err := s.client.itemByAuthor(ctx, repo, p)
	if err != nil || item == nil {
		return nil, err
	}
	_, set := s.pin(ctx)
	base := set.Base(repo)
	if s.items != nil {
		accepted, err := s.items.ItemBase(ctx, *item)
		if err != nil {
			return nil, fmt.Errorf("github: the base of %s: %w", item, err)
		}
		if accepted != "" {
			base = accepted
		}
	}
	if base != "" && p.Base.Ref != base {
		return nil, nil
	}
	return item, nil
}

// itemByAuthor is pull.item, and with a session app says which bot may deliver:
// the session app, by the branch alone whatever the body says, and the app of
// the client, as before. A pull request of another bot delivers none.
func (c *Client) itemByAuthor(ctx context.Context, repo string, p pull) (*store.ItemRef, error) {
	item := p.item(repo)
	if c.sessions == nil || p.User == nil || p.User.Type != events.AuthorBot {
		return item, nil
	}
	session, err := c.sessions.botLogin(ctx)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(p.User.Login, session) {
		p.Body = ""
		return p.item(repo), nil
	}
	if item == nil {
		return nil, nil
	}
	own, err := c.own(ctx, &author{Login: p.User.Login, Type: p.User.Type}, nil)
	if err != nil || !own {
		return nil, err
	}
	return item, nil
}

// item is the item a pull request delivers: Closes #<n> in its body or a
// branch <type>/<n>-<slug>. A head of another repository delivers none: anyone
// can open one and write its body. Neither does the branch of a task, whatever
// the body says: a person merges its pull request, and no flow takes it.
func (p pull) item(repo string) *store.ItemRef {
	if p.fork(repo) || taskBranch.MatchString(p.Head.Ref) {
		return nil
	}
	m := closes.FindStringSubmatch(p.Body)
	if m == nil {
		m = branchOf.FindStringSubmatch(p.Head.Ref)
	}
	if m == nil {
		return nil
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &store.ItemRef{Repo: repo, Number: n}
}

func (p pull) payload(repo string) events.Pull {
	out := events.Pull{Pull: p.Number, Head: p.Head.SHA, HeadRef: p.Head.Ref, BaseRef: p.Base.Ref, Fork: p.fork(repo)}
	if p.User != nil {
		out.Author, out.AuthorType = p.User.Login, p.User.Type
	}
	return out
}

// heads returns the last head event of each pull request.
func (s *Source) heads(ctx context.Context, repo string) (map[int]store.Event, error) {
	return s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.PullOpened, events.PullHeadChanged)
}

// observePull reads a pull request and appends its head, or how it ended. A
// delivery may be old: its payload would set the head back to one before.
func (s *Source) observePull(ctx context.Context, via Via, repo string, number int) error {
	defer s.lock(repo, number)()
	return s.appendPull(ctx, via, repo, number)
}

// appendPull is observePull with the lock of the pull request held.
func (s *Source) appendPull(ctx context.Context, via Via, repo string, number int) error {
	var p pull
	err := s.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(number), &p)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	case p.Number != number || p.Head.SHA == "":
		return errors.New("github: a pull request needs a number and a head")
	case p.State == "closed":
		return s.appendClosed(ctx, via, repo, p)
	}
	return s.appendHead(ctx, via, repo, p)
}

// observeHead appends the head of an open pull request: pull_request.opened
// for the first one the log sees, else pull_request.head_changed.
func (s *Source) observeHead(ctx context.Context, via Via, repo string, p pull) error {
	if p.Number <= 0 || p.Head.SHA == "" {
		return errors.New("github: a pull request needs a number and a head")
	}
	defer s.lock(repo, p.Number)()
	return s.appendHead(ctx, via, repo, p)
}

// appendHead is observeHead with the lock of the pull request held.
func (s *Source) appendHead(ctx context.Context, via Via, repo string, p pull) error {
	heads, err := s.heads(ctx, repo)
	if err != nil {
		return err
	}
	typ := events.PullOpened
	if _, seen := heads[p.Number]; seen {
		typ = events.PullHeadChanged
	}
	item, err := s.itemOf(ctx, repo, p)
	if err != nil {
		return err
	}
	return s.emit(ctx, via, typ, events.HeadKey(repo, p.Number, p.Head.SHA), item, p.payload(repo))
}

func (s *Source) observeClosed(ctx context.Context, via Via, repo string, p pull) error {
	if p.Number <= 0 || p.Head.SHA == "" {
		return errors.New("github: a pull request needs a number and a head")
	}
	defer s.lock(repo, p.Number)()
	return s.appendClosed(ctx, via, repo, p)
}

// appendClosed is observeClosed with the lock of the pull request held.
func (s *Source) appendClosed(ctx context.Context, via Via, repo string, p pull) error {
	item, err := s.itemOf(ctx, repo, p)
	if err != nil {
		return err
	}
	if p.Merged || p.MergedAt != nil {
		return s.emit(ctx, via, events.PullMerged, events.MergedKey(repo, p.Number), item, p.payload(repo))
	}
	return s.emit(ctx, via, events.PullClosed, events.ClosedKey(repo, p.Number, p.Head.SHA), item, p.payload(repo))
}

// passing are the conclusions of a check suite that do not fail it.
var passing = map[string]bool{"success": true, "neutral": true, "skipped": true}

// observeChecks appends checks.completed once every check suite of the head
// with check runs has completed. A suite without runs never completes: GitHub
// creates one for every app that may write checks. For the pull request of an
// item in a repository whose merges wait only for the required checks, success
// is appended once those have passed, see requiredPassed, and not before.
func (s *Source) observeChecks(ctx context.Context, via Via, repo string, number int, head string) error {
	defer s.lock(repo, number)()
	type suite struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Runs       int    `json:"latest_check_runs_count"`
	}
	var suites []suite
	err := s.client.pages(ctx, repo, "/commits/{sha}/check-suites", "/commits/"+head+"/check-suites?per_page=100",
		false, func(body []byte) error {
			var page struct {
				Suites []suite `json:"check_suites"`
			}
			err := json.Unmarshal(body, &page)
			suites = append(suites, page.Suites...)
			return err
		})
	if err != nil {
		return err
	}
	ran, running, conclusion := false, false, events.ConclusionSuccess
	for _, su := range suites {
		switch {
		case su.Runs == 0:
		case su.Status != "completed":
			running = true
		default:
			ran = true
			if !passing[su.Conclusion] {
				conclusion = events.ConclusionFailure
			}
		}
	}
	_, set := s.pin(ctx)
	requiredOnly := set.RequiredChecksOnly(repo) && conclusion == events.ConclusionSuccess
	if !ran || (running && !requiredOnly) {
		return nil
	}
	heads, err := s.heads(ctx, repo)
	if err != nil {
		return err
	}
	// The event names the item of its pull request and is written once, so the
	// pull request comes first, also when its delivery failed or is not read.
	if _, seen := heads[number]; !seen {
		if err := s.appendPull(ctx, via, repo, number); err != nil {
			return err
		}
		if heads, err = s.heads(ctx, repo); err != nil {
			return err
		}
		if _, seen := heads[number]; !seen {
			return nil
		}
	}
	if requiredOnly && heads[number].Item != nil {
		if passed, err := s.requiredPassed(ctx, repo, number, head, running); err != nil || !passed {
			return err
		}
	} else if running {
		return nil
	}
	checks := events.Checks{Pull: number, Head: head, Conclusion: conclusion}
	// The names only say more about a failure: a failed read does not hold the
	// event back, but a rate limit stops the read as everywhere.
	var limit *RateLimitError
	if conclusion == events.ConclusionFailure {
		checks.Failed, err = s.client.failedChecks(ctx, repo, head)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &limit):
		case err != nil:
			s.logger.Warn("reading the failed checks failed", "repo", repo, "head", head, "error", err)
		}
	}
	item := heads[number].Item
	if err := s.emit(ctx, via, events.ChecksCompleted, events.ChecksKey(repo, number, head, conclusion),
		item, checks); err != nil {
		return err
	}
	if limit != nil {
		return limit
	}
	// A check that failed and runs again has not passed yet.
	if conclusion != events.ConclusionSuccess || running {
		return nil
	}
	return s.observeFlaky(ctx, via, repo, number, head, item)
}

// requiredPassed reports whether the required checks of the head have passed and
// no other one has failed, as the merge judges them: a success the merge does
// not see yet would not be told again. Nothing is read when the log has the
// success already; while a check still runs there is nothing to say then.
func (s *Source) requiredPassed(ctx context.Context, repo string, number int, head string, running bool) (bool, error) {
	logged, err := s.log.EventByKey(ctx, events.SourceGitHub, events.ChecksKey(repo, number, head, events.ConclusionSuccess))
	if err != nil || logged != nil {
		return logged != nil && !running, err
	}
	conclusion, err := s.client.RequiredChecks(ctx, repo, number, head)
	return conclusion == events.ConclusionSuccess, err
}

// observeFlaky appends check.flaky for each check the log says failed on the
// head that has passed now.
func (s *Source) observeFlaky(ctx context.Context, via Via, repo string, number int, head string, item *store.ItemRef) error {
	failure, err := s.log.EventByKey(ctx, events.SourceGitHub,
		events.ChecksKey(repo, number, head, events.ConclusionFailure))
	if err != nil || failure == nil {
		return err
	}
	var checks events.Checks
	if err := json.Unmarshal(failure.Payload, &checks); err != nil {
		return fmt.Errorf("github: event %s: %w", failure.Key, err)
	}
	for _, c := range checks.Failed {
		flaky := events.FlakyCheck{
			Repo: repo, Check: c.Name, URL: c.URL, Commit: head, Pull: number, FailedAt: failure.Time.UTC(),
		}
		if item != nil {
			flaky.Item = item.Number
		}
		if err := s.emit(ctx, via, events.CheckFlaky, events.FlakyKey(repo, head, c.Name), nil, flaky); err != nil {
			return err
		}
	}
	return nil
}
