// The removal of kept worktrees: the write of an admin on the web listener,
// the orders to a worker in the answers to it, and its report
// (docs/worker.md#kept-branches).

package dispatcher

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// keptOrders are those an answer to the worker carries. When they cannot be
// read the answer has none and the log says why: an exchange does not fail for
// them.
func (s *Server) keptOrders(r *http.Request, id store.Identity) protocol.KeptOrders {
	requested, safe, err := s.store.KeptOrders(r.Context(), id.WorkerID)
	if err != nil {
		recordOf(r.Context()).context(s.log).Error("removals of kept worktrees are not sent", "exchange", exchange(r), "error", err)
		return protocol.KeptOrders{}
	}
	return protocol.KeptOrders{RemoveKept: namedLeases(requested), SafeKept: namedLeases(safe)}
}

func namedLeases(leases []store.KeptLease) []protocol.KeptLease {
	var out []protocol.KeptLease
	for _, k := range leases {
		out = append(out, protocol.KeptLease{
			Job:   jobPrefix + strconv.FormatInt(k.JobID, 10),
			Lease: leasePrefix + strconv.FormatInt(k.LeaseID, 10),
		})
	}
	return out
}

func (s *Server) keptRemoved(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.KeptRemovedRequest
	if !s.decode(w, r, &req) {
		return
	}
	var results []store.KeptResult
	for _, result := range req.Results {
		for _, k := range keptLeases([]protocol.KeptLease{result.KeptLease}) {
			results = append(results, store.KeptResult{
				KeptLease: k, Removed: result.Outcome == protocol.KeptOutcomeRemoved, Reason: result.Reason,
			})
		}
	}
	if err := s.store.ReportKeptRemovals(r.Context(), id.WorkerID, id.User, id.Worker, results); err != nil {
		s.internal(w, r, err)
		return
	}
	recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
	s.reply(w, r, http.StatusOK, &protocol.KeptRemovedResponse{Header: header, Status: protocol.StatusOK})
}

// keptRemoveHandler serves POST /v1/kept-remove, for the role admin only.
func (s *Server) keptRemoveHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
		if !ok {
			return
		}
		if !isAdmin(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeKeptRemove)
		if !ok {
			return
		}
		var one *store.KeptLease
		if !request.AllSafe {
			named := keptLeases([]protocol.KeptLease{{Job: request.Job, Lease: request.Lease}})
			if len(named) != 1 {
				q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
				return
			}
			one = &named[0]
		}
		asked, err := s.store.RequestKeptRemoval(r.Context(), request.User, request.Worker, q.reader.User, one)
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, protocol.RefusedNoKept)
		case err != nil:
			s.internal(w, r, err)
		default:
			q.done("", protocol.KeptRemoveResponse{
				Version: protocol.ReadVersion, User: request.User, Worker: request.Worker, Asked: asked,
			})
		}
	}
}
