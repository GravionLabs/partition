// The writes of the web listener on pauses, priorities, the slots of workers
// and handed-over items (ADR 0007, docs/read.md): those of partition pause,
// unpause, priority, slots and item resume, with the rights of the roles instead of those
// of the machine.

package dispatcher

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// workStore is what these writes change and read; *store.Store is one.
type workStore interface {
	ItemVisible(ctx context.Context, reader store.Reader, repoUsers map[string]string, item store.ItemRef) error
	ReadReviews(ctx context.Context, reader store.Reader, repoUsers map[string]string, item store.ItemRef, role string) ([]store.Review, error)
	Pause(ctx context.Context, repo, reason, by string, via ...store.Via) (held store.Pause, changed bool, err error)
	PauseNewItems(ctx context.Context, repo, reason, by string, via ...store.Via) (held store.Pause, changed bool, err error)
	Unpause(ctx context.Context, repo, by string, via ...store.Via) (held store.Pause, changed bool, err error)
	Pauses(ctx context.Context) (store.Pauses, error)
	SetPriority(ctx context.Context, ref store.ItemRef, to store.Priority, by string, via ...store.Via) (store.PriorityChange, error)
	LimitSlots(ctx context.Context, user, worker string, n int, until time.Time, by string, via ...store.Via) (store.WorkerSlots, error)
	UnlimitSlots(ctx context.Context, user, worker, by string, via ...store.Via) (w store.WorkerSlots, changed bool, err error)
}

// runningWork carries out the writes of a person on the work that runs: pauses,
// priorities, slots, and items and tasks that are with a person or taken over.
type runningWork struct {
	callers      *callers
	store        workStore
	repositories func() ReadRepositories
	// take, moveOn and dismiss each decide and write in one transaction.
	// moveOn gives the item back or, with solve, asks for it to be solved.
	take    func(ctx context.Context, ref store.ItemRef, who taker) error
	moveOn  func(ctx context.Context, ref store.ItemRef, who taker, solve *flow.SolveRequested) error
	dismiss func(ctx context.Context, ref store.ItemRef, who taker) (changed bool, err error)
}

// userOf is the user of a repository, empty for one that is not known.
func userOf(set ReadRepositories, repo string) string {
	for name, user := range set.Users() {
		if strings.EqualFold(name, repo) {
			return user
		}
	}
	return ""
}

// pauseHandler serves POST /v1/pause and, with pause false, /v1/unpause. The
// instance needs the role admin; a repository also takes operator from its
// user.
func (p *runningWork) pauseHandler(verifier *webauth.Verifier, pause bool) http.HandlerFunc {
	decode := protocol.DecodeUnpause
	if pause {
		decode = protocol.DecodePause
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		admin := isAdmin(q.account)
		if !mayWrite(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, decode)
		if !ok {
			return
		}
		// A repository that is not known has no user, so an operator learns
		// nothing about it.
		if !admin && (request.Repo == "" || userOf(p.repositories(), request.Repo) != q.reader.User) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		var held store.Pause
		var changed bool
		var err error
		if pause {
			set := p.store.Pause
			if request.Kind == protocol.PauseNewItems {
				set = p.store.PauseNewItems
			}
			held, changed, err = set(r.Context(), request.Repo, strings.TrimSpace(request.Reason), q.reader.User, store.ViaWeb)
		} else {
			_, changed, err = p.store.Unpause(r.Context(), request.Repo, q.reader.User, store.ViaWeb)
		}
		switch {
		case errors.Is(err, store.ErrNotGranted):
			q.refuse(http.StatusNotFound, protocol.RefusedNoRepo)
			return
		case err != nil:
			p.callers.internal(w, r, err)
			return
		}
		holding, err := p.store.Pauses(r.Context())
		if err != nil {
			p.callers.internal(w, r, err)
			return
		}
		out := protocol.PauseResponse{
			Version: protocol.ReadVersion, Repo: request.Repo, Changed: changed, Replaced: held.Replaced, Pauses: []protocol.ReadPause{},
		}
		for _, p := range holding {
			if p.Repo == "" || strings.EqualFold(p.Repo, request.Repo) {
				out.Pauses = append(out.Pauses, protocol.ReadPause{Repo: p.Repo, Kind: p.Kind, Reason: p.Reason, By: p.By, Since: p.Since.UTC()})
			}
		}
		q.done("", out)
	}
}

// priorityHandler serves POST /v1/priority, with the rights of the pause of a
// repository: admin for every one, operator for those of the person.
func (p *runningWork) priorityHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !mayWrite(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodePriority)
		if !ok {
			return
		}
		if !isAdmin(q.account) && userOf(p.repositories(), request.Repo) != q.reader.User {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		change, err := p.store.SetPriority(r.Context(), ref, store.Priority(request.Priority), q.reader.User, store.ViaWeb)
		switch {
		case errors.Is(err, store.ErrNotGranted):
			q.refuse(http.StatusNotFound, protocol.RefusedNoRepo)
			return
		case err != nil:
			p.callers.internal(w, r, err)
			return
		}
		out := protocol.PriorityResponse{
			Version: protocol.ReadVersion, Repo: change.Ref.Repo, Number: change.Ref.Number,
			Old: string(change.Old), Priority: string(change.New), Changed: change.Changed,
			State: string(change.State), UnreleasedBlockers: []string{},
		}
		for _, b := range change.Unreleased {
			out.UnreleasedBlockers = append(out.UnreleasedBlockers, b.String())
		}
		if change.RaisedBy != nil {
			out.RaisedBy = change.RaisedBy.String()
		}
		q.done(change.Ref.String(), out)
	}
}

// slotsHandler serves POST /v1/slots. It needs the role operator: with it a
// person limits their own workers, with admin too every worker.
func (p *runningWork) slotsHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !q.operator() {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeSlots)
		if !ok {
			return
		}
		// Before anything is read, so that the answer says nothing about the
		// workers of others.
		if !isAdmin(q.account) && request.User != q.reader.User {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		var slots store.WorkerSlots
		var err error
		if request.Slots == nil {
			slots, _, err = p.store.UnlimitSlots(r.Context(), request.User, request.Worker, q.reader.User, store.ViaWeb)
		} else {
			var until time.Time
			if request.Until != nil {
				until = *request.Until
			}
			slots, err = p.store.LimitSlots(r.Context(), request.User, request.Worker, *request.Slots, until, q.reader.User, store.ViaWeb)
		}
		var limit *store.LimitError
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, protocol.RefusedNoWorker)
			return
		case errors.As(err, &limit):
			q.refuseValue(limit)
			return
		case err != nil:
			p.callers.internal(w, r, err)
			return
		}
		out := protocol.SlotsResponse{
			Version: protocol.ReadVersion, User: request.User, Worker: request.Worker, Max: slots.Max, Used: slots.Used,
		}
		if l := slots.Limit; l != nil {
			out.Limit = &protocol.SlotsLimit{Slots: l.Slots, By: l.By}
			if !l.Until.IsZero() {
				until := l.Until.UTC()
				out.Limit.Until = &until
			}
		}
		q.done("", out)
	}
}

// giveBackHandler serves POST /v1/give-back, with the rights of the take-over.
func (p *runningWork) giveBackHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !q.operator() {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeGiveBack)
		if !ok {
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		err := p.store.ItemVisible(r.Context(), q.reader, p.repositories().Users(), ref)
		if err == nil {
			err = p.moveOn(r.Context(), ref,
				taker{by: q.reader.User, every: q.reader.All, web: true, repoUser: userOf(p.repositories(), ref.Repo)}, nil)
		}
		var refusal *takeRefusal
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, "no_item")
		case errors.As(err, &refusal):
			status := http.StatusConflict
			if refusal.code == protocol.RefusedNoRight {
				status = http.StatusForbidden
			}
			q.refuse(status, refusal.code)
		case err != nil:
			p.callers.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.GiveBackResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number,
			})
		}
	}
}

// solveHandler serves POST /v1/solve, Try to solve, with the rights of the
// give-back. The session is told the findings of the latest review.
func (p *runningWork) solveHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !q.operator() {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeSolve)
		if !ok {
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		reviews, err := p.store.ReadReviews(r.Context(), q.reader, p.repositories().Users(), ref, flow.RoleReview)
		if err == nil {
			solve := flow.SolveRequested{Note: request.Note}
			if len(reviews) > 0 {
				solve.Findings = reviews[len(reviews)-1].Result.Findings
			}
			err = p.moveOn(r.Context(), ref,
				taker{by: q.reader.User, every: q.reader.All, web: true, repoUser: userOf(p.repositories(), ref.Repo)}, &solve)
		}
		var refusal *takeRefusal
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, "no_item")
		case errors.As(err, &refusal):
			status := http.StatusConflict
			if refusal.code == protocol.RefusedNoRight {
				status = http.StatusForbidden
			}
			q.refuse(status, refusal.code)
		case err != nil:
			p.callers.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.SolveResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number,
			})
		}
	}
}

// dismissTaskHandler serves POST /v1/dismiss-task, with the rights of the
// give-back.
func (p *runningWork) dismissTaskHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := p.callers.write(w, r, verifier)
		if !ok {
			return
		}
		if !q.operator() {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeDismissTask)
		if !ok {
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number, Kind: store.KindTask}
		changed := false
		err := p.store.ItemVisible(r.Context(), q.reader, p.repositories().Users(), ref)
		if err == nil {
			changed, err = p.dismiss(r.Context(), ref,
				taker{by: q.reader.User, every: q.reader.All, web: true})
		}
		var refusal *takeRefusal
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, protocol.RefusedNoTask)
		case errors.As(err, &refusal):
			status := http.StatusConflict
			if refusal.code == protocol.RefusedNoRight {
				status = http.StatusForbidden
			}
			q.refuse(status, refusal.code)
		case err != nil:
			p.callers.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.DismissTaskResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number, Changed: changed,
			})
		}
	}
}
