// The writes of the web listener on pauses, priorities, the slots of workers
// and handed-over items (ADR 0007, docs/read.md): those of partition pause,
// unpause, priority, slots and item resume, with the rights of the roles instead of those
// of the machine.

package dispatcher

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// webWrite is one request of a person that changes something.
type webWrite struct {
	w       http.ResponseWriter
	r       *http.Request
	reader  store.Reader
	account webauth.Account
}

// write signs the person of a write in.
func (s *Server) write(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (webWrite, bool) {
	reader, account, ok := s.person(w, r, verifier)
	return webWrite{w: w, r: r, reader: reader, account: account}, ok
}

func (q webWrite) operator() bool { return slices.Contains(q.account.Roles, webauth.RoleOperator) }

func (q webWrite) refuse(status int, code string) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome = code })
	httpError(q.w, status, code)
}

// refuseValue refuses with the message of the check of the command.
func (q webWrite) refuseValue(err error) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome = protocol.RefusedInvalidValue })
	writeJSON(q.w, http.StatusBadRequest, map[string]string{
		"error": protocol.RefusedInvalidValue, "message": err.Error(),
	})
}

func (q webWrite) done(item string, answer any) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome, r.item = "ok", item })
	writeJSON(q.w, http.StatusOK, answer)
}

// decodeBody reads the body of a write, and answers when it cannot.
func decodeBody[T any](q webWrite, decode func([]byte) (T, error)) (T, bool) {
	return decodeBodyUpTo(q, protocol.MaxWriteBytes, decode)
}

// decodeBodyUpTo is decodeBody with a limit of the body.
func decodeBodyUpTo[T any](q webWrite, limit int64, decode func([]byte) (T, error)) (T, bool) {
	var zero T
	if kind, _, err := mime.ParseMediaType(q.r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		q.refuse(http.StatusUnsupportedMediaType, protocol.RefusedInvalid)
		return zero, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(q.w, q.r.Body, limit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		q.refuse(http.StatusRequestEntityTooLarge, protocol.RefusedTooLarge)
		return zero, false
	}
	var request T
	if err == nil {
		request, err = decode(body)
	}
	if err != nil {
		q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
		return zero, false
	}
	return request, true
}

// userOf is the user of a repository, empty for one that is not known.
func (s *Server) userOf(repo string) string {
	for name, user := range s.repositories().Users() {
		if strings.EqualFold(name, repo) {
			return user
		}
	}
	return ""
}

// pauseHandler serves POST /v1/pause and, with pause false, /v1/unpause. The
// instance needs the role admin; a repository also takes operator from its
// user.
func (s *Server) pauseHandler(verifier *webauth.Verifier, pause bool) http.HandlerFunc {
	decode := protocol.DecodeUnpause
	if pause {
		decode = protocol.DecodePause
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
		if !admin && (request.Repo == "" || s.userOf(request.Repo) != q.reader.User) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		var held store.Pause
		var changed bool
		var err error
		if pause {
			set := s.store.Pause
			if request.Kind == protocol.PauseNewItems {
				set = s.store.PauseNewItems
			}
			held, changed, err = set(r.Context(), request.Repo, strings.TrimSpace(request.Reason), q.reader.User, store.ViaWeb)
		} else {
			_, changed, err = s.store.Unpause(r.Context(), request.Repo, q.reader.User, store.ViaWeb)
		}
		switch {
		case errors.Is(err, store.ErrNotGranted):
			q.refuse(http.StatusNotFound, protocol.RefusedNoRepo)
			return
		case err != nil:
			s.internal(w, r, err)
			return
		}
		holding, err := s.store.Pauses(r.Context())
		if err != nil {
			s.internal(w, r, err)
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
func (s *Server) priorityHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
		if !isAdmin(q.account) && s.userOf(request.Repo) != q.reader.User {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		change, err := s.store.SetPriority(r.Context(), ref, store.Priority(request.Priority), q.reader.User, store.ViaWeb)
		switch {
		case errors.Is(err, store.ErrNotGranted):
			q.refuse(http.StatusNotFound, protocol.RefusedNoRepo)
			return
		case err != nil:
			s.internal(w, r, err)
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
func (s *Server) slotsHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
			slots, _, err = s.store.UnlimitSlots(r.Context(), request.User, request.Worker, q.reader.User, store.ViaWeb)
		} else {
			var until time.Time
			if request.Until != nil {
				until = *request.Until
			}
			slots, err = s.store.LimitSlots(r.Context(), request.User, request.Worker, *request.Slots, until, q.reader.User, store.ViaWeb)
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
			s.internal(w, r, err)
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
func (s *Server) giveBackHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
		err := s.store.ItemVisible(r.Context(), q.reader, s.repositories().Users(), ref)
		if err == nil {
			err = resume(r.Context(), s.store, s.flows, ref,
				taker{by: q.reader.User, every: q.reader.All, web: true, repoUser: s.userOf(ref.Repo)})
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
			s.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.GiveBackResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number,
			})
		}
	}
}

// solveHandler serves POST /v1/solve, Try to solve, with the rights of the
// give-back. The session is told the findings of the latest review.
func (s *Server) solveHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
		reviews, err := s.store.ReadReviews(r.Context(), q.reader, s.repositories().Users(), ref, flow.RoleReview)
		if err == nil {
			solve := flow.SolveRequested{Note: request.Note}
			if len(reviews) > 0 {
				solve.Findings = reviews[len(reviews)-1].Result.Findings
			}
			err = moveOn(r.Context(), s.store, s.flows, ref,
				taker{by: q.reader.User, every: q.reader.All, web: true, repoUser: s.userOf(ref.Repo)}, &solve)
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
			s.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.SolveResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number,
			})
		}
	}
}

// dismissTaskHandler serves POST /v1/dismiss-task, with the rights of the
// give-back.
func (s *Server) dismissTaskHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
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
		err := s.store.ItemVisible(r.Context(), q.reader, s.repositories().Users(), ref)
		if err == nil {
			changed, err = dismissTask(r.Context(), s.store, ref,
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
			s.internal(w, r, err)
		default:
			q.done(ref.String(), protocol.DismissTaskResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number, Changed: changed,
			})
		}
	}
}
