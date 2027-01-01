// The check for updates in the web app (docs/read.md): POST /v1/check-update has
// the newest release of partition read at once. It starts no update.

package dispatcher

import (
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/webauth"
)

// checkUpdateHandler serves POST /v1/check-update to an admin. A read that
// failed is an answer too, which says so.
func (s *Server) checkUpdateHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
		if !ok {
			return
		}
		if _, ok := decodeBody(q, protocol.DecodeCheckUpdate); !ok {
			return
		}
		if !isAdmin(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		if s.releases == nil || !isRelease(s.version) {
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedNoRelease })
			writeJSON(w, http.StatusConflict, map[string]string{"error": protocol.RefusedNoRelease, "message": ownBuild})
			return
		}
		if err := s.releases.check(r.Context(), s.now()); err != nil {
			s.log.Warn("the newest release of partition is not read", "error", err)
		}
		q.done("", protocol.CheckUpdateResponse{
			Version: protocol.ReadVersion, NewestRelease: *s.releases.read(s.version),
		})
	}
}
