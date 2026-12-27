// The read side (docs/read.md): GET /v1/state, GET /v1/events, GET
// /v1/findings and GET /v1/item-events, the state snapshot, the event stream,
// and the findings and past events of an item a display reads with a read
// token. It changes nothing and appends no
// event.

package dispatcher

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Defaults of the stream.
const (
	DefaultKeepAlive          = 15 * time.Second
	DefaultStreamWriteTimeout = 10 * time.Second
)

// streamBatch bounds the events one query of a stream reads.
const streamBatch = 200

// streamListenRetry is the wait before the stream listens again after an error.
const streamListenRetry = time.Second

// wakeup tells the open streams that there may be new events. It never blocks.
type wakeup struct {
	mu sync.Mutex
	ch chan struct{}
}

// wait returns a channel that is closed by the next wake.
func (w *wakeup) wait() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ch == nil {
		w.ch = make(chan struct{})
	}
	return w.ch
}

func (w *wakeup) wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ch != nil {
		close(w.ch)
		w.ch = nil
	}
}

// RunStream wakes the open streams whenever an event is committed, until ctx
// ends. Without it a stream sends new events with its next keep-alive only.
func (s *Server) RunStream(ctx context.Context) {
	for {
		err := s.store.Listen(ctx, s.wakeup.wake)
		if ctx.Err() != nil {
			return
		}
		s.log.Warn("stream cannot listen for events", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(streamListenRetry):
		}
	}
}

// reader checks the read token of a request; a missing, unknown, revoked or
// worker token is 401.
func (s *Server) reader(w http.ResponseWriter, r *http.Request) (store.Reader, string, bool) {
	rec := recordOf(r.Context())
	token, ok := bearer(r)
	if !ok {
		rec.set(func(r *record) { r.outcome = "no_token" })
		httpError(w, http.StatusUnauthorized, "a bearer token is required")
		return store.Reader{}, "", false
	}
	reader, err := s.store.AuthenticateReader(r.Context(), token)
	switch {
	case errors.Is(err, store.ErrUnknownToken):
		rec.set(func(r *record) { r.outcome = "unknown_token" })
		httpError(w, http.StatusUnauthorized, "unknown token")
	case errors.Is(err, store.ErrRevokedToken):
		rec.set(func(r *record) { r.outcome = "revoked_token" })
		httpError(w, http.StatusUnauthorized, "revoked token")
	case err != nil:
		s.internal(w, r, err)
	default:
		rec.set(func(r *record) { r.user = reader.User })
		return reader, token, true
	}
	return store.Reader{}, "", false
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeState(w, r, reader)
	}
}

// writeState answers GET /v1/state for a reader, on either listener.
func (s *Server) writeState(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	// One answer sees one state of the repositories.
	set := s.repositories()
	users := set.Users()
	state, err := s.store.ReadState(r.Context(), reader, users, inWorkOf(set))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := readState(state, s.now())
	addVersions(&out, s.version)
	addTakeOver(&out, s.flows)
	out.Backup = readBackup(state.LastBackup, s.backupWarn, s.now())
	// After the database: an issue accepted in between shows as an event after
	// the position of the state.
	s.addBlocked(&out, reader, set, users)
	for i, b := range out.BlockedIssues {
		out.BlockedIssues[i].Priority, out.BlockedIssues[i].RaisedBy = priorityOf(state.Priorities, b.Repo, b.Number)
	}
	if err := s.addIdle(r.Context(), &out, reader, users); err != nil {
		s.internal(w, r, err)
		return
	}
	out.Rhythms, err = RhythmStatuses(r.Context(), s.store, func(kind string) []config.RepoRhythm {
		// Each belongs to the user of its repository.
		return slices.DeleteFunc(set.Rhythms(kind), func(rh config.RepoRhythm) bool {
			return !reader.All && users[rh.Repo] != reader.User
		})
	}, s.now())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if out.SecretAlerts, err = secretAlerts(r.Context(), s.store, reader, set, users); err != nil {
		s.internal(w, r, err)
		return
	}
	data, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// priorityOf is the priority of an issue and the issue that raises it, both
// empty for a normal one.
func priorityOf(priorities []store.IssuePriority, repo string, number int) (priority, raisedBy string) {
	for _, p := range priorities {
		if p.Ref.Number == number && strings.EqualFold(p.Ref.Repo, repo) {
			if p.RaisedBy != nil {
				raisedBy = p.RaisedBy.String()
			}
			return string(p.Priority), raisedBy
		}
	}
	return "", ""
}

// addVersions names the version of the dispatcher and marks the workers with
// another one. A worker of an unknown version is not marked.
func addVersions(out *protocol.ReadState, version string) {
	out.DispatcherVersion = version
	for i, w := range out.Workers {
		out.Workers[i].VersionDiffers = version != "" && w.Version != "" && w.Version != version
	}
}

// readBackup is the last good backup as the state names it. It is too old when
// it ended longer ago than warnAfter; without one, or with a zero warnAfter,
// nothing is.
func readBackup(last *time.Time, warnAfter time.Duration, now time.Time) *protocol.ReadBackup {
	if last == nil {
		return &protocol.ReadBackup{}
	}
	at := last.UTC()
	return &protocol.ReadBackup{At: &at, TooOld: warnAfter > 0 && now.Sub(at) > warnAfter}
}

// addBlocked adds to the state what the reader may see of the blocked issues,
// the unread repositories and those that cannot be read: each belongs to the user of its repository.
func (s *Server) addBlocked(out *protocol.ReadState, reader store.Reader, set ReadRepositories,
	users map[string]string) {
	var issues []store.BlockedIssue
	var unread []string
	switch {
	case s.blockedOf != nil:
		issues, unread = s.blockedOf(set.Accepted())
	case s.blocked != nil:
		issues, unread = s.blocked()
	default:
		unread = slices.Sorted(slices.Values(set.Accepted()))
	}
	// An item is shown with what it waits for, also to a reader who owns the
	// item and not its repository.
	listed := map[string]bool{}
	blockers := map[string][]string{}
	for _, i := range issues {
		blockers[strings.ToLower(i.Ref.String())] = i.Blockers
	}
	for n, item := range out.Items {
		ref := strings.ToLower(store.ItemRef{Repo: item.Repo, Number: item.Number}.String())
		if item.Step == flow.StepHandover && item.Inactive == "" && len(blockers[ref]) > 0 &&
			startsAnew(s.flows, item.Flow.Name, item.Flow.Version) {
			out.Items[n].WaitsForBlockers = blockers[ref]
			listed[ref] = true
		}
	}
	userOf := func(repo string) string {
		for name, user := range users {
			if strings.EqualFold(name, repo) {
				return user
			}
		}
		return ""
	}
	visible := func(repo string) bool { return reader.All || userOf(repo) == reader.User }
	out.BlockedIssues, out.UnreadRepos = []protocol.ReadBlockedIssue{}, []string{}
	for _, i := range issues {
		if visible(i.Ref.Repo) || listed[strings.ToLower(i.Ref.String())] {
			out.BlockedIssues = append(out.BlockedIssues, protocol.ReadBlockedIssue{
				Repo: i.Ref.Repo, Number: i.Ref.Number, Title: i.Title, User: userOf(i.Ref.Repo),
				Blockers: i.Blockers, ReadAt: i.ReadAt.UTC(),
			})
		}
	}
	for _, repo := range unread {
		if visible(repo) {
			out.UnreadRepos = append(out.UnreadRepos, repo)
		}
	}
	if s.unreadableOf == nil {
		return
	}
	for _, r := range s.unreadableOf(set.Accepted()) {
		if visible(r.Repo) {
			out.UnreadableRepos = append(out.UnreadableRepos, protocol.ReadUnreadableRepo{
				Repo: r.Repo, Code: r.Code, Reason: r.Reason, Branch: r.Branch, Since: r.Since.UTC(),
			})
		}
	}
}

func readState(st store.State, now time.Time) protocol.ReadState {
	out := protocol.ReadState{
		Version: protocol.ReadVersion, Position: st.Position, ReadAt: now.UTC(),
		Workers: []protocol.ReadWorker{}, Items: []protocol.ReadItem{},
		WaitingJobs: []protocol.ReadWaitingJob{}, Leases: []protocol.ReadLease{}, Pauses: []protocol.ReadPause{},
		Tasks: []protocol.ReadTask{}, Releases: readReleases(st.Releases), RedBases: []protocol.ReadRedBase{},
	}
	for _, b := range st.RedBases {
		out.RedBases = append(out.RedBases, protocol.ReadRedBase{
			Repo: b.Repo, Branch: b.Branch, Commit: b.Commit, Since: b.Since.UTC(), URL: b.URL,
		})
	}
	for _, p := range st.Pauses {
		out.Pauses = append(out.Pauses, protocol.ReadPause{Repo: p.Repo, Kind: p.Kind, Reason: p.Reason, By: p.By, Since: p.Since.UTC()})
	}
	if d := st.CostDay; d != nil {
		limit := &protocol.ReadCostLimit{
			Day: d.Start.Format(time.DateOnly), TimeZone: d.Start.Location().String(),
			LimitUSD: d.LimitUSD, SpentUSD: d.SpentUSD, State: protocol.CostBelow,
			SessionsWithoutCost: d.UnknownCount, WithoutCost: []string{},
		}
		switch {
		case d.Reached():
			limit.State = protocol.CostReached
		case d.Near():
			limit.State = protocol.CostNear
		}
		for _, u := range d.Unknown {
			limit.WithoutCost = append(limit.WithoutCost, u.Name())
		}
		out.CostLimit = limit
	}
	for _, w := range st.Workers {
		worker := protocol.ReadWorker{
			User: w.User, Name: w.Name, UserDisabled: w.UserDisabled, Version: w.Version, Tags: w.Tags, Slots: w.Slots, Used: w.Used,
			Free: max(w.Slots-w.Used, 0), AccountsAtLimit: []protocol.LimitAccount{},
			KeptWorktrees: w.KeptWorktrees, KeptBytes: w.KeptBytes, Preconditions: w.Preconditions, Harnesses: readHarnesses(w.Harnesses),
		}
		for _, k := range w.Kept {
			kept := protocol.ReadKept{
				Job: jobPrefix + strconv.FormatInt(k.JobID, 10), Lease: leasePrefix + strconv.FormatInt(k.LeaseID, 10),
				Title: k.Title, Ended: k.Ended,
			}
			if k.Item != nil {
				kept.Repo, kept.Number = k.Item.Repo, k.Item.Number
				if k.Item.Kind != store.KindIssue {
					kept.Kind = string(k.Item.Kind)
				}
			}
			worker.Kept = append(worker.Kept, kept)
		}
		worker.SlotsBy = protocol.SlotsByMaximum
		if w.Applied != nil {
			current := *w.Applied == w.Revision
			worker.FollowsSettings, worker.SettingsRevision, worker.SettingsCurrent = true, w.Applied, &current
			worker.MaxSlots, worker.RefusedSettings = w.MaxSlots, w.Refused
		}
		if !w.Until.IsZero() {
			until := w.Until.UTC()
			worker.SlotsUntil = &until
		}
		if l := w.Limit; l != nil {
			// A number of the schedule above the maximum counts as the maximum.
			n := min(l.Slots, w.Slots)
			worker.Limit = &n
			worker.Free = max(n-w.Used, 0)
			worker.LimitUntil = worker.SlotsUntil
			worker.SlotsBy = protocol.SlotsByHand
			if l.Scheduled {
				worker.SlotsBy = protocol.SlotsBySchedule
			}
		}
		if worker.Tags == nil {
			worker.Tags = []string{}
		}
		if w.LastSeen != nil {
			seen := w.LastSeen.UTC()
			worker.LastSeen = &seen
		}
		for _, a := range w.AtLimit {
			worker.AccountsAtLimit = append(worker.AccountsAtLimit,
				protocol.LimitAccount{Harness: a.Harness, Account: a.Account, ResetsAt: a.ResetsAt})
		}
		out.Workers = append(out.Workers, worker)
	}
	for _, i := range st.Items {
		var since *time.Time
		if i.HandoverSince != nil {
			at := i.HandoverSince.UTC()
			since = &at
		}
		out.Items = append(out.Items, protocol.ReadItem{
			Repo: i.Ref.Repo, Number: i.Ref.Number, Title: i.Title, User: i.User, Step: i.Step, HandoverReason: i.HandoverReason, HandoverCode: i.HandoverCode, HandoverSince: since, Inactive: i.Inactive,
			SessionsUsed: i.SessionsUsed, Budget: i.Budget, Pull: i.Pull, Flow: protocol.ReadFlow{Name: i.FlowName, Version: i.FlowVersion},
			WaitsForRedBase: i.WaitsForRedBase,
		})
	}
	for i, item := range out.Items {
		out.Items[i].Priority, out.Items[i].RaisedBy = priorityOf(st.Priorities, item.Repo, item.Number)
	}
	for _, j := range st.WaitingJobs {
		out.WaitingJobs = append(out.WaitingJobs, readWaitingJob(j))
	}
	for _, l := range st.Leases {
		out.Leases = append(out.Leases, readLease(l))
	}
	for _, t := range st.Tasks {
		task := protocol.ReadTask{
			Repo: t.Ref.Repo, Number: t.Ref.Number, Kind: t.FlowName, User: t.User, Step: t.Step, Reason: t.Reason,
			SessionsUsed: t.SessionsUsed, Budget: t.Budget, Flow: protocol.ReadFlow{Name: t.FlowName, Version: t.FlowVersion},
			OvertakenBy: t.OvertakenBy, DismissedBy: t.DismissedBy, Settled: t.Settled,
		}
		if t.RequestedAt != nil {
			at := t.RequestedAt.UTC()
			task.RequestedAt = &at
		}
		if t.EndedAt != nil {
			at := t.EndedAt.UTC()
			task.EndedAt = &at
		}
		for _, w := range t.Wrote {
			task.Wrote = append(task.Wrote, protocol.ReadWritten{Type: w.Type, Number: w.Number})
		}
		if t.Waiting != nil {
			job := readWaitingJob(*t.Waiting)
			job.Repo = t.Ref.Repo
			task.Waiting = &job
		}
		if t.Lease != nil {
			lease := readLease(*t.Lease)
			lease.Repo = t.Ref.Repo
			task.Lease = &lease
		}
		out.Tasks = append(out.Tasks, task)
	}
	return out
}

// readReleases keeps of each repository its open release and the last ended
// one. The rows are the two newest of each, the newest first, so the second of a
// repository counts only behind an open one.
func readReleases(rows []store.ReleaseRow) []protocol.ReadRelease {
	out := []protocol.ReadRelease{}
	for _, row := range rows {
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].Repo, row.Ref.Repo) && !out[n-1].Open {
			continue
		}
		out = append(out, readRelease(row))
	}
	return out
}

func readRelease(row store.ReleaseRow) protocol.ReadRelease {
	release := protocol.ReadRelease{
		Repo: row.Ref.Repo, Number: row.Ref.Number, User: row.User, Step: row.Step,
		Open: !slices.Contains(flow.ReleaseEndSteps(), row.Step), Items: []int{},
	}
	var st flow.ReleaseState
	// A state that cannot be read ends the release at its next event.
	// No command takes it either.
	readable := true
	if len(row.State) > 0 && json.Unmarshal(row.State, &st) != nil {
		st, readable = flow.ReleaseState{}, false
	}
	if release.Open && readable {
		release.Commands = flow.ReleaseCommands(row.Step, st)
	}
	if !release.Open && row.StepChangedAt != nil {
		at := row.StepChangedAt.UTC()
		release.EndedAt = &at
	}
	release.Commit = st.Commit
	if m := st.Milestone; m != nil {
		release.Milestone = &protocol.ReadMilestone{Number: m.Number, Title: m.Title}
		release.Left = st.Left
	}
	release.Items = append(release.Items, st.Items...)
	if c := st.Candidate; c != nil {
		release.Candidate = &protocol.ReadCandidate{Commit: c.Commit, Version: c.Version, URL: c.URL}
	}
	if st.Run != nil {
		release.RunURL = st.Run.URL
	}
	// After the merge the release run is the one to look at.
	if st.Deploy != nil {
		release.RunURL = st.Deploy.URL
	}
	switch {
	case !release.Open:
		release.Reason = st.Reason
		if row.Step == flow.StepReleased {
			release.ReleasedVersion = st.Version
		}
	case row.Step == flow.StepNew:
		release.Waiting = "the dispatcher"
	default:
		release.Waiting, release.NeedsPerson = st.Waiting, flow.ReleaseNeedsPerson(row.Step)
	}
	return release
}

func readWaitingJob(j store.WaitingJob) protocol.ReadWaitingJob {
	overlaps := ""
	if j.Overlaps != nil {
		overlaps = j.Overlaps.String()
	}
	return protocol.ReadWaitingJob{
		Place: j.Place, Overlaps: overlaps, RepairsRedBase: j.RepairsRedBase,
		Job: jobPrefix + strconv.FormatInt(j.JobID, 10), Repo: j.Item.Repo, Number: j.Item.Number,
		User: j.User, Role: j.Role, Since: j.Since.UTC(), Needs: append([]string{}, j.Needs...), Reason: j.Reason,
	}
}

func readLease(l store.LiveLease) protocol.ReadLease {
	return protocol.ReadLease{
		Job: jobPrefix + strconv.FormatInt(l.JobID, 10), Lease: leasePrefix + strconv.FormatInt(l.LeaseID, 10),
		Repo: l.Item.Repo, Number: l.Item.Number, User: l.User, Worker: l.Worker, Role: l.Role,
		Since: l.Since.UTC(), ExpiresAt: l.ExpiresAt.UTC(),
	}
}

func (s *Server) findings(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeFindings(w, r, reader)
	}
}

// writeFindings answers GET /v1/findings for a reader, on either listener. An
// item the reader may not see is answered as one that does not exist.
func (s *Server) writeFindings(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	rec := recordOf(r.Context())
	item, ok := itemOf(r)
	if !ok {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, "repo=<owner/repo> and number=<n> are required")
		return
	}
	reviews, err := s.store.ReadReviews(r.Context(), reader, s.repositories().Users(), item, flow.RoleReview)
	if errors.Is(err, store.ErrNotFound) {
		rec.set(func(r *record) { r.outcome = "no_item" })
		httpError(w, http.StatusNotFound, "no such item")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := protocol.ReadFindings{
		Version: protocol.ReadVersion, Repo: item.Repo, Number: item.Number, Reviews: []protocol.ReadReview{},
	}
	for _, review := range reviews {
		out.Reviews = append(out.Reviews, protocol.ReadReview{
			Job: jobPrefix + strconv.FormatInt(review.JobID, 10), Time: review.Time.UTC(),
			Verdict: review.Result.Verdict, Commit: review.Result.Commit,
			Findings: append([]protocol.Finding{}, review.Result.Findings...),
			Evidence: review.Result.Evidence,
		})
	}
	data, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// itemOf reads the item named by the query parameters repo and number.
func itemOf(r *http.Request) (store.ItemRef, bool) {
	repo := r.URL.Query().Get("repo")
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	return store.ItemRef{Repo: repo, Number: number},
		repo != "" && err == nil && number > 0 && number <= math.MaxInt32
}

func (s *Server) itemEvents(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeItemEvents(w, r, reader)
	}
}

// writeItemEvents answers GET /v1/item-events for a reader, on either
// listener: one part of the events of an item, as messages of the stream. An
// item the reader may not see is answered as one that does not exist.
func (s *Server) writeItemEvents(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	rec := recordOf(r.Context())
	invalid := func(message string) {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, message)
	}
	item, ok := itemOf(r)
	if !ok {
		invalid("repo=<owner/repo> and number=<n> are required")
		return
	}
	query := r.URL.Query()
	after, limit := int64(0), streamBatch
	if text := query.Get("after"); text != "" {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < 0 {
			invalid("after=<position> is not a position")
			return
		}
		after = n
	}
	if text := query.Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > streamBatch {
			invalid(fmt.Sprintf("limit=<n> is from 1 to %d", streamBatch))
			return
		}
		limit = n
	}
	users := s.repositories().Users()
	err := s.store.ItemVisible(r.Context(), reader, users, item)
	if errors.Is(err, store.ErrNotFound) {
		rec.set(func(r *record) { r.outcome = "no_item" })
		httpError(w, http.StatusNotFound, "no such item")
		return
	}
	var end int64
	if err == nil {
		end, err = s.store.StreamEnd(r.Context())
	}
	if err == nil && after > end {
		rec.set(func(r *record) { r.outcome = "beyond_end" })
		httpError(w, http.StatusConflict, "the position is beyond the last one; start again")
		return
	}
	var events []store.StreamEvent
	var next int64
	if err == nil {
		events, next, err = s.store.ReadItemEvents(r.Context(), reader, users, item, after, end, limit)
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := protocol.ReadItemEvents{
		Version: protocol.ReadVersion, Repo: item.Repo, Number: item.Number,
		Events: []protocol.ReadEvent{}, Position: next, More: next < end,
	}
	for _, ev := range events {
		out.Events = append(out.Events, readEvent(ev))
	}
	data, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// position is where a stream starts: the header Last-Event-ID, else the query
// parameter after.
func position(r *http.Request) (int64, bool) {
	text := r.Header.Get("Last-Event-ID")
	if text == "" {
		text = r.URL.Query().Get("after")
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil && n >= 0
}

// connKey is the context key of the connection of a request.
type connKey struct{}

// streamWriter writes to a stream with a deadline for each write, and lets a
// stop of the server break a write that is stalled.
type streamWriter struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration

	// conn is the TCP connection of the stream, which carries nothing else
	// (Serve speaks HTTP/1.1 only); nil if Serve does not serve the request.
	conn net.Conn

	mu                     sync.Mutex
	writing, stopped, done bool
}

// deadline sets the write deadline unless the stream was stopped. A zero time
// is no deadline: nothing bounds the pause between two writes.
func (sw *streamWriter) deadline(t time.Time) error {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.stopped {
		return context.Canceled
	}
	return sw.rc.SetWriteDeadline(t)
}

// stop breaks a write in progress; it does nothing after finish. A connection
// whose write is stalled is closed: the close of TLS would else wait seconds
// for the reader to take its alert.
func (sw *streamWriter) stop() {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if !sw.done {
		sw.stopped = true
		_ = sw.rc.SetWriteDeadline(time.Now())
		if sw.writing && sw.conn != nil {
			_ = sw.conn.Close()
		}
	}
}

// finish bounds what the server still writes after the handler returns.
func (sw *streamWriter) finish() {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.done = true
	if !sw.stopped {
		_ = sw.rc.SetWriteDeadline(time.Now().Add(sw.timeout))
	}
}

func (sw *streamWriter) setWriting(writing bool) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.writing = writing
}

func (sw *streamWriter) send(data []byte) error {
	sw.setWriting(true)
	defer sw.setWriting(false)
	if err := sw.deadline(time.Now().Add(sw.timeout)); err != nil {
		return err
	}
	if _, err := sw.w.Write(data); err != nil {
		return err
	}
	if err := sw.rc.Flush(); err != nil {
		return err
	}
	return sw.deadline(time.Time{})
}

// streamEnded says why what a stream was opened with holds no more; it is the
// outcome of the log line.
type streamEnded string

func (e streamEnded) Error() string { return "stream ended: " + string(e) }

// stream serves GET /v1/events for a read token.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	_, token, ok := s.reader(w, r)
	if !ok {
		return
	}
	s.writeStream(r.Context(), w, r, func(ctx context.Context) (store.Reader, error) {
		reader, err := s.store.AuthenticateReader(ctx, token)
		if errors.Is(err, store.ErrUnknownToken) || errors.Is(err, store.ErrRevokedToken) {
			err = streamEnded("token_ended")
		}
		return reader, err
	})
}

// writeStream answers GET /v1/events until ctx ends or current returns a
// streamEnded. current says who reads now. It runs outside the request timeout
// and holds no database connection while it writes or waits. A cause of ctx
// that is a streamEnded is logged as the outcome.
func (s *Server) writeStream(ctx context.Context, w http.ResponseWriter, r *http.Request,
	current func(context.Context) (store.Reader, error)) {
	rec := recordOf(r.Context())
	after, ok := position(r)
	if !ok {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, "a position is required: after=<position> or Last-Event-ID")
		return
	}
	end, err := s.store.StreamEnd(r.Context())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if after > end {
		rec.set(func(r *record) { r.outcome = "beyond_end" })
		httpError(w, http.StatusConflict, "the position is beyond the last one; read the state again")
		return
	}

	sw := &streamWriter{w: w, rc: http.NewResponseController(w), timeout: s.streamWrite}
	if raw, ok := r.Context().Value(connKey{}).(*tls.Conn); ok {
		sw.conn = raw.NetConn()
	}
	// The server's deadlines are those of a short request.
	if err := errors.Join(sw.rc.SetReadDeadline(time.Time{}), sw.deadline(time.Time{})); err != nil {
		s.internal(w, r, err)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		var ended streamEnded
		if errors.As(context.Cause(ctx), &ended) {
			rec.set(func(r *record) { r.outcome = string(ended) })
		}
	}()
	unhook := context.AfterFunc(s.stopping, func() {
		cancel()
		sw.stop()
	})
	defer func() {
		unhook()
		sw.finish()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rec.set(func(r *record) { r.outcome = "streamed" })
	if err := sw.send(nil); err != nil {
		return
	}

	keepAlive := time.NewTicker(s.keepAlive)
	defer keepAlive.Stop()
	for ctx.Err() == nil {
		// Taken before the read, so an event committed during it is not missed.
		woken := s.wakeup.wait()
		// The token must still hold, and may read what it reads now.
		reader, err := current(ctx)
		var ended streamEnded
		if errors.As(err, &ended) {
			rec.set(func(r *record) { r.outcome = string(ended) })
			return
		}
		var events []store.StreamEvent
		if err == nil {
			events, after, err = s.store.ReadStream(ctx, reader, s.repositories().Users(), after, streamBatch)
		}
		if err != nil {
			if ctx.Err() == nil {
				rec.set(func(r *record) { r.outcome = "error" })
				s.log.Error("stream failed", "error", err)
			}
			return
		}
		if len(events) > 0 {
			var buf bytes.Buffer
			for _, ev := range events {
				// A batch to a slow reader may outlast what holds it open.
				if ctx.Err() != nil {
					return
				}
				if _, err := current(ctx); errors.As(err, &ended) {
					rec.set(func(r *record) { r.outcome = string(ended) })
					return
				}
				if err := writeMessage(&buf, ev); err != nil {
					s.log.Error("stream failed", "error", err)
					return
				}
				// One message per write, so the deadline is per message.
				if err := sw.send(buf.Bytes()); err != nil {
					return
				}
				buf.Reset()
			}
			keepAlive.Reset(s.keepAlive)
			if len(events) == streamBatch {
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-woken:
		case <-keepAlive.C:
			if err := sw.send([]byte(": keep-alive\n\n")); err != nil {
				return
			}
		}
	}
}

// writeMessage writes one event as an SSE message.
func writeMessage(buf *bytes.Buffer, ev store.StreamEvent) error {
	data, err := json.Marshal(readEvent(ev))
	if err != nil {
		return fmt.Errorf("event at %d: %w", ev.Stream, err)
	}
	fmt.Fprintf(buf, "id: %d\ndata: %s\n\n", ev.Stream, data)
	return nil
}

// readEvent is an event as a reader gets it.
func readEvent(ev store.StreamEvent) protocol.ReadEvent {
	msg := protocol.ReadEvent{
		Version: protocol.ReadVersion, Position: ev.Stream, Time: ev.Time.UTC(), Type: ev.Type,
		Data: eventData(ev),
	}
	if ev.Item != nil {
		ref := &protocol.ReadItemRef{Repo: ev.Item.Repo, Number: ev.Item.Number}
		// A release has numbers of its own, so it is not named as an item: a
		// reader would take it for the issue of that number.
		if ev.Item.Kind == store.KindRelease {
			msg.Release = ref
		} else {
			msg.Item = ref
		}
	}
	if ev.Worker != "" {
		msg.Worker = &protocol.ReadWorkerRef{User: ev.WorkerUser, Name: ev.Worker}
	}
	return msg
}
