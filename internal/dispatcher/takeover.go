// A write of the web listener (ADR 0007, docs/read.md): a signed-in person
// takes an item over. It is the take-over of partition item take, with
// the rights of the roles instead of those of the machine.

package dispatcher

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// takeOverHandler serves POST /v1/take-over. It needs the role operator: with
// it a person takes over their own items, with admin too every item.
func (s *Server) takeOverHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.person(w, r, verifier)
		if !ok {
			return
		}
		rec := recordOf(r.Context())
		refuse := func(status int, code, message string) {
			rec.set(func(r *record) { r.outcome = code })
			httpError(w, status, message)
		}
		if !slices.Contains(account.Roles, webauth.RoleOperator) {
			refuse(http.StatusForbidden, protocol.RefusedNoRight, protocol.RefusedNoRight)
			return
		}
		if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
			refuse(http.StatusUnsupportedMediaType, "invalid", "the body is application/json")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxTakeOverBytes))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			refuse(http.StatusRequestEntityTooLarge, "invalid", "the body is larger than 4 KiB")
			return
		}
		var request protocol.TakeOverRequest
		if err == nil {
			request, err = protocol.DecodeTakeOver(body)
		}
		if err != nil {
			refuse(http.StatusBadRequest, "invalid", `the body is {"repo":"<owner/repo>","number":<n>}`)
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		users := s.repositories().Users()
		err = s.store.ItemVisible(r.Context(), reader, users, ref)
		if err == nil {
			who := taker{by: reader.User, every: reader.All, web: true}
			for name, user := range users {
				if strings.EqualFold(name, ref.Repo) {
					who.repoUser = user
				}
			}
			err = take(r.Context(), s.store, s.flows, ref, who, nil)
		}
		var refusal *takeRefusal
		switch {
		case errors.Is(err, store.ErrNotFound):
			refuse(http.StatusNotFound, "no_item", "no such item")
		case errors.As(err, &refusal):
			status := http.StatusConflict
			if refusal.code == protocol.RefusedNoRight {
				status = http.StatusForbidden
			}
			refuse(status, refusal.code, refusal.code)
		case err != nil:
			s.internal(w, r, err)
		default:
			rec.set(func(r *record) { r.outcome, r.item = "ok", ref.String() })
			// The flow hands every taken-over item over; the loop does so next.
			writeJSON(w, http.StatusOK, protocol.TakeOverResponse{
				Version: protocol.ReadVersion, Repo: ref.Repo, Number: ref.Number, Step: flow.StepHandover,
			})
		}
	}
}

// addTakeOver says for each item what its flow version allows.
func addTakeOver(out *protocol.ReadState, flows *flow.Registry) {
	for i, item := range out.Items {
		if heldBack(flows, store.KindIssue, item.Flow.Name, item.Flow.Version, item.Step) {
			continue
		}
		if f, ok := flows.Get(item.Flow.Name, item.Flow.Version); ok {
			out.Items[i].CanTakeOver = flow.Subscribed(f, flow.EventItemTakenOver)
			out.Items[i].CanGiveBack = flow.Subscribed(f, flow.EventItemResumed)
			out.Items[i].CanSolve = flow.Subscribed(f, flow.EventSolveRequested)
		}
	}
}
