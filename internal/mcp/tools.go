// The tools that read: each asks the read side and changes nothing.

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

var repoForm = regexp.MustCompile(`^[^/\s#]+/[^/\s#]+$`)

// maxEventParts bounds the requests for the events of one item; a part holds
// at most 200.
const maxEventParts = 50

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`

	run func(context.Context, json.RawMessage) (*answer, error)
}

func newTool(name, title, description string, properties map[string]any, required []string,
	run func(context.Context, json.RawMessage) (*answer, error)) tool {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return tool{
		Name: name, Title: title, InputSchema: schema, run: run,
		Description: description + " Read only: it changes nothing. A long answer is cut and says in left_out what is missing.",
		Annotations: map[string]any{
			"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false,
		},
	}
}

func (s *Server) allTools() []tool {
	text := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	repo := text("only of this repository, as owner/repo")
	return []tool{
		newTool("state", "What needs a person, runs and waits",
			"What needs a person (handed-over items, releases, release pull requests partition could not comment on and failed tasks that are not overtaken, settled or dismissed), what runs and what waits, each with the "+
				"reason where one is recorded, also the issues blocked by others, the repositories that cannot be read, pauses, the cost limit of the day and since when the instance is idle. "+
				"Merged, closed and withdrawn items are not listed.",
			map[string]any{"repo": repo}, nil, s.stateTool),
		newTool("workers", "The workers",
			"The workers with their slots, limits, accounts at their limit, version and last heartbeat.",
			map[string]any{}, nil, s.workersTool),
		newTool("item", "One item",
			"One item with its step, the findings and evidence of its reviews and its events, the oldest first.",
			map[string]any{
				"repo":   text("the repository of the item, as owner/repo"),
				"number": map[string]any{"type": "integer", "minimum": 1, "description": "the number of its issue"},
			}, []string{"repo", "number"}, s.itemTool),
		newTool("figures", "The figures of a period",
			"Merges, handovers, median lead time, its split into waiting for the first session and delivering, the 85th percentiles of these three, and cost of the sessions of a period of at most 90 days. "+
				"A figure without data is null, not 0; the cost is a lower bound.",
			map[string]any{
				"since": text("the start, an RFC 3339 time or a date YYYY-MM-DD (UTC)"),
				"until": text("the end, in the same form; now when left out"),
				"repo":  repo,
			}, []string{"since"}, s.figuresTool),
	}
}

// arguments decodes the arguments of a call and refuses unknown ones.
func arguments(data json.RawMessage, into any) error {
	if len(data) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("the arguments are not valid: %w", err)
	}
	return nil
}

func checkRepo(repo string) error {
	if repo != "" && !repoForm.MatchString(repo) {
		return errors.New("repo must be owner/repo")
	}
	return nil
}

func name(repo string, number int) string { return fmt.Sprintf("%s#%d", repo, number) }

func (s *Server) stateTool(ctx context.Context, data json.RawMessage) (*answer, error) {
	var args struct {
		Repo string `json:"repo"`
	}
	if err := arguments(data, &args); err != nil {
		return nil, err
	}
	if err := checkRepo(args.Repo); err != nil {
		return nil, err
	}
	state, err := s.state(ctx)
	if err != nil {
		return nil, err
	}
	in := func(repo string) bool { return args.Repo == "" || strings.EqualFold(repo, args.Repo) }

	out := newAnswer()
	out.fields["read_at"] = state.ReadAt
	needs, running, waiting := out.list("needs_person"), out.list("running"), out.list("waiting")
	blocked, unread := out.list("blocked"), out.list("repositories_not_read")

	titles := map[string]string{}
	for _, i := range state.Items {
		titles[name(i.Repo, i.Number)] = i.Title
	}
	entry := func(of, title string, more map[string]any) map[string]any {
		more["item"] = of
		if title != "" {
			more["title"] = title
		}
		return more
	}
	job := func(j protocol.ReadWaitingJob, more map[string]any) map[string]any {
		more["role"], more["since"] = j.Role, j.Since
		if j.Reason != "" {
			more["reason"] = j.Reason
		}
		if len(j.Needs) > 0 {
			more["needs_tags"] = j.Needs
		}
		return more
	}
	lease := func(l protocol.ReadLease, more map[string]any) map[string]any {
		more["role"], more["worker"], more["since"] = l.Role, l.User+"/"+l.Worker, l.Since
		return more
	}

	// busy are the items that run or are listed.
	busy := map[string]bool{}
	for _, l := range state.Leases {
		of := name(l.Repo, l.Number)
		busy[of] = true
		if in(l.Repo) {
			running.add(lease(l, entry(of, titles[of], map[string]any{})))
		}
	}
	jobs := map[string]protocol.ReadWaitingJob{}
	for _, j := range state.WaitingJobs {
		of := name(j.Repo, j.Number)
		if _, first := jobs[of]; !first {
			jobs[of] = j
		}
	}
	for _, i := range state.Items {
		of := name(i.Repo, i.Number)
		j, queued := jobs[of]
		listed := busy[of]
		busy[of] = true
		switch {
		case !in(i.Repo), i.Step == flow.StepClosed, i.Step == flow.StepMerged, i.Step == flow.StepDone,
			i.Inactive != "" && !listed && !queued:
		case len(i.WaitsForBlockers) > 0:
			// Listed under blocked.
		case i.Step == flow.StepHandover && i.Inactive == "":
			reason := i.HandoverReason
			if reason == "" {
				reason = "no reason recorded"
			}
			needs.add(entry(of, i.Title, map[string]any{"step": i.Step, "reason": reason}))
		case !listed:
			more := map[string]any{"step": i.Step}
			if queued {
				job(j, more)
			}
			waiting.add(entry(of, i.Title, more))
		}
	}
	// A job of an item the state does not list waits too.
	for _, j := range state.WaitingJobs {
		if of := name(j.Repo, j.Number); !busy[of] && in(j.Repo) {
			busy[of] = true
			waiting.add(job(j, entry(of, "", map[string]any{})))
		}
	}
	for _, r := range state.Releases {
		if !r.Open || !in(r.Repo) {
			continue
		}
		e := map[string]any{"release": fmt.Sprintf("%s#release-%d", r.Repo, r.Number), "step": r.Step, "reason": r.Waiting}
		if r.NeedsPerson {
			needs.add(e)
		} else {
			waiting.add(e)
		}
	}
	for _, t := range state.Tasks {
		if t.Step == flow.StepDone || t.Step == flow.StepDropped || !in(t.Repo) ||
			// A failed task that asks nothing anymore is over.
			t.Step == flow.StepFailed && !t.AsksPerson() {
			continue
		}
		e := map[string]any{"task": fmt.Sprintf("%s#task-%d", t.Repo, t.Number), "kind": t.Kind, "step": t.Step}
		if t.Reason != "" {
			e["reason"] = t.Reason
		}
		switch {
		case t.Step == flow.StepFailed:
			needs.add(e)
		case t.Lease != nil:
			running.add(lease(*t.Lease, e))
		case t.Waiting != nil:
			waiting.add(job(*t.Waiting, e))
		default:
			waiting.add(e)
		}
	}
	for _, i := range state.BlockedIssues {
		if in(i.Repo) {
			blocked.add(entry(name(i.Repo, i.Number), i.Title,
				map[string]any{"blocked_by": i.Blockers, "read_at": i.ReadAt}))
		}
	}
	for _, repo := range state.UnreadRepos {
		if in(repo) {
			unread.add(repo)
		}
	}
	addUntold(needs, state.UntoldReleases, in)
	addUnreadable(out.list("repositories_unreadable"), state.UnreadableRepos, in)
	pauses := out.list("pauses")
	for _, p := range state.Pauses {
		if p.Repo == "" || in(p.Repo) {
			pauses.add(p)
		}
	}
	if i := state.Idle; i != nil {
		idle := *i
		idle.Holders = slices.DeleteFunc(slices.Clone(i.Holders), func(h protocol.ReadIdleHolder) bool { return !in(h.Repo) })
		out.fields["idle"] = idle
	}
	if c := state.CostLimit; c != nil {
		limit := *c
		limit.WithoutCost = nil
		out.fields["cost_limit"] = limit
	}
	return out, nil
}

// addUntold adds the release pull requests that need a person whom no comment
// tells.
func addUntold(needs *list, releases []protocol.ReadUntoldRelease, in func(repo string) bool) {
	for _, r := range releases {
		if in(r.Repo) {
			needs.add(map[string]any{"release_pull_request": name(r.Repo, r.Pull), "reason": r.Text,
				"comment_not_written": r.Reason, "since": r.Since})
		}
	}
}

// addUnreadable adds the repositories that cannot be read.
func addUnreadable(unreadable *list, repos []protocol.ReadUnreadableRepo, in func(repo string) bool) {
	for _, r := range repos {
		if in(r.Repo) {
			unreadable.add(r)
		}
	}
}

func (s *Server) workersTool(ctx context.Context, data json.RawMessage) (*answer, error) {
	if err := arguments(data, &struct{}{}); err != nil {
		return nil, err
	}
	state, err := s.state(ctx)
	if err != nil {
		return nil, err
	}
	out := newAnswer()
	out.fields["read_at"] = state.ReadAt
	out.fields["dispatcher_version"] = state.DispatcherVersion
	workers := out.list("workers")
	for _, w := range state.Workers {
		// Silent is judged at the time the dispatcher read, so the clock of
		// this machine does not count.
		workers.add(struct {
			protocol.ReadWorker
			Silent bool `json:"silent"`
		}{w, w.LastSeen == nil || state.ReadAt.Sub(*w.LastSeen) > protocol.WorkerSilentAfter})
	}
	return out, nil
}

func (s *Server) itemTool(ctx context.Context, data json.RawMessage) (*answer, error) {
	var args struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
	}
	if err := arguments(data, &args); err != nil {
		return nil, err
	}
	if !repoForm.MatchString(args.Repo) || args.Number < 1 || args.Number > math.MaxInt32 {
		return nil, errors.New("repo (owner/repo) and number (1 or more) are required")
	}
	query := url.Values{"repo": {args.Repo}, "number": {strconv.Itoa(args.Number)}}
	missing := func(err error) error {
		if errors.Is(err, errNotFound) {
			return fmt.Errorf("there is no item %s that this token may see: %w", name(args.Repo, args.Number), err)
		}
		return err
	}
	var findings protocol.ReadFindings
	if err := s.read(ctx, protocol.PathFindings, query, &findings, &findings.Version); err != nil {
		return nil, missing(err)
	}
	state, err := s.state(ctx)
	if err != nil {
		return nil, err
	}

	out := newAnswer()
	of := name(args.Repo, args.Number)
	out.fields["read_at"] = state.ReadAt
	for _, i := range state.Items {
		if i.Number == args.Number && strings.EqualFold(i.Repo, args.Repo) {
			of = name(i.Repo, i.Number)
			out.fields["state"] = i
		}
	}
	out.fields["item"] = of
	for _, l := range state.Leases {
		if name(l.Repo, l.Number) == of {
			out.fields["running"] = l
		}
	}
	for _, j := range state.WaitingJobs {
		if name(j.Repo, j.Number) == of {
			out.fields["waiting"] = j
		}
	}
	reviews := out.list("reviews")
	reviews.newest = true
	for _, review := range findings.Reviews {
		reviews.add(review)
	}

	events := out.list("events")
	events.newest = true
	after := int64(0)
	for part := 1; ; part++ {
		query.Set("after", strconv.FormatInt(after, 10))
		var page protocol.ReadItemEvents
		if err := s.read(ctx, protocol.PathItemEvents, query, &page, &page.Version); err != nil {
			return nil, missing(err)
		}
		for _, ev := range page.Events {
			e := map[string]any{"time": ev.Time, "type": ev.Type, "data": ev.Data}
			if ev.Worker != nil {
				e["worker"] = ev.Worker.User + "/" + ev.Worker.Name
			}
			events.add(e)
		}
		// Only the newest are kept while the parts come.
		if n := len(events.entries) - maxEntries; n > 0 {
			events.entries, events.dropped = events.entries[n:], events.dropped+n
		}
		if !page.More || page.Position <= after {
			break
		}
		if part == maxEventParts {
			out.notes = append(out.notes, "the newest events: the item has more than are read")
			break
		}
		after = page.Position
	}
	return out, nil
}

// periodTime reads an RFC 3339 time or a date, which is its start in UTC.
func periodTime(text string) (time.Time, error) {
	if t, err := time.Parse(time.DateOnly, text); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return t, errors.New("since and until are an RFC 3339 time or a date YYYY-MM-DD")
	}
	return t.UTC(), nil
}

func (s *Server) figuresTool(ctx context.Context, data json.RawMessage) (*answer, error) {
	var args struct {
		Since string `json:"since"`
		Until string `json:"until"`
		Repo  string `json:"repo"`
	}
	if err := arguments(data, &args); err != nil {
		return nil, err
	}
	if err := checkRepo(args.Repo); err != nil {
		return nil, err
	}
	since, err := periodTime(args.Since)
	if err != nil {
		return nil, err
	}
	until := time.Now().UTC().Truncate(time.Second)
	if args.Until != "" {
		if until, err = periodTime(args.Until); err != nil {
			return nil, err
		}
	}
	query := url.Values{"since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}}
	if args.Repo != "" {
		query.Set("repo", args.Repo)
	}
	var totals protocol.ReadTotals
	if err := s.read(ctx, protocol.PathTotals, query, &totals, &totals.Version); err != nil {
		return nil, err
	}
	out := newAnswer()
	out.fields["figures"] = totals
	return out, nil
}
