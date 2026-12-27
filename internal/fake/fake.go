// Package fake holds a tracker and a code host in memory, so the dispatcher
// and its flows run end to end in tests without GitHub (ADR 0004). Both write
// the events GitHub would give, with the same types and keys, to an event log.
package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func appendEvent(ctx context.Context, log events.Log, typ, key string, item *store.ItemRef, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = log.AppendEvent(ctx, store.NewEvent{Source: events.SourceGitHub, Key: key, Type: typ, Item: item, Payload: data})
	return err
}

// RequestPlan appends plan.requested for an issue with the plan label: text
// stands for its title and text, labelEvent for the event that set the label.
// The same pair is one request.
func (t *Tracker) RequestPlan(ctx context.Context, item store.ItemRef, text string, labelEvent int64) error {
	return appendEvent(ctx, t.log, events.PlanRequested, events.PlanKey(item.Repo, item.Number, text, labelEvent, 0), nil,
		events.Plan{Repo: item.Repo, Issue: item.Number, Label: config.DefaultPlanLabel, TextSHA256: text, LabelEvent: labelEvent})
}

// RemovePlanLabel records the removal of a plan label.
func (t *Tracker) RemovePlanLabel(_ context.Context, item store.ItemRef, label, _ string) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return false, t.fail
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteUnplan, Text: label})
	return true, nil
}

// Kinds of a Write.
const (
	WriteHandover = "handover"
	WriteMirror   = "mirror"
	WriteResume   = "resume"
	WriteMark     = "mark"
	WriteClose    = "close"
	// WriteUnplan is the removal of a plan label; the text is the label.
	WriteUnplan = "unplan"
	// WriteFlakyIssue and WriteFlakyComment are those of a flaky check; the
	// item is the issue, the text the check and its commits.
	WriteFlakyIssue   = "flaky_issue"
	WriteFlakyComment = "flaky_comment"
	WriteReport       = "report"
)

// Write is one write to the tracker.
type Write struct {
	Item store.ItemRef
	Kind string
	// Text is the reason of a handover, the step of a mirror or the pull
	// request of a close, "#12".
	Text string
}

// Tracker accepts items and records the writes of the dispatcher.
type Tracker struct {
	log events.Log

	mu     sync.Mutex
	writes []Write
	// comments are those of the proposals, by number.
	comments map[int][]string
	labels   map[store.ItemRef][]string
	closed   map[store.ItemRef]bool
	// waiting maps an item to the open one that blocks it.
	waiting map[store.ItemRef]store.ItemRef
	// flaky holds the open issue of each check of a repository.
	flaky map[string]*flakyIssue
	// flakyWait, when set, holds a comment back until then.
	flakyWait time.Time
	// dependency holds the issue of each dependency update pull request.
	dependency     map[string]*dependencyIssue
	dependencyWait time.Time
	closedIssues   map[int]bool
	notDependency  map[string]bool
	// alerts is what a read of the alerts of a repository answers.
	alerts      map[string]events.DependencyAlerts
	alertReads  map[string]int
	alertIssues map[string][]alertsIssue
	proposals   []Proposal
	// accepted holds the key of the standing acceptance, withdrawal the
	// position of the withdrawal after it.
	accepted map[store.ItemRef]string
	// private are the repositories that are not public, reports the comment
	// of the report of each item.
	private    map[string]bool
	reports    map[store.ItemRef]string
	withdrawal map[store.ItemRef]int64
	fail       error
	// The code scanning alerts and their issues.
	scanning map[string]events.CodeScanningAlerts
	// The secret scanning alerts and how often they were read.
	secrets        map[string]events.SecretScanningAlerts
	secretReads    map[string]int
	scanningReads  map[string]int
	scanningIssues map[string][]events.CodeScanningIssue
}

// NewTracker returns a tracker that appends to the log.
func NewTracker(log events.Log) *Tracker {
	return &Tracker{flaky: map[string]*flakyIssue{}, dependency: map[string]*dependencyIssue{},
		closedIssues: map[int]bool{}, notDependency: map[string]bool{}, log: log, labels: map[store.ItemRef][]string{},
		alerts: map[string]events.DependencyAlerts{}, scanning: map[string]events.CodeScanningAlerts{},
		secrets: map[string]events.SecretScanningAlerts{}, secretReads: map[string]int{},
		scanningReads: map[string]int{}, scanningIssues: map[string][]events.CodeScanningIssue{}, alertReads: map[string]int{}, alertIssues: map[string][]alertsIssue{},
		closed: map[store.ItemRef]bool{}, private: map[string]bool{}, reports: map[store.ItemRef]string{}, waiting: map[store.ItemRef]store.ItemRef{},
		accepted: map[store.ItemRef]string{}, withdrawal: map[store.ItemRef]int64{}}
}

// Accept appends item.accepted for the item with its required tags.
func (t *Tracker) Accept(ctx context.Context, item store.ItemRef, tags ...string) error {
	return t.AcceptLabeled(ctx, item, nil, tags...)
}

// AcceptLabeled appends item.accepted for the item with its labels and its
// required tags.
func (t *Tracker) AcceptLabeled(ctx context.Context, item store.ItemRef, labels []string, tags ...string) error {
	return t.accept(ctx, item, events.Item{RequiredTags: tags, Labels: labels})
}

// AcceptLimited is Accept with a cost limit line of the issue.
func (t *Tracker) AcceptLimited(ctx context.Context, item store.ItemRef, usd float64) error {
	return t.accept(ctx, item, events.Item{CostLimitUSD: usd})
}

// AcceptTitled appends item.accepted for the item with the title of its issue
// and its required tags.
func (t *Tracker) AcceptTitled(ctx context.Context, item store.ItemRef, title string, tags ...string) error {
	return t.accept(ctx, item, events.Item{Title: title, RequiredTags: tags})
}

// AcceptWaiting appends item.accepted for an item that so many issues wait for.
func (t *Tracker) AcceptWaiting(ctx context.Context, item store.ItemRef, waiting int) error {
	return t.accept(ctx, item, events.Item{Waiting: waiting})
}

// AcceptTouching appends item.accepted for an item whose issue names the paths.
func (t *Tracker) AcceptTouching(ctx context.Context, item store.ItemRef, paths ...string) error {
	return t.accept(ctx, item, events.Item{Paths: paths})
}

func (t *Tracker) accept(ctx context.Context, item store.ItemRef, payload events.Item) error {
	hash := "fake-" + strconv.Itoa(item.Number)
	key := events.AcceptedKey(item.Repo, item.Number, hash)
	t.mu.Lock()
	if at := t.withdrawal[item]; at != 0 {
		key = events.AcceptedAgainKey(item.Repo, item.Number, hash, at)
	}
	t.accepted[item] = key
	t.mu.Unlock()
	payload.Number, payload.BodySHA256 = item.Number, hash
	return appendEvent(ctx, t.log, events.ItemAccepted, key, &item, payload)
}

// Block makes the item wait for the blocker: Read accepts it once the blocker
// is closed.
func (t *Tracker) Block(item, blocker store.ItemRef) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waiting[item] = blocker
}

// Read is one read of a repository by the reader: it accepts the items that
// waited for one that is closed now.
func (t *Tracker) Read(ctx context.Context, repo string) error {
	t.mu.Lock()
	var free []store.ItemRef
	for item, blocker := range t.waiting {
		if item.Repo == repo && t.closed[blocker] {
			free = append(free, item)
			delete(t.waiting, item)
		}
	}
	t.mu.Unlock()
	for _, item := range free {
		if err := t.Accept(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

// CloseByHand closes the issue of an item as a person does.
func (t *Tracker) CloseByHand(item store.ItemRef) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed[item] = true
}

// Withdraw appends item.withdrawn for the standing acceptance of the item.
func (t *Tracker) Withdraw(ctx context.Context, item store.ItemRef) error {
	payload, err := json.Marshal(events.Item{Number: item.Number, BodySHA256: "fake-" + strconv.Itoa(item.Number)})
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	position, _, err := t.log.AppendEvent(ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.WithdrawalOf(t.accepted[item]), Type: events.ItemWithdrawn, Item: &item, Payload: payload,
	})
	t.withdrawal[item] = position
	return err
}

// Fail makes every write fail with err until it is called with nil.
func (t *Tracker) Fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fail = err
}

// Handover adds the label agent:handover and records the reason.
func (t *Tracker) Handover(_ context.Context, item store.ItemRef, reason string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	if !slices.Contains(t.labels[item], "agent:handover") {
		t.labels[item] = append(t.labels[item], "agent:handover")
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteHandover, Text: reason})
	return nil
}

// Mark adds the label agent:handover, without a comment.
func (t *Tracker) Mark(_ context.Context, item store.ItemRef) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	if !slices.Contains(t.labels[item], "agent:handover") {
		t.labels[item] = append(t.labels[item], "agent:handover")
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteMark})
	return nil
}

// Resume removes the label agent:handover.
func (t *Tracker) Resume(_ context.Context, item store.ItemRef) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	t.labels[item] = slices.DeleteFunc(t.labels[item], func(l string) bool { return l == "agent:handover" })
	t.writes = append(t.writes, Write{Item: item, Kind: WriteResume})
	return nil
}

// Close closes the issue and records the pull request. One that is closed
// already is left alone.
func (t *Tracker) Close(_ context.Context, item store.ItemRef, pull int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	if !t.closed[item] {
		t.closed[item] = true
		t.writes = append(t.writes, Write{Item: item, Kind: WriteClose, Text: "#" + strconv.Itoa(pull)})
	}
	return nil
}

// Private makes a repository a private one; every other is public.
func (t *Tracker) Private(repo string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.private[repo] = true
}

// ReportComment is the comment of the report of an item, empty for none.
func (t *Tracker) ReportComment(item store.ItemRef) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reports[item]
}

// PublishReport keeps one comment per item and closes the issue unless the
// report is withheld.
func (t *Tracker) PublishReport(_ context.Context, item store.ItemRef, report protocol.Report) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return false, t.fail
	}
	withheld := report.HasSecurity() && !t.private[item.Repo]
	t.reports[item] = report.Comment(withheld)
	t.writes = append(t.writes, Write{Item: item, Kind: WriteReport})
	if !withheld {
		t.closed[item] = true
	}
	return withheld, nil
}

type flakyIssue struct {
	number  int
	commits map[string]bool
}

// ReportFlaky keeps one open issue per check, which names each commit once.
func (t *Tracker) ReportFlaky(_ context.Context, repo, check string, cases []events.FlakyCheck, create bool) (events.FlakyIssue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var none events.FlakyIssue
	if t.fail != nil {
		return none, t.fail
	}
	key := repo + "/" + check
	issue, kind := t.flaky[key], WriteFlakyComment
	if issue == nil {
		if !create {
			return none, nil
		}
		issue, kind = &flakyIssue{number: 100 + len(t.flaky), commits: map[string]bool{}}, WriteFlakyIssue
	}
	var commits []string
	for _, c := range cases {
		if !issue.commits[c.Commit] {
			commits = append(commits, c.Commit)
		}
	}
	found := events.FlakyIssue{Number: issue.number}
	if len(commits) == 0 {
		return found, nil
	}
	if kind == WriteFlakyComment && !t.flakyWait.IsZero() {
		found.Wait = t.flakyWait
		return found, nil
	}
	for _, c := range commits {
		issue.commits[c] = true
	}
	t.flaky[key] = issue
	t.writes = append(t.writes, Write{Item: store.ItemRef{Repo: repo, Number: issue.number}, Kind: kind,
		Text: check + " " + strings.Join(commits, " ")})
	return found, nil
}

// HoldFlakyComments makes ReportFlaky ask to wait until then before it
// comments; the zero time ends that.
func (t *Tracker) HoldFlakyComments(until time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flakyWait = until
}

// Mirror records the step as the status of the item.
func (t *Tracker) Mirror(_ context.Context, item store.ItemRef, step string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteMirror, Text: step})
	return nil
}

// Writes returns the writes so far, in order.
func (t *Tracker) Writes() []Write {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.writes)
}

// Labels returns the labels the dispatcher added to an item.
func (t *Tracker) Labels(item store.ItemRef) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.labels[item])
}

// pull is a pull request of the code host.
type pull struct {
	// failed names the checks that failed, see FailedChecks.
	failed []string
	// body is what SetPull set; SetPull and SetFiles set files.
	body  string
	files []string
	gone  []string
	// title and commits are those of OpenPull.
	title   string
	commits []string
	item    store.ItemRef
	head    string
	branch  string
	closed  bool
	merged  bool
	// checks is the conclusion of all checks of head, required that of the required ones, each empty while they run.
	checks, required string
	conflicting      bool
	// person is why a person has to merge it.
	person string
	// base and defaultWorkflows are those of OpenSync.
	base             string
	defaultWorkflows bool
	carries          string
}

// Merge is one merge call of the dispatcher.
type Merge struct {
	Repo   string
	Pull   int
	Head   string
	Method string
}

// CodeHost holds pull requests and appends their events. It merges like
// GitHub: only the head it is given, and it appends pull_request.merged.
type CodeHost struct {
	// The comments of release pull requests and the commits heads lack.
	comments       map[string][]string
	commentFailure error
	lacking        map[[2]string]bool
	closedReleases map[string]bool

	log events.Log

	mu         sync.Mutex
	pulls      map[string]*pull
	baseChecks string
	baseFailed []string
	merges     []Merge
	reads      int
	unknown    int
	// failFiles, when set, fails NeedsPerson, PullFiles and MissingPictures.
	failFiles error
	// commits are those of the base a release may take, by repository;
	// failCommits, when set, fails their read.
	commits     map[string][]flow.ReleaseCommit
	issues      map[string][2]string
	failCommits error
	// runs are the runs of workflows, started holds each call that started
	// one; candidates holds what a run built, by commit.
	runs       []*fakeRun
	started    []Start
	candidates map[string]*flow.Candidate
	failStart  error
	onStart    func()
	// failMerge, when set, fails the next merge calls; mergeAnyway merges
	// first.
	failMerge   error
	mergeAnyway bool
	// deletions are the calls of DeleteMergedBranch; failDelete, when set,
	// fails them, and keepBranches is why each keeps the branch.
	deletions    []BranchDeletion
	failDelete   error
	keepBranches string
	// faults are the issues of the faults of releases; failFaults, when set,
	// fails their writes, and lose lets a create succeed and fail after.
	faults     []*FaultIssue
	failFaults error
	lose       bool
	// releases holds the branches and pull requests of release candidates.
	releases   releaseBranches
	milestones milestones
}

// NewCodeHost returns a code host that appends to the log.
func NewCodeHost(log events.Log) *CodeHost {
	return &CodeHost{log: log, pulls: map[string]*pull{}, commits: map[string][]flow.ReleaseCommit{},
		candidates: map[string]*flow.Candidate{}}
}

func pullKey(repo string, number int) string { return repo + "#" + strconv.Itoa(number) }

// Push sets the head of a pull request of the item, opening it first:
// pull_request.opened for the first head, pull_request.head_changed after.
func (h *CodeHost) Push(ctx context.Context, item store.ItemRef, number int, head, branch string) error {
	h.mu.Lock()
	p, seen := h.pulls[pullKey(item.Repo, number)]
	if !seen {
		p = &pull{item: item}
		h.pulls[pullKey(item.Repo, number)] = p
	}
	p.head, p.branch, p.checks, p.required = head, branch, "", ""
	h.mu.Unlock()
	typ := events.PullHeadChanged
	if !seen {
		typ = events.PullOpened
	}
	return appendEvent(ctx, h.log, typ, events.HeadKey(item.Repo, number, head), &item,
		events.Pull{Pull: number, Head: head, HeadRef: branch, BaseRef: "main"})
}

func (h *CodeHost) get(repo string, number int) (pull, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return pull{}, fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	return *p, nil
}

// Checks completes the checks of the head of a pull request.
func (h *CodeHost) Checks(ctx context.Context, repo string, number int, conclusion string) error {
	p, err := h.get(repo, number)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.pulls[pullKey(repo, number)].checks = conclusion
	h.mu.Unlock()
	return appendEvent(ctx, h.log, events.ChecksCompleted, events.ChecksKey(repo, number, p.head, conclusion), &p.item,
		events.Checks{Pull: number, Head: p.head, Conclusion: conclusion})
}

// Close closes a pull request without a merge.
func (h *CodeHost) Close(ctx context.Context, repo string, number int) error {
	p, err := h.get(repo, number)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.pulls[pullKey(repo, number)].closed = true
	h.mu.Unlock()
	return appendEvent(ctx, h.log, events.PullClosed, events.ClosedKey(repo, number, p.head), &p.item,
		events.Pull{Pull: number, Head: p.head, HeadRef: p.branch, BaseRef: "main"})
}

// Head returns the head of a pull request and whether it is open.
func (h *CodeHost) Head(repo string, number int) (head string, open bool) {
	p, err := h.get(repo, number)
	if err != nil {
		return "", false
	}
	return p.head, !p.closed
}

// Conflict makes a pull request conflict with its base, or no longer.
func (h *CodeHost) Conflict(repo string, number int, conflicting bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.conflicting = conflicting
	return nil
}

// SetPull sets the files a pull request changes and its description, which
// MissingPictures judges.
func (h *CodeHost) SetPull(repo string, number int, body string, files ...string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.body, p.files = body, slices.Clone(files)
	return nil
}

// OpenPull opens a pull request of no item, as a session does by hand, from
// branch into base with what it says.
func (h *CodeHost) OpenPull(repo string, number int, text events.PullText) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)] = &pull{branch: text.Branch, base: text.Base, title: text.Title, body: text.Body,
		commits: slices.Clone(text.Commits), head: strings.Repeat("e", 40)}
}

// PullText returns what a pull request says.
func (h *CodeHost) PullText(_ context.Context, repo string, number int) (events.PullText, error) {
	p, err := h.get(repo, number)
	if err != nil {
		return events.PullText{}, err
	}
	return events.PullText{Title: p.title, Body: p.body, Branch: p.branch, Base: p.base, Commits: slices.Clone(p.commits)}, nil
}

// CarryPictures makes CarriesPictures answer why for a pull request; empty
// takes it back.
func (h *CodeHost) CarryPictures(repo string, number int, why string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.carries = why
	return nil
}

// CarriesPictures returns what CarryPictures set.
func (h *CodeHost) CarriesPictures(_ context.Context, repo string, number int, _ events.PullState) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p, ok := h.pulls[pullKey(repo, number)]; ok {
		return p.carries, nil
	}
	return "", nil
}

// MissingPictures judges what SetPull set; FailFiles fails it too.
func (h *CodeHost) MissingPictures(_ context.Context, repo string, number int, _ events.PullState, paths, looked []string) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFiles != nil {
		return "", "", h.failFiles
	}
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return "", "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	reason, why := flow.MissingPictures(repo, number, paths, p.files, p.body, looked)
	return reason, why, nil
}

// NeedPerson leaves the merge of a pull request to a person for the reason;
// empty takes it back.
func (h *CodeHost) NeedPerson(repo string, number int, why string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.person = why
	return nil
}

// SetFiles sets the paths PullFiles returns for a pull request, none before.
func (h *CodeHost) SetFiles(repo string, number int, files ...string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.files = files
	return nil
}

// SetGone sets which of the paths PullFiles returns are taken away.
func (h *CodeHost) SetGone(repo string, number int, gone ...string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.gone = gone
	return nil
}

// PullFiles returns the paths SetFiles and SetGone set.
func (h *CodeHost) PullFiles(_ context.Context, repo string, number int, _ events.PullState) ([]string, []string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFiles != nil {
		return nil, nil, "", h.failFiles
	}
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return nil, nil, "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	return p.files, p.gone, "", nil
}

// FailFiles makes NeedsPerson, PullFiles and MissingPictures fail with err until it is called with nil.
func (h *CodeHost) FailFiles(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failFiles = err
}

// NeedsPerson returns the reason NeedPerson set.
func (h *CodeHost) NeedsPerson(_ context.Context, repo string, number int, _ events.PullState) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFiles != nil {
		return "", h.failFiles
	}
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	return p.person, nil
}

// OpenSync opens a pull request of no item, as the session of a sync does, from
// branch into base, with the workflow files of the default branch when
// workflows says so and no other workflow files to leave to a person.
func (h *CodeHost) OpenSync(repo string, number int, head, branch, base string, workflows bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)] = &pull{head: head, branch: branch, base: base, defaultWorkflows: workflows}
}

// SyncChecks completes the checks of a pull request of no item. No event
// says so, as for the pull request of a sync.
func (h *CodeHost) SyncChecks(repo string, number int, conclusion string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].checks = conclusion
}

// SyncNeedsPerson refuses another branch or base and a head that lacks a
// commit, see Lack, and else returns the reason NeedPerson set, unless the pull
// request was opened with the workflow files of the default branch.
func (h *CodeHost) SyncNeedsPerson(_ context.Context, repo string, number int, facts events.PullState, sync flow.SyncMerge) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFiles != nil {
		return "", "", h.failFiles
	}
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return "", "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	switch {
	case p.base != sync.Base || p.branch != sync.Branch:
		return flow.RefusedNotTheSync, "another pull request", nil
	case h.lacking[[2]string{sync.Release, facts.Head}] || h.lacking[[2]string{sync.Default, facts.Head}]:
		return flow.RefusedNotTheSync, "a head of the conflict is left out", nil
	case p.person != "" && !p.defaultWorkflows:
		return flow.RefusedWorkflowFiles, p.person, nil
	}
	return "", "", nil
}

// UnknownConflicts makes the next n reads leave open whether the pull request
// conflicts, as GitHub does right after a push.
func (h *CodeHost) UnknownConflicts(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unknown = n
}

// FailMerges makes the merge calls fail with err until it is called with nil.
// With merged, the call merges first and fails after, as a call that times
// out after GitHub merged.
func (h *CodeHost) FailMerges(err error, merged bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failMerge, h.mergeAnyway = err, merged
}

// PullFacts returns the state of a pull request as GitHub would.
func (h *CodeHost) PullFacts(_ context.Context, repo string, number int) (events.PullState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reads++
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return events.PullState{}, fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	state := events.PullState{State: events.StateOpen, Head: p.head, Mergeable: "MERGEABLE", Checks: p.checks, BaseChecks: h.baseChecks, BaseRef: "main",
		FailedChecks: slices.Clone(p.failed), BaseFailedChecks: slices.Clone(h.baseFailed)}
	switch {
	case p.merged:
		state.State = events.StateMerged
	case p.closed:
		state.State = events.StateClosed
	}
	if p.conflicting {
		state.Mergeable = events.Conflicting
	}
	if h.unknown > 0 {
		h.unknown--
		state.Mergeable = events.Unknown
	}
	return state, nil
}

// Merge merges a pull request when head is its head, records the call and
// appends pull_request.merged.
func (h *CodeHost) Merge(ctx context.Context, repo string, number int, head, method string) (string, error) {
	h.mu.Lock()
	h.merges = append(h.merges, Merge{Repo: repo, Pull: number, Head: head, Method: method})
	p, ok := h.pulls[pullKey(repo, number)]
	switch {
	case !ok:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	case h.failMerge != nil && !h.mergeAnyway:
		h.mu.Unlock()
		return "", h.failMerge
	case p.merged || p.closed:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: pull request %s#%d is not open", repo, number)
	case p.head != head:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: HTTP 409: head branch was modified")
	case p.conflicting:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: HTTP 405: pull request is not mergeable")
	}
	p.merged = true
	fail := h.failMerge
	item, branch := p.item, p.branch
	h.mu.Unlock()
	// The pull request of a release belongs to no item.
	if item != (store.ItemRef{}) {
		if err := appendEvent(ctx, h.log, events.PullMerged, events.MergedKey(repo, number), &item,
			events.Pull{Pull: number, Head: head, HeadRef: branch, BaseRef: "main"}); err != nil {
			return "", err
		}
	}
	if fail != nil {
		return "", fail
	}
	return MergeCommit(head), nil
}

// Merges returns the merge calls so far, in order.
func (h *CodeHost) Merges() []Merge {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.merges)
}

// Reads returns the number of PullFacts calls so far.
func (h *CodeHost) Reads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reads
}

// SetReleaseCommits sets the commits of the base of a repository that the
// default branch does not have, the newest first.
func (h *CodeHost) SetReleaseCommits(repo string, commits ...flow.ReleaseCommit) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.commits[repo] = commits
}

// FailReleaseCommits makes ReleaseCommits fail with err until it is called
// with nil.
func (h *CodeHost) FailReleaseCommits(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failCommits = err
}

// ReleaseCommits returns the commits SetReleaseCommits set, up to since.
func (h *CodeHost) ReleaseCommits(_ context.Context, repo, _, since string) ([]flow.ReleaseCommit, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failCommits != nil {
		return nil, h.failCommits
	}
	commits := h.commits[repo]
	if i := slices.IndexFunc(commits, func(c flow.ReleaseCommit) bool { return c.Commit == since }); i >= 0 {
		commits = commits[:i]
	}
	return slices.Clone(commits), nil
}

// SetIssue sets the title and body of an issue.
func (h *CodeHost) SetIssue(repo string, number int, title, body string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.issues == nil {
		h.issues = map[string][2]string{}
	}
	h.issues[repo+"#"+strconv.Itoa(number)] = [2]string{title, body}
}

// IssueText returns what SetIssue set.
func (h *CodeHost) IssueText(_ context.Context, repo string, number int) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	text, ok := h.issues[repo+"#"+strconv.Itoa(number)]
	if !ok {
		return "", "", fmt.Errorf("fake: no issue %d of %s", number, repo)
	}
	return text[0], text[1], nil
}

// Start is one call that started a workflow.
type Start struct {
	Repo, Workflow, Ref string
	Inputs              map[string]string
}

type fakeRun struct {
	flow.ReleaseRun
	repo, workflow, title string
	state                 flow.RunRead
}

// FailStarts makes StartRun fail with err until it is called with nil.
func (h *CodeHost) FailStarts(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failStart = err
}

// OnStart is called after StartRun started a run, before it returns.
func (h *CodeHost) OnStart(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onStart = f
}

// Starts returns the calls that started a workflow, in order.
func (h *CodeHost) Starts() []Start {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.started)
}

// FinishRun completes a run with a conclusion at the time.
func (h *CodeHost) FinishRun(id int64, conclusion string, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.runs {
		if r.ID == id {
			r.state = flow.RunRead{Status: "completed", Conclusion: conclusion, Updated: at}
		}
	}
}

// SetCandidate sets what was built from a commit.
func (h *CodeHost) SetCandidate(c flow.Candidate) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.candidates[c.Commit] = &c
}

// StartRun starts a run named "Candidate <request>".
func (h *CodeHost) StartRun(_ context.Context, repo, workflow, ref string, inputs map[string]string) (*flow.ReleaseRun, error) {
	h.mu.Lock()
	if h.failStart != nil {
		defer h.mu.Unlock()
		return nil, h.failStart
	}
	h.started = append(h.started, Start{Repo: repo, Workflow: workflow, Ref: ref, Inputs: inputs})
	id := int64(len(h.runs) + 1)
	run := &fakeRun{
		ReleaseRun: flow.ReleaseRun{ID: id, URL: "https://github.example/" + repo + "/actions/runs/" + strconv.FormatInt(id, 10)},
		repo:       repo, workflow: workflow, title: "Candidate " + inputs["request"],
		state: flow.RunRead{Status: "in_progress"},
	}
	h.runs = append(h.runs, run)
	hook, out := h.onStart, run.ReleaseRun
	h.mu.Unlock()
	if hook != nil {
		hook()
	}
	return &out, nil
}

// FindRun returns the newest run whose name holds request.
func (h *CodeHost) FindRun(_ context.Context, repo, workflow, request string, _ time.Time) (*flow.ReleaseRun, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range slices.Backward(h.runs) {
		if r.repo == repo && r.workflow == workflow && strings.HasSuffix(r.title, " "+request) {
			out := r.ReleaseRun
			return &out, nil
		}
	}
	return nil, nil
}

// ReadRun returns how far a run is.
func (h *CodeHost) ReadRun(_ context.Context, repo string, id int64) (flow.RunRead, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.runs {
		if r.repo == repo && r.ID == id {
			return r.state, nil
		}
	}
	return flow.RunRead{}, fmt.Errorf("fake: no run %d of %s", id, repo)
}

// FindCandidate returns what SetCandidate set for the commit.
func (h *CodeHost) FindCandidate(_ context.Context, _, commit string, _ int64) (*flow.Candidate, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.candidates[commit], nil
}

// MergeCommit is the commit the fake host makes by merging the head.
func MergeCommit(head string) string { return "merge-of-" + head }

// Kinds of the writes of a dependency update.
const (
	WriteDependencyIssue   = "dependency_issue"
	WriteDependencyComment = "dependency_comment"
)

type dependencyIssue struct {
	number    int
	heads     map[string]bool
	ended     bool
	commented time.Time
}

// ReportDependency keeps one issue per pull request, which names each head
// once and its end once. A write is recorded as "<pull> <news> <head>".
func (t *Tracker) ReportDependency(_ context.Context, repo string, r events.DependencyReport) (events.DependencyIssue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var none events.DependencyIssue
	if t.fail != nil {
		return none, t.fail
	}
	key := repo + "#" + strconv.Itoa(r.Pull)
	issue, kind := t.dependency[key], WriteDependencyComment
	if issue == nil {
		if !r.Create {
			return none, nil
		}
		if t.notDependency[key] {
			return events.DependencyIssue{NotOne: true}, nil
		}
		issue, kind = &dependencyIssue{number: 200 + len(t.dependency), heads: map[string]bool{}}, WriteDependencyIssue
	}
	found := events.DependencyIssue{Number: issue.number}
	red := r.News == events.DependencyRed
	if t.closedIssues[issue.number] || (red && issue.heads[r.Head]) || (!red && issue.ended) {
		return found, nil
	}
	if kind == WriteDependencyComment && !t.dependencyWait.IsZero() {
		found.Wait = t.dependencyWait
		return found, nil
	}
	if red {
		issue.heads[r.Head] = true
	} else {
		issue.ended = true
	}
	t.dependency[key] = issue
	t.writes = append(t.writes, Write{Item: store.ItemRef{Repo: repo, Number: issue.number}, Kind: kind,
		Text: strconv.Itoa(r.Pull) + " " + r.News + " " + r.Head})
	return found, nil
}

// WriteAlertsIssue is the kind of the write of an issue of dependency alerts.
const WriteAlertsIssue = "alerts_issue"

type alertsIssue struct {
	number int
	alerts []int
}

// SetDependencyAlerts sets what DependencyAlerts answers for a repository.
func (t *Tracker) SetDependencyAlerts(repo string, read events.DependencyAlerts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.alerts[repo] = read
}

// AlertReads returns how often the alerts of a repository were read.
func (t *Tracker) AlertReads(repo string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.alertReads[repo]
}

// DependencyAlerts returns what SetDependencyAlerts set.
func (t *Tracker) DependencyAlerts(_ context.Context, repo string) (events.DependencyAlerts, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.alertReads[repo]++
	if t.fail != nil {
		return events.DependencyAlerts{}, t.fail
	}
	return t.alerts[repo], nil
}

// ReportAlerts keeps one open issue of alerts per repository and names no
// alert twice. A write is recorded as "<repo> <alerts>". CloseIssue closes one.
func (t *Tracker) ReportAlerts(_ context.Context, repo string, r events.AlertReport) ([]events.NamedAlerts, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return nil, t.fail
	}
	var named []events.NamedAlerts
	told, open := map[int]bool{}, false
	for _, i := range t.alertIssues[repo] {
		named = append(named, events.NamedAlerts{Issue: i.number, Alerts: i.alerts})
		open = open || !t.closedIssues[i.number]
		for _, n := range i.alerts {
			told[n] = true
		}
	}
	if open {
		return named, nil
	}
	issue := alertsIssue{number: 300 + len(t.alertIssues[repo])}
	var text []string
	for _, a := range r.Alerts {
		if !told[a.Number] {
			issue.alerts = append(issue.alerts, a.Number)
			text = append(text, strconv.Itoa(a.Number))
		}
	}
	if len(issue.alerts) == 0 {
		return named, nil
	}
	t.alertIssues[repo] = append(t.alertIssues[repo], issue)
	t.writes = append(t.writes, Write{Item: store.ItemRef{Repo: repo, Number: issue.number}, Kind: WriteAlertsIssue,
		Text: repo + " " + strings.Join(text, ",")})
	return append(named, events.NamedAlerts{Issue: issue.number, Alerts: issue.alerts}), nil
}

// HoldDependencyComments makes ReportDependency ask to wait until then before
// it comments; the zero time ends that.
func (t *Tracker) HoldDependencyComments(until time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dependencyWait = until
}

// CloseIssue closes an issue of a dependency update as a person does.
func (t *Tracker) CloseIssue(number int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closedIssues[number] = true
}

// NotADependency makes ReportDependency say that the pull request is no
// update of a bot.
func (t *Tracker) NotADependency(repo string, pull int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.notDependency[repo+"#"+strconv.Itoa(pull)] = true
}

// CommentRelease writes the comment with the mark on a pull request once, see
// dispatcher.SyncHost.
func (h *CodeHost) CommentRelease(_ context.Context, repo string, number int, mark, body string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.commentFailure != nil {
		return h.commentFailure
	}
	key := pullKey(repo, number)
	if slices.ContainsFunc(h.comments[key], func(c string) bool { return strings.HasPrefix(c, mark) }) {
		return nil
	}
	if h.comments == nil {
		h.comments = map[string][]string{}
	}
	h.comments[key] = append(h.comments[key], mark+"\n"+body)
	return nil
}

// Comments returns the comments on a pull request.
func (h *CodeHost) Comments(repo string, number int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.comments[pullKey(repo, number)])
}

// FailComments makes every comment on a release pull request fail with err;
// nil ends it.
func (h *CodeHost) FailComments(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.commentFailure = err
}

// Lack makes head not contain the commit, as after a rebase or a squash; every
// other head contains every commit.
func (h *CodeHost) Lack(commit, head string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lacking == nil {
		h.lacking = map[[2]string]bool{}
	}
	h.lacking[[2]string{commit, head}] = true
}

// SetReleaseOpen closes a release pull request or opens it again; every other
// one is open.
func (h *CodeHost) SetReleaseOpen(repo string, number int, open bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closedReleases == nil {
		h.closedReleases = map[string]bool{}
	}
	h.closedReleases[pullKey(repo, number)] = !open
}

// PullOpen reports whether the release pull request is open.
func (h *CodeHost) PullOpen(_ context.Context, repo string, number int) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.closedReleases[pullKey(repo, number)], nil
}

// Contains reports whether head contains the commit.
func (h *CodeHost) Contains(_ context.Context, _, commit, head string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.lacking[[2]string{commit, head}], nil
}

// SetSecretScanningAlerts sets what SecretScanningAlerts answers for a
// repository.
func (t *Tracker) SetSecretScanningAlerts(repo string, read events.SecretScanningAlerts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.secrets[repo] = read
}

// SecretScanningReads returns how often the alerts of a repository were read.
func (t *Tracker) SecretScanningReads(repo string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.secretReads[repo]
}

// SecretScanningAlerts returns what SetSecretScanningAlerts set.
func (t *Tracker) SecretScanningAlerts(_ context.Context, repo string) (events.SecretScanningAlerts, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.secretReads[repo]++
	if t.fail != nil {
		return events.SecretScanningAlerts{}, t.fail
	}
	return t.secrets[repo], nil
}

// WriteCodeScanningIssue is the kind of the write of an issue of code scanning
// alerts.
const WriteCodeScanningIssue = "code_scanning_issue"

// SetCodeScanningAlerts sets what CodeScanningAlerts answers for a repository.
func (t *Tracker) SetCodeScanningAlerts(repo string, read events.CodeScanningAlerts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scanning[repo] = read
}

// CodeScanningReads returns how often the alerts of a repository were read.
func (t *Tracker) CodeScanningReads(repo string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.scanningReads[repo]
}

// CodeScanningAlerts returns what SetCodeScanningAlerts set.
func (t *Tracker) CodeScanningAlerts(_ context.Context, repo string) (events.CodeScanningAlerts, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scanningReads[repo]++
	if t.fail != nil {
		return events.CodeScanningAlerts{}, t.fail
	}
	return t.scanning[repo], nil
}

// CodeScanningIssues returns the issues ReportCodeScanning created, all of
// them when since is not zero; CloseIssue closes one.
func (t *Tracker) CodeScanningIssues(_ context.Context, repo string, since time.Time) ([]events.CodeScanningIssue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return nil, t.fail
	}
	var out []events.CodeScanningIssue
	for _, i := range t.scanningIssues[repo] {
		i.Open = !t.closedIssues[i.Number]
		if i.Open || !since.IsZero() {
			out = append(out, i)
		}
	}
	return out, nil
}

// ReportCodeScanning records a write as "<repo> <label> <alerts>".
func (t *Tracker) ReportCodeScanning(_ context.Context, repo string, r events.CodeScanningReport) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return 0, t.fail
	}
	issue := events.CodeScanningIssue{Number: 400 + len(t.scanningIssues[repo]), Batch: r.Batch}
	t.scanningIssues[repo] = append(t.scanningIssues[repo], issue)
	var numbers []string
	for _, a := range r.Alerts {
		numbers = append(numbers, strconv.Itoa(a.Number))
	}
	t.writes = append(t.writes, Write{Item: store.ItemRef{Repo: repo, Number: issue.Number}, Kind: WriteCodeScanningIssue,
		Text: repo + " " + r.Label + " " + strings.Join(numbers, ",")})
	return issue.Number, nil
}

// BranchDeletion is one call of DeleteMergedBranch.
type BranchDeletion struct {
	Repo string
	Pull int
	Base string
}

// FailBranchDeletions makes DeleteMergedBranch fail with err; nil takes it
// back.
func (h *CodeHost) FailBranchDeletions(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failDelete = err
}

// KeepBranches makes DeleteMergedBranch keep every branch, saying why; empty
// takes it back.
func (h *CodeHost) KeepBranches(why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keepBranches = why
}

// BranchDeletions returns the calls that did not fail, in order.
func (h *CodeHost) BranchDeletions() []BranchDeletion {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.deletions)
}

// DeleteMergedBranch records the call and names the branch of the pull
// request.
func (h *CodeHost) DeleteMergedBranch(_ context.Context, repo string, number int, base string) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	switch {
	case !ok:
		return "", "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	case h.failDelete != nil:
		return p.branch, "", h.failDelete
	}
	h.deletions = append(h.deletions, BranchDeletion{Repo: repo, Pull: number, Base: base})
	return p.branch, h.keepBranches, nil
}
