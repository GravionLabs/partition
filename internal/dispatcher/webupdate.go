// The update of the workers in the web app (docs/read.md): POST
// /v1/update-workers starts it as partition update --workers does, by
// store.RequestUpdate. Which worker is asked next is decided in updatestep.go
// alone.

package dispatcher

import (
	"context"
	"errors"
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// updateStarter stores the version the workers are asked for.
type updateStarter interface {
	RequestUpdate(ctx context.Context, version, by string, via ...store.Via) (changed bool, err error)
}

// errReleaseUnread says that the release of the dispatcher could not be read.
var errReleaseUnread = errors.New("the release of the dispatcher cannot be read")

// startWorkersUpdate has the workers asked for the version own of this
// dispatcher, for the person by with an account. A refusal is a takeRefusal.
func startWorkersUpdate(ctx context.Context, starter updateStarter, releases *Releases, own, by string,
	account webauth.Account) (changed bool, err error) {
	if !isAdmin(account) {
		return false, refused(protocol.RefusedNoRight, "the update of the workers needs the role admin")
	}
	if !isRelease(own) {
		return false, refused(protocol.RefusedNoRelease, "%s", noRelease)
	}
	if releases == nil {
		return false, errReleaseUnread
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	// Asked at each start: a release may be withdrawn at any time.
	release, err := releases.find(ctx, own)
	if err != nil {
		return false, errors.Join(errReleaseUnread, err)
	}
	if release.Withdrawn {
		reason := release.Reason
		if reason == "" {
			reason = "no reason is given"
		}
		return false, refused(protocol.RefusedReleaseWithdrawn, "%s", reason)
	}
	return starter.RequestUpdate(ctx, own, by, store.ViaWeb)
}

// updateWorkersHandler serves POST /v1/update-workers to an admin.
func (s *Server) updateWorkersHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
		if !ok {
			return
		}
		if _, ok := decodeBody(q, protocol.DecodeUpdateWorkers); !ok {
			return
		}
		err := s.refuseDuringUpdate(r.Context())
		changed := false
		if err == nil {
			changed, err = startWorkersUpdate(r.Context(), s.store, s.releases, s.version, q.reader.User, q.account)
		}
		var refusal *takeRefusal
		switch {
		case errors.As(err, &refusal) && refusal.code == protocol.RefusedNoRight:
			q.refuse(http.StatusForbidden, refusal.code)
		case errors.As(err, &refusal):
			recordOf(r.Context()).set(func(r *record) { r.outcome = refusal.code })
			writeJSON(w, http.StatusConflict, map[string]string{"error": refusal.code, "message": refusal.message})
		case errors.Is(err, errReleaseUnread):
			s.log.Error("the update of the workers is not started", "error", err)
			q.refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
		case err != nil:
			s.internal(w, r, err)
		default:
			q.done("", protocol.UpdateWorkersResponse{
				Version: protocol.ReadVersion, WantedVersion: s.version, Changed: changed,
			})
		}
	}
}
